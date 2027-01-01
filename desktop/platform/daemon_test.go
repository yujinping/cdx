package platform

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mapGetenv(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestResolveStateDir(t *testing.T) {
	home := func() (string, error) { return "/Users/me", nil }

	got, err := resolveStateDir(mapGetenv(map[string]string{"CDX_STATE_DIR": "/a", "CODEX_WEB_STATE_DIR": "/b"}), home)
	if err != nil || got != "/a" {
		t.Fatalf("CDX_STATE_DIR precedence: got %q, %v", got, err)
	}
	got, err = resolveStateDir(mapGetenv(map[string]string{"CDX_STATE_DIR": "", "CODEX_WEB_STATE_DIR": "/b"}), home)
	if err != nil || got != "/b" {
		t.Fatalf("CODEX_WEB_STATE_DIR fallback: got %q, %v", got, err)
	}
	got, err = resolveStateDir(mapGetenv(map[string]string{}), home)
	if err != nil || got != "/Users/me/.config/cdx/states" {
		t.Fatalf("default state dir: got %q, %v", got, err)
	}
	got, err = resolveStateDir(mapGetenv(map[string]string{"CDX_CONFIG_DIR": "/x/cdx"}), home)
	if err != nil || got != "/x/cdx/states" {
		t.Fatalf("state dir under config override: got %q, %v", got, err)
	}
	boom := errors.New("no home")
	if _, err := resolveStateDir(mapGetenv(map[string]string{}), func() (string, error) { return "", boom }); !errors.Is(err, boom) {
		t.Fatalf("home error should propagate, got %v", err)
	}
}

func TestFindCDX(t *testing.T) {
	noExec := func(string) bool { return false }
	noLook := func(string) (string, error) { return "", errors.New("not found") }

	got, err := findCDX(mapGetenv(map[string]string{"CDX_BIN": "/opt/my-cdx"}), "/exe", noExec, noLook)
	if err != nil || got != "/opt/my-cdx" {
		t.Fatalf("CDX_BIN wins: got %q, %v", got, err)
	}
	got, err = findCDX(mapGetenv(map[string]string{}), "/exe", func(p string) bool { return p == "/exe/cdx" }, noLook)
	if err != nil || got != "/exe/cdx" {
		t.Fatalf("same dir: got %q, %v", got, err)
	}
	got, err = findCDX(mapGetenv(map[string]string{}), "/exe", noExec, func(name string) (string, error) {
		if name == "cdx" {
			return "/usr/local/bin/cdx", nil
		}
		return "", errors.New("not found")
	})
	if err != nil || got != "/usr/local/bin/cdx" {
		t.Fatalf("PATH: got %q, %v", got, err)
	}
	got, err = findCDX(mapGetenv(map[string]string{}), "/exe", func(p string) bool { return p == "/usr/local/bin/cdx" }, noLook)
	if err != nil || got != "/usr/local/bin/cdx" {
		t.Fatalf("fixed fallback path: got %q, %v", got, err)
	}
	got, err = findCDX(mapGetenv(map[string]string{}), "/exe", func(p string) bool { return p == "/opt/homebrew/bin/cdx" }, noLook)
	if err != nil || got != "/opt/homebrew/bin/cdx" {
		t.Fatalf("opt/homebrew fallback path: got %q, %v", got, err)
	}
	if _, err := findCDX(mapGetenv(map[string]string{}), "/exe", noExec, noLook); err == nil || !strings.Contains(err.Error(), "cdx") {
		t.Fatalf("missing cdx error should mention cdx, got %v", err)
	}
}

func TestAugmentPATH(t *testing.T) {
	cases := []struct{ name, in, home, want string }{
		{
			name: "keeps existing then appends common dirs",
			in:   "/usr/bin:/bin",
			home: "/Users/me",
			want: "/usr/bin:/bin:/Users/me/.local/bin:/usr/local/bin:/opt/homebrew/bin:/Users/me/go/bin",
		},
		{
			name: "dedupes existing entries",
			in:   "/usr/local/bin:/usr/bin:/usr/local/bin",
			home: "/Users/me",
			want: "/usr/local/bin:/usr/bin:/Users/me/.local/bin:/opt/homebrew/bin:/Users/me/go/bin",
		},
		{
			name: "empty PATH starts from system defaults",
			in:   "",
			home: "/Users/me",
			want: "/usr/bin:/bin:/usr/sbin:/sbin:/Users/me/.local/bin:/usr/local/bin:/opt/homebrew/bin:/Users/me/go/bin",
		},
	}
	for _, c := range cases {
		if got := augmentPATH(c.in, c.home); got != c.want {
			t.Errorf("%s: augmentPATH(%q, %q) = %q, want %q", c.name, c.in, c.home, got, c.want)
		}
	}
}

func TestEndpointURL(t *testing.T) {
	ep := Endpoint{Base: "http://127.0.0.1:5299", Token: " abc\n", Port: 5299}
	if got, want := ep.URL(), "http://127.0.0.1:5299/?token=abc"; got != want {
		t.Fatalf("URL() = %q, want %q", got, want)
	}
}

func TestCDXEnv(t *testing.T) {
	base := []string{"PATH=/usr/bin:/bin", "CDX_NO_OPEN=0", "HOME=/Users/me", "CDX_CONFIG_DIR=/Users/me/.config/cdx"}
	got := cdxEnv(base, "/Users/me")
	found := 0
	var gotPath string
	for _, kv := range got {
		if strings.HasPrefix(kv, "CDX_NO_OPEN=") {
			found++
			if kv != "CDX_NO_OPEN=1" {
				t.Fatalf("CDX_NO_OPEN should be overwritten, got %q", kv)
			}
		}
		if strings.HasPrefix(kv, "PATH=") {
			gotPath = strings.TrimPrefix(kv, "PATH=")
		}
	}
	if found != 1 {
		t.Fatalf("CDX_NO_OPEN entries = %d, want 1 (%v)", found, got)
	}
	wantPath := "/usr/bin:/bin:/Users/me/.local/bin:/usr/local/bin:/opt/homebrew/bin:/Users/me/go/bin"
	if gotPath != wantPath {
		t.Fatalf("PATH = %q, want %q", gotPath, wantPath)
	}
	if !contains(got, "CDX_CONFIG_DIR=/Users/me/.config/cdx") {
		t.Fatalf("CDX_CONFIG_DIR must be passed through: %v", got)
	}
	if !contains(got, "HOME=/Users/me") || len(got) != len(base) {
		t.Fatalf("other env entries must be preserved: %v", got)
	}
}

func TestReadPortToken(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cdx.port"), []byte("5299\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, token, err := readPortToken(dir)
	if err != nil || port != 5299 || token != "tok123" {
		t.Fatalf("readPortToken = %d %q %v", port, token, err)
	}
	if _, _, err := readPortToken(t.TempDir()); err == nil {
		t.Fatal("missing files should error")
	}
}

func TestWaitHealthy(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok" {
			t.Errorf("bad health request: %s token=%q", r.URL.Path, r.Header.Get("X-Auth-Token"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	defer srv.Close()

	health, err := waitHealthy(context.Background(), srv.Client(), srv.URL, "tok", time.Second, time.Millisecond, func(time.Duration) {})
	if err != nil {
		t.Fatalf("waitHealthy should succeed on 3rd try: %v", err)
	}
	if len(health.Capabilities) != 1 || health.Capabilities[0] != "file.save" {
		t.Fatalf("health capabilities = %v, want file.save", health.Capabilities)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	_, err = waitHealthy(context.Background(), bad.Client(), bad.URL, "tok", 20*time.Millisecond, time.Millisecond, func(time.Duration) {})
	if err == nil {
		t.Fatal("waitHealthy should fail after timeout")
	}
}

func TestRunStart(t *testing.T) {
	var gotDir, gotName string
	var gotArgs, gotEnv []string
	runCmd := func(dir, name string, args []string, env []string, _ []*os.File) (string, string, error) {
		gotDir, gotName, gotArgs, gotEnv = dir, name, args, env
		return "started\n", "", nil
	}
	if err := runStart(runCmd, "/usr/local/bin/cdx", []string{"CDX_NO_OPEN=1"}, "/Users/me", nil); err != nil {
		t.Fatalf("runStart: %v", err)
	}
	if gotDir != "/Users/me" {
		t.Fatalf("runStart dir = %q, want /Users/me", gotDir)
	}
	if gotName != "/usr/local/bin/cdx" || len(gotArgs) != 1 || gotArgs[0] != "start" {
		t.Fatalf("runStart invoked %q %v", gotName, gotArgs)
	}
	if len(gotEnv) != 1 || gotEnv[0] != "CDX_NO_OPEN=1" {
		t.Fatalf("runStart env = %v", gotEnv)
	}

	fail := func(dir, name string, args []string, env []string, _ []*os.File) (string, string, error) {
		return "", "cdx: boom stderr\n", errors.New("exit status 1")
	}
	err := runStart(fail, "/usr/local/bin/cdx", nil, "/Users/me", nil)
	if err == nil || !strings.Contains(err.Error(), "boom stderr") {
		t.Fatalf("runStart error should include stderr, got %v", err)
	}
}

func TestRunSuccess(t *testing.T) {
	state := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var started atomic.Bool
	var startEnv []string
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return []string{"PATH=/usr/bin"} },
		RunCmd: func(dir, name string, args []string, env []string, files []*os.File) (string, string, error) {
			if name != "/usr/local/bin/cdx" || len(args) != 1 || args[0] != "start" {
				t.Errorf("unexpected cdx start: %q %v", name, args)
			}
			if dir != "/Users/me" {
				t.Errorf("cdx start dir = %q, want /Users/me", dir)
			}
			started.Store(true)
			startEnv = env
			return "", "", nil
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}

	ep, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	defer lease.Close()
	if !started.Load() {
		t.Fatal("run should call cdx start")
	}
	if !contains(startEnv, "CDX_NO_OPEN=1") {
		t.Fatalf("cdx start env missing CDX_NO_OPEN=1: %v", startEnv)
	}
	if !contains(startEnv, "PATH=/usr/bin:/Users/me/.local/bin:/usr/local/bin:/opt/homebrew/bin:/Users/me/go/bin") {
		t.Fatalf("cdx start env PATH not augmented: %v", startEnv)
	}
	want := "http://127.0.0.1:" + u.Port() + "/?token=tok123"
	if ep.URL() != want {
		t.Fatalf("run url = %q, want %q", ep.URL(), want)
	}
	u2, _ := url.Parse(srv.URL)
	if ep.Port != portOf(u2) || ep.Token != "tok123" {
		t.Fatalf("endpoint = %+v", ep)
	}
}

func TestRunFallsBackToLegacyStateForRunningDaemon(t *testing.T) {
	home := t.TempDir()
	legacy := filepath.Join(home, ".codex-web")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok-legacy" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(legacy, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "token"), []byte("tok-legacy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{}),
		Home:     func() (string, error) { return home, nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return []string{"PATH=/usr/bin"} },
		RunCmd: func(string, string, []string, []string, []*os.File) (string, string, error) {
			return "CDX 已在运行", "", nil
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}
	ep, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run with legacy daemon: %v", err)
	}
	defer lease.Close()
	if ep.URL() != srv.URL+"/?token=tok-legacy" {
		t.Fatalf("legacy endpoint = %q", ep.URL())
	}
	if _, err := os.Stat(filepath.Join(legacy, "token")); err != nil {
		t.Fatalf("desktop must not migrate the legacy state behind a running daemon: %v", err)
	}
}

func TestRunStartFailureSkipsHealth(t *testing.T) {
	state := t.TempDir()
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return nil },
		RunCmd: func(string, string, []string, []string, []*os.File) (string, string, error) {
			return "", "cdx: 端口被占用", errors.New("exit status 1")
		},
		Client:  http.DefaultClient,
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}
	_, _, err := Run(deps)
	if err == nil || !strings.Contains(err.Error(), "端口被占用") {
		t.Fatalf("run error should include cdx stderr, got %v", err)
	}
}

// 升级后留下的旧守护进程没有新接口：`cdx start` 会直接复用它，所以 Run
// 要认出 /api/health 缺能力，并用解析到的 cdx 重启一次再连。
func TestRunRestartsDaemonMissingCapabilities(t *testing.T) {
	state := t.TempDir()
	var restarted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if restarted.Load() {
			_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls []string
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return nil },
		RunCmd: func(dir, name string, args []string, env []string, files []*os.File) (string, string, error) {
			calls = append(calls, strings.Join(args, " "))
			if len(args) == 1 && args[0] == "restart" {
				restarted.Store(true)
			}
			return "", "", nil
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}

	ep, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	defer lease.Close()
	if strings.Join(calls, ",") != "start,restart" {
		t.Fatalf("cdx calls = %v, want start then restart", calls)
	}
	if want := srv.URL + "/?token=tok123"; ep.URL() != want {
		t.Fatalf("endpoint url = %q, want %q", ep.URL(), want)
	}
}

// 重启后仍缺能力就不能无限重启：报错让用户手动处理。
func TestRunFailsWhenRestartedDaemonStillLacksCapabilities(t *testing.T) {
	state := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var calls []string
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return nil },
		RunCmd: func(dir, name string, args []string, env []string, files []*os.File) (string, string, error) {
			calls = append(calls, strings.Join(args, " "))
			return "", "", nil
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}

	_, _, err := Run(deps)
	if err == nil || !strings.Contains(err.Error(), "cdx restart") {
		t.Fatalf("run error = %v, want an actionable cdx restart hint", err)
	}
	if strings.Join(calls, ",") != "start,restart" {
		t.Fatalf("cdx calls = %v, want exactly one restart", calls)
	}
}

// TestRunMergesShellEnv: the login shell environment is merged over the App's
// (launchd's minimal) environment before cdx start, so the daemon inherits the
// API keys a terminal would have.
func TestRunMergesShellEnv(t *testing.T) {
	state := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var startEnv []string
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ: func() []string {
			return []string{"PATH=/usr/bin:/bin", "HOME=/Users/me", "APP_ONLY=1"}
		},
		ShellEnv: func() []string {
			return []string{"PATH=/opt/homebrew/bin:/usr/bin", "ALIYUN_BAILIAN_API_KEY=sk-test"}
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}
	deps.RunCmd = func(_, name string, args, env []string, files []*os.File) (string, string, error) {
		startEnv = env
		return "", "", nil
	}
	_, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	defer lease.Close()
	if v, ok := envValue(startEnv, "ALIYUN_BAILIAN_API_KEY"); !ok || v != "sk-test" {
		t.Fatalf("cdx start env is missing the shell API key: %v", startEnv)
	}
	if v, _ := envValue(startEnv, "PATH"); v != "/opt/homebrew/bin:/usr/bin:/Users/me/.local/bin:/usr/local/bin:/Users/me/go/bin" {
		t.Fatalf("PATH = %q, want the shell PATH augmented", v)
	}
	if v, ok := envValue(startEnv, "APP_ONLY"); !ok || v != "1" {
		t.Fatalf("app-only var lost: %v", startEnv)
	}
	if !contains(startEnv, "CDX_NO_OPEN=1") {
		t.Fatalf("CDX_NO_OPEN=1 missing: %v", startEnv)
	}
	paths := 0
	for _, kv := range startEnv {
		if strings.HasPrefix(kv, "PATH=") {
			paths++
		}
	}
	if paths != 1 {
		t.Fatalf("PATH appears %d times: %v", paths, startEnv)
	}
}

// TestRunShellEnvFallback: a nil shell capture leaves the App environment as it was.
func TestRunShellEnvFallback(t *testing.T) {
	state := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var startEnv []string
	deps := Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return []string{"PATH=/usr/bin:/bin", "HOME=/Users/me"} },
		ShellEnv: func() []string { return nil },
		RunCmd: func(_, _ string, _, env []string, files []*os.File) (string, string, error) {
			startEnv = env
			return "", "", nil
		},
		Client:  srv.Client(),
		Sleep:   func(time.Duration) {},
		Timeout: time.Second,
		Poll:    time.Millisecond,
	}
	_, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	defer lease.Close()
	if v, _ := envValue(startEnv, "PATH"); v != "/usr/bin:/bin:/Users/me/.local/bin:/usr/local/bin:/opt/homebrew/bin:/Users/me/go/bin" {
		t.Fatalf("PATH = %q, want the app PATH augmented", v)
	}
	if v, ok := envValue(startEnv, "HOME"); !ok || v != "/Users/me" {
		t.Fatalf("HOME lost: %v", startEnv)
	}
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
