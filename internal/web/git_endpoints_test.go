package web

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitTestRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("config", "user.name", "t")
	run("config", "user.email", "t@example.com")
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt", "one\ntwo\n")
	write("sub/b.txt", "hello\n")
	run("add", ".")
	run("commit", "-q", "-m", "init")
	return dir
}

func TestGitEndpoints(t *testing.T) {
	_, ts, _ := newServer(t)
	dir := gitTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	q := url.Values{"cwd": {dir}}
	res := request(t, ts, "GET", "/api/git/status?"+q.Encode(), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("status endpoint %d", res.StatusCode)
	}
	b := decode(t, res)
	if b["ok"] != true || b["repo"] != true {
		t.Fatalf("payload = %#v", b)
	}

	q = url.Values{"cwd": {dir}, "path": {"a.txt"}}
	res = request(t, ts, "GET", "/api/git/diff?"+q.Encode(), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("diff endpoint %d", res.StatusCode)
	}
	d := decode(t, res)
	if !strings.Contains(d["diff"].(string), "+three") {
		t.Fatalf("diff payload = %#v", d)
	}

	res = request(t, ts, "GET", "/api/git/branches?"+q.Encode(), nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("branches endpoint %d", res.StatusCode)
	}
	b = decode(t, res)
	if b["ok"] != true || b["repo"] != true {
		t.Fatalf("branches payload = %#v", b)
	}
	res = request(t, ts, "POST", "/api/git/checkout?"+q.Encode(), map[string]any{"branch": "--help"}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("invalid checkout status = %d", res.StatusCode)
	}

	notRepo := t.TempDir()
	res = request(t, ts, "GET", "/api/git/status?"+url.Values{"cwd": {notRepo}}.Encode(), nil, nil)
	b = decode(t, res)
	if b["ok"] != true || b["repo"] != false {
		t.Fatalf("non-repo payload = %#v", b)
	}
}
