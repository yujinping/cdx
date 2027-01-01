package kernel

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveConfigDirPrecedence(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"explicit", map[string]string{"CDX_CONFIG_DIR": "/x/cfg"}, "/x/cfg"},
		{"xdg", map[string]string{"XDG_CONFIG_HOME": "/home/u/.xconfig"}, "/home/u/.xconfig/cdx"},
		{"default", map[string]string{}, "/home/u/.config/cdx"},
	}
	for _, c := range cases {
		if got := ResolveConfigDir(func(k string) string { return c.env[k] }, "/home/u"); got != c.want {
			t.Fatalf("%s: ResolveConfigDir = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestMigrateConfigFilesMovesLegacyConfig: files left in the state directory
// move to the config directory once, keeping their content and 0600 mode; the
// gateway config gets its new name.
func TestMigrateConfigFilesMovesLegacyConfig(t *testing.T) {
	state := t.TempDir()
	config := filepath.Join(t.TempDir(), "cdx")
	legacy := map[string]string{
		"settings.json":   `{"gitIgnoreFilter":false}` + "\n",
		"openers.json":    `{"files":"vi"}` + "\n",
		"workspaces.json": `{"version":2,"workspaces":[]}` + "\n",
		"pricing.json":    `{"currency":"USD"}` + "\n",
		"modelgw.toml":    "[[instances]]\nid = \"workbuddy\"\n",
	}
	for name, body := range legacy {
		if err := os.WriteFile(filepath.Join(state, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	failed, warnings := MigrateConfigFiles(state, config)
	if len(warnings) != 0 || len(failed) != 0 {
		t.Fatalf("MigrateConfigFiles: failed=%v warnings=%v", failed, warnings)
	}
	for name := range legacy {
		if _, err := os.Stat(filepath.Join(state, name)); !os.IsNotExist(err) {
			t.Fatalf("legacy %s should be gone: %v", name, err)
		}
	}
	expect := map[string]string{
		"settings.json":             `{"gitIgnoreFilter":false}` + "\n",
		"openers.json":              `{"files":"vi"}` + "\n",
		"workspaces.json":           `{"version":2,"workspaces":[]}` + "\n",
		"pricing.json":              `{"currency":"USD"}` + "\n",
		"model-gateway-config.toml": "[[instances]]\nid = \"workbuddy\"\n",
	}
	for name, want := range expect {
		path := filepath.Join(config, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if string(raw) != want {
			t.Fatalf("%s content = %q, want %q", name, raw, want)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %v, want 0600", name, info.Mode().Perm())
		}
	}
	// Idempotent: a second run does nothing.
	if failed, warnings := MigrateConfigFiles(state, config); len(warnings) != 0 || len(failed) != 0 {
		t.Fatalf("second MigrateConfigFiles: failed=%v warnings=%v", failed, warnings)
	}
}

// TestMigrateConfigFilesKeepsCurrent: when both copies exist the config
// directory wins and the legacy file is left alone.
func TestMigrateConfigFilesKeepsCurrent(t *testing.T) {
	state := t.TempDir()
	config := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(`{"gitIgnoreFilter":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "settings.json"), []byte(`{"gitIgnoreFilter":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if failed, warnings := MigrateConfigFiles(state, config); len(warnings) != 0 || len(failed) != 0 {
		t.Fatalf("unexpected: %v %v", failed, warnings)
	}
	raw, err := os.ReadFile(filepath.Join(config, "settings.json"))
	if err != nil || string(raw) != `{"gitIgnoreFilter":true}` {
		t.Fatalf("config copy must win: %q %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(state, "settings.json")); err != nil {
		t.Fatalf("legacy copy must be left alone: %v", err)
	}
}

// TestMigrateConfigFilesFallbackWhenConfigDirUnwritable: a config directory
// that cannot be created keeps the legacy path resolvable for reads.
func TestMigrateConfigFilesFallbackWhenConfigDirUnwritable(t *testing.T) {
	state := t.TempDir()
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(blocker, "cdx")
	if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	failed, warnings := MigrateConfigFiles(state, config)
	if len(warnings) == 0 {
		t.Fatal("expected a migration warning")
	}
	if got := failed["settings.json"]; got != filepath.Join(state, "settings.json") {
		t.Fatalf("legacy settings path = %q", got)
	}
}

// TestStorePathsConfigDir: config files are read and written under ConfigDir
// (with legacy overrides), while state files stay in StateDir.
func TestStorePathsConfigDir(t *testing.T) {
	state := t.TempDir()
	config := t.TempDir()
	store := NewStore(state, t.TempDir(), "")
	store.ConfigDir = config
	if err := store.SaveSettings(AppSettings{GitIgnoreFilter: false, ChangesTab: true}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if _, err := os.Stat(filepath.Join(config, "settings.json")); err != nil {
		t.Fatalf("settings.json should be in config dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("settings.json should not be in state dir: %v", err)
	}
	if got := store.LoadSettings(); got.GitIgnoreFilter || !got.ChangesTab {
		t.Fatalf("LoadSettings = %+v", got)
	}
	if err := store.SaveOpenPreference("files", "vi"); err != nil {
		t.Fatalf("SaveOpenPreference: %v", err)
	}
	if got := store.OpenPreferencesFile(); got != filepath.Join(config, "openers.json") {
		t.Fatalf("OpenPreferencesFile = %q", got)
	}
	if err := os.WriteFile(filepath.Join(config, "pricing.json"), []byte(`{"currency":"USD"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := store.LoadCostPricing(); got.Currency != "USD" || got.Source != "override" {
		t.Fatalf("LoadCostPricing = %+v", got)
	}
	// State data stays in the state directory.
	store.Audit("test", map[string]any{})
	if _, err := os.Stat(filepath.Join(state, "audit.jsonl")); err != nil {
		t.Fatalf("audit.jsonl should stay in state dir: %v", err)
	}
	// A failed migration keeps the file readable from the state directory.
	legacyRead := NewStore(state, t.TempDir(), "")
	legacyRead.ConfigDir = config
	legacyRead.LegacyConfig = map[string]string{"settings.json": filepath.Join(state, "settings.json")}
	if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(`{"gitIgnoreFilter":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := legacyRead.LoadSettings(); got.GitIgnoreFilter {
		t.Fatalf("legacy settings should be read: %+v", got)
	}
}
