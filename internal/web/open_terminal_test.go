package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yujinping/cdx/internal/kernel"
)

// terminalServer builds a Server whose kernel has a stubbed terminal launcher.
func terminalServer(root string, launcher kernel.TerminalLauncher) *Server {
	k := kernel.New(kernel.Config{})
	k.SetTerminalLauncher(launcher)
	return &Server{
		k:     k,
		store: &kernel.Store{StateDir: filepath.Join(root, "state"), Home: root},
	}
}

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
			s := terminalServer(root, func(cwd string) error { launched = cwd; return nil })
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
	s := terminalServer(root, func(string) error { called = true; return nil })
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
	s := terminalServer(root, func(string) error { return errors.New("no desktop terminal") })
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
	s := terminalServer(root, func(cwd string) error { launched = cwd; return nil })
	s.cfg = Config{Token: "test-token"}
	s.port = 43210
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
	s := terminalServer(root, func(string) error { called = true; return nil })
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
