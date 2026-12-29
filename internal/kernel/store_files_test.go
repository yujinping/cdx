package kernel

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func listFiles(t *testing.T, s *Store, ctx context.Context, cwd, query string) (files []string, total int) {
	t.Helper()
	res, err := s.ListFiles(ctx, cwd, query)
	if err != nil {
		t.Fatalf("ListFiles(%q): %v", query, err)
	}
	files = append([]string(nil), res["files"].([]string)...)
	total = res["total"].(int)
	return files, total
}

func TestListFilesCachesWithinTTLAndRefreshesAfter(t *testing.T) {
	dir := gitTestRepo(t)
	s := NewStore(t.TempDir(), dir, "")
	s.filesTTL = 60 * time.Millisecond
	ctx := context.Background()

	if files, _ := listFiles(t, s, ctx, dir, ""); len(files) == 0 {
		t.Fatalf("initial files = %v", files)
	}
	if err := os.WriteFile(filepath.Join(dir, "fresh-file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// TTL 内复用索引：新文件暂不可见
	if files, _ := listFiles(t, s, ctx, dir, "fresh-file"); len(files) != 0 {
		t.Fatalf("TTL 内不应重建索引，got %v", files)
	}
	time.Sleep(90 * time.Millisecond)
	if files, _ := listFiles(t, s, ctx, dir, "fresh-file"); len(files) != 1 || files[0] != "fresh-file.txt" {
		t.Fatalf("TTL 后应重建索引，got %v", files)
	}
}

func TestListFilesCacheEvictsOldestCWD(t *testing.T) {
	s := NewStore(t.TempDir(), "", "")
	s.filesTTL = time.Hour
	ctx := context.Background()
	dirs := make([]string, 0, 33)
	for i := 0; i < 33; i++ {
		d := filepath.Join(t.TempDir(), fmt.Sprintf("ws%02d", i))
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "a.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, d)
		// 保证每条缓存 at 单调递增，淘汰顺序确定
		_, _ = listFiles(t, s, ctx, d, "")
		time.Sleep(time.Millisecond)
	}
	s.filesMu.Lock()
	n := len(s.filesCache)
	_, oldestKept := s.filesCache[NormalizePath(dirs[0], s.Home)]
	_, newestKept := s.filesCache[NormalizePath(dirs[len(dirs)-1], s.Home)]
	s.filesMu.Unlock()
	if n > 32 {
		t.Fatalf("缓存 cwd 数 = %d，应 <= 32", n)
	}
	if oldestKept {
		t.Fatalf("最旧的 cwd 应被淘汰")
	}
	if !newestKept {
		t.Fatalf("最新的 cwd 应保留")
	}
}

func TestListFilesCanceledDoesNotCache(t *testing.T) {
	dir := gitTestRepo(t)
	s := NewStore(t.TempDir(), dir, "")
	s.filesTTL = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ListFiles(ctx, dir, ""); err == nil {
		t.Fatalf("取消的请求应返回错误")
	}
	s.filesMu.Lock()
	_, cached := s.filesCache[NormalizePath(dir, s.Home)]
	s.filesMu.Unlock()
	if cached {
		t.Fatalf("取消的请求不应写入缓存")
	}
}

func TestListFilesFilterSortAndTotal(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("a.txt")
	mustWrite("bb.txt")
	mustWrite("sub/c.txt")
	s := NewStore(t.TempDir(), dir, "")
	ctx := context.Background()

	files, total := listFiles(t, s, ctx, dir, "")
	want := []string{"a.txt", "bb.txt", "sub/c.txt"}
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %v, want %v", files, want)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	filtered, total2 := listFiles(t, s, ctx, dir, "sub")
	if !reflect.DeepEqual(filtered, []string{"sub/c.txt"}) || total2 != 3 {
		t.Fatalf("filtered = %v total=%d", filtered, total2)
	}
}

func TestListFilesTop50AndTotal(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 60; i++ {
		name := fmt.Sprintf("f%02d.txt", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := NewStore(t.TempDir(), dir, "")
	files, total := listFiles(t, s, context.Background(), dir, "")
	if len(files) != 50 {
		t.Fatalf("files 数 = %d, want 50", len(files))
	}
	if total != 60 {
		t.Fatalf("total = %d, want 60", total)
	}
}
