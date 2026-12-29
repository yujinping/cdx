package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
)

// sidebarState is the sidebar's widget state that must survive a frame: the
// list, the workspace tree's expansion, the search box, the pop-up menus and
// the dialogs.
type sidebarState struct {
	list    vui.ListState
	rows    []sidebarRow
	rowKeys map[string]int

	// wsExpanded overrides the default expansion of a workspace (expanded when
	// it is the current working directory).
	wsExpanded map[string]bool

	searchOpen bool
	searchText string
	viewMenu   bool

	threadMenus map[string]*bool
	wsMenus     map[string]*bool

	// The add-workspace dialog: the typed path and the directory the /api/fs
	// picker is showing.
	addOpen   bool
	addPath   string
	addDir    string
	addParent string
	addDirs   []api.DirEntry

	renameOpen bool
	renameID   string
	renameText string

	deleteOpen bool
	deleteID   string

	loadMoreFor string
}

// sidebarRowKind tells the rows apart: a workspace header, a conversation, and
// a note under an empty workspace.
type sidebarRowKind uint8

const (
	sidebarRowWorkspace sidebarRowKind = iota
	sidebarRowThread
	sidebarRowNote
)

type sidebarRow struct {
	key    string
	kind   sidebarRowKind
	path   string
	group  app.WorkspaceGroup
	thread app.ThreadRow
	note   string
}

// sidebarView declares the left column: a narrow rail when collapsed, the
// workspace tree, the search box and the footer otherwise.
func (m *Model) sidebarView() {
	t := vui.PageTheme()
	if m.S.Local != nil && m.S.Local.SidebarCollapsed {
		m.sidebarCapsule(t)
		return
	}

	// A drag leaves the new width in Pos. The same Pos also moves when the
	// window gets too narrow (the splitter clamps it), so only a change inside
	// the same span is taken as the user's choice and persisted.
	if m.sideSplit.Span > 0 {
		if m.sideSplit.Span == m.sideSpan {
			if m.sideSettle {
				m.sideSettle = false
			} else if m.sideSplit.Pos != m.sideWidth() {
				_ = m.S.SetSidebarWidth(m.sideSplit.Pos)
			}
		}
		m.sideSpan = m.sideSplit.Span
	}
	m.sideSplit.Pos = m.sideWidth()

	vui.Column().Width(m.sideSplit.Pos).FillHeight().Shrink(0).Background(t.Muted).Pad(8).Gap(6).Children(func() {
		vui.Text("侧栏").Bold()
		m.sidebarHead()
		if m.sidebar.searchOpen {
			m.sidebarSearchBox()
		}
		m.sidebarListView()
		m.sidebarFooterView()
	})

	// The divider renames its hit so a double click can restore the default
	// width: the Splitter handles its own pointer events, so the event is read
	// off the canvas under the same identity.
	id := vui.ID()
	vui.Splitter(&m.sideSplit).Mins(platform.MinSidebarWidth, 420).Hit(id, "调整侧栏宽度")
	if ev, ok := vui.Canvas().PointerOn(id); ok && ev.Kind == gfx.PointerUp && ev.ClickCount >= 2 {
		if err := m.S.ResetSidebarWidth(); err == nil {
			// The next paint must take the new width as the one to show, not
			// mistake the old Pos for a drag and write it back.
			m.sideSettle = true
		}
	}
}

// sidebarCapsule is the collapsed rail: one button that expands the sidebar.
func (m *Model) sidebarCapsule(t *vui.Theme) {
	vui.Column().Width(44).FillHeight().Shrink(0).Background(t.Muted).Pad(4).Children(func() {
		btn := vui.Button("").Small().Hit(vui.ID(), "展开侧栏")
		btn.Children(func() { vui.Text("»").FontSize(15) })
		if btn.Clicked() {
			_ = m.S.ToggleSidebar()
		}
	})
}

// sidebarHead is the row above the tree: the workspace label, the search
// toggle, the view options and the add-workspace button.
func (m *Model) sidebarHead() {
	vui.Row().FillWidth().Gap(4).Children(func() {
		vui.Text("工作区").Small().Muted().Grow(1).Ellipsis()
		if vui.Button("搜索会话").Small().Ghost().Clicked() {
			m.toggleSidebarSearch()
		}
		btn := vui.Button("视图选项").Small().Ghost()
		if btn.Clicked() {
			m.sidebar.viewMenu = !m.sidebar.viewMenu
		}
		vui.Menu(btn, &m.sidebar.viewMenu, m.sidebarViewMenu)
		if vui.Button("添加目录").Small().Ghost().Clicked() {
			m.openAddWorkspace()
		}
	})
}

// sidebarViewMenu is the 「视图选项」 menu: sort, archived filter and refresh.
func (m *Model) sidebarViewMenu(menu *vui.MenuItems) {
	ctx := m.Context()
	menu.Label("排序方式")
	if menu.Item("最近更新").Checked(m.S.SortMode != "title").Clicked() {
		m.S.SetSortMode("updated")
	}
	if menu.Item("按名称").Checked(m.S.SortMode == "title").Clicked() {
		m.S.SetSortMode("title")
	}
	menu.Separator()
	menu.Label("筛选会话")
	if menu.Item("隐藏已归档").Checked(m.S.ArchivedFilter != "only").Clicked() {
		m.S.SetArchivedFilter("hide")
		_ = m.S.LoadThreads(ctx, true)
	}
	if menu.Item("仅显示已归档").Checked(m.S.ArchivedFilter == "only").Clicked() {
		m.S.SetArchivedFilter("only")
		_ = m.S.LoadThreads(ctx, true)
	}
	menu.Separator()
	if menu.Item("刷新会话").Clicked() {
		_ = m.S.RefreshThreads(ctx)
	}
}

// sidebarSearchBox is the search field under the header. Escape closes it and
// clears the query (the page shortcut does the same when the field is not
// focused).
func (m *Model) sidebarSearchBox() {
	vui.Row().FillWidth().Gap(4).Children(func() {
		field := vui.TextField(&m.sidebar.searchText, "会话搜索", "搜索会话").Grow(1).AutoFocus().
			OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
				if ev.Key == gfx.KeyEscape {
					m.closeSidebarSearch()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
		if field.Changed() {
			m.S.SetSearchQuery(m.sidebar.searchText)
			_ = m.S.LoadThreads(m.Context(), true)
		}
		if vui.Button("关闭搜索").Small().Ghost().Clicked() {
			m.closeSidebarSearch()
		}
	})
}

func (m *Model) toggleSidebarSearch() {
	if m.sidebar.searchOpen {
		m.closeSidebarSearch()
		return
	}
	m.sidebar.searchOpen = true
	m.sidebar.searchText = m.S.SearchQuery
}

func (m *Model) closeSidebarSearch() {
	if !m.sidebar.searchOpen {
		return
	}
	m.sidebar.searchOpen = false
	m.sidebar.searchText = ""
	if m.S.SearchQuery != "" {
		m.S.SetSearchQuery("")
		_ = m.S.LoadThreads(m.Context(), true)
	}
}

// sidebarListView is the workspace tree: headers with their conversations
// flattened into one virtualized list, so scrolling and row identity survive
// the tree expanding and collapsing.
func (m *Model) sidebarListView() {
	rows := m.sidebarRows()
	m.sidebar.rows = rows
	m.sidebar.list.Key = m.sidebarRowKeyAt
	m.sidebar.list.Label = m.sidebarRowLabel
	m.sidebar.list.NoTypeahead = true
	vui.List(&m.sidebar.list, len(rows), func(row vui.ListRow) {
		if row.Index < 0 || row.Index >= len(m.sidebar.rows) {
			return
		}
		r := m.sidebar.rows[row.Index]
		el := row.Element.PadX(4).PadY(2)
		if r.kind == sidebarRowWorkspace {
			el = el.Background(vui.PageTheme().Muted)
		}
		el.Children(func() { m.sidebarRowView(r) })
	}).Grow(1)

	// 无限滚动：滚到底加载下一页，全部工作区收起时不触发。列表就在页面里
	// 声明（和右栏的懒加载一样），按游标记住已经试过的那一页：失败了不重试，
	// 游标变了才再试。
	if m.S.ThreadsHasMore && m.sidebar.list.AtEnd() && m.hasExpandedWorkspace() && m.sidebar.loadMoreFor != m.S.ThreadsCursor {
		m.sidebar.loadMoreFor = m.S.ThreadsCursor
		_ = m.S.LoadMoreThreads(m.Context())
	}
}

// sidebarRows flattens the workspace groups into list rows.
func (m *Model) sidebarRows() []sidebarRow {
	groups := m.S.WorkspaceGroups()
	rows := make([]sidebarRow, 0, len(groups)*3)
	for _, g := range groups {
		rows = append(rows, sidebarRow{key: "ws:" + g.Path, kind: sidebarRowWorkspace, path: g.Path, group: g})
		if !m.workspaceExpanded(g.Path) {
			continue
		}
		if len(g.Threads) == 0 {
			note := "还没有会话"
			if !g.Exists {
				note = "目录不存在"
			}
			rows = append(rows, sidebarRow{key: "note:" + g.Path, kind: sidebarRowNote, path: g.Path, note: note})
			continue
		}
		for _, t := range g.Threads {
			rows = append(rows, sidebarRow{key: "thread:" + t.ID, kind: sidebarRowThread, path: g.Path, thread: t, group: g})
		}
	}
	return rows
}

func (m *Model) sidebarRowKeyAt(i int) int {
	if i < 0 || i >= len(m.sidebar.rows) {
		return 0
	}
	return m.sidebarKey(m.sidebar.rows[i].key)
}

func (m *Model) sidebarKey(key string) int {
	if m.sidebar.rowKeys == nil {
		m.sidebar.rowKeys = map[string]int{}
	}
	if k, ok := m.sidebar.rowKeys[key]; ok {
		return k
	}
	k := (len(m.sidebar.rowKeys) + 1) % 2147483647
	m.sidebar.rowKeys[key] = k
	return k
}

func (m *Model) sidebarRowLabel(i int) string {
	if i < 0 || i >= len(m.sidebar.rows) {
		return ""
	}
	r := m.sidebar.rows[i]
	switch r.kind {
	case sidebarRowWorkspace:
		return "工作区 " + workspaceName(r.path)
	case sidebarRowThread:
		return app.ThreadLabel(r.thread)
	default:
		return r.note
	}
}

func (m *Model) sidebarRowView(r sidebarRow) {
	switch r.kind {
	case sidebarRowWorkspace:
		m.sidebarWorkspaceRow(r)
	case sidebarRowThread:
		m.sidebarThreadRow(r)
	default:
		vui.Text(r.note).Small().Muted()
	}
}

// workspaceName is the last path element, or the path itself for a root.
func workspaceName(path string) string {
	name := path
	if i := strings.LastIndex(strings.TrimRight(path, "/"), "/"); i >= 0 {
		name = path[i+1:]
	}
	if name == "" {
		name = path
	}
	return name
}

// workspaceExpanded reports whether the workspace shows its conversations: by
// default the current working directory is open, the rest are folded.
func (m *Model) workspaceExpanded(path string) bool {
	if v, ok := m.sidebar.wsExpanded[path]; ok {
		return v
	}
	return path == m.S.CurrentCwd() || path == m.S.WorkDir
}

func (m *Model) toggleWorkspaceExpanded(path string) {
	if m.sidebar.wsExpanded == nil {
		m.sidebar.wsExpanded = map[string]bool{}
	}
	m.sidebar.wsExpanded[path] = !m.workspaceExpanded(path)
}

func (m *Model) expandWorkspace(path string) {
	if m.sidebar.wsExpanded == nil {
		m.sidebar.wsExpanded = map[string]bool{}
	}
	m.sidebar.wsExpanded[path] = true
}

// hasExpandedWorkspace reports whether any workspace shows its conversations
// (the Web UI only loads more threads when one does).
func (m *Model) hasExpandedWorkspace() bool {
	for _, g := range m.S.WorkspaceGroups() {
		if m.workspaceExpanded(g.Path) {
			return true
		}
	}
	return false
}

// sidebarWorkspaceRow is one workspace header: the toggle, the pin mark, the
// count, the new-conversation button and the workspace menu.
func (m *Model) sidebarWorkspaceRow(r sidebarRow) {
	g := r.group
	name := workspaceName(g.Path)
	vui.Row().FillWidth().Gap(4).Children(func() {
		hdr := vui.Button("").Ghost().Small().Grow(1).Hit(vui.ID(), "工作区 "+name)
		hdr.Children(func() { vui.Text(name).Small().Ellipsis() })
		if g.Path == m.S.CurrentCwd() || g.Path == m.S.WorkDir {
			hdr = hdr.Secondary()
		}
		if hdr.Clicked() {
			m.toggleWorkspaceExpanded(g.Path)
		}
		if g.Pinned {
			vui.Text("置顶").Small().Muted()
		}
		vui.Text(strconv.Itoa(len(g.Threads))).Small().Muted()

		plus := vui.Button("").Small().Ghost().Hit(vui.ID(), "在此新建会话："+name)
		plus.Children(func() { vui.Text("＋").Small() })
		if plus.Clicked() {
			m.newThreadIn(g.Path)
		}

		menu := vui.Button("").Small().Ghost().Hit(vui.ID(), "工作区操作："+name)
		menu.Children(func() { vui.Text("⋯").Small() })
		open := m.wsMenuOpen(g.Path)
		if menu.Clicked() {
			*open = !*open
		}
		vui.Menu(menu, open, func(mi *vui.MenuItems) { m.sidebarWorkspaceMenu(mi, g) })
	})
}

// newThreadIn switches the workspace and starts a new conversation there.
func (m *Model) newThreadIn(path string) {
	m.S.SelectWorkspace(m.Context(), path)
	m.expandWorkspace(path)
	m.S.NewThread()
	m.syncDraft()
}

// wsMenuOpen is the open flag of one workspace's menu (stable per path).
func (m *Model) wsMenuOpen(path string) *bool {
	if m.sidebar.wsMenus == nil {
		m.sidebar.wsMenus = map[string]*bool{}
	}
	p, ok := m.sidebar.wsMenus[path]
	if !ok {
		p = new(bool)
		m.sidebar.wsMenus[path] = p
	}
	return p
}

// sidebarWorkspaceMenu is the workspace's context menu (the ⋯ button).
func (m *Model) sidebarWorkspaceMenu(menu *vui.MenuItems, g app.WorkspaceGroup) {
	ctx := m.Context()
	if g.Pinned {
		if menu.Item("取消置顶").Clicked() {
			vui.After(func() { _ = m.S.PinWorkspace(ctx, g.Path, false) })
		}
	} else if menu.Item("置顶").Clicked() {
		vui.After(func() { _ = m.S.PinWorkspace(ctx, g.Path, true) })
	}
	if menu.Item("复制绝对路径").Clicked() {
		m.copyText(g.Path, "已复制工作区路径")
	}
	if menu.Item("在文件管理器中显示").Clicked() {
		if err := m.B.Reveal(ctx, g.Path); err != nil {
			m.toast("显示工作区失败：" + err.Error())
		}
	}
	menu.Separator()
	if menu.Item("从列表移除").Destructive().Clicked() {
		vui.After(func() { _ = m.S.RemoveWorkspace(ctx, g.Path) })
	}
}

// sidebarThreadRow is one conversation: unread dot, title, runtime state and
// the row menu.
func (m *Model) sidebarThreadRow(r sidebarRow) {
	th := r.thread
	label := app.ThreadLabel(th)
	vui.Row().FillWidth().Gap(4).Children(func() {
		if th.Unread && th.ID != m.S.CurrentID {
			vui.Text("●").Small().Color(vui.PageTheme().Primary)
		}
		btn := vui.Button(label).Ghost().Small().Grow(1)
		if th.ID == m.S.CurrentID {
			btn = btn.Secondary()
		}
		if btn.Clicked() {
			m.openSidebarThread(th.ID)
		}
		if th.Running {
			vui.Text("运行中").Small().Muted()
		} else if th.Awaiting {
			vui.Text("待确认").Small().Muted()
		}

		menu := vui.Button("").Small().Ghost().Hit(vui.ID(), "会话操作："+label)
		menu.Children(func() { vui.Text("⋯").Small() })
		open := m.threadMenuOpen(th.ID)
		if menu.Clicked() {
			*open = !*open
		}
		vui.Menu(menu, open, func(mi *vui.MenuItems) { m.sidebarThreadMenu(mi, th) })
	})
}

// threadMenuOpen is the open flag of one conversation's menu.
func (m *Model) threadMenuOpen(id string) *bool {
	if m.sidebar.threadMenus == nil {
		m.sidebar.threadMenus = map[string]*bool{}
	}
	p, ok := m.sidebar.threadMenus[id]
	if !ok {
		p = new(bool)
		m.sidebar.threadMenus[id] = p
	}
	return p
}

// openSidebarThread switches to the conversation from a row click and loads
// the composer draft that belongs to it.
func (m *Model) openSidebarThread(id string) {
	if err := m.S.OpenThread(m.Context(), id); err != nil {
		return
	}
	m.syncDraft()
}

// sidebarThreadMenu is the conversation context menu (the ⋯ button).
func (m *Model) sidebarThreadMenu(menu *vui.MenuItems, th app.ThreadRow) {
	ctx := m.Context()
	if menu.Item("重命名").Clicked() {
		m.sidebar.renameOpen = true
		m.sidebar.renameID = th.ID
		m.sidebar.renameText = app.ThreadLabel(th)
	}
	if menu.Item("分叉会话").Clicked() {
		vui.After(func() {
			newID, err := m.S.ForkThread(ctx, th.ID, "")
			if err != nil || newID == "" {
				return
			}
			if err := m.S.OpenThread(ctx, newID); err == nil {
				m.syncDraft()
			}
		})
	}
	if menu.Item("压缩上下文").Clicked() {
		vui.After(func() { _ = m.S.CompactThread(ctx, th.ID) })
	}
	if menu.Item("导出 Markdown").Clicked() {
		vui.After(func() { m.exportThreadMarkdown(th.ID) })
	}
	if menu.Item("导出 JSON").Clicked() {
		vui.After(func() { m.exportThreadJSON(th.ID) })
	}
	if menu.Item("复制 resume 命令").Clicked() {
		m.copyText("codex resume "+th.ID, "已复制 resume 命令")
	}
	if m.S.ArchivedFilter == "only" {
		if menu.Item("取消归档").Clicked() {
			vui.After(func() { _ = m.S.ArchiveThread(ctx, th.ID, false) })
		}
	} else if menu.Item("归档").Clicked() {
		vui.After(func() { _ = m.S.ArchiveThread(ctx, th.ID, true) })
	}
	if menu.Item("删除…").Destructive().Clicked() {
		m.sidebar.deleteOpen = true
		m.sidebar.deleteID = th.ID
	}
}

// sidebarFooterView is the bottom strip: the Codex CLI version, the
// connection state and the badges that need attention.
func (m *Model) sidebarFooterView() {
	vui.Column().FillWidth().Gap(4).Children(func() {
		vui.Row().FillWidth().Gap(6).Children(func() {
			vui.Text(m.codexVersionLabel()).Small().Muted().Grow(1).Ellipsis()
			vui.Badge(m.connLabel())
		})
		if label, ok := m.authBadge(); ok {
			vui.Badge(label)
		}
		if label, ok := m.rateBadge(); ok {
			vui.Badge(label)
		}
	})
}

// codexVersionLabel is the Codex CLI version line (codex --version).
func (m *Model) codexVersionLabel() string {
	if m.S == nil || m.S.CodexVersion == "" {
		return "Codex CLI 版本未知"
	}
	return "Codex CLI " + m.S.CodexVersion
}

// accountInfo is the part of the account payload the badge reads.
type accountInfo struct {
	Type     string `json:"type"`
	Email    string `json:"email"`
	PlanType string `json:"planType"`
}

// authBadge mirrors the Web UI's paintAuthBadge: a ChatGPT login shows who is
// signed in, a present API key stays quiet, a missing one is called out.
func (m *Model) authBadge() (string, bool) {
	b := m.S.Boot
	if b == nil {
		return "", false
	}
	if len(b.Account) > 0 {
		var acct accountInfo
		if json.Unmarshal(b.Account, &acct) == nil {
			switch acct.Type {
			case "chatgpt":
				who := acct.Email
				if who == "" {
					who = acct.PlanType
				}
				if who == "" {
					who = "ChatGPT"
				}
				return "已登录 · " + who, true
			case "apiKey":
				return "", false
			}
		}
	}
	if b.KeyPresent {
		return "", false
	}
	if truthyJSON(b.RequiresOpenaiAuth) {
		return "未登录", true
	}
	return "登录状态未知", true
}

func truthyJSON(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	switch t := v.(type) {
	case nil:
		return false
	case string:
		return t != ""
	case float64:
		return t != 0
	default:
		return true
	}
}

// rateLimitsInfo is the part of the rate-limit payload the quota badge reads.
type rateLimitsInfo struct {
	Primary *struct {
		UsedPercent float64 `json:"usedPercent"`
	} `json:"primary"`
}

// rateBadge is the remaining quota, like the Web UI's paintRate.
func (m *Model) rateBadge() (string, bool) {
	if len(m.S.RateLimits) == 0 {
		return "", false
	}
	var rl rateLimitsInfo
	if json.Unmarshal(m.S.RateLimits, &rl) != nil || rl.Primary == nil {
		return "", false
	}
	used := rl.Primary.UsedPercent
	if used < 0 {
		used = 0
	}
	if used > 100 {
		used = 100
	}
	return fmt.Sprintf("配额 %d%%", int(math.Round(100-used))), true
}
