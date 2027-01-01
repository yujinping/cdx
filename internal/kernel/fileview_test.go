package kernel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func fileViewStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	return NewStore(t.TempDir(), dir, ""), dir
}

func fileRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestReadFileViewReturnsRevisionAndEditable(t *testing.T) {
	s, dir := fileViewStore(t)
	content := []byte("hello\n")
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "hello.txt")
	if err != nil {
		t.Fatal(err)
	}
	if view.Revision != fileRevision(content) || !view.Editable {
		t.Fatalf("view = %+v, want revision %s and editable", view, fileRevision(content))
	}

	invalid := []byte{'a', 0xff, 'b'}
	if err := os.WriteFile(filepath.Join(dir, "invalid.txt"), invalid, 0o644); err != nil {
		t.Fatal(err)
	}
	view, err = ReadFileView(s, dir, "invalid.txt")
	if err != nil {
		t.Fatal(err)
	}
	if view.Editable {
		t.Fatalf("invalid UTF-8 marked editable: %+v", view)
	}

	bom := append([]byte{0xef, 0xbb, 0xbf}, []byte("text")...)
	if err := os.WriteFile(filepath.Join(dir, "bom.txt"), bom, 0o644); err != nil {
		t.Fatal(err)
	}
	view, err = ReadFileView(s, dir, "bom.txt")
	if err != nil {
		t.Fatal(err)
	}
	if view.Editable {
		t.Fatalf("BOM file marked editable: %+v", view)
	}
}

func TestWriteFileViewPreservesBytesAndPermissions(t *testing.T) {
	s, dir := fileViewStore(t)
	target := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(target, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "notes.md")
	if err != nil {
		t.Fatal(err)
	}
	next := "# 新内容\n\n- one\r\n"
	saved, err := WriteFileView(s, dir, "notes.md", next, view.Revision)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != next {
		t.Fatalf("saved bytes = %q, want %q", got, next)
	}
	if saved.Path != "notes.md" || saved.Text != next || saved.Size != int64(len(next)) ||
		saved.Revision != fileRevision([]byte(next)) || !saved.Editable {
		t.Fatalf("saved view = %+v", saved)
	}
	st, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %o, want 640", st.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "notes.md" {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestWriteFileViewRejectsStaleRevision(t *testing.T) {
	s, dir := fileViewStore(t)
	target := filepath.Join(dir, "notes.md")
	if err := os.WriteFile(target, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "notes.md")
	if err != nil {
		t.Fatal(err)
	}
	external := []byte("external\n")
	if err := os.WriteFile(target, external, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = WriteFileView(s, dir, "notes.md", "local edit\n", view.Revision)
	if !errors.Is(err, ErrFileConflict) {
		t.Fatalf("err = %v, want ErrFileConflict", err)
	}
	got, readErr := os.ReadFile(target)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !bytes.Equal(got, external) {
		t.Fatalf("conflict changed file to %q", got)
	}
}

func TestWriteFileViewSafetyAndInputLimits(t *testing.T) {
	s, dir := fileViewStore(t)
	target := filepath.Join(dir, "notes.md")
	original := []byte("base\n")
	if err := os.WriteFile(target, original, 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "notes.md")
	if err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	outside := filepath.Join(outsideDir, "outside.txt")
	if err := os.WriteFile(outside, []byte("outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "escape.txt")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
	}

	tests := []struct {
		name     string
		path     string
		text     string
		revision string
		want     error
	}{
		{name: "missing revision", path: "notes.md", text: "x", want: ErrMissingRevision},
		{name: "path outside", path: "../outside.txt", text: "x", revision: view.Revision, want: ErrPathOutside},
		{name: "missing file", path: "new.txt", text: "x", revision: view.Revision, want: ErrPathMissing},
		{name: "directory", path: ".", text: "x", revision: view.Revision, want: ErrPathNotFile},
		{name: "nul", path: "notes.md", text: "a\x00b", revision: view.Revision, want: ErrNotEditable},
		{name: "invalid utf8", path: "notes.md", text: string([]byte{'a', 0xff}), revision: view.Revision, want: ErrNotEditable},
		{name: "too large", path: "notes.md", text: strings.Repeat("x", MaxFileViewBytes+1), revision: view.Revision, want: ErrTooLarge},
	}
	if runtime.GOOS != "windows" {
		tests = append(tests, struct {
			name     string
			path     string
			text     string
			revision string
			want     error
		}{name: "symlink escape", path: "escape.txt", text: "x", revision: view.Revision, want: ErrPathOutside})
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := WriteFileView(s, dir, tc.path, tc.text, tc.revision)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, original) {
		t.Fatalf("failed saves changed original to %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file was created: %v", err)
	}
}

func TestWriteFileViewRejectsReadOnlyAndBOM(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX write-bit semantics")
	}
	s, dir := fileViewStore(t)
	target := filepath.Join(dir, "readonly.txt")
	if err := os.WriteFile(target, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "readonly.txt")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o444); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(target, 0o644) }()
	if _, err := WriteFileView(s, dir, "readonly.txt", "next\n", view.Revision); err == nil {
		t.Fatal("read-only file save succeeded")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "base\n" {
		t.Fatalf("read-only file changed to %q", got)
	}

	bom := filepath.Join(dir, "bom.txt")
	if err := os.WriteFile(bom, append([]byte{0xef, 0xbb, 0xbf}, []byte("base")...), 0o644); err != nil {
		t.Fatal(err)
	}
	bomView, err := ReadFileView(s, dir, "bom.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteFileView(s, dir, "bom.txt", "next", bomView.Revision); !errors.Is(err, ErrNotEditable) {
		t.Fatalf("BOM save err = %v, want ErrNotEditable", err)
	}
}

func TestWriteFileViewSerializesSameRevision(t *testing.T) {
	s, dir := fileViewStore(t)
	target := filepath.Join(dir, "race.txt")
	if err := os.WriteFile(target, []byte("base\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	view, err := ReadFileView(s, dir, "race.txt")
	if err != nil {
		t.Fatal(err)
	}
	const writers = 6
	start := make(chan struct{})
	results := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		value := strings.Repeat(string(rune('a'+i)), 4) + "\n"
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := WriteFileView(s, dir, "race.txt", value, view.Revision)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrFileConflict) {
			t.Fatalf("unexpected save error: %v", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful writers = %d, want 1", success)
	}
}
