package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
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

// The default tree follows the compressed Web forest: synthetic branch nodes,
// current ancestors expanded, child indentation, and fold state on click.
func TestSidebarRendersCompressedWorkspaceTree(t *testing.T) {
	m, _ := newTestModel(t)
	cwd := "/Users/edy/workspace/yujinping.top/cdx"
	m.S.WorkDir = cwd
	m.S.Workspaces = []api.WorkspaceView{
		{Path: cwd, Exists: true},
		{Path: "/Users/edy/workspace/yujinping.top/dsh-auth", Exists: true},
		// A second unrelated branch keeps yujinping.top as a synthetic folder;
		// with only one branch the Web forest flattens the single top folder.
		{Path: "/Users/edy/workspace/nanguang-projects/other", Exists: true},
	}
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "当前会话", Cwd: cwd, UpdatedAt: 3},
		{ID: "t2", Name: "另一会话", Cwd: "/Users/edy/workspace/yujinping.top/dsh-auth", UpdatedAt: 2},
	}
	d := openDriver(t, m)
	snap := d.Snapshot()
	// A list row's own hit spans the full width; the clickable header button
	// inside carries the indent.
	parent, okParent := innermostHitByLabel(snap, "工作区 yujinping.top")
	child, okChild := innermostHitByLabel(snap, "工作区 cdx")
	if !okParent || !okChild {
		t.Fatalf("synthetic tree rows missing: %v", labelValues(snap))
	}
	if child.Bounds.X <= parent.Bounds.X {
		t.Fatalf("child workspace is not indented: parent X=%v child X=%v", parent.Bounds.X, child.Bounds.X)
	}
	if !hasText(snap, "当前会话") || hasText(snap, "另一会话") {
		t.Fatalf("current branch should expand only the current workspace: %v", labelValues(snap))
	}

	clickHit(t, d, "工作区 yujinping.top")
	if hasHit(d.Snapshot(), "工作区 cdx") {
		t.Fatal("clicking a synthetic directory did not collapse its subtree")
	}
}

// A pinned workspace shows the pin before its name and trades the count for
// ellipsis then plus on hover, matching the Web row order.
func TestSidebarWorkspaceRowVisualOrder(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/cdx"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/cdx", Exists: true, Pinned: true}}
	d := openDriver(t, m)
	hoverHit(t, d, "工作区 cdx")
	snap := d.Snapshot()
	pin, ok := hitByLabel(snap, "已置顶：cdx")
	if !ok {
		t.Fatalf("pin hit is missing: %v", snap.Hits)
	}
	var name *gfx.Rect
	for i := range snap.Labels {
		if snap.Labels[i].Value == "cdx" {
			name = &snap.Labels[i].Bounds
			break
		}
	}
	if name == nil || pin.Bounds.X+pin.Bounds.Width > name.X+1 {
		t.Fatalf("pin is not before the workspace name: pin=%+v name=%v", pin.Bounds, name)
	}
	menu, okMenu := hitByLabel(snap, "工作区操作：cdx")
	plus, okPlus := hitByLabel(snap, "在此新建会话：cdx")
	if !okMenu || !okPlus || menu.Bounds.X >= plus.Bounds.X {
		t.Fatalf("hover actions are not ordered menu then plus: menu=%+v plus=%+v", menu.Bounds, plus.Bounds)
	}
}

// At rest the Web UI hides .ws-acts and .row-menu (display:none), so the
// workspace count and the conversation timestamp sit against the row's right
// edge and a long title ellipsizes instead of pushing the timestamp away.
func TestSidebarRestActionsDoNotShiftMeta(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Now = func() time.Time { return time.Unix(200, 0) }
	cwd := "/work/a"
	m.S.WorkDir = cwd
	m.S.Workspaces = []api.WorkspaceView{{Path: cwd, Exists: true}}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "一个很长很长很长很长很长很长很长很长很长很长的会话标题", Cwd: cwd, UpdatedAt: 195}}
	d := openDriver(t, m)
	snap := d.Snapshot()
	edge := m.sideWidth()
	var when *gfx.Rect
	for i := range snap.Labels {
		if snap.Labels[i].Value == "刚刚" {
			when = &snap.Labels[i].Bounds
			break
		}
	}
	if when == nil {
		t.Fatalf("thread timestamp is missing: %v", labelValues(snap))
	}
	if when.X+when.Width < edge-24 {
		t.Fatalf("timestamp is not flush with the row's right edge: when=%+v edge=%v", *when, edge)
	}
	var count *gfx.Rect
	for i := range snap.Labels {
		if snap.Labels[i].Value == "1" && snap.Labels[i].Bounds.X > edge-40 {
			count = &snap.Labels[i].Bounds
			break
		}
	}
	if count == nil {
		t.Fatalf("workspace count is not flush with the row's right edge: %v", labelValues(snap))
	}
	var title *gfx.Rect
	for i := range snap.Labels {
		if strings.HasPrefix(snap.Labels[i].Value, "一个很长") {
			title = &snap.Labels[i].Bounds
			if !strings.HasSuffix(snap.Labels[i].Value, "…") {
				t.Fatalf("long title is not ellipsized: %q", snap.Labels[i].Value)
			}
			break
		}
	}
	if title == nil {
		t.Fatalf("thread title is missing: %v", labelValues(snap))
	}
	if title.X+title.Width > when.X {
		t.Fatalf("long title is not clipped before the timestamp: title=%+v when=%+v", *title, *when)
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
	revealLabel := "在文件管理器中显示"
	if runtime.GOOS == "darwin" {
		revealLabel = "在 Finder 中显示"
	}
	for _, want := range []string{"置顶", "复制绝对路径", revealLabel, "从列表移除"} {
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
	clickHit(t, d, revealLabel)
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

// TestSidebarAddWorkspaceModal: the Web-compatible 660px directory picker has
// path jump, shortcuts, a scrollable list, and confirms the browsed directory.
func TestSidebarAddWorkspaceModal(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work"
	f.FSFn = func(_ context.Context, dir string, files bool) (api.FSResponse, error) {
		if files {
			t.Fatalf("workspace picker asked for files in %q", dir)
		}
		switch dir {
		case "/work":
			dirs := make([]api.DirEntry, 0, 32)
			dirs = append(dirs, api.DirEntry{Name: "proj", Path: "/work/proj", Type: "dir"})
			for i := 0; i < 31; i++ {
				name := fmt.Sprintf("d%d", i)
				dirs = append(dirs, api.DirEntry{Name: name, Path: "/work/" + name, Type: "dir", Hidden: i == 30})
			}
			return api.FSResponse{OK: true, Path: "/work", Parent: "/", Home: "/Users/edy", Root: "/", Dirs: dirs}, nil
		case "/tmp/direct":
			return api.FSResponse{OK: true, Path: "/tmp/direct", Parent: "/tmp", Home: "/Users/edy", Root: "/", Dirs: []api.DirEntry{
				{Name: "nested", Path: "/tmp/direct/nested", Type: "dir"},
			}}, nil
		case "/work/proj":
			return api.FSResponse{OK: true, Path: "/work/proj", Parent: "/work", Home: "/Users/edy", Root: "/"}, nil
		}
		return api.FSResponse{}, errors.New("no such dir")
	}
	f.WsOpFn = func(_ context.Context, op, path string) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{OK: true, Workspaces: []api.WorkspaceView{{Path: path, Exists: true}}}, nil
	}
	d := openDriver(t, m)

	clickHit(t, d, "添加目录")
	snap := d.Snapshot()
	if !hasText(snap, "选择工作目录") {
		t.Fatalf("add-workspace modal title is missing: %v", snap.Labels)
	}
	for _, label := range []string{"工作目录路径", "跳转", "主目录", "桌面", "文档", "下载", "根目录", "取消", "确认"} {
		if !hasHit(snap, label) && !hasText(snap, label) {
			t.Fatalf("directory picker is missing %q: %v", label, labelValues(snap))
		}
	}
	if !hasHit(snap, "proj") {
		t.Fatalf("directory listing is missing proj: %v", snap.Hits)
	}
	list, ok := hitByLabel(snap, "工作目录列表")
	if !ok || list.Bounds.Width < 560 || list.Bounds.Height < 120 || list.Bounds.Height > 520 {
		t.Fatalf("directory list is not a bounded scroll region: %+v", list.Bounds)
	}
	clickHit(t, d, "proj")
	if m.sidebar.addDir != "/work/proj" {
		t.Fatalf("browsed dir = %q, want /work/proj", m.sidebar.addDir)
	}
	clickHit(t, d, "确认")
	if len(f.WsOpCalls) != 1 || f.WsOpCalls[0] != "add|/work/proj" {
		t.Fatalf("WsOpCalls = %v, want add|/work/proj", f.WsOpCalls)
	}
	if m.sidebar.addOpen {
		t.Fatal("the modal stayed open after adding")
	}
	if !hasHit(d.Snapshot(), "工作区 proj") {
		t.Fatalf("the added workspace is not in the tree: %v", d.Snapshot().Hits)
	}

	clickHit(t, d, "添加目录")
	clickHit(t, d, "工作目录路径")
	if err := d.Type("/tmp/direct"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "跳转")
	if m.sidebar.addDir != "/tmp/direct" {
		t.Fatalf("path jump browsed %q, want /tmp/direct", m.sidebar.addDir)
	}
	clickHit(t, d, "确认")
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

// TestSidebarViewMenu: all five Web groups and their order/state.
func TestSidebarViewMenu(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "视图选项")
	snap := d.Snapshot()
	for _, want := range []string{"显示方式", "按工作区", "按工作区树", "关注", "每个工作区会话上限", "启用上限", "排序方式", "最近更新", "按名称", "筛选会话", "隐藏已归档", "仅显示已归档", "刷新会话"} {
		if !hasHit(snap, want) {
			if !hasText(snap, want) {
				t.Fatalf("the view menu is missing %q: %v", want, labelValues(snap))
			}
		}
	}
	order := []string{"按工作区", "按工作区树", "关注", "启用上限", "最近更新", "按名称", "隐藏已归档", "仅显示已归档", "刷新会话"}
	lastY := float32(-1)
	for _, label := range order {
		hit, ok := hitByLabel(snap, label)
		if !ok || (lastY >= 0 && hit.Bounds.Y <= lastY) {
			t.Fatalf("view menu order is wrong at %q: %v", label, snap.Hits)
		}
		lastY = hit.Bounds.Y
	}
	clickHit(t, d, "启用上限")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"5 条", "10 条", "15 条", "20 条", "关闭上限"} {
		if !hasHit(d.Snapshot(), want) {
			t.Fatalf("session-limit submenu is missing %q", want)
		}
	}
	clickHit(t, d, "15 条")
	if !m.Local.SessionLimitEnabled || m.Local.SessionLimitCount != 15 {
		t.Fatalf("session limit = %+v", m.Local)
	}

	clickHit(t, d, "视图选项")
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

func TestSidebarHeadIconButtonsUseWebGeometry(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	search, okSearch := hitByLabel(d.Snapshot(), "搜索会话")
	view, okView := hitByLabel(d.Snapshot(), "视图选项")
	add, okAdd := hitByLabel(d.Snapshot(), "添加目录")
	if !okSearch || !okView || !okAdd {
		t.Fatalf("sidebar head actions missing: %v", d.Snapshot().Hits)
	}
	for label, hit := range map[string]gfx.Hit{"搜索会话": search, "视图选项": view, "添加目录": add} {
		if hit.Bounds.Width != 26 || hit.Bounds.Height != 26 {
			t.Fatalf("%s size = %.1fx%.1f, want 26x26", label, hit.Bounds.Width, hit.Bounds.Height)
		}
	}
	if gap := view.Bounds.X - (search.Bounds.X + search.Bounds.Width); gap != 1 {
		t.Fatalf("search/view gap = %v, want 1", gap)
	}
	if gap := add.Bounds.X - (view.Bounds.X + view.Bounds.Width); gap != 1 {
		t.Fatalf("view/add gap = %v, want 1", gap)
	}

	hoverHit(t, d, "视图选项")
	assertSidebarButtonBand(t, d.Snapshot(), view.Bounds, m.panel2())
	clickHit(t, d, "视图选项")
	assertSidebarButtonBand(t, d.Snapshot(), view.Bounds, m.panel2())
}

func TestSidebarHeadIconsUseWebGeometry(t *testing.T) {
	heads := []struct {
		name string
		icon gfx.Icon
		old  gfx.Icon
	}{
		{"搜索会话", sidebarSearchIcon, Search},
		{"视图选项", sidebarViewIcon, SlidersHorizontal},
		{"添加目录", sidebarAddFolderIcon, FolderPlus},
	}
	for _, tc := range heads {
		if tc.icon.ViewBox != 24 || tc.icon.Stroke != 1.7 {
			t.Fatalf("%s icon viewBox/stroke = %v/%v, want 24/1.7", tc.name, tc.icon.ViewBox, tc.icon.Stroke)
		}
		if len(tc.icon.Commands) == 0 || reflect.DeepEqual(tc.icon.Commands, tc.old.Commands) {
			t.Fatalf("%s still uses the generic Lucide icon geometry", tc.name)
		}
	}
	menus := map[string]gfx.Icon{
		"工作区": sidebarMenuWorkspaceIcon, "树": sidebarMenuTreeIcon, "关注": sidebarMenuAttentionIcon,
		"时钟": sidebarMenuClockIcon, "排序": sidebarMenuSortIcon, "归档": sidebarMenuArchiveIcon,
		"刷新": sidebarMenuRefreshIcon,
	}
	for name, icon := range menus {
		if icon.ViewBox != 16 || icon.Stroke != 1.3 || len(icon.Commands) == 0 {
			t.Fatalf("menu icon %s = viewBox %v stroke %v commands %d, want 16/1.3", name, icon.ViewBox, icon.Stroke, len(icon.Commands))
		}
	}
	if dot := sidebarMenuAttentionDotIcon; dot.ViewBox != 16 || dot.Stroke != 0 || len(dot.Commands) == 0 {
		t.Fatalf("关注 centre dot = viewBox %v stroke %v commands %d, want a filled 16px dot", dot.ViewBox, dot.Stroke, len(dot.Commands))
	}
}

func assertSidebarButtonBand(t *testing.T, snap vapp.Snapshot, bounds gfx.Rect, fill gfx.Color) {
	t.Helper()
	for _, p := range snap.Primitives {
		if p.Kind != vapp.RectanglePrimitive || !sameFill(p.Color, fill) || p.Radius != 6 {
			continue
		}
		if p.Bounds.Width == bounds.Width && p.Bounds.Height == bounds.Height &&
			p.Bounds.X == bounds.X && p.Bounds.Y == bounds.Y {
			return
		}
	}
	t.Fatalf("no 6px-radius panel-2 band at sidebar button %+v: %+v", bounds, snap.Primitives)
}

func TestSidebarViewMenuUsesWebSurfaceAndItemGeometry(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)
	view, ok := hitByLabel(d.Snapshot(), "视图选项")
	if !ok {
		t.Fatal("视图选项 hit missing")
	}
	add, ok := hitByLabel(d.Snapshot(), "添加目录")
	if !ok {
		t.Fatal("添加目录 hit missing")
	}
	clickHit(t, d, "视图选项")
	snap := settleSidebarMenu(t, d)

	panel, ok := sidebarMenuPanel(snap)
	if !ok {
		t.Fatalf("216px / 12px-radius view menu panel missing: %+v", snap.Primitives)
	}
	if panel.Bounds.Width != 216 {
		t.Fatalf("view menu width = %v, want 216", panel.Bounds.Width)
	}
	if panel.Bounds.Y != view.Bounds.Y+view.Bounds.Height+6 {
		t.Fatalf("view menu top = %v, want %v (6px below button)", panel.Bounds.Y, view.Bounds.Y+view.Bounds.Height+6)
	}
	if right := panel.Bounds.X + panel.Bounds.Width; right != add.Bounds.X+add.Bounds.Width {
		t.Fatalf("view menu right edge = %v, want heading row right edge %v", right, add.Bounds.X+add.Bounds.Width)
	}
	if !sameFill(panel.Color, m.theme.Border) {
		t.Fatalf("view menu border = %+v, want --border %+v", panel.Color, m.theme.Border)
	}
	inner := panel.Bounds.Inset(gfx.All(1))
	hasFill, hasShadow := false, false
	for _, p := range snap.Primitives {
		if p.Kind == vapp.RectanglePrimitive && p.Bounds == inner && sameFill(p.Color, m.panel2()) {
			hasFill = true
		}
		if p.Kind == vapp.ShadowPrimitive && p.Bounds.X <= panel.Bounds.X && p.Bounds.Y <= panel.Bounds.Y &&
			p.Bounds.X+p.Bounds.Width >= panel.Bounds.X+panel.Bounds.Width &&
			p.Bounds.Y+p.Bounds.Height >= panel.Bounds.Y+panel.Bounds.Height {
			hasShadow = true
		}
	}
	if !hasFill || !hasShadow {
		t.Fatalf("view menu surface fill/shadow = %v/%v, want --panel-2 filled with Web shadow", hasFill, hasShadow)
	}

	group, ok := labelValue(snap, "显示方式")
	if !ok || group.FontSize != 10.5 || group.Bounds.X-panel.Bounds.X < 13.9 || group.Bounds.X-panel.Bounds.X > 14.1 {
		t.Fatalf("menu group label = %+v, want font 10.5 at panel+14", group)
	}
	item, ok := labelValue(snap, "按工作区")
	if !ok || item.FontSize != 13 || item.Bounds.X-panel.Bounds.X < 37.9 || item.Bounds.X-panel.Bounds.X > 38.1 {
		t.Fatalf("menu item label = %+v, want font 13 at panel+38", item)
	}
	check, ok := labelValue(snap, "✓")
	if !ok || check.FontSize != 12 || check.Bounds.X+check.Bounds.Width < panel.Bounds.X+201 || check.Bounds.X+check.Bounds.Width > panel.Bounds.X+203 {
		t.Fatalf("menu check = %+v, want a 12px mark ending at panel+202", check)
	}
	more, ok := labelValue(snap, "›")
	if !ok || more.FontSize != 16 || more.Bounds.X+more.Bounds.Width < panel.Bounds.X+201 || more.Bounds.X+more.Bounds.Width > panel.Bounds.X+203 {
		t.Fatalf("menu more marker = %+v, want a 16px chevron ending at panel+202", more)
	}

	separator := false
	for _, p := range snap.Primitives {
		if p.Kind == vapp.RectanglePrimitive && p.Bounds.Width == 204 && p.Bounds.Height == 1 &&
			p.Bounds.X == panel.Bounds.X+6 && sameFill(p.Color, m.borderSoft()) {
			separator = true
			break
		}
	}
	if !separator {
		t.Fatalf("view menu separator missing: want a 204x1 --border-soft line at panel+6")
	}

	hoverHit(t, d, "按工作区")
	hoverSnap := settleSidebarMenu(t, d)
	var band *vapp.Primitive
	for i, p := range hoverSnap.Primitives {
		if p.Kind == vapp.RectanglePrimitive && p.Radius == 8 && p.Bounds.Width == 204 && p.Bounds.Height == 34 &&
			sameRGBA(p.Color, m.sidebarMenuItemHover()) {
			band = &hoverSnap.Primitives[i]
			break
		}
	}
	if band == nil || band.Bounds.X != panel.Bounds.X+6 {
		t.Fatalf("hover item band = %+v, want 204x34 radius 8 at panel+6", band)
	}
}

// sameRGBA compares two colors including their alpha, for the translucent
// Web hover fills.
func sameRGBA(got, want gfx.Color) bool {
	alpha := got.Alpha - want.Alpha
	if alpha < 0 {
		alpha = -alpha
	}
	return sameRGB(got, want) && alpha < 0.01
}

func settleSidebarMenu(t *testing.T, d *vapp.Driver) vapp.Snapshot {
	t.Helper()
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatalf("settle the sidebar menu: %v", err)
	}
	if err := d.Paint(); err != nil {
		t.Fatalf("paint after settling: %v", err)
	}
	return d.Snapshot()
}

func sidebarMenuPanel(s vapp.Snapshot) (vapp.Primitive, bool) {
	for _, p := range s.Primitives {
		if p.Kind == vapp.RectanglePrimitive && p.Bounds.Width > 150 && p.Bounds.Height > 100 && p.Radius == 12 {
			return p, true
		}
	}
	return vapp.Primitive{}, false
}

func labelValue(s vapp.Snapshot, value string) (vapp.Label, bool) {
	for _, label := range s.Labels {
		if label.Value == value {
			return label, true
		}
	}
	return vapp.Label{}, false
}

func TestSidebarSessionLimitSwitchesTheSameMenuInPlace(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)
	clickHit(t, d, "视图选项")
	panel, ok := sidebarMenuPanel(settleSidebarMenu(t, d))
	if !ok {
		t.Fatal("view menu panel missing")
	}
	clickHit(t, d, "启用上限")
	snap := settleSidebarMenu(t, d)
	if hasHit(snap, "按名称") || hasText(snap, "显示方式") {
		t.Fatalf("session limit opened a second menu instead of replacing the first: %v", labelValues(snap))
	}
	for _, want := range []string{"每个工作区显示数量", "5 条", "10 条", "15 条", "20 条", "关闭上限"} {
		if !hasHit(snap, want) && !hasText(snap, want) {
			t.Fatalf("in-place session limit panel missing %q: %v", want, labelValues(snap))
		}
	}
	switched, ok := sidebarMenuPanel(snap)
	if !ok || switched.Bounds.X != panel.Bounds.X || switched.Bounds.Width != panel.Bounds.Width || switched.Radius != 12 {
		t.Fatalf("session limit panel changed surface: before=%+v after=%+v", panel, switched)
	}
	number, ok := labelValue(snap, "5")
	if !ok || number.FontSize != 13 {
		t.Fatalf("session limit number column = %+v, want a 13px number", number)
	}
	if center := number.Bounds.X + number.Bounds.Width/2; center < panel.Bounds.X+20.5 || center > panel.Bounds.X+22.5 {
		t.Fatalf("session limit number centre = %v, want panel+21.5 (a 15px column at panel+14)", center)
	}
	countLabel, ok := labelValue(snap, "5 条")
	if !ok || countLabel.FontSize != 13 || countLabel.Bounds.X-panel.Bounds.X < 36.9 || countLabel.Bounds.X-panel.Bounds.X > 37.1 {
		t.Fatalf("session limit label = %+v, want font 13 at panel+37", countLabel)
	}
	offLabel, ok := labelValue(snap, "关闭上限")
	if !ok || offLabel.FontSize != 13 || offLabel.Bounds.X-panel.Bounds.X < 37.9 || offLabel.Bounds.X-panel.Bounds.X > 38.1 {
		t.Fatalf("关闭上限 label = %+v, want font 13 at panel+38", offLabel)
	}
	clickHit(t, d, "15 条")
	if !m.Local.SessionLimitEnabled || m.Local.SessionLimitCount != 15 {
		t.Fatalf("session limit = %+v", m.Local)
	}
	if hasHit(d.Snapshot(), "15 条") {
		t.Fatal("choosing a session limit did not close the menu")
	}
}

func TestSidebarViewMenuFitsNarrowSidebar(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.SidebarWidth = platform.MinSidebarWidth
	d := openDriver(t, m)
	add, ok := hitByLabel(d.Snapshot(), "添加目录")
	if !ok {
		t.Fatal("添加目录 hit missing")
	}
	clickHit(t, d, "视图选项")
	snap := settleSidebarMenu(t, d)
	panel, ok := sidebarMenuPanel(snap)
	if !ok {
		t.Fatalf("narrow view menu panel missing: %+v", snap.Primitives)
	}
	if panel.Bounds.Width != 204 || panel.Bounds.Width > m.sideDisplayWidth()-36 {
		t.Fatalf("narrow view menu width = %v, want 204 (sidebar %v minus the 8px head inset)", panel.Bounds.Width, m.sideDisplayWidth())
	}
	if panel.Bounds.X < 12 {
		t.Fatalf("narrow view menu left edge = %v, want inside the sidebar gutter", panel.Bounds.X)
	}
	if right := panel.Bounds.X + panel.Bounds.Width; right != add.Bounds.X+add.Bounds.Width {
		t.Fatalf("narrow view menu right edge = %v, want heading row right edge %v", right, add.Bounds.X+add.Bounds.Width)
	}
}

func TestSidebarViewMenuEscapeClosesAndRestoresFocus(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)
	view, ok := hitByLabel(d.Snapshot(), "视图选项")
	if !ok {
		t.Fatal("视图选项 hit missing")
	}
	clickHit(t, d, "视图选项")
	settleSidebarMenu(t, d)
	clickHit(t, d, "启用上限")
	settleSidebarMenu(t, d)
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.sidebar.viewMenu || m.sidebar.viewMenuLimit {
		t.Fatalf("Escape left the view menu open (limit page %v)", m.sidebar.viewMenuLimit)
	}
	if got := d.Snapshot().Focused; got != view.ID {
		t.Fatalf("focus after closing the view menu = %v, want the trigger %v", got, view.ID)
	}

	// Reopening starts from the main page, not the session-limit page.
	clickHit(t, d, "视图选项")
	snap := settleSidebarMenu(t, d)
	if !hasHit(snap, "按工作区树") || hasHit(snap, "5 条") {
		t.Fatalf("reopened view menu did not reset to the main page: %v", labelValues(snap))
	}
}

// Attention mode replaces workspace rows with the Web priority groups and
// keeps the header actions available.
func TestSidebarAttentionViewAndFlatSwitch(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{
		{ID: "wait", Name: "等你", Cwd: "/work/a", Awaiting: true},
		{ID: "run", Name: "运行", Cwd: "/work/a", Running: true},
		{ID: "unread", Name: "未看", Cwd: "/work/a", Unread: true},
	}
	m.S.ViewMode = app.ViewModeAttention
	d := openDriver(t, m)
	snap := d.Snapshot()
	for _, want := range []string{"等你处理", "运行中", "刚完成未看", "等你", "运行", "未看"} {
		if !hasText(snap, want) {
			t.Fatalf("attention view is missing %q: %v", want, labelValues(snap))
		}
	}
	if hasHit(snap, "工作区 a") {
		t.Fatal("attention view must not render workspace rows")
	}
	clickHit(t, d, "视图选项")
	clickHit(t, d, "按工作区")
	if m.S.ViewMode != app.ViewModeWorkspace || m.Local.ViewMode != app.ViewModeWorkspace {
		t.Fatalf("view mode = %q / %q", m.S.ViewMode, m.Local.ViewMode)
	}
	if !hasHit(d.Snapshot(), "工作区 a") {
		t.Fatal("flat workspace view did not return workspace rows")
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

// TestSidebarThreadRowPaddingClickOpensThread: the .thread-item box is the
// click target as a whole, so a click in its padding (outside the title
// button) opens the conversation too, like the Web row.
func TestSidebarThreadRowPaddingClickOpensThread(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 1}}
	f.RPCFn = func(context.Context, string, any, int) (json.RawMessage, error) {
		return json.RawMessage(`{"data":[]}`), nil
	}
	d := openDriver(t, m)
	title, ok := innermostHitByLabel(d.Snapshot(), "甲会话")
	if !ok {
		t.Fatal("the thread row is missing")
	}
	item, ok := rowHit(d.Snapshot(), title)
	if !ok {
		t.Fatalf("the thread item hit is missing: %v", d.Snapshot().Hits)
	}
	// The title button starts 8px inside the item (its padding); click that
	// padding strip instead of the button.
	x, y := item.Bounds.X+4, item.Bounds.Y+item.Bounds.Height/2
	if err := d.Click(x, y); err != nil {
		t.Fatalf("click thread item padding: %v", err)
	}
	if m.S.CurrentID != "t1" {
		t.Fatalf("clicking the thread item's padding opened %q, want t1", m.S.CurrentID)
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

// innermostHitByLabel picks the narrowest matching hit: when a List row and
// the button inside it share a name, the button's bounds are the indented one.
func innermostHitByLabel(s vapp.Snapshot, label string) (gfx.Hit, bool) {
	var best gfx.Hit
	found := false
	for _, h := range s.Hits {
		if h.Label != label || h.Container {
			continue
		}
		if !found || h.Bounds.Width < best.Bounds.Width {
			best, found = h, true
		}
	}
	return best, found
}

// labelAlphaNear returns the painted alpha of the label with the given value
// whose bounds start right of x.
func labelAlphaNear(s vapp.Snapshot, value string, minX float32) (float32, bool) {
	for _, l := range s.Labels {
		if l.Value == value && l.Bounds.X >= minX {
			return l.Color.Alpha, true
		}
	}
	return 0, false
}

// moveHit moves the pointer over a hit's centre and repaints, like the real
// pointer path from the row onto its hover actions.
func moveHit(t *testing.T, d *vapp.Driver, h gfx.Hit) {
	t.Helper()
	b := h.Bounds
	if err := d.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatalf("move to %q: %v", h.Label, err)
	}
	if err := d.Paint(); err != nil {
		t.Fatalf("paint after move to %q: %v", h.Label, err)
	}
}

// TestSidebarThreadRowActionsStayHovered: the hover-revealed ⋯ button is part
// of the row's state tree, so moving the pointer from the row onto it keeps
// the row hovered (the timestamp stays hidden, the button stays visible) and
// the click opens the menu.
func TestSidebarThreadRowActionsStayHovered(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Now = func() time.Time { return time.Unix(200, 0) }
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/a", Exists: true}}
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 195},
		{ID: "t2", Name: "乙会话", Cwd: "/work/a", UpdatedAt: 190},
	}
	m.S.CurrentID = "t1" // the selected row's ⋯ must be just as reachable
	d := openDriver(t, m)

	hoverHit(t, d, "甲会话")
	snap := d.Snapshot()
	if a, ok := labelAlphaNear(snap, "刚刚", 100); !ok || a != 0 {
		t.Fatalf("hovered row still paints the timestamp: alpha=%v ok=%v", a, ok)
	}
	menu, ok := hitByLabel(snap, "会话操作：甲会话")
	if !ok {
		t.Fatalf("thread row actions are missing: %v", snap.Hits)
	}
	moveHit(t, d, menu)
	snap = d.Snapshot()
	if a, ok := labelAlphaNear(snap, "刚刚", 100); !ok || a != 0 {
		t.Fatalf("moving onto ⋯ dropped the row hover: timestamp alpha=%v ok=%v", a, ok)
	}
	clickHit(t, d, "会话操作：甲会话")
	if !hasHit(d.Snapshot(), "重命名") {
		t.Fatal("clicking ⋯ from the hovered row did not open the thread menu")
	}
}

// TestSidebarWorkspaceRowActionsStayHovered: moving the pointer from a
// workspace row onto its ＋ and ⋯ actions keeps the row hovered (the count
// stays hidden) and both buttons act.
func TestSidebarWorkspaceRowActionsStayHovered(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/work/a", Exists: true},
		{Path: "/work/b", Exists: true},
	}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 2}}
	d := openDriver(t, m)

	hoverHit(t, d, "工作区 b")
	snap := d.Snapshot()
	edge := m.sideWidth()
	if a, ok := labelAlphaNear(snap, "0", edge-60); !ok || a != 0 {
		t.Fatalf("hovered workspace still paints the count: alpha=%v ok=%v", a, ok)
	}
	plus, ok := hitByLabel(snap, "在此新建会话：b")
	if !ok {
		t.Fatalf("workspace actions are missing: %v", snap.Hits)
	}
	moveHit(t, d, plus)
	snap = d.Snapshot()
	if a, ok := labelAlphaNear(snap, "0", edge-60); !ok || a != 0 {
		t.Fatalf("moving onto ＋ dropped the workspace row hover: count alpha=%v ok=%v", a, ok)
	}
	clickHit(t, d, "在此新建会话：b")
	if m.S.WorkDir != "/work/b" || m.S.CurrentID != "" {
		t.Fatalf("＋ did not start a new conversation in /work/b: dir=%q current=%q", m.S.WorkDir, m.S.CurrentID)
	}

	// The ⋯ button opens the workspace menu from the hovered row.
	hoverHit(t, d, "工作区 b")
	snap = d.Snapshot()
	menu, ok := hitByLabel(snap, "工作区操作：b")
	if !ok {
		t.Fatalf("workspace menu button is missing: %v", snap.Hits)
	}
	moveHit(t, d, menu)
	snap = d.Snapshot()
	if a, ok := labelAlphaNear(snap, "0", edge-60); !ok || a != 0 {
		t.Fatalf("moving onto ⋯ dropped the workspace row hover: count alpha=%v ok=%v", a, ok)
	}
	clickHit(t, d, "工作区操作：b")
	if !hasHit(d.Snapshot(), "从列表移除") {
		t.Fatal("clicking ⋯ from the hovered workspace row did not open the menu")
	}
}

// labelInSidebar returns the sidebar label with the given text.
func labelInSidebar(s vapp.Snapshot, value string) (vapp.Label, bool) {
	for _, l := range s.Labels {
		if l.Value == value && l.Bounds.X < 300 {
			return l, true
		}
	}
	return vapp.Label{}, false
}

// rowHit returns the presentational hit of the sidebar row that holds h.
func rowHit(s vapp.Snapshot, h gfx.Hit) (gfx.Hit, bool) {
	var best gfx.Hit
	found := false
	for _, c := range s.Hits {
		if c.Label != "" || c.Container {
			continue
		}
		if c.Bounds.X >= h.Bounds.X || c.Bounds.Width <= h.Bounds.Width {
			continue
		}
		if c.Bounds.Y > h.Bounds.Y || c.Bounds.Y+c.Bounds.Height < h.Bounds.Y+h.Bounds.Height {
			continue
		}
		if !found || c.Bounds.Width < best.Bounds.Width {
			best, found = c, true
		}
	}
	return best, found
}

// sameFill reports whether a painted color is fill at full opacity.
func sameFill(got, want gfx.Color) bool {
	if got.Alpha < 0.999 {
		return false
	}
	diff := func(a, b float32) float32 {
		if a > b {
			return a - b
		}
		return b - a
	}
	return diff(got.Red, want.Red) < 0.01 && diff(got.Green, want.Green) < 0.01 && diff(got.Blue, want.Blue) < 0.01
}

// hoverBands returns the panel-2 filled rectangles inside the sidebar (x <
// sideEdge) whose vertical centre lies inside span: the row highlight layers.
func hoverBands(s vapp.Snapshot, fill gfx.Color, span gfx.Rect, sideEdge float32) []vapp.Primitive {
	var out []vapp.Primitive
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive || !sameFill(p.Color, fill) {
			continue
		}
		cy := p.Bounds.Y + p.Bounds.Height/2
		if cy < span.Y || cy > span.Y+span.Height {
			continue
		}
		if p.Bounds.X+p.Bounds.Width > sideEdge+0.5 {
			continue
		}
		out = append(out, p)
	}
	return out
}

// TestSidebarWorkspaceRowHoverCoversRow: the hover highlight of a workspace row
// is one panel-2 band over the whole row (its padding and hover actions
// included, 8px radius like .ws-row), not a pill inside the name button.
func TestSidebarWorkspaceRowHoverCoversRow(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/a", Exists: true}, {Path: "/work/b", Exists: true}}
	d := openDriver(t, m)

	name, ok := innermostHitByLabel(d.Snapshot(), "工作区 b")
	if !ok {
		t.Fatal("the workspace row is missing")
	}
	if rest := hoverBands(d.Snapshot(), m.panel2(), name.Bounds, m.sideWidth()); len(rest) != 0 {
		t.Fatalf("a resting workspace row paints a hover band: %+v", rest)
	}

	hoverHit(t, d, "工作区 b")
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	bands := hoverBands(snap, m.panel2(), name.Bounds, m.sideWidth())
	if len(bands) != 1 {
		t.Fatalf("hovered workspace row paints %d panel-2 bands, want 1: %+v", len(bands), bands)
	}
	band := bands[0]
	if band.Radius != 8 {
		t.Fatalf("workspace hover band radius = %v, want 8", band.Radius)
	}
	row, ok := rowHit(snap, name)
	if !ok {
		t.Fatalf("the workspace row hit is missing: %v", snap.Hits)
	}
	if band.Bounds != row.Bounds {
		t.Fatalf("workspace hover band = %+v, want the whole row %+v", band.Bounds, row.Bounds)
	}
	plus, okPlus := hitByLabel(snap, "在此新建会话：b")
	menu, okMenu := hitByLabel(snap, "工作区操作：b")
	if !okPlus || !okMenu {
		t.Fatalf("workspace hover actions are missing: %v", snap.Hits)
	}
	for _, h := range []gfx.Hit{name, menu, plus} {
		if h.Bounds.X < band.Bounds.X || h.Bounds.X+h.Bounds.Width > band.Bounds.X+band.Bounds.Width {
			t.Fatalf("hover band %+v does not cover %q horizontally: %+v", band.Bounds, h.Label, h.Bounds)
		}
	}

	// Leaving the row fades the same single band out.
	if err := d.Move(600, 400); err != nil {
		t.Fatal(err)
	}
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if after := hoverBands(d.Snapshot(), m.panel2(), name.Bounds, m.sideWidth()); len(after) != 0 {
		t.Fatalf("the row highlight stayed after the pointer left: %+v", after)
	}

	// The row's padding is part of the click target: .ws-row toggles on a click
	// anywhere, not only on the name button.
	if err := d.Click(row.Bounds.X+4, row.Bounds.Y+row.Bounds.Height/2); err != nil {
		t.Fatalf("click workspace row padding: %v", err)
	}
	if !m.workspaceExpanded("/work/b") {
		t.Fatal("clicking the workspace row padding did not expand the node")
	}
}

// TestSidebarThreadRowHoverCoversRow: a conversation row highlights its whole
// .thread-item box (title through the ⋯ action, 7px radius), and the title
// rises to the foreground ink on hover as .thread-item:hover does.
func TestSidebarThreadRowHoverCoversRow(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Now = func() time.Time { return time.Unix(200, 0) }
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/a", Exists: true}}
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "甲会话", Cwd: "/work/a", UpdatedAt: 195},
		{ID: "t2", Name: "乙会话", Cwd: "/work/a", UpdatedAt: 190},
	}
	m.S.CurrentID = "t1"
	d := openDriver(t, m)

	activeTitle, okA := labelInSidebar(d.Snapshot(), "甲会话")
	restTitle, okR := labelInSidebar(d.Snapshot(), "乙会话")
	if !okA || !okR {
		t.Fatalf("thread titles are missing: %v", labelValues(d.Snapshot()))
	}
	if restTitle.Color == activeTitle.Color {
		t.Fatal("a resting thread title should be muted, not the active foreground ink")
	}

	title, ok := innermostHitByLabel(d.Snapshot(), "乙会话")
	if !ok {
		t.Fatal("the thread row is missing")
	}
	hoverHit(t, d, "乙会话")
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	bands := hoverBands(snap, m.panel2(), title.Bounds, m.sideWidth())
	if len(bands) != 1 {
		t.Fatalf("hovered thread row paints %d panel-2 bands, want 1: %+v", len(bands), bands)
	}
	band := bands[0]
	if band.Radius != 7 {
		t.Fatalf("thread hover band radius = %v, want 7", band.Radius)
	}
	row, ok := rowHit(snap, title)
	if !ok {
		t.Fatalf("the thread row hit is missing: %v", snap.Hits)
	}
	if band.Bounds != row.Bounds {
		t.Fatalf("thread hover band = %+v, want the whole item %+v", band.Bounds, row.Bounds)
	}
	menu, ok := hitByLabel(snap, "会话操作：乙会话")
	if !ok {
		t.Fatalf("the thread action is missing: %v", snap.Hits)
	}
	for _, h := range []gfx.Hit{title, menu} {
		if h.Bounds.X < band.Bounds.X || h.Bounds.X+h.Bounds.Width > band.Bounds.X+band.Bounds.Width {
			t.Fatalf("hover band %+v does not cover %q horizontally: %+v", band.Bounds, h.Label, h.Bounds)
		}
	}
	hoverTitle, ok := labelInSidebar(snap, "乙会话")
	if !ok {
		t.Fatal("the hovered thread title is missing")
	}
	if hoverTitle.Color != activeTitle.Color {
		t.Fatalf("hovered thread title color = %+v, want the foreground ink %+v", hoverTitle.Color, activeTitle.Color)
	}

	// The active row draws its --row-active box (rim included) over the whole
	// .thread-item, and keeps it while hovered: .thread-item.active comes
	// after :hover in the Web sheet.
	hoverHit(t, d, "甲会话")
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	activeHit, ok := innermostHitByLabel(snap, "甲会话")
	if !ok {
		t.Fatal("the active thread row is missing")
	}
	activeRow, ok := rowHit(snap, activeHit)
	if !ok {
		t.Fatalf("the active thread row hit is missing: %v", snap.Hits)
	}
	rim := hoverBands(snap, m.rowActiveBorder(), activeHit.Bounds, m.sideWidth())
	if len(rim) != 1 {
		t.Fatalf("active thread row paints %d row-active rims, want 1: %+v", len(rim), rim)
	}
	if rim[0].Bounds != activeRow.Bounds || rim[0].Radius != 7 {
		t.Fatalf("active thread box = %+v (radius %v), want the whole item %+v (radius 7)", rim[0].Bounds, rim[0].Radius, activeRow.Bounds)
	}
	if fills := hoverBands(snap, m.panel2(), activeHit.Bounds, m.sideWidth()); len(fills) != 0 {
		t.Fatalf("the active row turned into a hover fill: %+v", fills)
	}
}

// TestSidebarAttentionRowHoverCoversRow: the 关注 view's conversation rows
// highlight their whole row too (8px radius), title ink rising on hover.
func TestSidebarAttentionRowHoverCoversRow(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Threads = []app.ThreadRow{
		{ID: "wait", Name: "等你", Cwd: "/work/a", Awaiting: true},
		{ID: "run", Name: "运行", Cwd: "/work/a", Running: true},
	}
	m.S.CurrentID = "run"
	m.S.ViewMode = app.ViewModeAttention
	d := openDriver(t, m)

	activeTitle, okA := labelInSidebar(d.Snapshot(), "运行")
	restTitle, okR := labelInSidebar(d.Snapshot(), "等你")
	if !okA || !okR {
		t.Fatalf("attention titles are missing: %v", labelValues(d.Snapshot()))
	}
	if restTitle.Color == activeTitle.Color {
		t.Fatal("a resting attention title should be muted, not the active foreground ink")
	}

	title, ok := innermostHitByLabel(d.Snapshot(), "等你")
	if !ok {
		t.Fatal("the attention row is missing")
	}
	hoverHit(t, d, "等你")
	if err := d.Advance(300 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	bands := hoverBands(snap, m.panel2(), title.Bounds, m.sideWidth())
	if len(bands) != 1 {
		t.Fatalf("hovered attention row paints %d panel-2 bands, want 1: %+v", len(bands), bands)
	}
	band := bands[0]
	if band.Radius != 8 {
		t.Fatalf("attention hover band radius = %v, want 8", band.Radius)
	}
	row, ok := rowHit(snap, title)
	if !ok {
		t.Fatalf("the attention row hit is missing: %v", snap.Hits)
	}
	if band.Bounds != row.Bounds {
		t.Fatalf("attention hover band = %+v, want the whole row %+v", band.Bounds, row.Bounds)
	}
	menu, ok := hitByLabel(snap, "会话操作：等你")
	if !ok {
		t.Fatalf("the attention action is missing: %v", snap.Hits)
	}
	if menu.Bounds.X+menu.Bounds.Width > band.Bounds.X+band.Bounds.Width {
		t.Fatalf("attention hover band %+v does not cover the action %+v", band.Bounds, menu.Bounds)
	}
	hoverTitle, ok := labelInSidebar(snap, "等你")
	if !ok {
		t.Fatal("the hovered attention title is missing")
	}
	if hoverTitle.Color != activeTitle.Color {
		t.Fatalf("hovered attention title color = %+v, want the foreground ink %+v", hoverTitle.Color, activeTitle.Color)
	}
}

// Only an expanded real workspace enables the scroll-to-bottom page load:
// an expanded synthetic directory whose real children are all folded has no
// conversations to scroll, like the Web UI's hasExpandedWorkspace.
func TestSidebarHasExpandedWorkspaceIgnoresSyntheticOnly(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/tree/a", Exists: true},
		{Path: "/tree/b", Exists: true},
	}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "甲会话", Cwd: "/tree/a", UpdatedAt: 1}}
	m.sidebar.wsExpanded = map[string]bool{
		"/work": false, "/tree": true, "/tree/a": false, "/tree/b": false,
	}
	if m.hasExpandedWorkspace() {
		t.Fatal("an expanded synthetic directory alone must not count as an expanded workspace")
	}
	m.sidebar.wsExpanded["/tree/a"] = true
	if !m.hasExpandedWorkspace() {
		t.Fatal("an expanded real workspace must count")
	}
}

// Expanding or folding a node is written to the local config and restored when
// a new model is built from it (the Web UI's ws-expanded map).
func TestSidebarExpansionPersists(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	local := platform.LoadLocalConfig(cfgPath)
	f := &apptest.Fake{}
	s := app.New(f, local)
	m := New(s, f, new(vapp.Delivery), local)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/work/a", Exists: true},
		{Path: "/work/b", Exists: true},
	}

	m.toggleWorkspaceExpanded("/work/a") // fold the current workspace
	m.toggleWorkspaceExpanded("/work/b") // expand the other one
	if v, ok := local.WSExpanded["/work/a"]; !ok || v {
		t.Fatalf("Local.WSExpanded[/work/a] = %v (present=%v), want false", v, ok)
	}
	if v := local.WSExpanded["/work/b"]; !v {
		t.Fatal("Local.WSExpanded[/work/b] should be true")
	}

	reloadedLocal := platform.LoadLocalConfig(cfgPath)
	s2 := app.New(&apptest.Fake{}, reloadedLocal)
	s2.WorkDir = "/work/a"
	m2 := New(s2, &apptest.Fake{}, new(vapp.Delivery), reloadedLocal)
	if m2.workspaceExpanded("/work/a") {
		t.Fatal("the folded workspace was not restored from the local config")
	}
	if !m2.workspaceExpanded("/work/b") {
		t.Fatal("the expanded workspace was not restored from the local config")
	}
}

// Opening a conversation expands its workspace and every tree ancestor, even
// when the user had folded them (the Web UI's applyResumeSettings).
func TestSidebarOpenThreadExpandsCwdAndAncestors(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/a/c"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/work/a/b", Exists: true},
		{Path: "/work/a/c", Exists: true},
		// A second branch keeps /work/a as a synthetic node in the tree.
		{Path: "/work/d/e", Exists: true},
	}
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "乙会话", Cwd: "/work/a/b", UpdatedAt: 2},
		{ID: "t2", Name: "丙会话", Cwd: "/work/a/c", UpdatedAt: 1},
	}
	// The synthetic /work/a branch and the target workspace start folded.
	m.sidebar.wsExpanded = map[string]bool{"/work/a": false, "/work/a/b": false}
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1","name":"乙会话","cwd":"/work/a/b"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return json.RawMessage(`{}`), nil
	}

	m.openSidebarThread("t1")
	if !m.workspaceExpanded("/work/a/b") {
		t.Fatal("opening the thread did not expand its workspace")
	}
	if !m.workspaceExpanded("/work/a") {
		t.Fatal("opening the thread did not expand its ancestor")
	}
	if v, ok := m.Local.WSExpanded["/work/a"]; !ok || !v {
		t.Fatalf("ancestor expansion was not persisted: %+v", m.Local.WSExpanded)
	}
}

// Boot CWD is the home directory, but the tree follows the chosen workspace:
// the home directory stays synthetic and is compressed away instead of turning
// into a real "edy" node at the top of the sidebar.
func TestSidebarInitialTreeRootsFromCwd(t *testing.T) {
	f := &apptest.Fake{}
	local := platform.DefaultLocalConfig()
	s := app.New(f, local)
	f.BootstrapFn = func(context.Context) (api.Bootstrap, error) {
		return api.Bootstrap{
			OK:  true,
			CWD: "/Users/edy",
			Workspaces: api.WorkspacesPayload{Workspaces: []api.WorkspaceView{
				{Path: "/Users/edy/workspace/yujinping.top/cdx", Exists: true},
				{Path: "/Users/edy/workspace/yujinping.top/dsh-auth", Exists: true},
				{Path: "/Users/edy/workspace/nanguang-projects/other", Exists: true},
			}},
		}, nil
	}
	if err := s.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := New(s, f, new(vapp.Delivery), local)
	d := openDriver(t, m)
	snap := d.Snapshot()
	if !hasHit(snap, "工作区 yujinping.top") {
		t.Fatalf("saved workspace subtree missing: %v", labelValues(snap))
	}
	if hasHit(snap, "工作区 edy") {
		t.Fatalf("boot home must stay synthetic and compress away: %v", labelValues(snap))
	}
}
