package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestProxyInjectsTokenAndRewritesHostOrigin(t *testing.T) {
	var gotToken, gotHost, gotOrigin, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Auth-Token")
		gotHost = r.Host
		gotOrigin = r.Header.Get("Origin")
		gotPath = r.URL.Path
		io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	const token = "local-cdx-token"
	proxy := newProxy(
		func() string { return upstream.Listener.Addr().String() },
		func() string { return token },
	)
	gw := httptest.NewServer(newHandler(proxy, func() string { return token }, "unused"))
	defer gw.Close()

	req, _ := http.NewRequest("GET", gw.URL+"/api/threads?x=1", nil)
	req.Header.Set("X-Auth-Token", "client-supplied")
	req.Header.Set("Origin", "https://dsh.example.test")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if gotToken != token {
		t.Fatalf("上游 X-Auth-Token = %q，期望网关注入 %q", gotToken, token)
	}
	if gotHost != upstream.Listener.Addr().String() {
		t.Fatalf("上游 Host = %q，期望 %q", gotHost, upstream.Listener.Addr().String())
	}
	if gotOrigin != "http://"+upstream.Listener.Addr().String() {
		t.Fatalf("上游 Origin = %q", gotOrigin)
	}
	if gotPath != "/api/threads" {
		t.Fatalf("上游 Path = %q", gotPath)
	}
}

func TestMissingTokenReturnsBadGateway(t *testing.T) {
	called := false
	h := newHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}), func() string { return "" }, "/tmp/none")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d，期望 502", rec.Code)
	}
	if called {
		t.Fatal("token 缺失时不应转发到上游")
	}
}

func TestUpstreamUnavailableReturnsBadGateway(t *testing.T) {
	proxy := newProxy(
		func() string { return "127.0.0.1:1" }, // 无人监听
		func() string { return "tok" },
	)
	gw := httptest.NewServer(newHandler(proxy, func() string { return "tok" }, "unused"))
	defer gw.Close()

	resp, err := http.Get(gw.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d，期望 502", resp.StatusCode)
	}
}

func TestGatewayStatePrefersConfigStatesAndFallsBackToLegacy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CDX_GW_STATE_DIR", "")
	t.Setenv("CDX_STATE_DIR", "")
	t.Setenv("CODEX_WEB_STATE_DIR", "")
	t.Setenv("CDX_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")

	newDir := filepath.Join(home, ".config", "cdx", "states")
	legacy := filepath.Join(home, ".codex-web")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "cdx.port"), []byte("5297\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("legacy-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirs := gatewayStateDirs()
	if len(dirs) != 2 || dirs[0] != newDir || dirs[1] != legacy {
		t.Fatalf("gatewayStateDirs = %v, want [%s %s]", dirs, newDir, legacy)
	}
	port, token, tokenFile := readStateSnapshot(dirs)
	if port != "5297" || token != "legacy-token" || tokenFile != filepath.Join(legacy, "token") {
		t.Fatalf("legacy fallback = %q %q %q", port, token, tokenFile)
	}

	if err := os.MkdirAll(newDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "cdx.port"), []byte("6297\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, "token"), []byte("new-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, token, tokenFile = readStateSnapshot(dirs)
	if port != "6297" || token != "new-token" || tokenFile != filepath.Join(newDir, "token") {
		t.Fatalf("new state should win = %q %q %q", port, token, tokenFile)
	}
}
