package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yujinping/cdx/api"
)

func TestFixedTabsSync(t *testing.T) {
	p := newRightPanel(false)
	if len(p.Tabs) != 1 || p.Tabs[0].ID != TabFiles || p.Active != TabFiles {
		t.Fatalf("initial tabs = %+v active=%q", p.Tabs, p.Active)
	}
	p.SyncFixedTabs(true)
	if len(p.Tabs) != 2 || p.Tabs[0].ID != TabChanges || p.Tabs[1].ID != TabFiles {
		t.Fatalf("changes on tabs = %+v", p.Tabs)
	}
	p.OpenFile("/work/a.go")
	if p.Active != "view:/work/a.go" {
		t.Fatalf("active after open = %q", p.Active)
	}
	p.SyncFixedTabs(false)
	if len(p.Tabs) != 2 || p.Tabs[0].ID != TabFiles || p.Tabs[1].ID != "view:/work/a.go" {
		t.Fatalf("changes off tabs = %+v", p.Tabs)
	}
	if p.Active != "view:/work/a.go" {
		t.Fatalf("active changed = %q", p.Active)
	}
	p.Activate(TabChanges)
	p.SyncFixedTabs(true)
	p.Activate(TabChanges)
	p.SyncFixedTabs(false)
	if p.Active != TabFiles {
		t.Fatalf("active after removing changes = %q", p.Active)
	}
}

func TestTabOperations(t *testing.T) {
	p := newRightPanel(false)
	tab := p.OpenFile("/work/a.go")
	if tab.ID != "view:/work/a.go" || tab.Title != "a.go" || p.Active != tab.ID {
		t.Fatalf("open file = %+v active=%q", tab, p.Active)
	}
	if again := p.OpenFile("/work/a.go"); again.ID != tab.ID || len(p.Tabs) != 2 {
		t.Fatalf("reopen duplicated tab: %+v", p.Tabs)
	}
	diff := p.OpenDiff("/work/a.go", "staged")
	if diff.ID != "diff:/work/a.go" || diff.Side != "staged" || p.Active != diff.ID {
		t.Fatalf("open diff = %+v", diff)
	}
	if d2 := p.OpenDiff("/work/a.go", "bogus"); d2.Side != "worktree" {
		t.Fatalf("bogus side normalized to %q", d2.Side)
	}

	// Fixed tabs refuse to close.
	if p.CloseTab(TabFiles) || p.CloseTab(TabChanges) {
		t.Fatal("fixed tab closed")
	}
	if p.CloseTab("missing") {
		t.Fatal("missing tab reported closed")
	}
	// Closing the active diff activates the previous tab (view).
	if !p.CloseTab("diff:/work/a.go") {
		t.Fatal("close diff failed")
	}
	if p.Active != "view:/work/a.go" {
		t.Fatalf("active after close = %q", p.Active)
	}
	// Closing the active file tab falls back to files.
	if !p.CloseTab("view:/work/a.go") {
		t.Fatal("close view failed")
	}
	if p.Active != TabFiles || len(p.Tabs) != 1 {
		t.Fatalf("tabs after close = %+v active=%q", p.Tabs, p.Active)
	}

	p.OpenFile("/work/b.go")
	p.OpenFile("/work/c.go")
	p.Cycle(1)
	if p.Active != TabFiles {
		t.Fatalf("cycle forward = %q", p.Active)
	}
	p.Cycle(-1)
	if p.Active != "view:/work/c.go" {
		t.Fatalf("cycle backward = %q", p.Active)
	}
	before := p.Open
	p.Toggle()
	if p.Open == before {
		t.Fatal("toggle did not change panel")
	}
	p.Toggle()
	if p.Open != before {
		t.Fatal("second toggle did not restore panel")
	}
}

func TestGroupChanges(t *testing.T) {
	files := []api.GitFile{
		{Path: "conflict.go", Conflicted: true, Index: "U", Worktree: "U"},
		{Path: "both.go", Index: "M", Worktree: "M"},
		{Path: "staged.go", Index: "A", Worktree: " "},
		{Path: "unstaged.go", Index: " ", Worktree: "M"},
		{Path: "new.go", Untracked: true, Index: "?", Worktree: "?"},
	}
	groups := GroupChanges(files)
	if len(groups) != 4 {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Kind != "conflict" || groups[1].Kind != "staged" || groups[2].Kind != "worktree" || groups[3].Kind != "untracked" {
		t.Fatalf("group kinds = %+v", groups)
	}
	if groups[0].Title != "冲突" || groups[1].Title != "已暂存的更改" || groups[2].Title != "更改" || groups[3].Title != "未跟踪" {
		t.Fatalf("group titles = %+v", groups)
	}
	if len(groups[1].Files) != 2 || len(groups[2].Files) != 2 {
		t.Fatalf("group sizes = %d/%d", len(groups[1].Files), len(groups[2].Files))
	}
	if got := GroupChanges(nil); len(got) != 0 {
		t.Fatalf("empty groups = %+v", got)
	}
}

func TestRefreshChangesGitAndFallback(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	s.CurrentID = "t1"
	now := time.Unix(1000, 0)
	s.Now = func() time.Time { return now }

	b.gitStatusFn = func(_ context.Context, cwd string) (api.GitStatusResponse, error) {
		return api.GitStatusResponse{OK: true, Repo: true, CWD: cwd, Branch: "main", Files: []api.GitFile{
			{Path: "a.go", Index: "M", Worktree: " "},
		}}, nil
	}
	if err := s.RefreshChanges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Panel.Changes.Fallback || s.Git.Status == nil || s.Git.Status.Branch != "main" {
		t.Fatalf("changes = %+v git=%+v", s.Panel.Changes, s.Git)
	}
	if len(s.Panel.Changes.Groups) != 1 || s.Panel.Changes.Groups[0].Kind != "staged" {
		t.Fatalf("groups = %+v", s.Panel.Changes.Groups)
	}
	// Within 10 seconds the cached data is reused.
	s.Panel.Changes.LoadedAt = now
	if err := s.EnsureChangesLoaded(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.gitStatusCalls) != 1 {
		t.Fatalf("git status called %d times", len(b.gitStatusCalls))
	}

	// Non-git workspace falls back to thread changes.
	b.gitStatusFn = func(context.Context, string) (api.GitStatusResponse, error) {
		return api.GitStatusResponse{OK: true, Repo: false, CWD: "/work"}, nil
	}
	b.changesFn = func(_ context.Context, threadID string) (api.ThreadChangesResponse, error) {
		return api.ThreadChangesResponse{OK: true, Changes: []api.ThreadChange{{Path: "x.go", Status: "modified"}}}, nil
	}
	if err := s.RefreshChanges(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !s.Panel.Changes.Fallback || len(s.Panel.Changes.ThreadChanges) != 1 || len(s.Panel.Changes.Groups) != 0 {
		t.Fatalf("fallback = %+v", s.Panel.Changes)
	}

	// Errors surface on the panel.
	b.gitStatusFn = func(context.Context, string) (api.GitStatusResponse, error) { return api.GitStatusResponse{}, errTest }
	if err := s.RefreshChanges(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if s.Panel.Changes.Error == "" {
		t.Fatal("panel error not set")
	}
}

func TestOpenDiffTabSideSelectionAndReload(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	s.Panel.Changes.Data = &api.GitStatusResponse{OK: true, Repo: true, Files: []api.GitFile{
		{Path: "staged.go", Index: "M", Worktree: " ", OldPath: "old.go"},
		{Path: "new.go", Untracked: true, Index: "?", Worktree: "?"},
	}}
	if err := s.OpenDiffTab(context.Background(), "staged.go", "worktree"); err != nil {
		t.Fatal(err)
	}
	if len(b.gitDiffCalls) != 1 {
		t.Fatalf("diff calls = %+v", b.gitDiffCalls)
	}
	q := b.gitDiffCalls[0]
	if !q.Staged || q.Path != "staged.go" || q.OldPath != "old.go" || q.CWD != "/work" {
		t.Fatalf("staged fallback query = %+v", q)
	}
	if s.Panel.Diff.Path != "staged.go" || s.Panel.Diff.Side != "staged" || s.Panel.Diff.Loading {
		t.Fatalf("diff state = %+v", s.Panel.Diff)
	}
	if tab := s.Panel.ActiveTab(); tab == nil || tab.Kind != TabKindDiff || tab.Side != "staged" {
		t.Fatalf("active tab = %+v", tab)
	}

	if err := s.OpenDiffTab(context.Background(), "new.go", "staged"); err != nil {
		t.Fatal(err)
	}
	q = b.gitDiffCalls[len(b.gitDiffCalls)-1]
	if !q.Untracked || q.Staged {
		t.Fatalf("untracked query = %+v", q)
	}

	if err := s.SetDiffSide(context.Background(), "staged"); err != nil {
		t.Fatal(err)
	}
	if q := b.gitDiffCalls[len(b.gitDiffCalls)-1]; !q.Staged {
		t.Fatalf("SetDiffSide query = %+v", q)
	}
	if tab := s.Panel.TabByID("diff:new.go"); tab == nil || tab.Side != "staged" {
		t.Fatalf("tab side = %+v", tab)
	}

	b.gitDiffFn = func(context.Context, GitDiffQuery) (api.GitDiffResponse, error) {
		return api.GitDiffResponse{}, errTest
	}
	if err := s.LoadDiff(context.Background(), "new.go", "worktree"); err == nil {
		t.Fatal("expected error")
	}
	if s.Panel.Diff.Error == "" || s.Panel.Diff.Loading {
		t.Fatalf("diff error state = %+v", s.Panel.Diff)
	}
	// SetDiffSide with no path is a no-op.
	s.Panel.Diff.Path = ""
	before := len(b.gitDiffCalls)
	if err := s.SetDiffSide(context.Background(), "staged"); err != nil || len(b.gitDiffCalls) != before {
		t.Fatalf("no-op SetDiffSide: err=%v calls=%d", err, len(b.gitDiffCalls))
	}
}

func TestFileViewModeAndDegrade(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.fileFn = func(_ context.Context, cwd, path string) (api.FileViewResponse, error) {
		switch path {
		case "/work/small.go":
			return api.FileViewResponse{OK: true, Path: path, Size: 10, Text: "package main\n"}, nil
		case "/work/big.go":
			return api.FileViewResponse{OK: true, Path: path, Size: MaxHighlightChars + 1, Text: "x"}, nil
		case "/work/long.go":
			return api.FileViewResponse{OK: true, Path: path, Size: 10, Text: strings.Repeat("line\n", MaxHighlightLines+1)}, nil
		default:
			return api.FileViewResponse{}, errTest
		}
	}
	if err := s.OpenFileTab(context.Background(), "/work/small.go"); err != nil {
		t.Fatal(err)
	}
	if s.Panel.View.Path != "/work/small.go" || s.Panel.View.Mode != "preview" || s.Panel.View.Degraded || s.Panel.View.Text == "" {
		t.Fatalf("view = %+v", s.Panel.View)
	}
	s.SetFileViewMode("source")
	if s.Panel.View.Mode != "source" {
		t.Fatalf("mode = %q", s.Panel.View.Mode)
	}
	// Refreshing the same file keeps source mode; a different file resets to preview.
	if err := s.LoadFileView(context.Background(), "/work/small.go"); err != nil {
		t.Fatal(err)
	}
	if s.Panel.View.Mode != "source" {
		t.Fatalf("mode lost on refresh: %q", s.Panel.View.Mode)
	}
	if err := s.LoadFileView(context.Background(), "/work/big.go"); err != nil || !s.Panel.View.Degraded || s.Panel.View.Mode != "preview" {
		t.Fatalf("big view = %+v err=%v", s.Panel.View, err)
	}
	if err := s.LoadFileView(context.Background(), "/work/long.go"); err != nil || !s.Panel.View.Degraded {
		t.Fatalf("long view = %+v err=%v", s.Panel.View, err)
	}
	if err := s.LoadFileView(context.Background(), "/work/missing.go"); err == nil || s.Panel.View.Error == "" || s.Panel.View.Loading {
		t.Fatalf("missing view = %+v err=%v", s.Panel.View, err)
	}
	s.SetFileViewMode("bogus")
	if s.Panel.View.Mode != "preview" {
		t.Fatalf("invalid mode = %q", s.Panel.View.Mode)
	}
}

type codedFileError struct{ code string }

func (e codedFileError) Error() string     { return e.code }
func (e codedFileError) ErrorCode() string { return e.code }

func TestFileViewDirtySaveConflictAndReload(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.fileFn = func(_ context.Context, _ string, path string) (api.FileViewResponse, error) {
		return api.FileViewResponse{
			OK: true, Path: path, Size: 5, Text: "base\n", Revision: "rev-1", Editable: true,
		}, nil
	}
	var saves []string
	b.saveFileFn = func(_ context.Context, cwd, path, text, revision string) (api.FileViewResponse, error) {
		saves = append(saves, cwd+"|"+path+"|"+revision+"|"+text)
		return api.FileViewResponse{
			OK: true, Path: path, Size: int64(len(text)), Text: text, Revision: "rev-2", Editable: true,
		}, nil
	}
	if err := s.OpenFileTab(context.Background(), "/work/notes.md"); err != nil {
		t.Fatal(err)
	}
	if s.Panel.View.Revision != "rev-1" || !s.Panel.View.Editable {
		t.Fatalf("loaded view = %+v", s.Panel.View)
	}
	s.SetFileViewMode("source")
	s.SetFileViewDraft("changed\n")
	if !s.Panel.View.Dirty {
		t.Fatal("changed draft is not dirty")
	}
	s.SetFileViewMode("preview")
	if s.Panel.View.Mode != "source" {
		t.Fatalf("dirty source switched to %q", s.Panel.View.Mode)
	}
	if err := s.OpenFileTab(context.Background(), "/work/other.go"); !errors.Is(err, ErrUnsavedFileChanges) {
		t.Fatalf("unsaved switch err = %v", err)
	}
	if err := s.LoadFileView(context.Background(), "/work/notes.md"); !errors.Is(err, ErrUnsavedFileChanges) {
		t.Fatalf("unsaved reload err = %v", err)
	}
	if err := s.SaveFileView(context.Background(), "changed\n"); err != nil {
		t.Fatal(err)
	}
	if len(saves) != 1 || saves[0] != "/work|/work/notes.md|rev-1|changed\n" {
		t.Fatalf("saves = %#v", saves)
	}
	if s.Panel.View.Text != "changed\n" || s.Panel.View.Revision != "rev-2" || s.Panel.View.Dirty ||
		s.Panel.View.Saving || s.Panel.View.SaveError != "" || s.Panel.View.Conflict {
		t.Fatalf("saved view = %+v", s.Panel.View)
	}
	if err := s.SaveFileView(context.Background(), "changed\n"); err != nil || len(saves) != 1 {
		t.Fatalf("unchanged save err=%v saves=%d", err, len(saves))
	}

	b.saveFileFn = func(context.Context, string, string, string, string) (api.FileViewResponse, error) {
		return api.FileViewResponse{}, codedFileError{code: "file_conflict"}
	}
	s.SetFileViewDraft("local edit\n")
	if err := s.SaveFileView(context.Background(), "local edit\n"); err == nil {
		t.Fatal("conflict save succeeded")
	}
	if !s.Panel.View.Dirty || !s.Panel.View.Conflict || s.Panel.View.Text != "changed\n" ||
		s.Panel.View.SaveError == "" || s.Panel.View.Saving {
		t.Fatalf("conflict view = %+v", s.Panel.View)
	}
	s.DiscardFileViewChanges()
	if s.Panel.View.Dirty || s.Panel.View.Conflict || s.Panel.View.SaveError != "" {
		t.Fatalf("discard view = %+v", s.Panel.View)
	}
	s.SetFileViewMode("preview")
	if s.Panel.View.Mode != "preview" {
		t.Fatalf("clean view mode = %q", s.Panel.View.Mode)
	}
}

func TestDirtyFileTabCannotClose(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.fileFn = func(_ context.Context, _ string, path string) (api.FileViewResponse, error) {
		return api.FileViewResponse{OK: true, Path: path, Text: "base\n", Size: 5, Revision: "r1", Editable: true}, nil
	}
	if err := s.OpenFileTab(context.Background(), "/work/notes.md"); err != nil {
		t.Fatal(err)
	}
	id := TabKindView + ":/work/notes.md"
	s.SetFileViewMode("source")
	s.SetFileViewDraft("changed\n")
	if s.ClosePanelTab(id) {
		t.Fatal("dirty file tab closed")
	}
	if s.Panel.TabByID(id) == nil {
		t.Fatal("dirty file tab disappeared")
	}
	s.DiscardFileViewChanges()
	if !s.ClosePanelTab(id) {
		t.Fatal("clean file tab did not close")
	}
}

func TestRefreshCurrentTabDispatches(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	s.Panel.Open = true

	if err := s.RefreshCurrentTab(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.fsCalls) != 1 {
		t.Fatalf("files tab should call FS: %+v", b.fsCalls)
	}

	s.Panel.SyncFixedTabs(true)
	s.Panel.Activate(TabChanges)
	if err := s.RefreshCurrentTab(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.gitStatusCalls) != 1 {
		t.Fatalf("changes tab should call GitStatus: %d", len(b.gitStatusCalls))
	}

	s.Panel.OpenFile("/work/a.go")
	if err := s.RefreshCurrentTab(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Panel.View.Path != "/work/a.go" {
		t.Fatalf("view tab did not load: %+v", s.Panel.View)
	}

	s.Panel.OpenDiff("/work/a.go", "worktree")
	if err := s.RefreshCurrentTab(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.gitDiffCalls) == 0 || s.Panel.Diff.Path != "/work/a.go" {
		t.Fatalf("diff tab did not load: %+v", s.Panel.Diff)
	}

	s.Panel.Active = "missing"
	if err := s.RefreshCurrentTab(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestFileTreeLazyLoadAndRefs(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.fsFn = func(_ context.Context, path string, files bool) (api.FSResponse, error) {
		if path == "/work/bad" {
			return api.FSResponse{}, errTest
		}
		return api.FSResponse{OK: true, Path: path, Entries: []api.DirEntry{
			{Name: "sub", Path: path + "/sub", Type: "dir"},
			{Name: "main.go", Path: path + "/main.go", Type: "file"},
		}}, nil
	}
	if err := s.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.fsCalls) != 1 || b.fsCalls[0].Path != "/work" || !b.fsCalls[0].Files {
		t.Fatalf("fs calls = %+v", b.fsCalls)
	}
	if got := s.Panel.Files.Nodes["/work"]; len(got) != 2 {
		t.Fatalf("root nodes = %+v", got)
	}
	if err := s.ToggleDir(context.Background(), "/work/sub"); err != nil {
		t.Fatal(err)
	}
	if !s.Panel.Files.Expanded["/work/sub"] || len(b.fsCalls) != 2 {
		t.Fatalf("expand: expanded=%v calls=%d", s.Panel.Files.Expanded, len(b.fsCalls))
	}
	// Collapsing does not refetch; re-expanding uses the cached children.
	if err := s.ToggleDir(context.Background(), "/work/sub"); err != nil {
		t.Fatal(err)
	}
	if s.Panel.Files.Expanded["/work/sub"] {
		t.Fatal("collapse failed")
	}
	if err := s.ToggleDir(context.Background(), "/work/sub"); err != nil {
		t.Fatal(err)
	}
	if len(b.fsCalls) != 2 {
		t.Fatalf("cached expand refetched: %d", len(b.fsCalls))
	}
	// Errors are recorded on the tree and loading is cleared.
	if err := s.LoadDir(context.Background(), "/work/bad"); err == nil {
		t.Fatal("expected error")
	}
	if s.Panel.Files.Error == "" || s.Panel.Files.Loading["/work/bad"] {
		t.Fatalf("tree error state = %+v", s.Panel.Files)
	}

	// Shift+click inserts @relative path, adding a space when needed.
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	s.SetDraft("看看")
	if got := s.InsertAtRef("/work/sub/a.go"); got != "@sub/a.go " {
		t.Fatalf("insert ref = %q", got)
	}
	if got := s.Draft(); got != "看看 @sub/a.go " {
		t.Fatalf("draft = %q", got)
	}
	// Selection refs.
	s.SetDraft("")
	if got := s.InsertSelectionRef("/work/a.go", 3, 8); got != "a.go:3-8" {
		t.Fatalf("selection ref = %q", got)
	}
	if got := s.InsertSelectionRef("/work/a.go", 7, 0); got != "a.go:7" {
		t.Fatalf("line ref = %q", got)
	}
	if got := s.InsertSelectionRef("/outside/x.go", 0, 0); got != "/outside/x.go" {
		t.Fatalf("absolute ref = %q", got)
	}
}

func TestSearchWorkspaceFilesUsesCurrentCwd(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	var gotCWD, gotQuery string
	b.fileSearchFn = func(_ context.Context, cwd, query string) (api.FileSearchResponse, error) {
		gotCWD, gotQuery = cwd, query
		return api.FileSearchResponse{
			OK: true, CWD: cwd,
			Entries: []api.FileSearchEntry{{Path: "src", Dir: true}, {Path: "src/main.go"}},
			Total:   2, Scanned: 3,
		}, nil
	}
	res, err := s.SearchWorkspaceFiles(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if gotCWD != "/work" || gotQuery != "main" {
		t.Fatalf("FileSearch called with cwd=%q query=%q, want /work main", gotCWD, gotQuery)
	}
	if len(res.Entries) != 2 || res.Total != 2 || res.Scanned != 3 {
		t.Fatalf("search result = %+v", res)
	}
}

func TestRevealInFileTreeExpandsAncestors(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.fsFn = func(_ context.Context, path string, files bool) (api.FSResponse, error) {
		return api.FSResponse{OK: true, Path: path, Entries: []api.DirEntry{
			{Name: "main.go", Path: path + "/main.go", Type: "file"},
		}}, nil
	}
	if err := s.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.RevealInFileTree(context.Background(), "/work/a/b"); err != nil {
		t.Fatal(err)
	}
	if !s.Panel.Files.Expanded["/work/a"] || !s.Panel.Files.Expanded["/work/a/b"] {
		t.Fatalf("ancestors not expanded: %+v", s.Panel.Files.Expanded)
	}
	if _, ok := s.Panel.Files.Nodes["/work/a"]; !ok {
		t.Fatalf("/work/a not loaded: %+v", s.Panel.Files.Nodes)
	}
	if _, ok := s.Panel.Files.Nodes["/work/a/b"]; !ok {
		t.Fatalf("/work/a/b not loaded: %+v", s.Panel.Files.Nodes)
	}
	// A directory outside the workspace is ignored, and so is the root itself.
	if err := s.RevealInFileTree(context.Background(), "/elsewhere/x"); err != nil {
		t.Fatal(err)
	}
	if err := s.RevealInFileTree(context.Background(), "/work"); err != nil {
		t.Fatal(err)
	}
	if len(s.Panel.Files.Expanded) != 2 {
		t.Fatalf("out-of-workspace reveal expanded something: %+v", s.Panel.Files.Expanded)
	}
}

func TestSelectWorkspaceResetsTree(t *testing.T) {
	s, _ := testState()
	s.WorkDir = "/work"
	s.Panel.Files = FileTree{Root: "/work", Nodes: map[string][]api.DirEntry{"/work": {{Name: "a"}}}}
	s.Skills = []api.Skill{{Name: "x"}}
	s.SelectWorkspace(context.Background(), "/other")
	if s.WorkDir != "/other" || s.Panel.Files.Root != "/other" || len(s.Panel.Files.Nodes) != 0 || s.Skills != nil {
		t.Fatalf("after select: workdir=%q files=%+v skills=%v", s.WorkDir, s.Panel.Files, s.Skills)
	}
	if s.CurrentCwd() != "/work" {
		// The open conversation keeps its own cwd.
		t.Fatalf("CurrentCwd = %q", s.CurrentCwd())
	}
	s.Current = nil
	if s.CurrentCwd() != "/other" {
		t.Fatalf("CurrentCwd without conversation = %q", s.CurrentCwd())
	}
}

func TestCheckoutBranchSuccessAndFailure(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.gitCheckFn = func(_ context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd, Branch: branch}, nil
	}
	b.gitBranchFn = func(_ context.Context, cwd string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd, Branch: "feat", Branches: []api.GitBranch{{Name: "feat", Current: true}}}, nil
	}
	if err := s.CheckoutBranch(context.Background(), "feat"); err != nil {
		t.Fatal(err)
	}
	if len(b.gitCheckCalls) != 1 || b.gitCheckCalls[0] != "feat" {
		t.Fatalf("checkout calls = %v", b.gitCheckCalls)
	}
	if s.Git.Branches == nil || s.Git.Branches.Branch != "feat" {
		t.Fatalf("branches = %+v", s.Git.Branches)
	}
	if len(b.gitStatusCalls) != 1 || len(b.fsCalls) != 1 {
		t.Fatalf("checkout should refresh changes and tree: %d/%d", len(b.gitStatusCalls), len(b.fsCalls))
	}

	// Failure raises both a toast and a retryable banner.
	b.gitCheckFn = func(context.Context, string, string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{}, sentinelError("工作区有未提交改动")
	}
	s.Toasts = nil
	if err := s.CheckoutBranch(context.Background(), "main"); err == nil {
		t.Fatal("expected error")
	}
	if s.Banner == nil || !strings.Contains(s.Banner.Message, "工作区有未提交改动") || len(s.Toasts) == 0 {
		t.Fatalf("failure feedback: banner=%+v toasts=%+v", s.Banner, s.Toasts)
	}
	if !strings.Contains(s.Banner.Message, "切换分支失败") {
		t.Fatalf("banner message = %q", s.Banner.Message)
	}
	b.gitCheckFn = func(_ context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{OK: true, CWD: cwd, Branch: branch}, nil
	}
	if err := s.RetryBanner(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Banner != nil {
		t.Fatal("banner should clear after successful retry")
	}
}

func TestLoadBranchesError(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.WorkDir = "/work"
	b.gitBranchFn = func(context.Context, string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{}, errTest
	}
	if err := s.LoadBranches(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if s.Git.Error == "" {
		t.Fatal("git error not set")
	}
}
