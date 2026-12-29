package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/yujinping/cdx/internal/kernel"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestOpenTerminalUsesDirectoryOrFileParent(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "some dir 'quoted'")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "file name")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	for name, want := range map[string]string{
		"directory": dir,
		"file":      dir,
	} {
		t.Run(name, func(t *testing.T) {
			path := dir
			if name == "file" {
				path = file
			}
			var launched string
			s := &Server{
				store:            &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
				terminalLauncher: func(cwd string) error { launched = cwd; return nil },
			}
			rec := callOpenTerminal(t, s, map[string]any{"path": path})

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if launched != want {
				t.Fatalf("launched cwd = %q, want %q", launched, want)
			}
			var got struct {
				OK   bool   `json:"ok"`
				Path string `json:"path"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			if !got.OK || got.Path != want {
				t.Fatalf("response = %+v, want ok path %q", got, want)
			}
		})
	}
}

func TestOpenTerminalRejectsMissingTargetWithoutLaunching(t *testing.T) {
	root := t.TempDir()
	called := false
	s := &Server{
		store:            &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
		terminalLauncher: func(string) error { called = true; return nil },
	}
	rec := callOpenTerminal(t, s, map[string]any{"path": filepath.Join(root, "missing")})

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("terminal launcher called for a missing target")
	}
}

func TestOpenTerminalReportsLauncherFailure(t *testing.T) {
	root := t.TempDir()
	s := &Server{
		store:            &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
		terminalLauncher: func(string) error { return errors.New("no desktop terminal") },
	}
	rec := callOpenTerminal(t, s, map[string]any{"path": root})

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body = %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("no desktop terminal")) {
		t.Fatalf("error response does not include launcher failure: %s", rec.Body.String())
	}
}

func TestOpenTerminalRoute(t *testing.T) {
	root := t.TempDir()
	var launched string
	s := &Server{
		cfg:              Config{Token: "test-token"},
		port:             43210,
		store:            &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
		terminalLauncher: func(cwd string) error { launched = cwd; return nil },
	}
	data, err := json.Marshal(map[string]any{"path": root})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:43210/api/open-terminal", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Auth-Token", "test-token")
	req.Header.Set("X-Codex-Web", "1")
	rec := httptest.NewRecorder()

	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if launched != root {
		t.Fatalf("launched cwd = %q, want %q", launched, root)
	}
}

func TestOpenTerminalRejectsUnsupportedTargetWithoutLaunching(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket is not available on Windows")
	}
	root, err := os.MkdirTemp("", "cdx-term-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	socket := filepath.Join(root, "service.sock")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	called := false
	s := &Server{
		store:            &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
		terminalLauncher: func(string) error { called = true; return nil },
	}
	rec := callOpenTerminal(t, s, map[string]any{"path": socket})

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if called {
		t.Fatal("terminal launcher called for an unsupported target")
	}
}

func callOpenTerminal(t *testing.T, s *Server, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/open-terminal", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.handleOpenTerminal(rec, req)
	return rec
}

func TestTerminalCommandForSystem(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a dir", "with 'quotes'")
	lookPath := func(available map[string]bool) func(string) (string, error) {
		return func(name string) (string, error) {
			if available[name] {
				return name, nil
			}
			return "", errors.New("not found")
		}
	}
	deps := func(env map[string]string, available map[string]bool, bundle string, bundleErr error) terminalDeps {
		return terminalDeps{
			getenv:           func(key string) string { return env[key] },
			lookPath:         lookPath(available),
			macDefaultBundle: func() (string, error) { return bundle, bundleErr },
		}
	}

	t.Run("macOS follows LaunchServices default terminal", func(t *testing.T) {
		got, err := terminalCommandFor("darwin", dir, deps(nil, map[string]bool{"open": true}, "com.googlecode.iterm2", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "open", Args: []string{"-b", "com.googlecode.iterm2", "--", dir}, Wait: true}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("macOS falls back to Apple Terminal without configured handler", func(t *testing.T) {
		got, err := terminalCommandFor("darwin", dir, deps(nil, map[string]bool{"open": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "open", Args: []string{"-a", "Terminal", "--", dir}, Wait: true}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("macOS reports LaunchServices lookup failure without fallback", func(t *testing.T) {
		_, err := terminalCommandFor("darwin", dir, deps(nil, map[string]bool{"open": true}, "", errors.New("plist broken")))
		if err == nil || !strings.Contains(err.Error(), "plist broken") {
			t.Fatalf("err = %v, want LaunchServices failure", err)
		}
	})

	t.Run("macOS TERMINAL overrides LaunchServices", func(t *testing.T) {
		bundleCalled := false
		d := deps(map[string]string{"TERMINAL": "/opt/kitty"}, map[string]bool{"open": true, "/opt/kitty": true}, "com.googlecode.iterm2", nil)
		d.macDefaultBundle = func() (string, error) { bundleCalled = true; return "com.googlecode.iterm2", nil }
		got, err := terminalCommandFor("darwin", dir, d)
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "/opt/kitty", Args: []string{"--directory", dir}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
		if bundleCalled {
			t.Fatal("LaunchServices consulted even though TERMINAL is configured")
		}
	})

	t.Run("Unix TERMINAL configured to missing binary is an error, not a fallback", func(t *testing.T) {
		_, err := terminalCommandFor("linux", dir, deps(map[string]string{"TERMINAL": "/opt/missing-kitty"}, map[string]bool{"xdg-terminal-exec": true, "gnome-terminal": true}, "", nil))
		if err == nil || !strings.Contains(err.Error(), "TERMINAL") {
			t.Fatalf("err = %v, want TERMINAL error", err)
		}
	})

	t.Run("Linux configured terminal", func(t *testing.T) {
		got, err := terminalCommandFor("linux", dir, deps(map[string]string{"TERMINAL": "/opt/kitty"}, map[string]bool{"/opt/kitty": true, "xdg-terminal-exec": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "/opt/kitty", Args: []string{"--directory", dir}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("Linux uses xdg-terminal-exec before platform fallbacks", func(t *testing.T) {
		got, err := terminalCommandFor("linux", dir, deps(nil, map[string]bool{"xdg-terminal-exec": true, "gnome-terminal": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "xdg-terminal-exec", Args: []string{"--dir=" + dir}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("Linux fallback", func(t *testing.T) {
		got, err := terminalCommandFor("linux", dir, deps(nil, map[string]bool{"gnome-terminal": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "gnome-terminal", Args: []string{"--working-directory=" + dir}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("Linux prefers a known terminal over generic alias", func(t *testing.T) {
		got, err := terminalCommandFor("linux", dir, deps(nil, map[string]bool{"x-terminal-emulator": true, "gnome-terminal": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		if got.Path != "gnome-terminal" {
			t.Fatalf("command path = %q, want gnome-terminal", got.Path)
		}
	})

	t.Run("Linux Konsole workdir option", func(t *testing.T) {
		got, err := terminalCommandFor("linux", dir, deps(nil, map[string]bool{"konsole": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "konsole", Args: []string{"--workdir", dir}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("Windows new console lets the system default terminal choose the host", func(t *testing.T) {
		got, err := terminalCommandFor("windows", dir, deps(nil, map[string]bool{"wt.exe": true, "powershell.exe": true}, "", nil))
		if err != nil {
			t.Fatal(err)
		}
		want := terminalCommand{Path: "powershell.exe", Args: []string{"-NoLogo", "-NoExit"}, NewConsole: true}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("command = %#v, want %#v", got, want)
		}
	})

	t.Run("no terminal", func(t *testing.T) {
		if _, err := terminalCommandFor("linux", dir, deps(nil, nil, "", nil)); err == nil {
			t.Fatal("expected an error when no terminal is available")
		}
	})
}

func TestLaunchTerminalCommandReportsFailure(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing-terminal")
	err := launchTerminalCommand(terminalCommand{Path: missing}, root)
	if err == nil || !strings.Contains(err.Error(), "启动终端失败") {
		t.Fatalf("err = %v, want launch failure", err)
	}
}

func TestParseDefaultTerminalBundleID(t *testing.T) {
	handlers := `{"LSHandlers":[
		{"LSHandlerContentType":"public.html","LSHandlerRoleAll":"com.google.chrome"},
		{"LSHandlerContentType":"public.unix-executable","LSHandlerRoleShell":"com.apple.Terminal","LSHandlerRoleAll":"com.example.other"},
		{"LSHandlerContentType":"public.unix-executable","LSHandlerRoleShell":"com.googlecode.iterm2"}
	]}`
	got, err := parseDefaultTerminalBundleID([]byte(handlers))
	if err != nil {
		t.Fatal(err)
	}
	if got != "com.googlecode.iterm2" {
		t.Fatalf("bundle = %q, want com.googlecode.iterm2", got)
	}

	t.Run("no executable handler", func(t *testing.T) {
		got, err := parseDefaultTerminalBundleID([]byte(`{"LSHandlers":[{"LSHandlerContentType":"public.html","LSHandlerRoleAll":"com.google.chrome"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got != "" {
			t.Fatalf("bundle = %q, want empty", got)
		}
	})

	t.Run("invalid JSON", func(t *testing.T) {
		if _, err := parseDefaultTerminalBundleID([]byte("not json")); err == nil {
			t.Fatal("expected a parse error")
		}
	})
}

func TestReadDefaultTerminalBundleID(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("plutil is macOS-only")
	}
	dir := t.TempDir()
	plist := filepath.Join(dir, "com.apple.launchservices.secure.plist")
	writePlist(t, plist, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>LSHandlers</key><array><dict>
<key>LSHandlerContentType</key><string>public.unix-executable</string>
<key>LSHandlerRoleShell</key><string>com.googlecode.iterm2</string>
</dict></array></dict></plist>`)
	got, err := readDefaultTerminalBundleID(plist)
	if err != nil {
		t.Fatal(err)
	}
	if got != "com.googlecode.iterm2" {
		t.Fatalf("bundle = %q, want com.googlecode.iterm2", got)
	}

	t.Run("missing plist means no configured handler", func(t *testing.T) {
		got, err := readDefaultTerminalBundleID(filepath.Join(dir, "absent.plist"))
		if err != nil {
			t.Fatal(err)
		}
		if got != "" {
			t.Fatalf("bundle = %q, want empty", got)
		}
	})
}

func writePlist(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
