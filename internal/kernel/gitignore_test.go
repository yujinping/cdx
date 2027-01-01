package kernel

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestDropIgnoredHandlesUnusualPaths: git quotes paths that hold non-ASCII
// bytes in its check-ignore output unless asked for -z, and the quoted form
// never matches the entry paths, so the tree would show ignored files in any
// workspace with a Chinese directory name.
func TestDropIgnoredHandlesUnusualPaths(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := filepath.Join(t.TempDir(), "中文 目录")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("ignored.log\n"), 0o644); err != nil {
		t.Fatalf("write .gitignore: %v", err)
	}
	init := exec.Command("git", "-C", dir, "init", "-q", "-b", "main")
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	entry := func(name, typ string) DirEntry {
		return DirEntry{Name: name, Path: filepath.Join(dir, name), Type: typ}
	}
	entries := []DirEntry{
		entry("ignored.log", "file"),
		entry("README.md", "file"),
		entry(".gitignore", "file"),
	}
	kept := dropIgnored(dir, entries)
	if len(kept) != 2 {
		t.Fatalf("dropIgnored kept %+v, want README.md and .gitignore", kept)
	}
	for _, e := range kept {
		if e.Name == "ignored.log" {
			t.Fatalf("ignored.log was not dropped: %+v", kept)
		}
	}
}
