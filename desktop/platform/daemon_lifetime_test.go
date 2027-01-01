//go:build darwin || linux

package platform

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestRunGivesStartADesktopLifetime(t *testing.T) {
	state, srv := lifetimeHealthServer(t, nil)
	var serviceReader *os.File
	var startEnv []string
	deps := lifetimeDeps(state, srv.Client())
	deps.RunCmd = func(dir, name string, args, env []string, files []*os.File) (string, string, error) {
		startEnv = env
		if len(files) != 1 {
			t.Fatalf("start inherited %d lifetime files, want 1", len(files))
		}
		if value, ok := envValue(env, lifetimeFDEnv); !ok || value != "3" {
			t.Fatalf("start lifetime fence = %q, %v; want fd 3", value, ok)
		}
		serviceReader = duplicateReadEnd(t, files[0])
		return "", "", nil
	}

	_, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if lease == nil {
		t.Fatal("run did not return the lifetime writer")
	}
	defer lease.Close()
	defer serviceReader.Close()

	readResult := beginLifetimeRead(serviceReader)
	assertNoEOFFrom(t, readResult)
	if err := lease.Close(); err != nil {
		t.Fatalf("close lease: %v", err)
	}
	assertEOF(t, readResult)
	if countEnv(startEnv, lifetimeFDEnv) != 1 {
		t.Fatalf("lifetime env count = %d in %v", countEnv(startEnv, lifetimeFDEnv), startEnv)
	}
}

func TestRunRestartUsesAFreshDesktopLifetime(t *testing.T) {
	restarted := &atomic.Bool{}
	state, srv := lifetimeHealthServer(t, restarted)
	var readers []*os.File
	var pipes []uint64
	deps := lifetimeDeps(state, srv.Client())
	deps.RunCmd = func(dir, name string, args, env []string, files []*os.File) (string, string, error) {
		if len(files) != 1 {
			t.Fatalf("%v inherited %d lifetime files, want 1", args, len(files))
		}
		var st syscall.Stat_t
		if err := syscall.Fstat(int(files[0].Fd()), &st); err != nil {
			t.Fatalf("stat lifetime pipe: %v", err)
		}
		pipes = append(pipes, uint64(st.Ino))
		readers = append(readers, duplicateReadEnd(t, files[0]))
		if strings.Join(args, " ") == "restart" {
			restarted.Store(true)
		}
		return "", "", nil
	}

	_, lease, err := Run(deps)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	defer lease.Close()
	for _, reader := range readers {
		defer reader.Close()
	}
	if len(readers) != 2 {
		t.Fatalf("owned commands = %d, want start and restart", len(readers))
	}
	if pipes[0] == pipes[1] {
		t.Fatalf("restart reused lifetime pipe inode %d", pipes[0])
	}
	if err := lease.Close(); err != nil {
		t.Fatalf("close lease: %v", err)
	}
	for i, reader := range readers {
		assertReadEOF(t, reader)
		if err := reader.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			t.Fatalf("close service reader %d: %v", i, err)
		}
	}
}

func lifetimeHealthServer(t *testing.T, restarted *atomic.Bool) (string, *httptest.Server) {
	t.Helper()
	state := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/health" || r.Header.Get("X-Auth-Token") != "tok123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if restarted != nil && !restarted.Load() {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"capabilities":["file.save"]}`))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	if err := os.WriteFile(filepath.Join(state, "cdx.port"), []byte(u.Port()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "token"), []byte("tok123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return state, srv
}

func lifetimeDeps(state string, client *http.Client) Deps {
	return Deps{
		Getenv:   mapGetenv(map[string]string{"CDX_STATE_DIR": state}),
		Home:     func() (string, error) { return "/Users/me", nil },
		ExeDir:   "/exe",
		IsExec:   func(string) bool { return false },
		LookPath: func(string) (string, error) { return "/usr/local/bin/cdx", nil },
		Environ:  func() []string { return nil },
		Client:   client,
		Sleep:    func(time.Duration) {},
		Timeout:  time.Second,
		Poll:     time.Millisecond,
	}
}

func duplicateReadEnd(t *testing.T, file *os.File) *os.File {
	t.Helper()
	fd, err := syscall.Dup(int(file.Fd()))
	if err != nil {
		t.Fatalf("duplicate lifetime read end: %v", err)
	}
	return os.NewFile(uintptr(fd), "service-lifetime-reader")
}

func beginLifetimeRead(reader *os.File) <-chan error {
	result := make(chan error, 1)
	go func() {
		var one [1]byte
		_, err := reader.Read(one[:])
		result <- err
	}()
	return result
}

func assertNoEOFFrom(t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		t.Fatalf("service lifetime ended while desktop was alive: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
}

func assertReadEOF(t *testing.T, reader *os.File) {
	t.Helper()
	assertEOF(t, beginLifetimeRead(reader))
}

func assertEOF(t *testing.T, result <-chan error) {
	t.Helper()
	select {
	case err := <-result:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("service lifetime read = %v, want EOF", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("service lifetime did not close with its desktop writer")
	}
}

func countEnv(env []string, key string) int {
	count := 0
	for _, entry := range env {
		if strings.HasPrefix(entry, key+"=") {
			count++
		}
	}
	return count
}
