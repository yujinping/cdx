package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// File preview degradation thresholds (same as the Web UI).
const (
	MaxHighlightChars = 400000
	MaxHighlightLines = 15000
)

var (
	// ErrUnsavedFileChanges prevents a destructive file/tab transition.
	ErrUnsavedFileChanges = errors.New("file has unsaved changes")
	// ErrFileNotEditable rejects edits for a degraded or non-text view.
	ErrFileNotEditable = errors.New("file view is not editable")
)

// Tab IDs and kinds for the right panel.
const (
	TabChanges = "changes"
	TabFiles   = "files"

	TabKindChanges = "changes"
	TabKindFiles   = "files"
	TabKindView    = "view"
	TabKindDiff    = "diff"
)

// Tab is one tab in the right panel. Fixed tabs ("changes", "files") cannot be
// closed; file view/diff tabs can.
type Tab struct {
	ID    string
	Kind  string
	Title string
	Path  string
	Side  string // diff side: "worktree" | "staged"
}

// FileTree is the lazily loaded file tree.
type FileTree struct {
	Root     string
	Nodes    map[string][]api.DirEntry
	Expanded map[string]bool
	Loading  map[string]bool
	Error    string
	LoadedAt time.Time
}

// ChangeGroup is one section of the changes view.
type ChangeGroup struct {
	Title string
	Kind  string // "conflict" | "staged" | "worktree" | "untracked"
	Files []api.GitFile
}

// ChangesState is the right panel's changes tab.
type ChangesState struct {
	Data          *api.GitStatusResponse
	Groups        []ChangeGroup
	ThreadChanges []api.ThreadChange
	Fallback      bool
	Error         string
	LoadedAt      time.Time
}

// FileViewState is the file preview tab body.
type FileViewState struct {
	Path      string
	Text      string
	Size      int64
	Mode      string // "preview" | "source"
	Revision  string
	Editable  bool
	Dirty     bool
	Saving    bool
	SaveError string
	Conflict  bool
	Degraded  bool
	Error     string
	Loading   bool
}

// DiffState is the diff preview body.
type DiffState struct {
	TabID   string
	Path    string
	Side    string
	Data    *api.GitDiffResponse
	Error   string
	Loading bool
}

// GitState is the branch information for the composer.
type GitState struct {
	Status   *api.GitStatusResponse
	Branches *api.GitBranchesResponse
	Error    string
}

// RightPanel is the right-hand panel model.
type RightPanel struct {
	Open   bool
	Width  float32
	Tabs   []Tab
	Active string

	Files   FileTree
	Changes ChangesState
	View    FileViewState
	Diff    DiffState
}

func newRightPanel(changesEnabled bool) RightPanel {
	p := RightPanel{
		Tabs: []Tab{},
		Files: FileTree{
			Nodes:    map[string][]api.DirEntry{},
			Expanded: map[string]bool{},
			Loading:  map[string]bool{},
		},
	}
	p.SyncFixedTabs(changesEnabled)
	return p
}

// SyncFixedTabs ensures the "changes" fixed tab exists only when the setting
// is on, and keeps "files" present. Fixed order: changes, files.
func (p *RightPanel) SyncFixedTabs(changesEnabled bool) {
	hasChanges := false
	hasFiles := false
	rest := make([]Tab, 0, len(p.Tabs))
	for _, t := range p.Tabs {
		switch t.ID {
		case TabChanges:
			hasChanges = true
		case TabFiles:
			hasFiles = true
		default:
			rest = append(rest, t)
		}
	}
	tabs := make([]Tab, 0, len(rest)+2)
	if changesEnabled {
		if !hasChanges {
			hasChanges = true
		}
		tabs = append(tabs, Tab{ID: TabChanges, Kind: TabKindChanges, Title: "变更"})
	}
	tabs = append(tabs, Tab{ID: TabFiles, Kind: TabKindFiles, Title: "文件"})
	tabs = append(tabs, rest...)
	p.Tabs = tabs
	if hasChanges && !changesEnabled && p.Active == TabChanges {
		p.Active = TabFiles
	}
	if p.Active == "" {
		p.Active = defaultTabID(p.Tabs)
	}
	if p.tabIndex(p.Active) < 0 {
		p.Active = defaultTabID(p.Tabs)
	}
	_ = hasFiles
}

func defaultTabID(tabs []Tab) string {
	for _, t := range tabs {
		if t.ID == TabFiles {
			return TabFiles
		}
	}
	if len(tabs) > 0 {
		return tabs[0].ID
	}
	return ""
}

func (p *RightPanel) tabIndex(id string) int {
	for i := range p.Tabs {
		if p.Tabs[i].ID == id {
			return i
		}
	}
	return -1
}

// TabByID returns the tab with this ID (nil when absent).
func (p *RightPanel) TabByID(id string) *Tab {
	if i := p.tabIndex(id); i >= 0 {
		return &p.Tabs[i]
	}
	return nil
}

// ActiveTab returns the active tab (nil when none).
func (p *RightPanel) ActiveTab() *Tab { return p.TabByID(p.Active) }

// Activate switches to a tab.
func (p *RightPanel) Activate(id string) bool {
	if p.tabIndex(id) < 0 {
		return false
	}
	p.Active = id
	return true
}

// OpenFile opens (or reuses) the file-view tab for path and activates it.
func (p *RightPanel) OpenFile(path string) Tab {
	id := TabKindView + ":" + path
	if t := p.TabByID(id); t != nil {
		p.Active = id
		return *t
	}
	tab := Tab{ID: id, Kind: TabKindView, Title: basename(path), Path: path}
	p.Tabs = append(p.Tabs, tab)
	p.Active = id
	return tab
}

// OpenDiff opens (or reuses) the diff tab for path and activates it.
func (p *RightPanel) OpenDiff(path, side string) Tab {
	if side != "staged" {
		side = "worktree"
	}
	id := TabKindDiff + ":" + path
	if t := p.TabByID(id); t != nil {
		t.Side = side
		p.Active = id
		return *t
	}
	tab := Tab{ID: id, Kind: TabKindDiff, Title: basename(path), Path: path, Side: side}
	p.Tabs = append(p.Tabs, tab)
	p.Active = id
	return tab
}

// CloseTab closes a closable tab and activates its neighbour (previous first,
// else next). Fixed tabs refuse to close.
func (p *RightPanel) CloseTab(id string) bool {
	i := p.tabIndex(id)
	if i < 0 {
		return false
	}
	kind := p.Tabs[i].Kind
	if kind == TabKindChanges || kind == TabKindFiles {
		return false
	}
	p.Tabs = append(p.Tabs[:i], p.Tabs[i+1:]...)
	if p.Active == id {
		switch {
		case i-1 >= 0:
			p.Active = p.Tabs[i-1].ID
		case i < len(p.Tabs):
			p.Active = p.Tabs[i].ID
		default:
			p.Active = defaultTabID(p.Tabs)
		}
	}
	if p.Diff.TabID == id {
		p.Diff = DiffState{}
	}
	if p.View.Path != "" && kind == TabKindView && id == TabKindView+":"+p.View.Path {
		p.View = FileViewState{}
	}
	return true
}

// Cycle moves the active tab by delta (wraps).
func (p *RightPanel) Cycle(delta int) {
	n := len(p.Tabs)
	if n == 0 {
		return
	}
	i := p.tabIndex(p.Active)
	if i < 0 {
		i = 0
	}
	i = (i + delta + n) % n
	p.Active = p.Tabs[i].ID
}

// Toggle opens/closes the panel.
func (p *RightPanel) Toggle() { p.Open = !p.Open }

// ------------------------------------------------------------------ changes

// GroupChanges splits git files into the four Web sections.
func GroupChanges(files []api.GitFile) []ChangeGroup {
	var conflicts, staged, unstaged, untracked []api.GitFile
	for _, f := range files {
		switch {
		case f.Conflicted:
			conflicts = append(conflicts, f)
		case f.Untracked:
			untracked = append(untracked, f)
		default:
			if f.Index != " " && f.Index != "?" && f.Index != "" {
				staged = append(staged, f)
			}
			if f.Worktree != " " && f.Worktree != "?" && f.Worktree != "" {
				unstaged = append(unstaged, f)
			}
		}
	}
	groups := make([]ChangeGroup, 0, 4)
	if len(conflicts) > 0 {
		groups = append(groups, ChangeGroup{Title: "冲突", Kind: "conflict", Files: conflicts})
	}
	if len(staged) > 0 {
		groups = append(groups, ChangeGroup{Title: "已暂存的更改", Kind: "staged", Files: staged})
	}
	if len(unstaged) > 0 {
		groups = append(groups, ChangeGroup{Title: "更改", Kind: "worktree", Files: unstaged})
	}
	if len(untracked) > 0 {
		groups = append(groups, ChangeGroup{Title: "未跟踪", Kind: "untracked", Files: untracked})
	}
	return groups
}

// gitDiffSides reports which diff versions exist for a file.
func gitDiffSides(f *api.GitFile) (staged, worktree bool) {
	if f == nil {
		return false, true
	}
	if f.Untracked {
		return false, true
	}
	return f.Index != " " && f.Index != "?" && f.Index != "",
		f.Worktree != " " && f.Worktree != "?" && f.Worktree != ""
}

// EnsureChangesLoaded loads git status for the current cwd once per 10s,
// falling back to thread changes when the workspace is not a git repository.
func (s *State) EnsureChangesLoaded(ctx context.Context) error {
	if s.Panel.Changes.Data != nil && s.now().Sub(s.Panel.Changes.LoadedAt) < 10*time.Second {
		return nil
	}
	return s.RefreshChanges(ctx)
}

// RefreshChanges reloads git status (or the thread-change fallback).
func (s *State) RefreshChanges(ctx context.Context) error {
	cwd := s.CurrentCwd()
	res, err := s.Backend.GitStatus(ctx, cwd)
	if err != nil {
		s.Panel.Changes.Error = err.Error()
		return err
	}
	s.Git.Status = &res
	s.Panel.Changes.LoadedAt = s.now()
	if !res.Repo {
		s.Panel.Changes.Data = &res
		s.Panel.Changes.Groups = nil
		s.Panel.Changes.Fallback = true
		s.Panel.Changes.Error = ""
		if s.CurrentID != "" {
			tc, err := s.Backend.ThreadChanges(ctx, s.CurrentID)
			if err == nil {
				s.Panel.Changes.ThreadChanges = tc.Changes
			}
		}
		return nil
	}
	s.Panel.Changes.Fallback = false
	s.Panel.Changes.Data = &res
	s.Panel.Changes.Error = ""
	s.Panel.Changes.Groups = GroupChanges(res.Files)
	return nil
}

// LoadBranches refreshes the branch list shown in the composer.
func (s *State) LoadBranches(ctx context.Context) error {
	res, err := s.Backend.GitBranches(ctx, s.CurrentCwd())
	if err != nil {
		s.Git.Error = err.Error()
		return err
	}
	s.Git.Branches = &res
	s.Git.Error = ""
	return nil
}

// CheckoutBranch switches branches; failures surface the raw reason.
func (s *State) CheckoutBranch(ctx context.Context, branch string) error {
	res, err := s.Backend.GitCheckout(ctx, s.CurrentCwd(), branch)
	if err != nil {
		msg := "切换分支失败：" + err.Error()
		s.Toast(msg)
		s.PushBanner(msg, func(ctx context.Context) error { return s.CheckoutBranch(ctx, branch) })
		return err
	}
	s.Git.Branches = &res
	s.Toast("已切换到分支 " + branch)
	_ = s.RefreshChanges(ctx)
	_ = s.RefreshFileTree(ctx)
	return nil
}

// OpenFileTab opens the file preview tab for path and loads it.
func (s *State) OpenFileTab(ctx context.Context, path string) error {
	if s.Panel.View.Dirty {
		return ErrUnsavedFileChanges
	}
	s.Panel.OpenFile(path)
	return s.LoadFileView(ctx, path)
}

// ClosePanelTab refuses to destroy the active file tab while its editor has a
// draft. Callers should offer Save or an explicit Discard first.
func (s *State) ClosePanelTab(id string) bool {
	if s.Panel.View.Dirty && id == TabKindView+":"+s.Panel.View.Path {
		return false
	}
	return s.Panel.CloseTab(id)
}

// LoadFileView fetches the text preview. Files over 400KB or 15000 lines are
// marked Degraded so the UI can render plain text / offer source mode.
func (s *State) LoadFileView(ctx context.Context, path string) error {
	if s.Panel.View.Dirty {
		return ErrUnsavedFileChanges
	}
	mode := firstNonEmpty(s.Panel.View.Mode, "preview")
	if s.Panel.View.Path != path {
		mode = "preview"
	}
	s.Panel.View = FileViewState{Path: path, Mode: mode, Loading: true}
	res, err := s.Backend.File(ctx, s.CurrentCwd(), path)
	if err != nil {
		s.Panel.View.Loading = false
		s.Panel.View.Error = err.Error()
		return err
	}
	view := FileViewState{
		Path:     path,
		Text:     res.Text,
		Size:     res.Size,
		Mode:     mode,
		Revision: res.Revision,
		Editable: res.Editable,
		Loading:  false,
	}
	if fileViewDegraded(res.Text, res.Size) {
		view.Degraded = true
		view.Editable = false
	}
	s.Panel.View = view
	return nil
}

// SetFileViewDraft records whether the editor differs from the loaded/saved
// baseline. The editor itself remains UI-owned; Text stays the disk baseline so
// Markdown preview never renders an unsaved buffer as if it were on disk.
func (s *State) SetFileViewDraft(text string) {
	v := &s.Panel.View
	if !v.Editable || v.Degraded {
		return
	}
	v.Dirty = text != v.Text
	if !v.Dirty {
		v.SaveError = ""
		v.Conflict = false
	}
}

// SaveFileView writes the editor's complete text after the loaded revision is
// accepted by the daemon. It never clears dirty on failure.
func (s *State) SaveFileView(ctx context.Context, text string) error {
	v := &s.Panel.View
	if !v.Editable || v.Degraded {
		return ErrFileNotEditable
	}
	if v.Saving {
		return nil
	}
	v.Dirty = text != v.Text
	if !v.Dirty {
		v.SaveError = ""
		v.Conflict = false
		return nil
	}
	v.Saving = true
	v.SaveError = ""
	v.Conflict = false
	res, err := s.Backend.SaveFile(ctx, s.CurrentCwd(), v.Path, text, v.Revision)
	v.Saving = false
	if err != nil {
		v.SaveError = err.Error()
		v.Conflict = fileErrorCode(err) == "file_conflict"
		return err
	}
	v.Text = res.Text
	v.Size = res.Size
	v.Revision = res.Revision
	v.Editable = res.Editable
	v.Dirty = false
	v.SaveError = ""
	v.Conflict = false
	v.Degraded = fileViewDegraded(res.Text, res.Size)
	if v.Degraded {
		v.Editable = false
	}
	return nil
}

// DiscardFileViewChanges drops the editor draft without changing the last
// loaded/saved baseline. Callers reset the editor text to View.Text.
func (s *State) DiscardFileViewChanges() {
	s.Panel.View.Dirty = false
	s.Panel.View.SaveError = ""
	s.Panel.View.Conflict = false
}

// ReloadFileView is the explicit destructive action behind “放弃并重新载入”.
func (s *State) ReloadFileView(ctx context.Context) error {
	path := s.Panel.View.Path
	if path == "" {
		return nil
	}
	s.DiscardFileViewChanges()
	return s.LoadFileView(ctx, path)
}

// SetFileViewMode switches the file preview between markdown preview and source.
func (s *State) SetFileViewMode(mode string) {
	if mode != "source" {
		mode = "preview"
	}
	if mode == "preview" && s.Panel.View.Dirty {
		return
	}
	s.Panel.View.Mode = mode
}

func fileViewDegraded(text string, size int64) bool {
	return size > MaxHighlightChars || strings.Count(text, "\n")+1 > MaxHighlightLines
}

func fileErrorCode(err error) string {
	var coded interface{ ErrorCode() string }
	if errors.As(err, &coded) {
		return coded.ErrorCode()
	}
	return ""
}

// OpenDiffTab opens the diff tab for path (side: worktree|staged).
func (s *State) OpenDiffTab(ctx context.Context, path, side string) error {
	if side != "staged" {
		side = "worktree"
	}
	if s.Panel.Changes.Data != nil {
		for i := range s.Panel.Changes.Data.Files {
			f := &s.Panel.Changes.Data.Files[i]
			if f.Path != path {
				continue
			}
			staged, worktree := gitDiffSides(f)
			if side == "staged" && !staged {
				if worktree {
					side = "worktree"
				}
			} else if side == "worktree" && !worktree {
				if staged {
					side = "staged"
				}
			}
		}
	}
	tab := s.Panel.OpenDiff(path, side)
	return s.LoadDiff(ctx, tab.Path, tab.Side)
}

// LoadDiff fetches the diff for path at side.
func (s *State) LoadDiff(ctx context.Context, path, side string) error {
	if side != "staged" {
		side = "worktree"
	}
	tabID := TabKindDiff + ":" + path
	var file *api.GitFile
	if s.Panel.Changes.Data != nil {
		for i := range s.Panel.Changes.Data.Files {
			if s.Panel.Changes.Data.Files[i].Path == path {
				file = &s.Panel.Changes.Data.Files[i]
				break
			}
		}
	}
	q := GitDiffQuery{
		CWD:       s.CurrentCwd(),
		Path:      path,
		Staged:    side == "staged",
		Untracked: file != nil && file.Untracked,
	}
	if file != nil {
		q.OldPath = file.OldPath
	}
	s.Panel.Diff = DiffState{TabID: tabID, Path: path, Side: side, Loading: true}
	res, err := s.Backend.GitDiff(ctx, q)
	if err != nil {
		s.Panel.Diff.Loading = false
		s.Panel.Diff.Error = err.Error()
		return err
	}
	s.Panel.Diff.Loading = false
	s.Panel.Diff.Data = &res
	return nil
}

// SetDiffSide switches the diff version (worktree/staged) and reloads.
func (s *State) SetDiffSide(ctx context.Context, side string) error {
	if side != "staged" {
		side = "worktree"
	}
	path := s.Panel.Diff.Path
	if path == "" {
		return nil
	}
	if t := s.Panel.TabByID(TabKindDiff + ":" + path); t != nil {
		t.Side = side
	}
	s.Panel.Diff.Side = side
	return s.LoadDiff(ctx, path, side)
}

// RefreshCurrentTab refreshes the data behind the active tab.
func (s *State) RefreshCurrentTab(ctx context.Context) error {
	tab := s.Panel.ActiveTab()
	if tab == nil {
		return nil
	}
	switch tab.Kind {
	case TabKindFiles:
		return s.RefreshFileTree(ctx)
	case TabKindChanges:
		return s.RefreshChanges(ctx)
	case TabKindView:
		return s.LoadFileView(ctx, tab.Path)
	case TabKindDiff:
		return s.LoadDiff(ctx, tab.Path, tab.Side)
	}
	return nil
}

// ------------------------------------------------------------------ file tree

// RefreshFileTree drops the cached nodes and reloads the workspace root.
func (s *State) RefreshFileTree(ctx context.Context) error {
	root := s.CurrentCwd()
	s.Panel.Files = FileTree{
		Root:     root,
		Nodes:    map[string][]api.DirEntry{},
		Expanded: map[string]bool{},
		Loading:  map[string]bool{},
	}
	return s.LoadDir(ctx, root)
}

// SearchWorkspaceFiles searches the current workspace's file index for the
// desktop file search dialog: files and folders, fuzzy match by name.
func (s *State) SearchWorkspaceFiles(ctx context.Context, query string) (api.FileSearchResponse, error) {
	return s.Backend.FileSearch(ctx, s.CurrentCwd(), query)
}

// LoadDir fetches one directory's entries (files=true).
func (s *State) LoadDir(ctx context.Context, dir string) error {
	if s.Panel.Files.Nodes == nil {
		s.Panel.Files.Nodes = map[string][]api.DirEntry{}
	}
	if s.Panel.Files.Loading == nil {
		s.Panel.Files.Loading = map[string]bool{}
	}
	s.Panel.Files.Loading[dir] = true
	defer delete(s.Panel.Files.Loading, dir)
	res, err := s.Backend.FS(ctx, dir, true)
	if err != nil {
		s.Panel.Files.Error = err.Error()
		return err
	}
	entries := res.Entries
	if len(entries) == 0 && len(res.Dirs) > 0 {
		entries = res.Dirs
	}
	s.Panel.Files.Nodes[dir] = entries
	s.Panel.Files.LoadedAt = s.now()
	s.Panel.Files.Error = ""
	return nil
}

// RevealInFileTree expands the folders leading to dir (absolute) in the right
// panel's file tree, loading each ancestor that is not loaded yet so the row
// becomes visible on the next paint.
func (s *State) RevealInFileTree(ctx context.Context, dir string) error {
	files := &s.Panel.Files
	root := files.Root
	if root == "" {
		root = s.CurrentCwd()
	}
	if root == "" {
		return nil
	}
	root = strings.TrimRight(root, "/")
	dir = strings.TrimRight(dir, "/")
	if dir == "" || dir == root {
		return nil
	}
	if files.Expanded == nil {
		files.Expanded = map[string]bool{}
	}
	rel := strings.TrimPrefix(dir, root+"/")
	if rel == dir {
		return nil // outside the workspace root
	}
	cur := root
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == "." {
			continue
		}
		cur = cur + "/" + part
		files.Expanded[cur] = true
		if _, ok := files.Nodes[cur]; !ok {
			if err := s.LoadDir(ctx, cur); err != nil {
				return err
			}
		}
	}
	return nil
}

// ToggleDir expands or collapses a directory, loading it on first expand.
func (s *State) ToggleDir(ctx context.Context, dir string) error {
	if s.Panel.Files.Expanded == nil {
		s.Panel.Files.Expanded = map[string]bool{}
	}
	if s.Panel.Files.Expanded[dir] {
		delete(s.Panel.Files.Expanded, dir)
		return nil
	}
	s.Panel.Files.Expanded[dir] = true
	if _, ok := s.Panel.Files.Nodes[dir]; ok {
		return nil
	}
	return s.LoadDir(ctx, dir)
}

// InsertAtRef appends "@<relative path> " to the composer draft (Shift+click
// on a file in the tree).
func (s *State) InsertAtRef(path string) string {
	rel := s.relativePath(path)
	insert := "@" + rel + " "
	draft := s.Draft()
	if draft != "" && !strings.HasSuffix(draft, " ") && !strings.HasSuffix(draft, "\n") {
		draft += " "
	}
	s.SetDraft(draft + insert)
	return insert
}

// InsertSelectionRef appends "path:start-end" to the draft (selection quote).
func (s *State) InsertSelectionRef(path string, start, end int) string {
	rel := s.relativePath(path)
	ref := rel
	if start > 0 {
		if end > 0 {
			ref = rel + ":" + itoa(start) + "-" + itoa(end)
		} else {
			ref = rel + ":" + itoa(start)
		}
	}
	draft := s.Draft()
	if draft != "" && !strings.HasSuffix(draft, " ") && !strings.HasSuffix(draft, "\n") {
		draft += " "
	}
	s.SetDraft(draft + ref + " ")
	return ref
}

func (s *State) relativePath(path string) string {
	root := s.CurrentCwd()
	if root == "" {
		return filepath.ToSlash(path)
	}
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(path)
}

func basename(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, "\\", "/"), "/")
	if p == "" {
		return ""
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
