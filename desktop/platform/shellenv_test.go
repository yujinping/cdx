package platform

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseEnvNUL(t *testing.T) {
	in := []byte("welcome\nA=1\x00B=2\x00FOO\x00A-B=x\x00C=\x00")
	got := parseEnvNUL(in)
	// The greeting is glued to the first record, so that whole record is
	// dropped; the valid records after it survive.
	want := []string{"B=2", "C="}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("parseEnvNUL = %q, want %q", got, want)
	}
	if got := parseEnvNUL(nil); len(got) != 0 {
		t.Fatalf("parseEnvNUL(nil) = %q, want empty", got)
	}
}

func TestMergeEnv(t *testing.T) {
	base := []string{"PATH=/usr/bin", "HOME=/Users/me", "APP_ONLY=1"}
	over := []string{"PATH=/opt/homebrew/bin:/usr/bin", "ALIYUN_BAILIAN_API_KEY=sk-test"}
	got := mergeEnv(base, over)

	if v, ok := envValue(got, "PATH"); !ok || v != "/opt/homebrew/bin:/usr/bin" {
		t.Fatalf("PATH = %q (found=%v), want the shell value", v, ok)
	}
	if v, ok := envValue(got, "ALIYUN_BAILIAN_API_KEY"); !ok || v != "sk-test" {
		t.Fatalf("shell-only key missing: %v", got)
	}
	if v, ok := envValue(got, "HOME"); !ok || v != "/Users/me" {
		t.Fatalf("app-only HOME lost: %v", got)
	}
	if v, ok := envValue(got, "APP_ONLY"); !ok || v != "1" {
		t.Fatalf("app-only var lost: %v", got)
	}
	paths := 0
	for _, kv := range got {
		if strings.HasPrefix(kv, "PATH=") {
			paths++
		}
	}
	if paths != 1 {
		t.Fatalf("PATH appears %d times: %v", paths, got)
	}
	if n := len(mergeEnv(base, nil)); n != len(base) {
		t.Fatalf("mergeEnv(base, nil) returned %d entries, want %d", n, len(base))
	}
}

func TestLoginShell(t *testing.T) {
	if got := loginShell(mapGetenv(map[string]string{"SHELL": "/bin/bash"})); got != "/bin/bash" {
		t.Fatalf("loginShell = %q, want /bin/bash", got)
	}
	if got := loginShell(mapGetenv(map[string]string{"SHELL": "  "})); got != "/bin/zsh" {
		t.Fatalf("empty SHELL should fall back to /bin/zsh, got %q", got)
	}
	if got := loginShell(mapGetenv(map[string]string{})); got != "/bin/zsh" {
		t.Fatalf("missing SHELL should fall back to /bin/zsh, got %q", got)
	}
}

func TestCaptureShellEnv(t *testing.T) {
	var gotShell string
	var gotArgs, gotEnv []string
	run := func(_ context.Context, shell string, args, env []string) ([]byte, error) {
		gotShell, gotArgs, gotEnv = shell, args, env
		return []byte("noise\nB=2\x00ALIYUN_BAILIAN_API_KEY=sk-test\x00"), nil
	}
	got := captureShellEnv("/bin/zsh", []string{"HOME=/Users/me"}, time.Second, run)
	if gotShell != "/bin/zsh" {
		t.Fatalf("ran shell %q, want /bin/zsh", gotShell)
	}
	if strings.Join(gotArgs, "\x00") != strings.Join([]string{"-l", "-i", "-c", "env -0"}, "\x00") {
		t.Fatalf("args = %q, want -l -i -c 'env -0'", gotArgs)
	}
	if len(gotEnv) != 1 || gotEnv[0] != "HOME=/Users/me" {
		t.Fatalf("env = %q, want the app environment", gotEnv)
	}
	if v, ok := envValue(got, "ALIYUN_BAILIAN_API_KEY"); !ok || v != "sk-test" {
		t.Fatalf("captured env = %q", got)
	}
	if _, ok := envValue(got, "noise\nB"); ok {
		t.Fatalf("glued noise should be dropped: %q", got)
	}

	boom := func(context.Context, string, []string, []string) ([]byte, error) {
		return nil, errors.New("no shell")
	}
	if got := captureShellEnv("/bin/zsh", nil, time.Second, boom); got != nil {
		t.Fatalf("failing shell should return nil, got %q", got)
	}

	empty := func(context.Context, string, []string, []string) ([]byte, error) { return nil, nil }
	if got := captureShellEnv("/bin/zsh", nil, time.Second, empty); got != nil {
		t.Fatalf("empty output should return nil, got %q", got)
	}

	slow := func(ctx context.Context, _ string, _ []string, _ []string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if got := captureShellEnv("/bin/zsh", nil, 20*time.Millisecond, slow); got != nil {
		t.Fatalf("timed out capture should return nil, got %q", got)
	}
}

func envValue(env []string, key string) (string, bool) {
	for _, kv := range env {
		if strings.HasPrefix(kv, key+"=") {
			return strings.TrimPrefix(kv, key+"="), true
		}
	}
	return "", false
}
