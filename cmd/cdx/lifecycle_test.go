package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildDir  string
	buildPath string
	buildErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if buildDir != "" {
		_ = os.RemoveAll(buildDir)
	}
	os.Exit(code)
}

func testCDXBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		buildDir, buildErr = os.MkdirTemp("", "cdx-lifecycle-test-")
		if buildErr != nil {
			return
		}
		buildPath = filepath.Join(buildDir, "cdx")
		cmd := exec.Command("go", "build", "-o", buildPath, ".")
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("go build: %w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return buildPath
}

func lifecycleEnv(t *testing.T) (stateDir string, env []string) {
	t.Helper()
	stateDir = t.TempDir()
	codex := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	env = withEnv(os.Environ(), map[string]string{
		"CDX_STATE_DIR":  stateDir,
		"CDX_CONFIG_DIR": stateDir,
		"CDX_BIND":       "127.0.0.1",
		"CDX_PORT":       strconv.Itoa(freePort(t)),
		"CDX_NO_OPEN":    "1",
		"CODEX_BIN":      codex,
	})
	return stateDir, env
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func withEnv(base []string, changes map[string]string) []string {
	out := make([]string, 0, len(base)+len(changes))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		if _, replace := changes[key]; replace {
			continue
		}
		if key == lifetimeFDEnv {
			continue
		}
		out = append(out, entry)
	}
	for key, value := range changes {
		out = append(out, key+"="+value)
	}
	return out
}

func runCDX(t *testing.T, bin string, env []string, lifetime *os.File, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	if lifetime != nil {
		cmd.Env = append(cmd.Env, lifetimeFDEnv+"=3")
		cmd.ExtraFiles = []*os.File{lifetime}
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("cdx %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func stopTestDaemon(t *testing.T, bin string, env []string) {
	t.Helper()
	cmd := exec.Command(bin, "stop")
	cmd.Env = env
	_ = cmd.Run()
}

func daemonPID(t *testing.T, stateDir string) int {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(stateDir, "cdx.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("invalid pid %q: %v", raw, err)
	}
	return pid
}

func waitForDead(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("daemon pid %d is still alive after its owner exited", pid)
}

func TestDesktopLifetimeStopsCreatedService(t *testing.T) {
	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	runCDX(t, bin, env, reader, "start")
	_ = reader.Close()
	pid := daemonPID(t, stateDir)

	time.Sleep(150 * time.Millisecond)
	if !alive(pid) {
		t.Fatalf("daemon pid %d exited while its owner was alive", pid)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	waitForDead(t, pid)
}

func TestInheritedLifetimeIsNotPassedToOrdinaryChildren(t *testing.T) {
	var fds [2]int
	if err := syscall.Pipe(fds[:]); err != nil {
		t.Fatal(err)
	}
	writer := os.NewFile(uintptr(fds[1]), "lifetime-writer")
	defer writer.Close()
	t.Setenv(lifetimeFDEnv, strconv.Itoa(fds[0]))
	lifetime, err := takeInheritedLifetime()
	if err != nil {
		t.Fatal(err)
	}
	defer lifetime.Close()
	if value := os.Getenv(lifetimeFDEnv); value != "" {
		t.Fatalf("%s was not removed from the service environment: %q", lifetimeFDEnv, value)
	}

	script := fmt.Sprintf(`test ! -e /dev/fd/%d && test -z "${%s+x}"`, fds[0], lifetimeFDEnv)
	cmd := exec.Command("sh", "-c", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("lifetime leaked to ordinary child: %v\n%s", err, out)
	}
}

func TestStartDoesNotAttachLifetimeToExistingService(t *testing.T) {
	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)

	runCDX(t, bin, env, nil, "start")
	pid := daemonPID(t, stateDir)

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out := runCDX(t, bin, env, reader, "start")
	_ = reader.Close()
	if !strings.Contains(out, "已在运行") {
		t.Fatalf("second start did not reuse the service: %s", out)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if got := daemonPID(t, stateDir); got != pid || !alive(pid) {
		t.Fatalf("closing an unused lifetime changed service pid %d to %d", pid, got)
	}
}

func TestOwnedLifetimeDoesNotStopReplacement(t *testing.T) {
	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	runCDX(t, bin, env, reader, "start")
	_ = reader.Close()
	oldPID := daemonPID(t, stateDir)

	runCDX(t, bin, env, nil, "restart")
	newPID := daemonPID(t, stateDir)
	if newPID == oldPID {
		t.Fatalf("restart kept the old pid %d", oldPID)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if !alive(newPID) {
		t.Fatalf("closing the old owner's lifetime stopped replacement pid %d", newPID)
	}
}

func TestRestartPassesLifetimeToTheNewService(t *testing.T) {
	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)

	runCDX(t, bin, env, nil, "start")
	oldPID := daemonPID(t, stateDir)
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	runCDX(t, bin, env, reader, "restart")
	_ = reader.Close()
	newPID := daemonPID(t, stateDir)
	if newPID == oldPID {
		t.Fatalf("restart kept the old pid %d", oldPID)
	}
	time.Sleep(100 * time.Millisecond)
	if !alive(newPID) {
		t.Fatalf("replacement pid %d exited while its owner was alive", newPID)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	waitForDead(t, newPID)
}

func TestConcurrentStartsOnlyAttachLifetimeToOneService(t *testing.T) {
	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)

	readers := make([]*os.File, 2)
	writers := make([]*os.File, 2)
	commands := make([]*exec.Cmd, 2)
	for i := range readers {
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		readers[i], writers[i] = reader, writer
		commands[i] = exec.Command(bin, "start")
		commands[i].Env = append(env, lifetimeFDEnv+"=3")
		commands[i].ExtraFiles = []*os.File{reader}
		if err := commands[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	for i, command := range commands {
		if err := command.Wait(); err != nil {
			t.Fatalf("concurrent start %d: %v", i, err)
		}
		_ = readers[i].Close()
	}
	pid := daemonPID(t, stateDir)

	if err := writers[0].Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if alive(pid) {
		if err := writers[1].Close(); err != nil {
			t.Fatal(err)
		}
		waitForDead(t, pid)
	} else {
		_ = writers[1].Close()
	}
}

func TestKilledDesktopClosesOwnedServiceLifetime(t *testing.T) {
	if os.Getenv("CDX_TEST_LIFETIME_HOLDER") == "1" {
		testLifetimeHolder(t)
		return
	}

	bin := testCDXBinary(t)
	stateDir, env := lifecycleEnv(t)
	defer stopTestDaemon(t, bin, env)
	ready := filepath.Join(t.TempDir(), "ready")

	helper := exec.Command(os.Args[0], "-test.run=^TestKilledDesktopClosesOwnedServiceLifetime$")
	helper.Env = append(env,
		"CDX_TEST_LIFETIME_HOLDER=1",
		"CDX_TEST_REAL_BIN="+bin,
		"CDX_TEST_READY="+ready,
	)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = helper.Process.Kill() }()

	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = helper.Process.Kill()
			_ = helper.Wait()
			t.Fatal("lifetime holder did not start its service")
		}
		time.Sleep(25 * time.Millisecond)
	}
	pid := daemonPID(t, stateDir)
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait()
	waitForDead(t, pid)
}

func testLifetimeHolder(t *testing.T) {
	t.Helper()
	bin := os.Getenv("CDX_TEST_REAL_BIN")
	ready := os.Getenv("CDX_TEST_READY")
	reader, owner, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	go func() {
		<-release
		_ = owner.Close()
	}()
	cmd := exec.Command(bin, "start")
	cmd.Env = append(os.Environ(), lifetimeFDEnv+"=3")
	cmd.ExtraFiles = []*os.File{reader}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("holder start: %v\n%s", err, out)
	}
	_ = reader.Close()
	if err := os.WriteFile(ready, []byte("ready\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for {
		time.Sleep(time.Hour)
	}
}
