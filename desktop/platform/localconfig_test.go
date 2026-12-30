package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLocalConfigMissingFileGivesDefaults(t *testing.T) {
	cfg := LoadLocalConfig(filepath.Join(t.TempDir(), "nope", "config.json"))
	if cfg.SidebarWidth != DefaultSidebarWidth || cfg.RightPanelWidth != DefaultRightPanelWidth {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.UsageCapsule != "context" || cfg.SortMode != "updated" || cfg.ArchivedFilter != "hide" {
		t.Fatalf("default prefs = %+v", cfg)
	}
	if cfg.ViewMode != "tree" || cfg.SessionLimitEnabled || cfg.SessionLimitCount != 10 {
		t.Fatalf("view defaults = %+v", cfg)
	}
	if cfg.Theme != "" {
		t.Fatalf("theme should follow the system by default, got %q", cfg.Theme)
	}
}

func TestLocalConfigSaveAndReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	cfg := LoadLocalConfig(path)
	cfg.Theme = "dark"
	cfg.Window = WindowState{X: 10, Y: 20, W: 1200, H: 800, Valid: true}
	cfg.SidebarWidth = 320
	cfg.SidebarCollapsed = true
	cfg.RightPanelOpen = true
	cfg.ShowCost = true
	cfg.UsageCapsule = "tok"
	cfg.SortMode = "title"
	cfg.ArchivedFilter = "only"
	cfg.ViewMode = "attention"
	cfg.SessionLimitEnabled = true
	cfg.SessionLimitCount = 20
	if err := cfg.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}
	got := LoadLocalConfig(path)
	if got.Theme != "dark" || got.Window != cfg.Window || got.SidebarWidth != 320 || !got.SidebarCollapsed ||
		!got.RightPanelOpen || !got.ShowCost || got.UsageCapsule != "tok" || got.SortMode != "title" || got.ArchivedFilter != "only" ||
		got.ViewMode != "attention" || !got.SessionLimitEnabled || got.SessionLimitCount != 20 {
		t.Fatalf("roundtrip = %+v", got)
	}
}

func TestLoadLocalConfigIgnoresCorruptOrOutOfRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg := LoadLocalConfig(path); cfg.SidebarWidth != DefaultSidebarWidth {
		t.Fatalf("corrupt file should yield defaults, got %+v", cfg)
	}
	raw, _ := json.Marshal(map[string]any{
		"sidebarWidth": 10, "rightPanelWidth": 10, "usageCapsule": "bogus", "theme": "neon",
		"viewMode": "bogus", "sessionLimitCount": 99,
	})
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := LoadLocalConfig(path)
	if cfg.SidebarWidth != DefaultSidebarWidth || cfg.RightPanelWidth != DefaultRightPanelWidth ||
		cfg.UsageCapsule != "context" || cfg.Theme != "" || cfg.ViewMode != "tree" || cfg.SessionLimitCount != 10 {
		t.Fatalf("out-of-range values should be clamped, got %+v", cfg)
	}
}

func TestLocalConfigPathHonoursEnvOverride(t *testing.T) {
	got, err := LocalConfigPath(mapGetenv(map[string]string{"CDX_DESKTOP_CONFIG": "/tmp/x.json"}))
	if err != nil || got != "/tmp/x.json" {
		t.Fatalf("path = %q, %v", got, err)
	}
	if got, err := LocalConfigPath(mapGetenv(map[string]string{})); err != nil || filepath.Base(got) != "config.json" {
		t.Fatalf("default path = %q, %v", got, err)
	}
}

func TestLocalConfigDefaultTrueSwitchesSurviveTurnOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := LoadLocalConfig(path)
	if !cfg.CollapseProcess || !cfg.CacheBreakWarn {
		t.Fatalf("collapseProcess/cacheBreakWarn should default to true: %+v", cfg)
	}
	cfg.CollapseProcess = false
	cfg.CacheBreakWarn = false
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	got := LoadLocalConfig(path)
	if got.CollapseProcess || got.CacheBreakWarn {
		t.Fatalf("turned-off switches reverted to defaults: %+v", got)
	}
}
