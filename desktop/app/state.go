package app

import (
	"context"
	"encoding/json"
	"strings"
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
	Model         string
	ModelProvider string
	ModelSource   string
	Effort        string
	Permission    string // read-only | workspace-write | full-access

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
	modelExplicit  bool
	sessionModel   *api.Model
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
	if s.Model == "" {
		sel := s.bootstrapChoice(boot)
		s.ModelSource, s.ModelProvider, s.Model = sel.Source, sel.Provider, sel.Model
	}
	s.Workspaces = boot.Workspaces.Workspaces
	s.Hidden = boot.Workspaces.Hidden
	s.RateLimits = boot.RateLimits
	s.Pending = normalizePending(boot.Pending)
	if s.WorkDir == "" {
		// The Web UI's boot(): a remembered cwd inside a known root, then the
		// first saved workspace, then the boot directory.
		switch {
		case s.Local != nil && s.CwdAllowed(s.Local.Cwd):
			s.WorkDir = s.Local.Cwd
		case len(s.Workspaces) > 0 && s.Workspaces[0].Path != "":
			s.WorkDir = s.Workspaces[0].Path
		default:
			s.WorkDir = boot.CWD
		}
	}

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

// CwdAllowed reports whether p is a known root (the boot cwd or a saved
// workspace) or lies inside one, mirroring the Web UI's cwdAllowed(p).
func (s *State) CwdAllowed(p string) bool {
	if p == "" {
		return false
	}
	roots := make([]string, 0, len(s.Workspaces)+1)
	if s.Boot != nil && s.Boot.CWD != "" {
		roots = append(roots, s.Boot.CWD)
	}
	for _, w := range s.Workspaces {
		if w.Path != "" {
			roots = append(roots, w.Path)
		}
	}
	for _, root := range roots {
		base := strings.TrimRight(root, "/")
		if base == "" {
			// A "/" root allows every absolute path, like base + '/' -> "/".
			if strings.HasPrefix(p, "/") {
				return true
			}
			continue
		}
		if p == base || strings.HasPrefix(p, base+"/") {
			return true
		}
	}
	return false
}

// SaveCwd remembers the current workspace locally, like the Web UI's
// LS.set('cwd', p), so the next launch reopens where the user was.
func (s *State) SaveCwd(path string) {
	if s.Local == nil {
		return
	}
	s.Local.Cwd = path
	s.saveLocal()
}

// setCwd makes path the current workspace, dropping per-workspace state, and
// persists it.
func (s *State) setCwd(path string) {
	if path == "" {
		return
	}
	if path != s.WorkDir {
		s.WorkDir = path
		s.skillsCWD = ""
		s.Skills = nil
		// The file tree is per workspace; drop stale nodes.
		s.Panel.Files = FileTree{Root: path}
	}
	s.SaveCwd(path)
}

// SelectWorkspace switches the active workspace for new conversations.
func (s *State) SelectWorkspace(ctx context.Context, path string) {
	_ = ctx
	s.setCwd(path)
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

// ModelOption returns the current selection's metadata from the catalog (or
// the thread-provided session option). Matching is by the full (source,
// provider, model) triple: the same provider+model under two sources stays
// two options.
func (s *State) ModelOption() *api.Model {
	models := s.models()
	choice := s.ModelChoice()
	for i := range models {
		if modelMatchesSelection(models[i], choice) {
			return &models[i]
		}
	}
	return nil
}

// catalogModels is the bootstrap model catalog without the thread-provided
// session option. Source inference (which must never consult a guessed
// option) reads only this list.
func (s *State) catalogModels() []api.Model {
	if s.Boot == nil {
		return nil
	}
	return s.Boot.Models
}

func (s *State) models() []api.Model {
	out := append([]api.Model(nil), s.catalogModels()...)
	if s.sessionModel != nil {
		for _, m := range out {
			if m.Value == s.sessionModel.Value && m.Provider == s.sessionModel.Provider && m.Source == s.sessionModel.Source {
				return out
			}
		}
		out = append(out, *s.sessionModel)
	}
	return out
}

func modelMatchesSelection(m api.Model, sel api.ModelSelection) bool {
	return m.Value == sel.Model && m.Provider == sel.Provider && m.Source == sel.Source
}

// sourceForPair returns the source when (provider, model) belongs to exactly
// one source in the catalog. Ambiguous or unknown pairs stay empty: the
// desktop must never guess an endpoint.
func (s *State) sourceForPair(provider, model string) string {
	if provider == "" || model == "" {
		return ""
	}
	sources := map[string]bool{}
	for _, m := range s.catalogModels() {
		if m.Provider == provider && m.Value == model {
			sources[m.Source] = true
		}
	}
	if len(sources) != 1 {
		return ""
	}
	for src := range sources {
		return src
	}
	return ""
}

// sourceLabelOf resolves a source's display label from the catalog.
func (s *State) sourceLabelOf(source string) string {
	if source == "" {
		return ""
	}
	for _, m := range s.catalogModels() {
		if m.Source == source && m.SourceLabel != "" {
			return m.SourceLabel
		}
	}
	return ""
}

// bootstrapChoice is the startup default triple: the bootstrap's default pair
// plus its defaultSource, falling back to the unique catalog source only.
func (s *State) bootstrapChoice(boot api.Bootstrap) api.ModelSelection {
	sel := api.ModelSelection{Provider: boot.Provider, Model: boot.DefaultModel}
	if sel.Model == "" {
		return sel
	}
	sel.Source = firstNonEmpty(boot.DefaultSource, s.sourceForPair(sel.Provider, sel.Model))
	return sel
}

// defaultModelChoice is the config fallback: the bootstrap default triple,
// then the catalog's default entry, then its first entry.
func (s *State) defaultModelChoice() api.ModelSelection {
	if s.Boot == nil {
		return api.ModelSelection{}
	}
	if s.Boot.DefaultModel != "" {
		return s.bootstrapChoice(*s.Boot)
	}
	for _, m := range s.Boot.Models {
		if m.IsDefault {
			return api.ModelSelection{Source: m.Source, Provider: m.Provider, Model: m.Value}
		}
	}
	if len(s.Boot.Models) > 0 {
		m := s.Boot.Models[0]
		return api.ModelSelection{Source: m.Source, Provider: m.Provider, Model: m.Value}
	}
	return api.ModelSelection{}
}

// ModelChoice returns the currently selected (source, provider, model) triple.
func (s *State) ModelChoice() api.ModelSelection {
	return api.ModelSelection{Source: s.ModelSource, Provider: s.ModelProvider, Model: s.Model}
}

// SetModelChoice is the explicit user selection entry: it records the full
// triple and marks the choice as explicit for the provider-switch decision.
func (s *State) SetModelChoice(sel api.ModelSelection) {
	prev := s.ModelChoice()
	s.ModelSource = sel.Source
	s.ModelProvider = sel.Provider
	s.Model = sel.Model
	s.modelExplicit = true
	if prev.Model != "" && (prev.Source != sel.Source || prev.Provider != sel.Provider || prev.Model != sel.Model) {
		s.warnCacheBreak(cacheBreakModelMsg)
	}
}

// ModelMenuGroup is one (source, provider) group of the picker: the same
// provider under two sources stays two groups, and the group label is
// disambiguated with the source label when provider display names collide.
type ModelMenuGroup struct {
	Source      string
	SourceLabel string
	Provider    string
	Label       string
	Options     []ModelMenuOption
}

// ModelMenuOption is one model leaf under a group. Label identifies the full
// selection on the picker trigger ("provider · model"); when the provider
// display name is shared by several sources, sourceLabel is appended. The
// provider group supplies identity in the menu, so its submenu shows the model
// label alone. Selected marks the current triple.
type ModelMenuOption struct {
	Model    api.Model
	Label    string
	Selected bool
}

// ModelMenu builds the picker groups for the current catalog + session option.
func (s *State) ModelMenu() []ModelMenuGroup {
	return buildModelMenu(s.models(), s.ModelChoice())
}

func buildModelMenu(models []api.Model, current api.ModelSelection) []ModelMenuGroup {
	groups := make([]ModelMenuGroup, 0)
	groupIndex := map[string]int{}
	groupKey := func(source, provider string) string { return source + "\x00" + provider }
	seen := map[string]bool{}
	for _, m := range models {
		// An unavailable but login-capable managed source has no model id; it
		// still forms a group so the menu can offer its login action.
		if m.Value == "" && !(m.Disabled && m.LoginSupported && m.Instance != "") {
			continue
		}
		key := groupKey(m.Source, m.Provider)
		idx, ok := groupIndex[key]
		if !ok {
			idx = len(groups)
			groupIndex[key] = idx
			groups = append(groups, ModelMenuGroup{
				Source:      m.Source,
				SourceLabel: m.SourceLabel,
				Provider:    m.Provider,
				Label:       firstNonEmpty(m.ProviderLabel, m.Provider, "provider 未确认"),
			})
		}
		g := &groups[idx]
		if g.SourceLabel == "" && m.SourceLabel != "" {
			g.SourceLabel = m.SourceLabel
		}
		leafKey := key + "\x00" + m.Value
		if seen[leafKey] {
			continue
		}
		seen[leafKey] = true
		g.Options = append(g.Options, ModelMenuOption{
			Model:    m,
			Selected: modelMatchesSelection(m, current),
		})
	}
	// Disambiguate colliding provider display names with the source label,
	// then with the provider ID if names still collide (mirrors the Web UI).
	labelUse := map[string]int{}
	for i := range groups {
		labelUse[groups[i].Label]++
	}
	for i := range groups {
		g := &groups[i]
		if labelUse[g.Label] < 2 {
			continue
		}
		tag := firstNonEmpty(g.SourceLabel, g.Source)
		if tag == "" && g.Provider != "" && g.Provider != g.Label {
			tag = g.Provider
		}
		if tag != "" {
			g.Label += "（" + tag + "）"
		}
	}
	finalUse := map[string]int{}
	for i := range groups {
		finalUse[groups[i].Label]++
	}
	for i := range groups {
		g := &groups[i]
		if finalUse[g.Label] > 1 && g.Provider != "" && !strings.Contains(g.Label, g.Provider) {
			g.Label += "（" + g.Provider + "）"
		}
	}
	for i := range groups {
		g := &groups[i]
		for j := range g.Options {
			g.Options[j].Label = modelMenuLeafLabel(g.Options[j].Model, g, labelUse)
		}
	}
	return groups
}

func modelMenuLeafLabel(m api.Model, g *ModelMenuGroup, labelUse map[string]int) string {
	name := firstNonEmpty(m.Label, m.Value)
	provider := firstNonEmpty(m.ProviderLabel, m.Provider)
	if provider != "" && labelUse[provider] > 1 {
		tag := firstNonEmpty(g.SourceLabel, g.Source)
		if tag == "" && m.Provider != "" && m.Provider != provider {
			tag = m.Provider
		}
		if tag != "" {
			provider += " · " + tag
		}
	}
	if provider == "" {
		return name
	}
	return provider + " · " + name
}

// ProviderDisplayName mirrors the Web UI's providerDisplayName: the
// provider's display label, disambiguated with " · sourceLabel" when that
// display name belongs to more than one (source, provider) group, and with
// "（provider ID）" when the display label differs from the ID.
func (s *State) ProviderDisplayName(sel api.ModelSelection) string {
	models := s.models()
	label := ""
	for _, m := range models {
		if m.Provider == sel.Provider && m.Source == sel.Source {
			label = firstNonEmpty(m.ProviderLabel, m.Provider)
			break
		}
	}
	if label == "" {
		for _, m := range models {
			if m.Provider == sel.Provider {
				label = firstNonEmpty(m.ProviderLabel, m.Provider)
				break
			}
		}
	}
	if label == "" {
		label = firstNonEmpty(sel.Provider, "provider 未确认")
	}
	groups := map[string]bool{}
	for _, m := range models {
		if firstNonEmpty(m.ProviderLabel, m.Provider, "provider 未确认") == label {
			groups[m.Source+"\x00"+m.Provider] = true
		}
	}
	if len(groups) > 1 && sel.Source != "" {
		return label + " · " + firstNonEmpty(s.sourceLabelOf(sel.Source), sel.Source)
	}
	if sel.Provider != "" && label != sel.Provider {
		return label + "（" + sel.Provider + "）"
	}
	return label
}

const cacheBreakModelMsg = "已换模型：缓存前缀会全部失效，下一轮输入按全价计费；任务切换建议新开会话。"

// SetModel changes the model used for the next turn (legacy entry without a
// provider; the pair-aware UI uses SetModelChoice).
func (s *State) SetModel(value string) {
	prev := s.Model
	s.Model = value
	if prev != "" && prev != value {
		s.warnCacheBreak(cacheBreakModelMsg)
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
