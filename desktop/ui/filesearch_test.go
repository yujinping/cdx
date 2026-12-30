package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

// fileSearchFake is rightPanelFake plus a substring file search over three
// entries (a folder, a nested file and a root file).
func fileSearchFake() *apptest.Fake {
	f := rightPanelFake()
	f.FileSearchFn = func(_ context.Context, cwd, query string) (api.FileSearchResponse, error) {
		all := []api.FileSearchEntry{
			{Path: "src", Dir: true},
			{Path: "src/main.go"},
			{Path: "docs/notes.md"},
		}
		q := strings.ToLower(strings.TrimSpace(query))
		entries := make([]api.FileSearchEntry, 0, len(all))
		for _, e := range all {
			if q == "" || strings.Contains(strings.ToLower(e.Path), q) {
				entries = append(entries, e)
			}
		}
		return api.FileSearchResponse{OK: true, CWD: cwd, Entries: entries, Total: len(entries), Scanned: len(all)}, nil
	}
	return f
}

func openFileSearchModel(t *testing.T) (*Model, *apptest.Fake) {
	t.Helper()
	m, _ := newTestModel(t)
	f := fileSearchFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	return m, f
}

func TestFileSearchButtonOpensOverlayAndFilters(t *testing.T) {
	m, _ := openFileSearchModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "搜索文件")
	if !m.fileSearch.open {
		t.Fatal("搜索文件 did not open the dialog")
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "搜索文件名或文件夹名") {
		t.Fatalf("search placeholder is missing: %v", labelValues(snap))
	}
	for _, want := range []string{"src", "src/main.go", "docs/notes.md"} {
		if !hasHit(snap, "打开 "+want) {
			t.Errorf("empty search does not list %q", want)
		}
	}

	clickHit(t, d, "搜索文件输入")
	if err := d.Type("main"); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	if !hasHit(snap, "打开 src/main.go") {
		t.Fatalf("filtered search lost src/main.go: %v", labelValues(snap))
	}
	if hasHit(snap, "打开 docs/notes.md") {
		t.Fatalf("filtered search still shows docs/notes.md: %v", labelValues(snap))
	}
	if !hasTextContaining(snap, "1 个结果") {
		t.Fatalf("result count is missing: %v", labelValues(snap))
	}

	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.open {
		t.Fatal("Enter did not close the search dialog")
	}
	if m.mainTab != app.TabKindView+":/work/src/main.go" {
		t.Fatalf("mainTab = %q, want the main.go preview", m.mainTab)
	}
	if !strings.Contains(m.S.Panel.View.Text, "package main") {
		t.Fatalf("preview text = %q", m.S.Panel.View.Text)
	}
}

func TestFileSearchKeyboardSelectionAndEscape(t *testing.T) {
	m, _ := openFileSearchModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "搜索文件")
	if err := d.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.selected != 1 {
		t.Fatalf("selected after KeyDown = %d, want 1", m.fileSearch.selected)
	}
	if err := d.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.selected != 0 {
		t.Fatalf("selected after KeyUp = %d, want 0", m.fileSearch.selected)
	}
	// Wrapping up from the first row lands on the last one.
	if err := d.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.selected != len(m.fileSearch.entries)-1 {
		t.Fatalf("selected after wrapping = %d, want %d", m.fileSearch.selected, len(m.fileSearch.entries)-1)
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.open {
		t.Fatal("Escape did not close the search dialog")
	}
}

func TestFileSearchBackdropClickCloses(t *testing.T) {
	m, _ := openFileSearchModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "搜索文件")
	if err := d.Click(40, 400); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.open {
		t.Fatal("clicking the backdrop did not close the search dialog")
	}
}

func TestFileSearchFolderResultRevealsInTree(t *testing.T) {
	m, _ := openFileSearchModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "搜索文件")
	clickHit(t, d, "打开 src")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.fileSearch.open {
		t.Fatal("choosing a folder did not close the search dialog")
	}
	if !m.S.Panel.Files.Expanded["/work/src"] {
		t.Fatalf("src did not expand: %+v", m.S.Panel.Files.Expanded)
	}
	if !hasText(d.Snapshot(), "main.go") {
		t.Fatalf("revealed tree has no main.go row: %v", labelValues(d.Snapshot()))
	}
}

func TestFileSearchEmptyResultAndError(t *testing.T) {
	m, f := openFileSearchModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "搜索文件")
	clickHit(t, d, "搜索文件输入")
	if err := d.Type("zzz"); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "没有匹配的文件或文件夹") {
		t.Fatalf("empty state text is missing: %v", labelValues(d.Snapshot()))
	}

	f.FileSearchFn = func(context.Context, string, string) (api.FileSearchResponse, error) {
		return api.FileSearchResponse{}, context.DeadlineExceeded
	}
	m.runFileSearch("zzz")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "搜索失败") {
		t.Fatalf("error state text is missing: %v", labelValues(d.Snapshot()))
	}
}
