package kernel

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func searchFiles(t *testing.T, s *Store, ctx context.Context, cwd, query string) FileSearchResult {
	t.Helper()
	res, err := s.SearchFiles(ctx, cwd, query)
	if err != nil {
		t.Fatalf("SearchFiles(%q): %v", query, err)
	}
	return res
}

func searchPaths(res FileSearchResult) []string {
	out := make([]string, 0, len(res.Entries))
	for _, e := range res.Entries {
		p := e.Path
		if e.Dir {
			p += "/"
		}
		out = append(out, p)
	}
	return out
}

func writeSearchFixture(t *testing.T, dir string) {
	t.Helper()
	for _, rel := range []string{
		"README.md",
		"main_test.go",
		"src/main.go",
		"src/app/util.go",
		"docs/guide.md",
		"notes/My Notes.md",
	} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSearchFilesMatchesNamesFoldersAndSubsequences(t *testing.T) {
	dir := t.TempDir()
	writeSearchFixture(t, dir)
	s := NewStore(t.TempDir(), dir, "")
	ctx := context.Background()

	// 文件名包含（前缀）：main 命中 src/main.go 与 main_test.go。
	res := searchFiles(t, s, ctx, dir, "main")
	if res.Total < 2 {
		t.Fatalf("main total = %d, want >= 2 (%v)", res.Total, searchPaths(res))
	}
	got := strings.Join(searchPaths(res), ",")
	if !strings.Contains(got, "src/main.go") || !strings.Contains(got, "main_test.go") {
		t.Fatalf("main 应命中 src/main.go 与 main_test.go：%s", got)
	}
	if res.Scanned < 8 {
		t.Fatalf("scanned = %d, want >= 8", res.Scanned)
	}

	// 子序列（模糊）：smg 在 src/main.go 路径里依次出现 s→m→g。
	res = searchFiles(t, s, ctx, dir, "smg")
	if !strings.Contains(strings.Join(searchPaths(res), ","), "src/main.go") {
		t.Fatalf("smg 应命中 src/main.go：%v", searchPaths(res))
	}

	// 文件夹名：src 精确命中的文件夹排最前，并包含其下文件。
	res = searchFiles(t, s, ctx, dir, "src")
	if len(res.Entries) == 0 || !res.Entries[0].Dir || res.Entries[0].Path != "src" {
		t.Fatalf("src 首条应为文件夹 src：%+v", res.Entries)
	}
	if !strings.Contains(strings.Join(searchPaths(res), ","), "src/main.go") {
		t.Fatalf("src 应带出 src/main.go：%v", searchPaths(res))
	}

	// 多词 + 含空格的文件名。
	res = searchFiles(t, s, ctx, dir, "my notes")
	if len(res.Entries) != 1 || res.Entries[0].Path != "notes/My Notes.md" {
		t.Fatalf("my notes = %+v", res.Entries)
	}

	// 无命中。
	res = searchFiles(t, s, ctx, dir, "zzzznotfound")
	if res.Total != 0 || len(res.Entries) != 0 {
		t.Fatalf("无命中 = %+v", res)
	}
}

func TestSearchFilesEmptyQueryListsRootEntries(t *testing.T) {
	dir := t.TempDir()
	writeSearchFixture(t, dir)
	s := NewStore(t.TempDir(), dir, "")
	res := searchFiles(t, s, context.Background(), dir, "")
	want := []string{"docs/", "notes/", "src/", "main_test.go", "README.md"}
	if got := searchPaths(res); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("空查询 = %v, want %v", got, want)
	}
	if res.Total != len(want) {
		t.Fatalf("空查询 total = %d, want %d", res.Total, len(want))
	}
}

func TestSearchFilesLimitAndTotal(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 130; i++ {
		name := fmt.Sprintf("f%03d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewStore(t.TempDir(), dir, "")
	res := searchFiles(t, s, context.Background(), dir, "f")
	if len(res.Entries) != 100 {
		t.Fatalf("entries = %d, want 100", len(res.Entries))
	}
	if res.Total != 130 {
		t.Fatalf("total = %d, want 130", res.Total)
	}
}

func TestSearchFilesMissingDir(t *testing.T) {
	s := NewStore(t.TempDir(), t.TempDir(), "")
	if _, err := s.SearchFiles(context.Background(), filepath.Join(t.TempDir(), "missing"), "x"); err == nil {
		t.Fatal("不存在的目录应报错")
	}
}

func TestSearchFilesGitIndexIncludesFolders(t *testing.T) {
	dir := gitTestRepo(t)
	s := NewStore(t.TempDir(), dir, "")
	res := searchFiles(t, s, context.Background(), dir, "sub")
	got := strings.Join(searchPaths(res), ",")
	if !strings.Contains(got, "sub/") || !strings.Contains(got, "sub/b.txt") {
		t.Fatalf("git 索引搜索 sub = %s", got)
	}
}
