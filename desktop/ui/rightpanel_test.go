package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

func rightPanelFake() *apptest.Fake {
	f := &apptest.Fake{}
	f.FSFn = func(_ context.Context, dir string, files bool) (api.FSResponse, error) {
		switch dir {
		case "/work":
			return api.FSResponse{OK: true, Path: dir, Entries: []api.DirEntry{
				{Name: "README.md", Path: "/work/README.md", Type: "file"},
				{Name: "src", Path: "/work/src", Type: "dir"},
			}}, nil
		case "/work/src":
			return api.FSResponse{OK: true, Path: dir, Entries: []api.DirEntry{
				{Name: "main.go", Path: "/work/src/main.go", Type: "file"},
			}}, nil
		}
		return api.FSResponse{OK: false}, errors.New("no such dir")
	}
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		switch path {
		case "/work/src/main.go":
			return api.FileViewResponse{OK: true, Path: path, Size: 42, Text: "package main\n\nfunc main() {}\n"}, nil
		case "/work/README.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 32, Text: "# 标题\n\n**粗体** 内容\n"}, nil
		}
		return api.FileViewResponse{}, errors.New("not found")
	}
	f.GitStatusFn = func(_ context.Context, cwd string) (api.GitStatusResponse, error) {
		return api.GitStatusResponse{
			OK: true, Repo: true, CWD: cwd, Branch: "main",
			Files: []api.GitFile{{
				Path: "both.txt", Index: "M", Worktree: "M", Additions: 2, Deletions: 1,
				StagedAdditions: 1, StagedDeletions: 0, WorktreeAdditions: 1, WorktreeDeletions: 1,
			}},
			Counts: api.GitCounts{Total: 1, Staged: 1, Unstaged: 1},
		}, nil
	}
	f.GitDiffFn = func(_ context.Context, q app.GitDiffQuery) (api.GitDiffResponse, error) {
		return api.GitDiffResponse{
			OK: true, Path: q.Path, Staged: q.Staged,
			Diff: "diff --git a/both.txt b/both.txt\n--- a/both.txt\n+++ b/both.txt\n@@ -1 +1 @@\n-old\n+new\n",
		}, nil
	}
	return f
}

func TestPanelFileTreeExpandAndPreview(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if !hasText(d.Snapshot(), "src") {
		t.Fatalf("root tree has no src row: %+v", d.Snapshot().Labels)
	}
	// Expand the directory from the tree row, then open the nested file.
	clickHit(t, d, "src")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Panel.Files.Expanded["/work/src"] {
		t.Fatalf("src did not expand: %+v", m.S.Panel.Files.Expanded)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "main.go") {
		t.Fatalf("expanded tree has no main.go row: %+v", d.Snapshot().Labels)
	}
	clickHit(t, d, "main.go")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	tab := m.S.Panel.ActiveTab()
	if tab == nil || tab.Kind != app.TabKindView || tab.Path != "/work/src/main.go" {
		t.Fatalf("active tab = %+v, want the main.go view", tab)
	}
	if !strings.Contains(m.S.Panel.View.Text, "package main") {
		t.Fatalf("file preview text = %q", m.S.Panel.View.Text)
	}
}

func TestPanelChangesGroupAndDiffVersionSwitch(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	m.S.Settings.ChangesTab = true
	m.S.Panel.SyncFixedTabs(true)
	if err := m.S.RefreshChanges(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if !hasHit(d.Snapshot(), "变更") {
		t.Fatal("changes tab is missing")
	}
	clickHit(t, d, "变更")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "已暂存的更改") || !hasText(d.Snapshot(), "更改") {
		t.Fatalf("change groups are missing: %+v", d.Snapshot().Labels)
	}
	// Open the staged group's diff and switch to the worktree version.
	clickHit(t, d, "both.txt")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if tab := m.S.Panel.ActiveTab(); tab == nil || tab.Kind != app.TabKindDiff || tab.Side != "staged" {
		t.Fatalf("diff tab = %+v, want staged", tab)
	}
	clickHit(t, d, "工作区")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.Diff.Side != "worktree" {
		t.Fatalf("diff side = %q, want worktree", m.S.Panel.Diff.Side)
	}
}

func TestPanelMarkdownPreviewAndSourceToggle(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), "/work/README.md"); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	// The preview opens in the conversation column: pick its tab in the tab
	// strip, then toggle its single 源码/预览 button.
	clickHit(t, d, "README.md")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Mode != "preview" {
		t.Fatalf("markdown mode = %q, want preview", m.S.Panel.View.Mode)
	}
	if !hasHit(d.Snapshot(), "源码") {
		t.Fatalf("preview toggle is missing 源码: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "源码")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Mode != "source" {
		t.Fatalf("markdown mode after toggle = %q, want source", m.S.Panel.View.Mode)
	}
	// The same button flips its label back to 预览.
	clickHit(t, d, "预览")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Mode != "preview" {
		t.Fatalf("markdown mode after second toggle = %q, want preview", m.S.Panel.View.Mode)
	}
}

func TestPanelTreeShiftClickInsertsAtReference(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	// Expand src, open README.md (it becomes a file tab of the panel), then
	// go back to the 文件 tab to Shift+click another file in the tree.
	clickHit(t, d, "src")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "README.md")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if tab := m.S.Panel.ActiveTab(); tab == nil || tab.Kind != app.TabKindView {
		t.Fatalf("active tab = %+v, want the README view", tab)
	}
	clickHit(t, d, "文件")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	// Shift+click main.go inserts an @ reference rather than opening a tab.
	if err := d.KeyDown(gfx.KeyShiftLeft, ""); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "main.go")
	if err := d.KeyUp(gfx.KeyShiftLeft, ""); err != nil {
		t.Fatal(err)
	}
	if got := m.S.Draft(); got != "@src/main.go " {
		t.Fatalf("draft after Shift+click = %q, want @src/main.go", got)
	}
	if tab := m.S.Panel.ActiveTab(); tab == nil || tab.Kind != app.TabKindFiles {
		t.Fatalf("active tab after Shift+click = %+v, want the file tree still", tab)
	}
}
