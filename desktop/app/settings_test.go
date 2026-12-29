package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

func TestSettingsPatchMap(t *testing.T) {
	if got := (SettingsPatch{}).Map(); len(got) != 0 {
		t.Fatalf("empty patch = %v", got)
	}
	b1, b2 := false, true
	pinned, limit := 5, 12
	perm := "read-only"
	patch := SettingsPatch{
		GitIgnoreFilter:         &b2,
		ChangesTab:              &b1,
		KeepTitleOnShortCommand: &b1,
		PinnedMax:               &pinned,
		AttentionReadLimit:      &limit,
		DefaultPermission:       &perm,
	}
	m := patch.Map()
	if m["gitIgnoreFilter"] != true || m["changesTab"] != false || m["keepTitleOnShortCommand"] != false {
		t.Fatalf("bool keys = %v", m)
	}
	if m["pinnedMax"] != 5 || m["attentionReadLimit"] != 12 || m["defaultPermission"] != "read-only" {
		t.Fatalf("numeric/string keys = %v", m)
	}
	if len(m) != 6 {
		t.Fatalf("patch keys = %d (%v)", len(m), m)
	}
}

func TestSaveSettingsEmptyPatchIsNoop(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	if err := s.SaveSettings(context.Background(), SettingsPatch{}); err != nil {
		t.Fatal(err)
	}
	if len(b.saveSetCalls) != 0 {
		t.Fatalf("empty patch posted %v", b.saveSetCalls)
	}
}

func TestSaveSettingsOptimisticAndRollback(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Settings = api.Settings{GitIgnoreFilter: false, ChangesTab: false, PinnedMax: 3}
	s.Backend = b
	b.saveSetFn = func(_ context.Context, patch map[string]any) (api.SettingsResponse, error) {
		// The UI must already show the optimistic value while the request is in flight.
		if patch["gitIgnoreFilter"] != true {
			t.Errorf("posted patch = %v", patch)
		}
		if s.Settings.GitIgnoreFilter != true {
			t.Errorf("optimistic value not applied before request")
		}
		return api.SettingsResponse{}, errTest
	}
	err := s.SetGitIgnoreFilter(context.Background(), true)
	if err == nil {
		t.Fatal("expected error")
	}
	if s.Settings.GitIgnoreFilter != false {
		t.Fatalf("not rolled back: %+v", s.Settings)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "保存设置失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestSaveSettingsResponseReplacesAndSyncs(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Settings = api.Settings{}
	s.Panel = newRightPanel(false)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Cwd: "/work"}

	respSettings := api.Settings{ChangesTab: true, GitIgnoreFilter: true, DefaultPermission: "read-only"}
	b.saveSetFn = func(_ context.Context, patch map[string]any) (api.SettingsResponse, error) {
		return api.SettingsResponse{OK: true, Settings: respSettings}, nil
	}

	if err := s.SetChangesTab(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if s.Settings != respSettings {
		t.Fatalf("settings = %+v", s.Settings)
	}
	if !s.SettingsLoaded {
		t.Fatal("SettingsLoaded not set")
	}
	if len(s.Panel.Tabs) != 2 || s.Panel.Tabs[0].ID != TabChanges {
		t.Fatalf("changes tab not synced: %+v", s.Panel.Tabs)
	}

	// GitIgnoreFilter triggers a file tree refresh.
	before := len(b.fsCalls)
	if err := s.SetGitIgnoreFilter(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if len(b.fsCalls) != before+1 || b.fsCalls[len(b.fsCalls)-1].Path != "/work" || !b.fsCalls[len(b.fsCalls)-1].Files {
		t.Fatalf("fs calls = %+v", b.fsCalls)
	}

	// DefaultPermission updates the composer's permission.
	if err := s.SetDefaultPermission(context.Background(), "read-only"); err != nil {
		t.Fatal(err)
	}
	if s.Permission != "read-only" {
		t.Fatalf("permission = %q", s.Permission)
	}
	// Invalid permission is ignored without a request.
	before = len(b.saveSetCalls)
	if err := s.SetDefaultPermission(context.Background(), "bogus"); err != nil {
		t.Fatal(err)
	}
	if len(b.saveSetCalls) != before {
		t.Fatalf("invalid permission posted")
	}
}

func TestSaveSettingsDefaultsWhenResponseEmpty(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Settings = api.Settings{}
	// Response has zero Settings: optimistic value must stay.
	b.saveSetFn = func(context.Context, map[string]any) (api.SettingsResponse, error) {
		return api.SettingsResponse{OK: true}, nil
	}
	if err := s.SetPinnedMax(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if s.Settings.PinnedMax != 7 {
		t.Fatalf("pinned max = %d", s.Settings.PinnedMax)
	}
	if err := s.SetAttentionReadLimit(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if s.Settings.AttentionReadLimit != 4 {
		t.Fatalf("attention limit = %d", s.Settings.AttentionReadLimit)
	}
	if err := s.SetKeepTitleOnShortCommand(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !s.Settings.KeepTitleOnShortCommand {
		t.Fatal("keep title not applied")
	}
}

func TestLocalPrefsPersist(t *testing.T) {
	path := t.TempDir() + "/config.json"
	cfg := platform.LoadLocalConfig(path)
	s := New(&fakeBackend{}, cfg)

	if err := s.SetTheme("dark"); err != nil {
		t.Fatal(err)
	}
	if err := s.ToggleSidebar(); err != nil {
		t.Fatal(err)
	}
	if !s.Local.SidebarCollapsed {
		t.Fatal("sidebar collapsed not set")
	}
	if err := s.SetSidebarWidth(10); err != nil {
		t.Fatal(err)
	}
	if s.Local.SidebarWidth != platform.MinSidebarWidth {
		t.Fatalf("sidebar width = %v", s.Local.SidebarWidth)
	}
	if err := s.ResetSidebarWidth(); err != nil {
		t.Fatal(err)
	}
	if s.Local.SidebarWidth != platform.DefaultSidebarWidth {
		t.Fatalf("sidebar reset = %v", s.Local.SidebarWidth)
	}
	if err := s.SetRightPanelWidth(1); err != nil {
		t.Fatal(err)
	}
	if s.Local.RightPanelWidth != platform.MinRightPanelWidth || s.Panel.Width != platform.MinRightPanelWidth {
		t.Fatalf("right width = %v / panel %v", s.Local.RightPanelWidth, s.Panel.Width)
	}
	if err := s.ResetRightPanelWidth(); err != nil {
		t.Fatal(err)
	}
	if s.Local.RightPanelWidth != platform.DefaultRightPanelWidth || s.Panel.Width != platform.DefaultRightPanelWidth {
		t.Fatalf("right reset = %v / panel %v", s.Local.RightPanelWidth, s.Panel.Width)
	}
	if err := s.ToggleRightPanel(); err != nil {
		t.Fatal(err)
	}
	if !s.Panel.Open || !s.Local.RightPanelOpen {
		t.Fatal("right panel toggle not persisted")
	}
	if err := s.SetShowCost(true); err != nil {
		t.Fatal(err)
	}
	if !s.Local.ShowCost || !s.Usage.ShowCost {
		t.Fatal("show cost not synced")
	}
	if err := s.SetCacheBreakWarn(false); err != nil {
		t.Fatal(err)
	}
	if s.Local.CacheBreakWarn || s.Usage.cacheBreakWarn {
		t.Fatal("cache break warn not synced")
	}
	if err := s.SetCollapseProcess(false); err != nil {
		t.Fatal(err)
	}
	if s.Local.CollapseProcess {
		t.Fatal("collapse process not saved")
	}
	if err := s.SetNotify(true); err != nil {
		t.Fatal(err)
	}
	if !s.Local.Notify {
		t.Fatal("notify not saved")
	}
	if err := s.SetUsageCapsule("tok"); err != nil {
		t.Fatal(err)
	}
	if s.Local.UsageCapsule != "tok" || s.Usage.Capsule != "tokens" {
		t.Fatalf("capsule = %q / %q", s.Local.UsageCapsule, s.Usage.Capsule)
	}
	if err := s.SetUsageCapsule("nope"); err != nil {
		t.Fatal(err)
	}
	if s.Local.UsageCapsule != "context" || s.Usage.Capsule != "ctx" {
		t.Fatalf("fallback capsule = %q / %q", s.Local.UsageCapsule, s.Usage.Capsule)
	}

	reloaded := platform.LoadLocalConfig(path)
	if reloaded.Theme != "dark" || !reloaded.SidebarCollapsed || !reloaded.RightPanelOpen || !reloaded.ShowCost {
		t.Fatalf("reloaded = %+v", reloaded)
	}
	if reloaded.CacheBreakWarn || reloaded.CollapseProcess || !reloaded.Notify || reloaded.UsageCapsule != "context" {
		t.Fatalf("reloaded prefs = %+v", reloaded)
	}
	if s.Theme() != "dark" {
		t.Fatalf("theme getter = %q", s.Theme())
	}
}
