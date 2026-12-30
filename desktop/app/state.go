package app

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

// State is the single source of truth the Viva pages render from. All fields
// are written on the UI thread; OpenThread is the only method the UI may call
// from a background goroutine, and it serializes its own apply step with mu.
type State struct {
	Backend Backend
	Local   *platform.LocalConfig

	// Now is the clock seam (tests inject a fake).
	Now func() time.Time

	Conn         ConnStatus
	Version      string
	CodexVersion string
	Boot         *api.Bootstrap

	Settings       api.Settings
	SettingsLoaded bool
	Workspaces     []api.WorkspaceView
	Hidden         []string
	RateLimits     json.RawMessage

	Threads             []ThreadRow
	ThreadsCursor       string
	ThreadsHasMore      bool
	SearchQuery         string
	SortMode            string // "updated" | "title"
	ArchivedFilter      string // "hide" | "only"
	ViewMode            string // "tree" | "workspace" | "attention"
	SessionLimitEnabled bool
	SessionLimitCount   int
	WorkDir             string

	// Composer selection state.
	Model      string
	Effort     string
	Permission string // read-only | workspace-write | full-access

	Current            *Conversation
	CurrentID          string
	Completion         Completion
	Pending            []api.PendingRequest
	Skills             []api.Skill
	AutoSend           *QueuedMessage
	Unread             int
	AttentionReadQueue []string
	SwitchingTo        string
	ThreadRefresh      bool

	Git    GitState
	Panel  RightPanel
	Usage  UsageState
	Cost   *api.CostResponse
	Diag   *api.DiagResponse
	Search SearchState
	Quick  QuickSwitch

	Toasts []Toast
	Banner *Banner

	// ExportRequested is set by /export for the UI to save the Markdown.
	ExportRequested bool

	// Reconnect is wired by the UI so the disconnect banner can retry.
	Reconnect func(ctx context.Context) error

	// OnTurnCompleted, when set, runs on the thread that applies events after a
	// turn finishes. main wires it to the OS notification sink.
	OnTurnCompleted func(CompletionNotice)

	mu             sync.Mutex
	skillsCWD      string
	skillsAt       time.Time
	toastSeq       int
	connBanner     bool
	resumeSeq      int
	localSeq       int
	pendingRenames []PendingRename
	manualNames    map[string]bool
	readStates     map[string]json.RawMessage
	usageByThread  map[string]api.UsageSnapshot
	drafts         map[string]string
	draftImages    map[string][]string
	imageNames     map[string]string
}

// New builds a State with defaults taken from the local config.
func New(b Backend, local *platform.LocalConfig) *State {
	if local == nil {
		local = platform.DefaultLocalConfig()
	}
	s := &State{
		Backend:             b,
		Local:               local,
		Now:                 time.Now,
		Conn:                ConnConnecting,
		SortMode:            local.SortMode,
		ArchivedFilter:      local.ArchivedFilter,
		ViewMode:            local.ViewMode,
		SessionLimitEnabled: local.SessionLimitEnabled,
		SessionLimitCount:   local.SessionLimitCount,
		manualNames:         map[string]bool{},
		readStates:          map[string]json.RawMessage{},
		usageByThread:       map[string]api.UsageSnapshot{},
		drafts:              map[string]string{},
		draftImages:         map[string][]string{},
		imageNames:          map[string]string{},
	}
	if s.SortMode != "title" {
		s.SortMode = "updated"
	}
	if s.ArchivedFilter != "only" {
		s.ArchivedFilter = "hide"
	}
	if s.ViewMode != ViewModeWorkspace && s.ViewMode != ViewModeAttention {
		s.ViewMode = ViewModeTree
	}
	s.SessionLimitEnabled, s.SessionLimitCount = NormalizeWorkspaceSessionLimit(s.SessionLimitEnabled, s.SessionLimitCount)
	s.Panel = newRightPanel(s.SettingsChangesTab())
	s.Usage = newUsageState(local)
	return s
}

func (s *State) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *State) saveLocal() {
	if s.Local == nil {
		return
	}
	_ = s.Local.Save()
}

// PendingThreads returns the sidebar rows in view order.
func (s *State) pendingCount() int { return len(s.Pending) }

// LoadBootstrap loads the first-screen data: health, bootstrap, settings,
// pending requests and the first page of threads.
func (s *State) LoadBootstrap(ctx context.Context) error {
	boot, err := s.Backend.Bootstrap(ctx)
	if err != nil {
		retry := func(ctx context.Context) error { return s.LoadBootstrap(ctx) }
		s.PushBanner("启动数据加载失败："+err.Error(), retry)
		return err
	}
	s.Boot = &boot
	if boot.Version != "" {
		s.Version = boot.Version
	}
	if v, err := s.Backend.CodexVersion(ctx); err == nil && v.Version != "" {
		s.CodexVersion = v.Version
	}
	if s.WorkDir == "" {
		s.WorkDir = boot.CWD
	}
	if s.Model == "" {
		s.Model = boot.DefaultModel
	}
	s.Workspaces = boot.Workspaces.Workspaces
	s.Hidden = boot.Workspaces.Hidden
	s.RateLimits = boot.RateLimits
	s.Pending = normalizePending(boot.Pending)

	if st, err := s.Backend.Settings(ctx); err == nil {
		s.Settings = st.Settings
		s.SettingsLoaded = true
		s.Panel.SyncFixedTabs(s.Settings.ChangesTab)
		if s.Permission == "" {
			s.Permission = DefaultPermission(s.Settings)
		}
	} else if s.Permission == "" {
		s.Permission = DefaultPermission(s.Settings)
	}

	if err := s.LoadThreads(ctx, true); err != nil {
		// LoadThreads already toasted; the banner carries a retry too.
		retry := func(ctx context.Context) error { return s.LoadThreads(ctx, true) }
		if s.Banner == nil {
			s.PushBanner("加载会话失败："+err.Error(), retry)
		}
	}
	s.refreshCounts()
	return nil
}

// LoadSettings refreshes the server-side settings.
func (s *State) LoadSettings(ctx context.Context) error {
	st, err := s.Backend.Settings(ctx)
	if err != nil {
		return err
	}
	s.Settings = st.Settings
	s.SettingsLoaded = true
	s.Panel.SyncFixedTabs(s.Settings.ChangesTab)
	return nil
}

// LoadWorkspaces refreshes the workspace list.
func (s *State) LoadWorkspaces(ctx context.Context) error {
	ws, err := s.Backend.Workspaces(ctx)
	if err != nil {
		return err
	}
	s.Workspaces = ws.Workspaces
	s.Hidden = ws.Hidden
	return nil
}

// LoadPending replaces the pending list from GET /api/pending.
func (s *State) LoadPending(ctx context.Context) error {
	resp, err := s.Backend.Pending(ctx)
	if err != nil {
		return err
	}
	s.Pending = normalizePending(resp.Pending)
	if s.Unread == 0 {
		// badge also reflects pending requests
	}
	return nil
}

// RefreshPending is an alias kept for readability at call sites.
func (s *State) RefreshPending(ctx context.Context) error { return s.LoadPending(ctx) }

// LoadDiag fetches runtime diagnostics.
func (s *State) LoadDiag(ctx context.Context) error {
	d, err := s.Backend.Diag(ctx)
	if err != nil {
		return err
	}
	s.Diag = &d
	return nil
}

// SelectWorkspace switches the active workspace for new conversations.
func (s *State) SelectWorkspace(ctx context.Context, path string) {
	if path == "" || path == s.WorkDir {
		return
	}
	s.WorkDir = path
	s.skillsCWD = ""
	s.Skills = nil
	// The file tree is per workspace; drop stale nodes.
	s.Panel.Files = FileTree{Root: path}
}

// CurrentCwd is the workspace path used for new turns and file lookups.
func (s *State) CurrentCwd() string {
	if s.Current != nil && s.Current.Cwd != "" {
		return s.Current.Cwd
	}
	return s.WorkDir
}

// TouchThreadRefresh marks the sidebar for a refresh after a turn finishes.
func (s *State) TouchThreadRefresh() { s.ThreadRefresh = true }

// ConsumeThreadRefresh returns and clears the pending refresh flag.
func (s *State) ConsumeThreadRefresh() bool {
	v := s.ThreadRefresh
	s.ThreadRefresh = false
	return v
}

// FullAccess reports whether the composer is in the unrestricted mode (used to
// colour the permission picker and auto-approve command/file requests).
func (s *State) FullAccess() bool { return s.Permission == "full-access" }

// ModelOption returns the current model's metadata from bootstrap.
func (s *State) ModelOption() *api.Model {
	for i := range s.models() {
		if s.models()[i].Value == s.Model {
			return &s.models()[i]
		}
	}
	return nil
}

func (s *State) models() []api.Model {
	if s.Boot == nil {
		return nil
	}
	return s.Boot.Models
}

// SetModel changes the model used for the next turn.
func (s *State) SetModel(value string) {
	prev := s.Model
	s.Model = value
	if prev != "" && prev != value {
		s.warnCacheBreak("已换模型：缓存前缀会全部失效，下一轮输入按全价计费；任务切换建议新开会话。")
	}
}

// SetEffort changes the reasoning effort for the next turn.
func (s *State) SetEffort(value string) {
	prev := s.Effort
	s.Effort = value
	if prev != "" && prev != value {
		s.warnCacheBreak("已改推理强度：部分上游会视为前缀变化，下一轮可能全价输入。")
	}
}

// SetPermission selects one of the three permission presets.
func (s *State) SetPermission(value string) {
	if PermissionPresetOf(value).Value != value {
		return
	}
	s.Permission = value
}

// permissionValue resolves the effective preset (defaults to workspace-write).
func (s *State) permissionValue() string {
	if s.Permission != "" {
		return PermissionPresetOf(s.Permission).Value
	}
	return DefaultPermission(s.Settings)
}

func (s *State) warnCacheBreak(msg string) {
	if s.Local != nil && !s.Local.CacheBreakWarn {
		return
	}
	if snap := s.Usage.Snapshot; snap == nil || snap.Total.TotalTokens <= 0 {
		return
	}
	s.ToastFor(msg, 5600*time.Millisecond)
}
