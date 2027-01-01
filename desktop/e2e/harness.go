// Package e2e drives the real CDX desktop page against a real cdx daemon and
// the fake codex, the same end-to-end surface the Web E2E baseline uses
// (e2e/web). Every case is named after its row in e2e/parity.md.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	vui "github.com/vivaui/viva/ui"
	vdesktop "github.com/vivaui/viva/ui/desktop"

	dapp "github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/cdxclient"
	"github.com/yujinping/cdx/desktop/platform"
	appui "github.com/yujinping/cdx/desktop/ui"
)

// App is one desktop run: a real cdx daemon (with the fake codex), the page
// model connected to it over HTTP + SSE, and a headless Viva window driving it.
type App struct {
	T testing.TB

	Session *headless.Session
	Model   *appui.Model
	State   *dapp.State

	StateDir string
	WorkDir  string

	Base  string
	Token string

	client *http.Client
	cancel context.CancelFunc
	cmd    *exec.Cmd
	log    string
}

// ---------------------------------------------------------------- repo

var (
	buildOnce sync.Once
	buildPath string
	buildErr  error
)

// repoRoot locates the repository from this file's path (desktop/e2e → ../..).
func repoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("e2e: cannot locate the repository root")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// cdxBinary builds cdx once per test run and returns the binary path.
func cdxBinary(t testing.TB) string {
	t.Helper()
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "cdx-e2e-bin-")
		if err != nil {
			buildErr = err
			return
		}
		buildPath = filepath.Join(dir, "cdx")
		cmd := exec.Command("go", "build", "-o", buildPath, "./cmd/cdx")
		cmd.Dir = repoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("build cdx: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return buildPath
}

// cleanupBuild drops the cdx binary built for this test run. TestMain calls it.
func cleanupBuild() {
	if buildPath != "" {
		_ = os.RemoveAll(filepath.Dir(buildPath))
	}
}

// ---------------------------------------------------------------- environment

// startEnv builds the child environment: the caller's, with the CDX variables
// the harness owns stripped first so the user's own daemon can never leak in.
func startEnv(overrides map[string]string) []string {
	strip := map[string]bool{
		"CDX_DAEMON": true, "CDX_NO_OPEN": true, "CDX_BIND": true, "CDX_REQUIRE_AUTH": true,
		"CDX_STATE_DIR": true, "CDX_CONFIG_DIR": true, "CDX_PORT": true, "PORT": true,
		"CODEX_BIN": true, "CODEX_WEB_TOKEN": true, "CODEX_WEB_SESSION": true,
		"CODEX_WEB_STATE_DIR": true, "CODEX_WEB_HOST": true,
	}
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strip[name] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}

func freePort(t testing.TB) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("pick a port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// ---------------------------------------------------------------- start

// StartApp boots a throwaway daemon with the fake codex, connects the real
// page model to it and opens the headless Viva window. Everything is torn
// down when the test ends.
func StartApp(t testing.TB) *App {
	t.Helper()
	root := repoRoot()
	bin := cdxBinary(t)

	stateDir := t.TempDir()
	workDir := t.TempDir()
	fixture := filepath.Join(workDir, "workspace")
	makeFixture(t, fixture)

	port := freePort(t)
	codexBin := filepath.Join(root, "e2e", "fake-codex", "fake_codex.py")
	if v := os.Getenv("CDX_E2E_CODEX_BIN"); v != "" {
		codexBin = v
	}
	env := startEnv(map[string]string{
		"CDX_STATE_DIR":  stateDir,
		"CDX_CONFIG_DIR": stateDir,
		"CDX_NO_OPEN":    "1",
		"CDX_BIND":      "127.0.0.1",
		"CDX_PORT":      fmt.Sprint(port),
		"CODEX_BIN":     codexBin,
		"CODEX_HOME":    filepath.Join(workDir, "codex-home"),
		"FAKE_SCENARIO": "default",
		"FAKE_DELAY":    "0.2",
		"FAKE_ROLLOUT":  "1",
	})
	if err := os.MkdirAll(filepath.Join(workDir, "codex-home"), 0o755); err != nil {
		t.Fatalf("codex home: %v", err)
	}

	a := &App{
		T:        t,
		StateDir: stateDir,
		WorkDir:  fixture,
		client:   &http.Client{Timeout: 10 * time.Second},
		log:      filepath.Join(stateDir, "cdx.log"),
	}

	// cdx run stays in the foreground so the test owns the daemon's lifetime.
	logFile, err := os.Create(a.log)
	if err != nil {
		t.Fatalf("daemon log: %v", err)
	}
	a.cmd = exec.Command(bin, "run")
	a.cmd.Dir = root
	a.cmd.Env = env
	a.cmd.Stdout = logFile
	a.cmd.Stderr = logFile
	if err := a.cmd.Start(); err != nil {
		logFile.Close()
		t.Fatalf("start cdx: %v", err)
	}
	t.Cleanup(func() {
		a.stopDaemon()
		logFile.Close()
		if t.Failed() {
			if b, err := os.ReadFile(a.log); err == nil {
				t.Logf("cdx daemon log:\n%s", b)
			}
		}
	})

	a.waitReady(t)
	a.post(t, "/api/workspaces", map[string]any{"op": "add", "path": a.WorkDir})
	a.post(t, "/api/settings", map[string]any{
		"changesTab": false, "gitIgnoreFilter": true, "keepTitleOnShortCommand": true,
	})

	// The page model, over the same HTTP + SSE client the app ships.
	ep := platform.Endpoint{Base: a.Base, Token: a.Token}
	backend := cdxclient.New(ep).Backend()
	local := platform.LoadLocalConfig(filepath.Join(stateDir, "desktop-config.json"))
	a.State = dapp.New(backend, local)
	delivery := new(vapp.Delivery)
	a.Model = appui.New(a.State, backend, delivery, local)

	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.Model.Start(ctx)

	page := vui.NewPage(a.Model.PageConfig())
	cfg := vdesktop.Configure(page, vapp.Config{
		Title: "CDX", Width: 1200, Height: 800, MinWidth: 640, MinHeight: 480,
		Delivery: delivery,
	})
	session, err := headless.Open(cfg, nil, headless.Options{})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	a.Session = session
	t.Cleanup(func() {
		session.Close()
		cancel()
	})

	a.WaitConnected(t)
	a.selectWorkspace(t)
	return a
}

func (a *App) stopDaemon() {
	if a.cmd == nil || a.cmd.Process == nil {
		return
	}
	_ = a.cmd.Process.Signal(os.Interrupt)
	done := make(chan struct{})
	go func() {
		_, _ = a.cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = a.cmd.Process.Kill()
	}
}

// waitReady waits for the daemon's port/token files and a healthy /api/health.
func (a *App) waitReady(t testing.TB) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		port, err1 := os.ReadFile(filepath.Join(a.StateDir, "cdx.port"))
		token, err2 := os.ReadFile(filepath.Join(a.StateDir, "token"))
		if err1 == nil && err2 == nil {
			a.Base = "http://127.0.0.1:" + strings.TrimSpace(string(port))
			a.Token = strings.TrimSpace(string(token))
			req, _ := http.NewRequest(http.MethodGet, a.Base+"/api/health", nil)
			req.Header.Set("X-Auth-Token", a.Token)
			resp, err := a.client.Do(req)
			if err == nil {
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode == http.StatusOK {
					return
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("cdx daemon not ready after 60s; log:\n%s", readFile(a.log))
}

// WaitConnected waits for the page to show the connected state.
func (a *App) WaitConnected(t testing.TB) {
	t.Helper()
	if err := a.Session.Expect("text", "已连接", "within", "20000"); err != nil {
		t.Fatalf("app did not connect: %v", err)
	}
}

// selectWorkspace points the page at the fixture workspace, the same value
// the Web baseline seeds into localStorage.
func (a *App) selectWorkspace(t testing.TB) {
	t.Helper()
	if real, err := filepath.EvalSymlinks(a.WorkDir); err == nil {
		a.WorkDir = real
	}
	a.State.SelectWorkspace(context.Background(), a.WorkDir)
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame: %v", err)
	}
}

// ---------------------------------------------------------------- daemon API

func (a *App) do(t testing.TB, method, path string, body any) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s: %v", path, err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, a.Base+path, reader)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	req.Header.Set("X-Auth-Token", a.Token)
	req.Header.Set("X-Codex-Web", "1")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func (a *App) post(t testing.TB, path string, body any) map[string]any {
	t.Helper()
	resp, raw := a.do(t, http.MethodPost, path, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST %s -> %d %s", path, resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("POST %s: %v (%s)", path, err, raw)
	}
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("POST %s returned %s", path, raw)
	}
	return out
}

func (a *App) get(t testing.TB, path string) map[string]any {
	t.Helper()
	resp, raw := a.do(t, http.MethodGet, path, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s -> %d %s", path, resp.StatusCode, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("GET %s: %v (%s)", path, err, raw)
	}
	return out
}

// SetScenario switches the fake codex's behaviour for the next turn, the same
// control files the Web E2E helpers write.
func (a *App) SetScenario(t testing.TB, name string, delay float64) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(a.StateDir, "fake-scenario"), []byte(name), 0o644); err != nil {
		t.Fatalf("scenario: %v", err)
	}
	if delay > 0 {
		v := fmt.Sprintf("%g", delay)
		if err := os.WriteFile(filepath.Join(a.StateDir, "fake-delay"), []byte(v), 0o644); err != nil {
			t.Fatalf("delay: %v", err)
		}
	}
}

func readFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
