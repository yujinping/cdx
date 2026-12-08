package web

import (
	"context"
	"errors"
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

func TestParsePorcelainV2(t *testing.T) {
	info := &gitRepoInfo{}
	raw := "1 .M N... 100644 100644 100644 aaa bbb a.txt\x00" +
		"2 R. N... 100644 100644 100644 aaa bbb R100 new name.txt\x00old name.txt\x00" +
		"? fresh.txt\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.txt\x00" +
		"! ignored.txt\x00"
	files := parsePorcelainV2(info, []byte(raw))
	if len(files) != 4 {
		t.Fatalf("files = %#v", files)
	}
	byPath := map[string]gitFile{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	if f := byPath["a.txt"]; f.Index != " " || f.Worktree != "M" {
		t.Fatalf("ordinary = %#v", f)
	}
	if f := byPath["new name.txt"]; f.OldPath != "old name.txt" || f.Index != "R" {
		t.Fatalf("rename = %#v", f)
	}
	if f := byPath["fresh.txt"]; !f.Untracked {
		t.Fatalf("untracked = %#v", f)
	}
	if f := byPath["conflict.txt"]; !f.Conflicted {
		t.Fatalf("unmerged = %#v", f)
	}
}

func TestParsePorcelainV2Subdir(t *testing.T) {
	info := &gitRepoInfo{Prefix: "ws"}
	raw := "1 .M N... 100644 100644 100644 aaa bbb ws/a.txt\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb outside.txt\x00"
	files := parsePorcelainV2(info, []byte(raw))
	if len(files) != 1 || files[0].Path != "a.txt" {
		t.Fatalf("prefix filter = %#v", files)
	}
}

func TestParseNumstat(t *testing.T) {
	raw := "3\t1\ta.txt\x00-\t-\timg.png\x00" +
		"2\t0\t\x00old.txt\x00new.txt\x00"
	stats := parseNumstat([]byte(raw))
	if got := stats["a.txt"]; got != [2]int{3, 1} {
		t.Fatalf("a.txt = %#v", got)
	}
	if got := stats["img.png"]; got != [2]int{-1, -1} {
		t.Fatalf("binary = %#v", got)
	}
	if got := stats["new.txt"]; got != [2]int{2, 0} {
		t.Fatalf("rename = %#v", got)
	}
}

func TestSafeWorkspaceRel(t *testing.T) {
	root := t.TempDir()
	if _, err := safeWorkspaceRel(root, "../escape"); err == nil {
		t.Fatal("expected traversal error")
	}
	if _, err := safeWorkspaceRel(root, "/etc/passwd"); err == nil {
		t.Fatal("expected absolute path error")
	}
	got, err := safeWorkspaceRel(root, "sub/a.txt")
	if err != nil || got != "sub/a.txt" {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestGitStatusAndDiff(t *testing.T) {
	dir := gitTestRepo(t)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\nthree\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("fresh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	res, err := gitStatus(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res["repo"] != true {
		t.Fatalf("repo = %#v", res)
	}
	byPath := map[string]gitFile{}
	files, _ := res["files"].([]gitFile)
	for _, f := range files {
		byPath[f.Path] = f
	}
	if f, ok := byPath["a.txt"]; !ok || f.Additions != 1 || f.Deletions != 0 || f.Worktree != "M" ||
		f.WorktreeAdditions != 1 || f.StagedAdditions != 0 {
		t.Fatalf("a.txt = %#v (all %#v)", f, files)
	}
	if f, ok := byPath["new.txt"]; !ok || !f.Untracked || f.Additions != 1 {
		t.Fatalf("new.txt = %#v", f)
	}

	d, err := gitFileDiff(ctx, dir, "a.txt", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d["diff"].(string); !strings.Contains(diff, "+three") {
		t.Fatalf("diff = %q", diff)
	}
	d, err = gitFileDiff(ctx, dir, "new.txt", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d["diff"].(string); !strings.Contains(diff, "+fresh") || !strings.Contains(diff, "new file mode") {
		t.Fatalf("untracked diff = %q", diff)
	}
	if _, err := gitFileDiff(ctx, dir, "../etc/passwd", "", false, false); err == nil {
		t.Fatal("expected traversal rejection")
	}
}

func TestGitRenameDiff(t *testing.T) {
	dir := gitTestRepo(t)
	ctx := context.Background()
	if _, stderr, code, err := runGit(ctx, dir, "mv", "a.txt", "b.txt"); err != nil || code != 0 {
		t.Fatalf("git mv: %s %v", stderr, err)
	}
	res, err := gitStatus(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := res["files"].([]gitFile)
	var renamed *gitFile
	for i := range files {
		if files[i].Path == "b.txt" {
			renamed = &files[i]
		}
	}
	if renamed == nil || renamed.OldPath != "a.txt" || renamed.Index != "R" {
		t.Fatalf("renamed = %#v (all %#v)", renamed, files)
	}
	if counts, _ := res["counts"].(map[string]int); counts["staged"] != 1 {
		t.Fatalf("counts = %#v", res["counts"])
	}
	d, err := gitFileDiff(ctx, dir, "b.txt", "a.txt", true, false)
	if err != nil {
		t.Fatal(err)
	}
	diff := d["diff"].(string)
	if !strings.Contains(diff, "rename from a.txt") || !strings.Contains(diff, "rename to b.txt") {
		t.Fatalf("rename diff = %q", diff)
	}
}

func TestGitStatusSubdirWorkspace(t *testing.T) {
	dir := gitTestRepo(t)
	sub := filepath.Join(dir, "sub")
	if err := os.WriteFile(filepath.Join(sub, "b.txt"), []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := gitStatus(context.Background(), sub)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := res["files"].([]gitFile)
	if len(files) != 1 || files[0].Path != "b.txt" {
		t.Fatalf("files = %#v", files)
	}
	d, err := gitFileDiff(context.Background(), sub, "b.txt", "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d["diff"].(string); !strings.Contains(diff, "+world") {
		t.Fatalf("diff = %q", diff)
	}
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

func TestGitBranchesAndCheckout(t *testing.T) {
	dir := gitTestRepo(t)
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("branch", "feature")

	res, err := gitBranches(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if res["repo"] != true {
		t.Fatalf("repo = %#v", res)
	}
	branches, _ := res["branches"].([]gitBranchInfo)
	var names []string
	var current string
	for _, b := range branches {
		names = append(names, b.Name)
		if b.Current {
			current = b.Name
		}
	}
	if current == "" || current != res["branch"] {
		t.Fatalf("current = %q payload = %#v", current, res)
	}
	if !strings.Contains(strings.Join(names, ","), "feature") {
		t.Fatalf("branches = %v", names)
	}

	out, err := gitCheckout(context.Background(), dir, "feature")
	if err != nil {
		t.Fatal(err)
	}
	if out["branch"] != "feature" {
		t.Fatalf("checkout = %#v", out)
	}
	status, err := gitStatus(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if status["branch"] != "feature" {
		t.Fatalf("status branch = %#v", status["branch"])
	}

	if _, err := gitCheckout(context.Background(), dir, "--help"); err == nil {
		t.Fatal("expected invalid branch error")
	}

	notRepo := t.TempDir()
	res, err = gitBranches(context.Background(), notRepo)
	if err != nil || res["repo"] != false {
		t.Fatalf("non-repo branches = %#v err=%v", res, err)
	}
	if _, err := gitCheckout(context.Background(), notRepo, "main"); !errors.Is(err, errNotGitRepo) {
		t.Fatalf("non-repo checkout err = %v", err)
	}
}
