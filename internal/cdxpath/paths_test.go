package cdxpath

import (
	"os"
	"path/filepath"
	"testing"
)

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestResolveUsesStatesUnderConfigDir(t *testing.T) {
	cases := []struct {
		name         string
		env          map[string]string
		wantConfig   string
		wantState    string
		wantExplicit bool
	}{
		{"default", map[string]string{}, "/home/u/.config/cdx", "/home/u/.config/cdx/states", false},
		{"config override", map[string]string{"CDX_CONFIG_DIR": "/x/cdx"}, "/x/cdx", "/x/cdx/states", false},
		{"xdg", map[string]string{"XDG_CONFIG_HOME": "/x/config"}, "/x/config/cdx", "/x/config/cdx/states", false},
		{"state override", map[string]string{"CDX_STATE_DIR": "/s", "CDX_CONFIG_DIR": "/x/cdx"}, "/x/cdx", "/s", true},
		{"legacy state override", map[string]string{"CODEX_WEB_STATE_DIR": "/old"}, "/home/u/.config/cdx", "/old", true},
		{"state override wins", map[string]string{"CDX_STATE_DIR": "/new", "CODEX_WEB_STATE_DIR": "/old"}, "/home/u/.config/cdx", "/new", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Resolve(mapEnv(tc.env), "/home/u")
			if got.ConfigDir != tc.wantConfig || got.StateDir != tc.wantState || got.ExplicitState != tc.wantExplicit {
				t.Fatalf("Resolve = %+v, want config=%q state=%q explicit=%v", got, tc.wantConfig, tc.wantState, tc.wantExplicit)
			}
			if got.LegacyStateDir != "/home/u/.codex-web" {
				t.Fatalf("LegacyStateDir = %q", got.LegacyStateDir)
			}
		})
	}
}

func TestMigrateStateMovesCredentialAndRuntime(t *testing.T) {
	legacy := t.TempDir()
	current := filepath.Join(t.TempDir(), "config", "states")
	files := map[string]struct {
		body string
		mode os.FileMode
	}{
		"token":                              {"tok", 0o600},
		"session-id":                         {"sess", 0o600},
		"cdx.log":                            {"log", 0o600},
		"modelgw/credentials/workbuddy.json": {`{"accessToken":"a"}`, 0o600},
		"modelgw/catalog-deadbeef.json":      {`{}`, 0o600},
		"uploads/a.png":                      {"png", 0o600},
		"backups/settings-2027.json":         {`{}`, 0o600},
	}
	for name, want := range files {
		path := filepath.Join(legacy, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(want.body), want.mode); err != nil {
			t.Fatal(err)
		}
	}

	result := MigrateState(legacy, current)
	if result.Failed || len(result.Warnings) != 0 || !result.Migrated {
		t.Fatalf("MigrateState = %+v", result)
	}
	for name, want := range files {
		path := filepath.Join(current, name)
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != want.body {
			t.Fatalf("%s = %q, %v; want %q", name, raw, err, want.body)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o, want 600", name, info.Mode().Perm())
		}
		if _, err := os.Stat(filepath.Join(legacy, name)); !os.IsNotExist(err) {
			t.Fatalf("legacy %s should be removed: %v", name, err)
		}
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("empty legacy dir should be removed: %v", err)
	}
	if again := MigrateState(legacy, current); again.Failed || again.Migrated || len(again.Warnings) != 0 {
		t.Fatalf("second MigrateState = %+v", again)
	}
}

func TestMigrateStateKeepsCurrentOnConflict(t *testing.T) {
	legacy := t.TempDir()
	current := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "token"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := MigrateState(legacy, current)
	if result.Failed || len(result.Warnings) != 0 {
		t.Fatalf("MigrateState = %+v", result)
	}
	raw, err := os.ReadFile(filepath.Join(current, "token"))
	if err != nil || string(raw) != "new" {
		t.Fatalf("current token = %q, %v", raw, err)
	}
	raw, err = os.ReadFile(filepath.Join(legacy, "token"))
	if err != nil || string(raw) != "old" {
		t.Fatalf("legacy conflict copy must stay: %q, %v", raw, err)
	}
}

func TestMigrateStateFailureLeavesLegacyUsable(t *testing.T) {
	legacy := t.TempDir()
	credential := filepath.Join(legacy, "modelgw", "credentials", "workbuddy.json")
	if err := os.MkdirAll(filepath.Dir(credential), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credential, []byte(`{"accessToken":"a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	current := filepath.Join(blocker, "states")
	result := MigrateState(legacy, current)
	if !result.Failed || len(result.Warnings) == 0 {
		t.Fatalf("MigrateState should fail when destination cannot be created: %+v", result)
	}
	raw, err := os.ReadFile(credential)
	if err != nil || string(raw) != `{"accessToken":"a"}` {
		t.Fatalf("legacy credential must remain readable: %q, %v", raw, err)
	}
}

func TestMigrateStateLeavesLegacyConfigFilesForConfigMigration(t *testing.T) {
	legacy := t.TempDir()
	current := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, "settings.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	result := MigrateState(legacy, current)
	if result.Failed || len(result.Warnings) != 0 {
		t.Fatalf("MigrateState = %+v", result)
	}
	if _, err := os.Stat(filepath.Join(current, "token")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(current, "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("config file must not move into states: %v", err)
	}
	if _, err := os.Stat(filepath.Join(legacy, "settings.json")); err != nil {
		t.Fatalf("config file must stay for config migration: %v", err)
	}
}
