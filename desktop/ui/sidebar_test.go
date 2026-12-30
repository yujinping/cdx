package ui

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
	"github.com/yujinping/cdx/desktop/platform"
)

// threadJSON is one thread/list record in the app-server shape.
func threadJSON(id, name, cwd string, updatedAt int64) json.RawMessage {
	b, _ := json.Marshal(map[string]any{
		"id": id, "name": name, "cwd": cwd, "updatedAt": updatedAt,
	})
	return b
}

// TestSidebarCapsuleCollapsesAndExpands: the sidebar collapses to a rail with
// the expand capsule and expands back, remembering the choice locally.
func TestSidebarCapsuleCollapsesAndExpands(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "第一个会话", Cwd: "/work/a"}}
	d := openDriver(t, m)

	snap := d.Snapshot()
	for _, want := range []string{"搜索会话", "视图选项", "添加目录"} {
		if !hasHit(snap, want) {
			t.Fatalf("sidebar header is missing %q: %v", want, snap.Hits)
		}
	}
	if !hasText(snap, "第一个会话") {
		t.Fatalf("sidebar does not list the thread: %v", snap.Labels)
	}

	clickHit(t, d, "收起侧栏")
	if !m.Local.SidebarCollapsed {
		t.Fatal("收起侧栏 did not collapse the sidebar")
	}
	snap = d.Snapshot()
	if hasText(snap, "第一个会话") {
		t.Fatal("the collapsed sidebar still shows threads")
	}
	if !hasHit(snap, "展开侧栏") {
		t.Fatal("the collapsed rail is missing the expand capsule")
	}
	clickHit(t, d, "展开侧栏")
	if m.Local.SidebarCollapsed {
		t.Fatal("展开侧栏 did not expand the sidebar")
	}
	if !hasText(d.Snapshot(), "第一个会话") {
		t.Fatal("the expanded sidebar does not list the thread again")
	}
}

// TestSidebarSplitterResetsOnDoubleClick: double-clicking the divider restores
// the default width (288).
func TestSidebarSplitterResetsOnDoubleClick(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.SidebarWidth = 400
	d := openDriver(t, m)
	if got := m.sideWidth(); got != 400 {
		t.Fatalf("sideWidth() = %v, want 400", got)
	}
	h, ok := hitByLabel(d.Snapshot(), "调整侧栏宽度")
	if !ok {
		t.Fatal("the sidebar divider has no hit")
	}
	b := h.Bounds
	if err := d.DoubleClick(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("double click divider: %v", err)
	}
	if m.Local.SidebarWidth != platform.DefaultSidebarWidth {
		t.Fatalf("width after double click = %v, want %v", m.Local.SidebarWidth, platform.DefaultSidebarWidth)
	}
}

// TestSidebarWorkspaceTree: workspaces are grouped, expand on click, and the
// header's ＋ starts a new conversation in that directory.
func TestSidebarWorkspaceTree(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/work/a", Exists: true, Pinned: true},
		{Path: "/work/b", Exists: true},
	}
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 300},
		{ID: "t2", Name: "乙会话", Cwd: "/work/b", UpdatedAt: 200},
	}
	d := openDriver(t, m)

	snap := d.Snapshot()
	if !hasHit(snap, "工作区 a") || !hasHit(snap, "工作区 b") {
		t.Fatalf("workspace headers are missing: %v", snap.Hits)
	}
	if !hasText(snap, "甲会话") {
		t.Fatal("the current workspace should be expanded")
	}
	if hasText(snap, "乙会话") {
		t.Fatal("a non-current workspace should start collapsed")
	}

	clickHit(t, d, "工作区 b")
	if !hasText(d.Snapshot(), "乙会话") {
		t.Fatal("clicking a workspace header did not expand it")
	}
	clickHit(t, d, "工作区 b")
	if hasText(d.Snapshot(), "乙会话") {
		t.Fatal("clicking the workspace header again did not collapse it")
	}

	// ＋ starts a new conversation in that directory.
	hoverHit(t, d, "工作区 b")
	clickHit(t, d, "在此新建会话：b")
	if m.S.WorkDir != "/work/b" {
		t.Fatalf("WorkDir = %q, want /work/b", m.S.WorkDir)
	}
	if m.S.CurrentID != "" {
		t.Fatalf("CurrentID = %q, want a new conversation", m.S.CurrentID)
	}
}

// TestSidebarWorkspaceMenu: pin, copy path, reveal and remove.
func TestSidebarWorkspaceMenu(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/a", Exists: true}}
	d := openDriver(t, m)

	// Pin.
	hoverHit(t, d, "工作区 a")
	clickHit(t, d, "工作区操作：a")
	snap := d.Snapshot()
	for _, want := range []string{"置顶", "复制绝对路径", "在文件管理器中显示", "从列表移除"} {
		if !hasHit(snap, want) {
			t.Fatalf("workspace menu is missing %q: %v", want, snap.Hits)
		}
	}
	clickHit(t, d, "置顶")
	if len(f.WsOpCalls) == 0 || f.WsOpCalls[0] != "pin|/work/a" {
		t.Fatalf("WsOpCalls = %v, want pin|/work/a", f.WsOpCalls)
	}

	// Copy absolute path.
	hoverHit(t, d, "工作区 a")
	clickHit(t, d, "工作区操作：a")
	clickHit(t, d, "复制绝对路径")
	if got := d.Clipboard(); got != "/work/a" {
		t.Fatalf("clipboard = %q, want /work/a", got)
	}

	// Reveal in the file manager.
	var revealed string
	f.RevealFn = func(_ context.Context, path string) error { revealed = path; return nil }
	hoverHit(t, d, "工作区 a")
	clickHit(t, d, "工作区操作：a")
	clickHit(t, d, "在文件管理器中显示")
	if revealed != "/work/a" {
		t.Fatalf("revealed %q, want /work/a", revealed)
	}

	// Remove from the list (only hides it; nothing is deleted).
	hoverHit(t, d, "工作区 a")
	clickHit(t, d, "工作区操作：a")
	clickHit(t, d, "从列表移除")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	want := "remove|/work/a"
	found := false
	for _, c := range f.WsOpCalls {
		if c == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("WsOpCalls = %v, want %s", f.WsOpCalls, want)
	}
}

// TestSidebarAddWorkspaceModal: browse directories through /api/fs, pick one,
// or paste a path.
func TestSidebarAddWorkspaceModal(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work"
	f.FSFn = func(_ context.Context, dir string, files bool) (api.FSResponse, error) {
		if files {
			t.Fatalf("workspace picker asked for files in %q", dir)
		}
		switch dir {
		case "/work":
			return api.FSResponse{OK: true, Path: "/work", Parent: "/", Dirs: []api.DirEntry{
				{Name: "proj", Path: "/work/proj", Type: "dir"},
			}}, nil
		case "/work/proj":
			return api.FSResponse{OK: true, Path: "/work/proj", Parent: "/work"}, nil
		}
		return api.FSResponse{}, errors.New("no such dir")
	}
	f.WsOpFn = func(_ context.Context, op, path string) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{OK: true, Workspaces: []api.WorkspaceView{{Path: path, Exists: true}}}, nil
	}
	d := openDriver(t, m)

	clickHit(t, d, "添加目录")
	snap := d.Snapshot()
	if !hasText(snap, "添加工作区") {
		t.Fatalf("add-workspace modal title is missing: %v", snap.Labels)
	}
	if !hasHit(snap, "proj") {
		t.Fatalf("directory listing is missing proj: %v", snap.Hits)
	}
	clickHit(t, d, "proj")
	if m.sidebar.addDir != "/work/proj" {
		t.Fatalf("browsed dir = %q, want /work/proj", m.sidebar.addDir)
	}
	clickHit(t, d, "添加当前目录")
	if len(f.WsOpCalls) != 1 || f.WsOpCalls[0] != "add|/work/proj" {
		t.Fatalf("WsOpCalls = %v, want add|/work/proj", f.WsOpCalls)
	}
	if m.sidebar.addOpen {
		t.Fatal("the modal stayed open after adding")
	}
	if !hasHit(d.Snapshot(), "工作区 proj") {
		t.Fatalf("the added workspace is not in the tree: %v", d.Snapshot().Hits)
	}

	// Typed path.
	clickHit(t, d, "添加目录")
	clickHit(t, d, "工作区路径")
	if err := d.Type("/tmp/direct"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "添加")
	if len(f.WsOpCalls) != 2 || f.WsOpCalls[1] != "add|/tmp/direct" {
		t.Fatalf("WsOpCalls = %v, want add|/tmp/direct", f.WsOpCalls)
	}
}

// TestSidebarSearch: the magnifier opens a search field that queries the server
// with searchTerm, and Escape closes it and clears the query.
func TestSidebarSearch(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "桌面重构", Cwd: "/work/a"}}
	d := openDriver(t, m)

	if hasHit(d.Snapshot(), "关闭搜索") {
		t.Fatal("the search box should start closed")
	}
	clickHit(t, d, "搜索会话")
	snap := d.Snapshot()
	if !hasHit(snap, "会话搜索") || !hasHit(snap, "关闭搜索") {
		t.Fatalf("the search box did not open: %v", snap.Hits)
	}
	if err := d.Type("桌面"); err != nil {
		t.Fatal(err)
	}
	if m.S.SearchQuery != "桌面" {
		t.Fatalf("SearchQuery = %q, want 桌面", m.S.SearchQuery)
	}
	last := f.ThreadsCalls[len(f.ThreadsCalls)-1]
	if last.Search != "桌面" {
		t.Fatalf("last threads query search = %q, want 桌面", last.Search)
	}

	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if m.sidebar.searchOpen {
		t.Fatal("Escape did not close the sidebar search")
	}
	if m.S.SearchQuery != "" {
		t.Fatalf("Escape did not clear the query: %q", m.S.SearchQuery)
	}
	last = f.ThreadsCalls[len(f.ThreadsCalls)-1]
	if last.Search != "" {
		t.Fatalf("last threads query after clearing has search %q", last.Search)
	}
	if hasHit(d.Snapshot(), "关闭搜索") {
		t.Fatal("the search box is still open after Escape")
	}

	// The close button closes and clears as well.
	clickHit(t, d, "搜索会话")
	clickHit(t, d, "会话搜索")
	if err := d.Type("abc"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "关闭搜索")
	if m.sidebar.searchOpen || m.S.SearchQuery != "" {
		t.Fatalf("关闭搜索 left searchOpen=%v query=%q", m.sidebar.searchOpen, m.S.SearchQuery)
	}
}

// TestSidebarViewMenu: sort, archived filter and refresh, with the checked
// state following the current settings.
func TestSidebarViewMenu(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "视图选项")
	snap := d.Snapshot()
	for _, want := range []string{"最近更新", "按名称", "隐藏已归档", "仅显示已归档", "刷新会话"} {
		if !hasHit(snap, want) {
			t.Fatalf("the view menu is missing %q: %v", want, snap.Hits)
		}
	}
	clickHit(t, d, "按名称")
	if m.S.SortMode != "title" || m.Local.SortMode != "title" {
		t.Fatalf("sort mode = %q / local %q, want title", m.S.SortMode, m.Local.SortMode)
	}

	clickHit(t, d, "视图选项")
	clickHit(t, d, "仅显示已归档")
	if m.S.ArchivedFilter != "only" || m.Local.ArchivedFilter != "only" {
		t.Fatalf("archived filter = %q / local %q, want only", m.S.ArchivedFilter, m.Local.ArchivedFilter)
	}
	last := f.ThreadsCalls[len(f.ThreadsCalls)-1]
	if !last.Archived {
		t.Fatalf("the archived filter did not re-query with archived=true: %+v", last)
	}

	before := len(f.ThreadsCalls)
	clickHit(t, d, "视图选项")
	clickHit(t, d, "刷新会话")
	if len(f.ThreadsCalls) <= before {
		t.Fatal("刷新会话 did not reload the thread list")
	}
}

// TestSidebarInfiniteScroll: reaching the end of the list loads the next page;
// with every workspace collapsed it does not.
func TestSidebarInfiniteScroll(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	f.ThreadsFn = func(_ context.Context, q app.ThreadsQuery) (api.ThreadsResponse, error) {
		if q.Cursor == "" {
			return api.ThreadsResponse{
				OK:         true,
				Data:       []json.RawMessage{threadJSON("t1", "甲会话", "/work/a", 2)},
				NextCursor: json.RawMessage(`"c1"`),
			}, nil
		}
		if q.Cursor != "c1" {
			t.Errorf("unexpected cursor %q", q.Cursor)
		}
		return api.ThreadsResponse{
			OK:   true,
			Data: []json.RawMessage{threadJSON("t2", "乙会话", "/work/a", 1)},
		}, nil
	}
	if err := m.S.LoadThreads(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if !m.S.ThreadsHasMore {
		t.Fatal("fixture should expose a next page")
	}
	d := openDriver(t, m)
	d.Paint()
	d.Paint()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(m.S.Threads) != 2 {
		t.Fatalf("threads after reaching the end = %d, want 2", len(m.S.Threads))
	}
	if m.S.ThreadsHasMore {
		t.Fatal("the last page should clear ThreadsHasMore")
	}
	if !hasText(d.Snapshot(), "乙会话") {
		t.Fatalf("the loaded page is not shown: %v", d.Snapshot().Labels)
	}
}

func TestSidebarNoInfiniteScrollWhenAllCollapsed(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	f.ThreadsFn = func(_ context.Context, q app.ThreadsQuery) (api.ThreadsResponse, error) {
		if q.Cursor != "" {
			t.Errorf("collapsed sidebar asked for the next page: %+v", q)
		}
		return api.ThreadsResponse{
			OK:         true,
			Data:       []json.RawMessage{threadJSON("t1", "甲会话", "/work/a", 2)},
			NextCursor: json.RawMessage(`"c1"`),
		}, nil
	}
	if err := m.S.LoadThreads(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	// Collapse the workspace before the page first paints, as if the user had
	// folded it and reopened the window.
	m.sidebar.wsExpanded = map[string]bool{"/work/a": false}
	d := openDriver(t, m)
	for i := 0; i < 3; i++ {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.S.Threads) != 1 {
		t.Fatalf("a collapsed tree loaded %d threads", len(m.S.Threads))
	}
}

// TestSidebarThreadRowOpensThread: clicking a conversation opens it.
func TestSidebarThreadRowOpensThread(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 1}}
	f.RPCFn = func(context.Context, string, any, int) (json.RawMessage, error) {
		return json.RawMessage(`{"data":[]}`), nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "甲会话")
	if m.S.CurrentID != "t1" {
		t.Fatalf("clicking the row opened %q, want t1", m.S.CurrentID)
	}
}

// TestSidebarThreadMenu: the row's ⋯ menu renames, forks, compacts, exports,
// copies the resume command, archives and deletes.
func TestSidebarThreadMenu(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 2},
		{ID: "t2", Name: "乙会话", Cwd: "/work/a", UpdatedAt: 1},
	}
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/read":
			return json.RawMessage(`{"thread":{"id":"t1","name":"甲会话","cwd":"/work/a"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	f.ActionFn = func(_ context.Context, id, action string, _ map[string]any) (json.RawMessage, error) {
		if action == "fork" {
			return json.RawMessage(`{"thread":{"id":"t9","name":"甲会话（分叉）"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	d := openDriver(t, m)

	hoverHit(t, d, "甲会话")
	clickHit(t, d, "会话操作：甲会话")
	snap := d.Snapshot()
	for _, want := range []string{"重命名", "分叉会话", "压缩上下文", "导出 Markdown", "导出 JSON", "复制 resume 命令", "归档", "删除…"} {
		if !hasHit(snap, want) {
			t.Fatalf("thread menu is missing %q: %v", want, snap.Hits)
		}
	}
	clickHit(t, d, "复制 resume 命令")
	if got := d.Clipboard(); got != "codex resume t1" {
		t.Fatalf("clipboard = %q, want codex resume t1", got)
	}

	// Rename through the modal, prefilled with the current title.
	hoverHit(t, d, "甲会话")
	clickHit(t, d, "会话操作：甲会话")
	clickHit(t, d, "重命名")
	if !m.sidebar.renameOpen {
		t.Fatal("重命名 did not open the dialog")
	}
	if m.sidebar.renameText != "甲会话" {
		t.Fatalf("rename field prefill = %q, want 甲会话", m.sidebar.renameText)
	}
	if _, ok := hitByLabel(d.Snapshot(), "会话名称"); !ok {
		t.Fatalf("rename field is missing: %v", d.Snapshot().Hits)
	}
	clickHit(t, d, "会话名称")
	if err := d.Type("改"); err != nil {
		t.Fatal(err)
	}
	renamed := strings.TrimSpace(m.sidebar.renameText)
	if renamed == "" || renamed == "甲会话" {
		t.Fatalf("typing did not change the name: %q", m.sidebar.renameText)
	}
	clickHit(t, d, "保存")
	if m.sidebar.renameOpen {
		t.Fatal("the rename dialog stayed open")
	}
	if !hasAction(f.ActionCalls, "rename", "t1") {
		t.Fatalf("rename was not sent: %+v", f.ActionCalls)
	}
	if got := m.S.ThreadByID("t1"); got == nil || got.Name != renamed {
		t.Fatalf("row after rename = %+v, want name %q", got, renamed)
	}
	menuLabel := "会话操作：" + renamed

	// Fork opens the new thread.
	hoverHit(t, d, renamed)
	clickHit(t, d, menuLabel)
	clickHit(t, d, "分叉会话")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.CurrentID != "t9" {
		t.Fatalf("fork did not open the new thread: CurrentID = %q", m.S.CurrentID)
	}

	// Compact.
	hoverHit(t, d, renamed)
	clickHit(t, d, menuLabel)
	clickHit(t, d, "压缩上下文")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasAction(f.ActionCalls, "compact", "t1") {
		t.Fatalf("compact was not sent: %+v", f.ActionCalls)
	}

	// Archive.
	hoverHit(t, d, renamed)
	clickHit(t, d, menuLabel)
	clickHit(t, d, "归档")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasAction(f.ActionCalls, "archive", "t1") {
		t.Fatalf("archive was not sent: %+v", f.ActionCalls)
	}
	if m.S.ThreadByID("t1") != nil {
		t.Fatal("the archived thread stayed in the list")
	}

	// Delete asks for confirmation first.
	hoverHit(t, d, "乙会话")
	clickHit(t, d, "会话操作：乙会话")
	clickHit(t, d, "删除…")
	if !m.sidebar.deleteOpen {
		t.Fatal("删除… did not ask for confirmation")
	}
	snap = d.Snapshot()
	if !hasText(snap, "删除这个会话？") {
		t.Fatalf("delete confirmation title is missing: %v", snap.Labels)
	}
	clickHit(t, d, "删除")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasAction(f.ActionCalls, "delete", "t2") {
		t.Fatalf("delete was not sent: %+v", f.ActionCalls)
	}
	if m.S.ThreadByID("t2") != nil {
		t.Fatal("the deleted thread stayed in the list")
	}
}

func hasAction(calls []apptest.ActionCall, action, id string) bool {
	for _, c := range calls {
		if c.Action == action && c.ThreadID == id {
			return true
		}
	}
	return false
}

// TestSidebarFooter: Codex CLI version, connection state and the auth badges.
func TestSidebarFooter(t *testing.T) {
	m, f := newTestModel(t)
	f.CodexVersionFn = func(context.Context) (api.CodexVersionResponse, error) {
		return api.CodexVersionResponse{OK: true, Version: "0.50.0"}, nil
	}
	f.BootstrapFn = func(context.Context) (api.Bootstrap, error) {
		return api.Bootstrap{
			OK:                 true,
			Version:            "v1",
			CWD:                "/work",
			RequiresOpenaiAuth: json.RawMessage(`true`),
		}, nil
	}
	if err := m.S.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.S.SetConn(app.ConnConnected)
	d := openDriver(t, m)
	snap := d.Snapshot()
	if !hasTextContaining(snap, "Codex CLI 0.50.0") {
		t.Fatalf("footer has no Codex CLI version: %v", snap.Labels)
	}
	if !hasText(snap, "已连接") {
		t.Fatalf("footer has no connection state: %v", snap.Labels)
	}
	if !hasText(snap, "未登录") {
		t.Fatalf("footer has no missing-login badge: %v", snap.Labels)
	}

	// A present API key is quiet.
	m.S.Boot.KeyPresent = true
	d.Paint()
	if hasText(d.Snapshot(), "未登录") {
		t.Fatal("a present API key still shows the login badge")
	}

	// A ChatGPT login shows who is signed in.
	m.S.Boot = &api.Bootstrap{
		OK:      true,
		Account: json.RawMessage(`{"type":"chatgpt","email":"dev@example.com"}`),
	}
	d.Paint()
	if !hasTextContaining(d.Snapshot(), "已登录 · dev@example.com") {
		t.Fatalf("account badge is missing: %v", d.Snapshot().Labels)
	}

	// Rate limits show the remaining quota.
	m.S.Boot = &api.Bootstrap{OK: true, KeyPresent: true}
	m.S.RateLimits = json.RawMessage(`{"primary":{"usedPercent":20}}`)
	d.Paint()
	if !hasText(d.Snapshot(), "配额 80%") {
		t.Fatalf("quota badge is missing: %v", d.Snapshot().Labels)
	}
}

// TestSidebarVersionUnknown: a failed codex --version shows 版本未知, not an
// empty label.
func TestSidebarVersionUnknown(t *testing.T) {
	m, f := newTestModel(t)
	f.CodexVersionFn = func(context.Context) (api.CodexVersionResponse, error) {
		return api.CodexVersionResponse{}, errors.New("no codex")
	}
	if err := m.S.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if !hasText(d.Snapshot(), "Codex CLI 版本未知") {
		t.Fatalf("footer does not say the version is unknown: %v", d.Snapshot().Labels)
	}
}

// TestSidebarExportRequest: the /export slash command saves the open thread as
// Markdown through the save dialog.
func TestSidebarExportRequest(t *testing.T) {
	m, f := newTestModel(t)
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1", Title: "导出测试"}
	f.RPCFn = func(context.Context, string, any, int) (json.RawMessage, error) {
		return json.RawMessage(`{"data":[]}`), nil
	}
	d := openDriver(t, m)
	out := t.TempDir() + "/out.md"
	if err := d.QueueSaveFile(out, nil); err != nil {
		t.Fatal(err)
	}
	m.S.ExportRequested = true
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.ExportRequested {
		t.Fatal("ExportRequested was not consumed")
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("exported file: %v", err)
	}
	if !strings.Contains(string(b), "# 导出测试") {
		t.Fatalf("exported markdown = %q", string(b))
	}
}
