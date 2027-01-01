package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func stateDirTestEnv(home string) []string {
	return withEnv(os.Environ(), map[string]string{
		"HOME":                home,
		"XDG_CONFIG_HOME":     "",
		"CDX_CONFIG_DIR":      "",
		"CDX_STATE_DIR":       "",
		"CODEX_WEB_STATE_DIR": "",
		"CDX_NO_OPEN":         "1",
	})
}

func writeWorkbuddyConfig(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".config", "cdx")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := "[[instances]]\nid = \"workbuddy\"\nadapter = \"workbuddy\"\ndisplay_name = \"WorkBuddy\"\n"
	if err := os.WriteFile(filepath.Join(dir, "model-gateway-config.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeLegacyWorkbuddyCredential(t *testing.T, home string) string {
	t.Helper()
	path := filepath.Join(home, ".codex-web", "modelgw", "credentials", "workbuddy.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"accessToken":"a","refreshToken":"r","uid":"u"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestModelgwStatusMigratesLegacyCredentialToConfigStates(t *testing.T) {
	bin := testCDXBinary(t)
	home := t.TempDir()
	writeWorkbuddyConfig(t, home)
	legacyCredential := writeLegacyWorkbuddyCredential(t, home)
	legacy := filepath.Join(home, ".codex-web")
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("legacy-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "settings.json"), []byte(`{"gitIgnoreFilter":false}`), 0o600); err != nil {
		t.Fatal(err)
	}

	out := runCDX(t, bin, stateDirTestEnv(home), nil, "modelgw", "status")
	if !strings.Contains(out, "workbuddy") || !strings.Contains(out, "已登录") {
		t.Fatalf("modelgw status after migration = %q", out)
	}
	newCredential := filepath.Join(home, ".config", "cdx", "states", "modelgw", "credentials", "workbuddy.json")
	if _, err := os.Stat(newCredential); err != nil {
		t.Fatalf("credential was not migrated to %s: %v", newCredential, err)
	}
	if _, err := os.Stat(legacyCredential); !os.IsNotExist(err) {
		t.Fatalf("legacy credential should be removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "cdx", "settings.json")); err != nil {
		t.Fatalf("legacy config file should still migrate to config dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "cdx", "states", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("config file must not land in states/: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("old state directory should be removed after migration: %v", err)
	}
}

func TestModelgwStatusKeepsLegacyStateWhileOldDaemonIsHealthy(t *testing.T) {
	bin := testCDXBinary(t)
	home := t.TempDir()
	writeWorkbuddyConfig(t, home)
	legacyCredential := writeLegacyWorkbuddyCredential(t, home)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "legacy-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	port := srv.Listener.Addr().String()
	_, port, _ = strings.Cut(port, ":")
	legacy := filepath.Join(home, ".codex-web")
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("legacy-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "cdx.port"), []byte(port), 0o600); err != nil {
		t.Fatal(err)
	}

	out := runCDX(t, bin, stateDirTestEnv(home), nil, "modelgw", "status")
	if !strings.Contains(out, "已登录") {
		t.Fatalf("modelgw status = %q", out)
	}
	if _, err := os.Stat(legacyCredential); err != nil {
		t.Fatalf("legacy credential must stay while old daemon answers: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "cdx", "states")); !os.IsNotExist(err) {
		t.Fatalf("healthy legacy daemon must prevent state migration: %v", err)
	}
}

func TestStartMigratesLegacyStateIntoConfigStates(t *testing.T) {
	bin := testCDXBinary(t)
	home := t.TempDir()
	codex := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	legacyCredential := writeLegacyWorkbuddyCredential(t, home)
	legacy := filepath.Join(home, ".codex-web")
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("legacy-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := append(stateDirTestEnv(home),
		"CDX_PORT="+strconv.Itoa(freePort(t)),
		"CDX_BIND=127.0.0.1",
		"CODEX_BIN="+codex,
	)
	runCDX(t, bin, env, nil, "start")
	defer stopTestDaemon(t, bin, env)

	newState := filepath.Join(home, ".config", "cdx", "states")
	if _, err := os.Stat(filepath.Join(newState, "token")); err != nil {
		t.Fatalf("start did not use states/ for runtime token: %v", err)
	}
	if _, err := os.Stat(filepath.Join(newState, "modelgw", "credentials", "workbuddy.json")); err != nil {
		t.Fatalf("start did not migrate WorkBuddy credential: %v", err)
	}
	if _, err := os.Stat(legacyCredential); !os.IsNotExist(err) {
		t.Fatalf("legacy credential should be gone after start migration: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatalf("legacy state dir should be gone after start migration: %v", err)
	}
}
