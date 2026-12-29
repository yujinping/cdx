package app

import (
	"context"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

// SettingsPatch carries the server-side settings to change. A nil field is
// omitted from the POST body (so the server rejects an empty patch, matching
// handleSettings).
type SettingsPatch struct {
	GitIgnoreFilter         *bool
	ChangesTab              *bool
	KeepTitleOnShortCommand *bool
	PinnedMax               *int
	AttentionReadLimit      *int
	DefaultPermission       *string
}

// Map converts the patch to the JSON body keys expected by POST /api/settings.
func (p SettingsPatch) Map() map[string]any {
	out := map[string]any{}
	if p.GitIgnoreFilter != nil {
		out["gitIgnoreFilter"] = *p.GitIgnoreFilter
	}
	if p.ChangesTab != nil {
		out["changesTab"] = *p.ChangesTab
	}
	if p.KeepTitleOnShortCommand != nil {
		out["keepTitleOnShortCommand"] = *p.KeepTitleOnShortCommand
	}
	if p.PinnedMax != nil {
		out["pinnedMax"] = *p.PinnedMax
	}
	if p.AttentionReadLimit != nil {
		out["attentionReadLimit"] = *p.AttentionReadLimit
	}
	if p.DefaultPermission != nil {
		out["defaultPermission"] = *p.DefaultPermission
	}
	return out
}

// SettingsChangesTab is the effective value of "右侧栏显示变更".
func (s *State) SettingsChangesTab() bool { return s.Settings.ChangesTab }

// SaveSettings applies a patch optimistically, calls POST /api/settings and
// rolls the local copy back when the request fails.
func (s *State) SaveSettings(ctx context.Context, patch SettingsPatch) error {
	body := patch.Map()
	if len(body) == 0 {
		return nil
	}
	prev := s.Settings
	// Optimistic apply so toggles react immediately.
	if patch.GitIgnoreFilter != nil {
		s.Settings.GitIgnoreFilter = *patch.GitIgnoreFilter
	}
	if patch.ChangesTab != nil {
		s.Settings.ChangesTab = *patch.ChangesTab
	}
	if patch.KeepTitleOnShortCommand != nil {
		s.Settings.KeepTitleOnShortCommand = *patch.KeepTitleOnShortCommand
	}
	if patch.PinnedMax != nil {
		s.Settings.PinnedMax = *patch.PinnedMax
	}
	if patch.AttentionReadLimit != nil {
		s.Settings.AttentionReadLimit = *patch.AttentionReadLimit
	}
	if patch.DefaultPermission != nil {
		s.Settings.DefaultPermission = *patch.DefaultPermission
	}
	resp, err := s.Backend.SaveSettings(ctx, body)
	if err != nil {
		s.Settings = prev
		s.Toast("保存设置失败：" + err.Error())
		return err
	}
	if resp.Settings != (api.Settings{}) {
		s.Settings = resp.Settings
	}
	s.SettingsLoaded = true
	if patch.ChangesTab != nil {
		s.Panel.SyncFixedTabs(s.Settings.ChangesTab)
	}
	if patch.GitIgnoreFilter != nil {
		// .gitignore 开关立即生效：重新拉取文件树。
		_ = s.RefreshFileTree(ctx)
	}
	if patch.DefaultPermission != nil {
		s.Permission = DefaultPermission(s.Settings)
	}
	return nil
}

// SetGitIgnoreFilter toggles hiding .gitignore'd files in the file tree.
func (s *State) SetGitIgnoreFilter(ctx context.Context, on bool) error {
	return s.SaveSettings(ctx, SettingsPatch{GitIgnoreFilter: &on})
}

// SetChangesTab toggles the fixed "变更" tab.
func (s *State) SetChangesTab(ctx context.Context, on bool) error {
	return s.SaveSettings(ctx, SettingsPatch{ChangesTab: &on})
}

// SetKeepTitleOnShortCommand toggles skipping auto-title for short commands.
func (s *State) SetKeepTitleOnShortCommand(ctx context.Context, on bool) error {
	return s.SaveSettings(ctx, SettingsPatch{KeepTitleOnShortCommand: &on})
}

// SetDefaultPermission changes the default permission for new sessions.
func (s *State) SetDefaultPermission(ctx context.Context, value string) error {
	if PermissionPresetOf(value).Value != value {
		return nil
	}
	return s.SaveSettings(ctx, SettingsPatch{DefaultPermission: &value})
}

// SetPinnedMax changes how many workspaces can be pinned.
func (s *State) SetPinnedMax(ctx context.Context, n int) error {
	return s.SaveSettings(ctx, SettingsPatch{PinnedMax: &n})
}

// SetAttentionReadLimit changes the attention read limit.
func (s *State) SetAttentionReadLimit(ctx context.Context, n int) error {
	return s.SaveSettings(ctx, SettingsPatch{AttentionReadLimit: &n})
}

// ------------------------------------------------------------- local prefs

// Theme returns the saved theme ("" follows the system).
func (s *State) Theme() string {
	if s.Local == nil {
		return ""
	}
	return s.Local.Theme
}

// SetTheme persists the light/dark preference ("" follows the system).
func (s *State) SetTheme(theme string) error {
	s.Local.Theme = theme
	return s.Local.Save()
}

// ToggleSidebar collapses/expands the sidebar.
func (s *State) ToggleSidebar() error {
	s.Local.SidebarCollapsed = !s.Local.SidebarCollapsed
	return s.Local.Save()
}

// SetSidebarWidth clamps to the 240 minimum and persists.
func (s *State) SetSidebarWidth(w float32) error {
	if w < platform.MinSidebarWidth {
		w = platform.MinSidebarWidth
	}
	s.Local.SidebarWidth = w
	return s.Local.Save()
}

// ResetSidebarWidth restores the default 288 (double-click the resizer).
func (s *State) ResetSidebarWidth() error {
	s.Local.SidebarWidth = platform.DefaultSidebarWidth
	return s.Local.Save()
}

// ToggleRightPanel opens/closes the right panel.
func (s *State) ToggleRightPanel() error {
	s.Panel.Open = !s.Panel.Open
	s.Local.RightPanelOpen = s.Panel.Open
	return s.Local.Save()
}

// SetRightPanelWidth clamps to the 280 minimum and persists.
func (s *State) SetRightPanelWidth(w float32) error {
	if w < platform.MinRightPanelWidth {
		w = platform.MinRightPanelWidth
	}
	s.Local.RightPanelWidth = w
	s.Panel.Width = w
	return s.Local.Save()
}

// ResetRightPanelWidth restores the default 300.
func (s *State) ResetRightPanelWidth() error {
	s.Local.RightPanelWidth = platform.DefaultRightPanelWidth
	s.Panel.Width = platform.DefaultRightPanelWidth
	return s.Local.Save()
}

// SetShowCost toggles the cost display.
func (s *State) SetShowCost(on bool) error {
	s.Local.ShowCost = on
	s.Usage.ShowCost = on
	return s.Local.Save()
}

// SetCacheBreakWarn toggles the cache-break warning toast.
func (s *State) SetCacheBreakWarn(on bool) error {
	s.Local.CacheBreakWarn = on
	s.Usage.cacheBreakWarn = on
	return s.Local.Save()
}

// SetCollapseProcess toggles collapsing process output by default.
func (s *State) SetCollapseProcess(on bool) error {
	s.Local.CollapseProcess = on
	return s.Local.Save()
}

// SetNotify toggles system notifications.
func (s *State) SetNotify(on bool) error {
	s.Local.Notify = on
	return s.Local.Save()
}

// SetUsageCapsule picks the usage pill variant (context|tok|cache).
func (s *State) SetUsageCapsule(value string) error {
	if value != "tok" && value != "cache" && value != "context" {
		value = "context"
	}
	s.Local.UsageCapsule = value
	switch value {
	case "tok":
		s.Usage.Capsule = "tokens"
	case "cache":
		s.Usage.Capsule = "cache"
	default:
		s.Usage.Capsule = "ctx"
	}
	s.recomputeUsage()
	if err := s.Local.Save(); err != nil {
		return err
	}
	return nil
}
