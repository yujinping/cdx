package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// makeFixture builds the git workspace the Web E2E baseline uses (e2e/run-web.sh):
// a committed base, a `feature` branch, staged + worktree edits, an untracked
// file and an ignored one. File tree, preview, changes and branch cases all
// read this same fixture.
func makeFixture(t testing.TB, dir string) {
	t.Helper()
	write := func(rel, body string) {
		t.Helper()
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	write(".gitignore", "ignored.log\n")
	write("README.md", "# E2E 样例工作区\n\n这是文件预览用的 **Markdown**。\n\n- 列表项一\n- 列表项二\n")
	write("src/app.js", "export function hello(name) {\n  return `hello ${name}`;\n}\n")
	write("both.txt", "# both.txt 基线\nfirst line\n")
	git("init", "-q", "-b", "main")
	git("config", "user.email", "e2e@example.com")
	git("config", "user.name", "CDX E2E")
	git("add", ".gitignore", "README.md", "src/app.js", "both.txt")
	git("commit", "-q", "-m", "chore: e2e fixture base")
	git("branch", "feature")

	// 更改组：src/app.js 工作区修改
	write("src/app.js", "export function hello(name) {\n  return `hello ${name}!`;\n}\n")
	// 已暂存的更改组：docs/staged.md 新文件已暂存
	write("docs/staged.md", "# 已暂存文档\n\nstaged 内容\n")
	git("add", "docs/staged.md")
	// both.txt 同时有暂存与工作区改动（diff 版本切换用）
	write("both.txt", "# both.txt 基线\nfirst line\nstaged 改动\n")
	git("add", "both.txt")
	write("both.txt", "# both.txt 基线\nfirst line\nstaged 改动\nworktree 改动\n")
	// 未跟踪
	write("untracked.txt", "尚未跟踪的新文件\n")
	// 被 .gitignore 忽略
	write("ignored.log", "ignored content\n")
}
