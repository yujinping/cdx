package ui

import (
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"strconv"
	"strings"
	"time"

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

	// addList is the directory picker's scrolling list.
	addList vui.ListState

	// wsExpanded overrides the default expansion of a workspace (expanded when
	// it is the current working directory).
	wsExpanded map[string]bool

	searchOpen bool
	searchText string
	viewMenu   bool
	// viewMenuLimit shows the session-limit page in place of the main view
	// menu, as the Web UI does, rather than a Viva side submenu.
	viewMenuLimit bool
	// viewButton and addButton are the two heading buttons' last laid-out
	// rectangles: the view menu hangs 6px under them, right-aligned with the
	// add button, and Viva only knows a box's rect after its layout.
	viewButton gfx.Rect
	addButton  gfx.Rect

	threadMenus map[string]*bool
	wsMenus     map[string]*bool

	// The add-workspace dialog: the typed path and the directory the /api/fs
	// picker is showing.
	addOpen   bool
	addField  vui.Field
	addDir    string
	addParent string
	addDirs   []api.DirEntry
	addHome   string
	addIndex  int

	renameOpen bool
	renameID   string
	renameText string

	deleteOpen bool
	deleteID   string

	loadMoreFor string
}

// sidebarRowKind tells the rows apart: a workspace header, a conversation, a
// note under an empty workspace, and the attention view's groups and rows.
type sidebarRowKind uint8

const (
	sidebarRowWorkspace sidebarRowKind = iota
	sidebarRowThread
	sidebarRowNote
	sidebarRowAttentionHead
	sidebarRowAttentionThread
	sidebarRowAttentionNote
)

type sidebarRow struct {
	key       string
	kind      sidebarRowKind
	path      string
	node      app.WorkspaceTreeNode
	depth     int
	thread    app.ThreadRow
	workspace string
	note      string
	label     string
	count     int
	// first and last mark the edges of a workspace's expanded block, where the
	// Web UI's .ws-threads margins (3px above, 9px below) sit.
	first bool
	last  bool
}

// sidebarView declares the left column: a narrow rail when collapsed, the
// workspace tree, the search box and the footer otherwise.
func (m *Model) sidebarView() {
	t := vui.PageTheme()
	if m.S.Local != nil && m.S.Local.SidebarCollapsed {
		m.sidebarCapsule(t)
		return
	}

	vui.Row().Width(m.sideDisplayWidth()).FillHeight().Shrink(0).Children(func() {
		vui.Column().FillHeight().Grow(1).Background(m.sidebarBg()).Children(func() {
			vui.Column().FillWidth().Grow(1).Children(func() {
				// The chrome above and the footer below keep the sidebar's 12px
				// gutter; the tree runs edge to edge so its scrollbar sits on the
				// sidebar's right edge, as the Web UI's .ws-tree does
				// (margin: 0 -12px 0 -4px; padding: 0 4px 6px).
				vui.Column().FillWidth().PadSides(10, 12, 0, 12).Children(func() {
					m.sidebarBrand()
					m.sidebarNewButton()
					m.sidebarHead()
					if m.sidebar.searchOpen {
						m.sidebarSearchBox()
					}
				})
				m.sidebarListView()
				vui.Column().FillWidth().PadSides(0, 12, 10, 12).Children(func() {
					m.sidebarFooterView()
				})
			})
		})
	})

	// The sidebar's hairline is --border-soft, as the Web UI's #sidebar
	// border-right is; the pointer strip is the transparent 7px .side-resizer
	// around it (R-59, R-60).
	m.paneDivider(&m.sideDiv, dividerSpec{
		label: "调整侧栏宽度",
		line:  m.borderSoft(),
		sign:  1,
		lo:    platform.MinSidebarWidth,
		width: m.sideDisplayWidth,
		max:   m.sideMaxWidth,
		set:   func(w float32) { _ = m.S.SetSidebarWidth(w) },
		reset: func() { _ = m.S.ResetSidebarWidth() },
	})
}

// sidebarRailWidth is the collapsed sidebar's rail: the expand button and the
// 1px --border-soft line beside it.
const sidebarRailWidth = 44

// sidebarCapsule is the collapsed rail: one button that expands the sidebar.
func (m *Model) sidebarCapsule(t *vui.Theme) {
	vui.Row().Width(sidebarRailWidth).FillHeight().Shrink(0).Background(m.sidebarBg()).Children(func() {
		vui.Column().FillHeight().Grow(1).PadTop(8).Items(vui.Center).Children(func() {
			if iconButton("展开侧栏", PanelLeft).Clicked() {
				_ = m.S.ToggleSidebar()
			}
		})
		vui.Row().Width(1).FillHeight().Background(m.borderSoft())
	})
}

// sidebarBrand is the top row of the sidebar: the accent mark, the product
// name, the version, the theme switch and the collapse button (the Web UI's
// .brand row).
func (m *Model) sidebarBrand() {
	t := vui.PageTheme()
	vui.Row().FillWidth().Height(26).Items(vui.Center).PadLeft(6).Gap(8).Children(func() {
		vui.Row().Width(9).Height(9).Radius(3).Background(t.Primary)
		vui.Text("CDX").FontSize(13).Bold()
		vui.Row().Grow(1)
		if m.S != nil && m.S.Version != "" {
			vui.Text("v" + m.S.Version).Mono().FontSize(11).Color(m.muted2())
		}
		icon := Sun
		if m.Dark() {
			icon = Moon
		}
		if iconButton("切换深浅色", icon).Clicked() {
			m.ToggleTheme()
		}
		if iconButton("收起侧栏", PanelLeft).Clicked() {
			_ = m.S.ToggleSidebar()
		}
	})
	vui.Row().FillWidth().Height(14)
}

// sidebarNewButton is the full-width outline button under the brand row
// (the Web UI's #btn-new).
func (m *Model) sidebarNewButton() {
	t := vui.PageTheme()
	// public/style.css .new: a panel-filled button with its own rim
	// (light #dfe4ea, dark rgba(255,255,255,.075)) that lifts to --panel-2 on
	// hover.
	rim := gfx.RGBA(255, 255, 255, 0.075)
	if !m.Dark() {
		rim = gfx.RGB24(0xdfe4ea)
	}
	btn := vui.Button("").Ghost().FillWidth().Height(38).Border(1, rim).Radius(9).
		Background(t.Card).Hit(vui.ID(), "新对话").
		Hover(vui.Look{}.Background(m.panel2())).Transition()
	btn.Children(func() {
		vui.Row().FillWidth().Items(vui.Center).PadX(10).Gap(9).Children(func() {
			vui.Icon(Plus).Color(m.muted2()).StateFrom(btn).Hover(vui.Look{}.Color(t.Foreground)).Transition()
			vui.Text("新对话").FontSize(13).Weight(gfx.WeightMedium)
		})
	})
	if btn.Clicked() {
		m.newThread()
	}
	vui.Row().FillWidth().Height(14)
}

// sidebarHead is the row above the tree: the workspace label, the search
// toggle, the view options and the add-workspace button.
func (m *Model) sidebarHead() {
	// .ws-head: margin 4px 2px 6px, an 11px --muted-2 label and three 26px
	// icon buttons (magnifier, sliders, folder-plus) spaced 1px apart.
	vui.Row().FillWidth().Height(4)
	vui.Row().FillWidth().Height(26).Items(vui.Center).PadLeft(2).Gap(1).Children(func() {
		vui.Text("工作区").FontSize(11).Color(m.muted2()).Grow(1)
		if m.sidebarHeadIconButton("搜索会话", sidebarSearchIcon, m.sidebar.searchOpen).Clicked() {
			m.toggleSidebarSearch()
		}
		viewBtn := m.sidebarHeadIconButton("视图选项", sidebarViewIcon, m.sidebar.viewMenu).
			Draw(func(d *vui.DrawContext) { m.sidebar.viewButton = d.Rect })
		if viewBtn.Clicked() {
			m.sidebar.viewMenu = !m.sidebar.viewMenu
			m.sidebar.viewMenuLimit = false
		}
		addBtn := m.sidebarHeadIconButton("添加目录", sidebarAddFolderIcon, false).
			Draw(func(d *vui.DrawContext) { m.sidebar.addButton = d.Rect })
		if addBtn.Clicked() {
			m.openAddWorkspace()
		}
	})
	m.sidebarViewMenuAt()
	vui.Row().FillWidth().Height(6)
}

// sidebarViewMenuAt opens the view menu 6px under the heading buttons with
// its right edge on the action row's right edge, as .ws-menu's
// top:calc(100% + 6px); right:0 does. Viva opens a menu 4px under its anchor,
// so the anchor rect is moved down 2px to land on the Web gap.
func (m *Model) sidebarViewMenuAt() {
	if !m.sidebar.viewMenu {
		m.sidebar.viewMenuLimit = false
		return
	}
	view, add := m.sidebar.viewButton, m.sidebar.addButton
	anchor := gfx.Rect{X: add.X, Y: view.Y + 2, Width: add.Width, Height: view.Height}
	vui.MenuAt(&m.sidebar.viewMenu, anchor, m.sidebarViewMenu)
}

// sidebarViewMenu is the 「视图选项」 menu, mirroring public/sidemenu.js:
// display mode, the per-workspace session limit, sort, archived filter and
// refresh, in that order.
func (m *Model) sidebarViewMenu(menu *vui.MenuItems) {
	ctx := m.Context()
	width := m.sidebarViewMenuWidth()
	menu.Unpainted().
		DrawPanel(m.paintSidebarViewMenuPanel).
		DrawItem(m.paintSidebarViewMenuItem).
		Align(vui.End)
	menu.WidthRange(width, width)
	menu.RowHeight(sidebarMenuItemHeight)

	if m.sidebar.viewMenuLimit {
		m.sidebarViewMenuLimit(menu)
		return
	}
	menu.Label("显示方式")
	if menu.Item("按工作区").Chosen(m.S.ViewMode == app.ViewModeWorkspace).Clicked() {
		m.S.SetViewMode(app.ViewModeWorkspace)
	}
	if menu.Item("按工作区树").Chosen(m.S.ViewMode == app.ViewModeTree).Clicked() {
		m.S.SetViewMode(app.ViewModeTree)
	}
	if menu.Item("关注").Chosen(m.S.ViewMode == app.ViewModeAttention).Clicked() {
		m.S.SetViewMode(app.ViewModeAttention)
	}
	menu.Separator()
	menu.Label("每个工作区会话上限")
	limitLabel := "启用上限"
	if m.S.SessionLimitEnabled {
		limitLabel = fmt.Sprintf("已启用 · %d 条", m.S.SessionLimitCount)
	}
	if menu.Item(limitLabel).Toggled() {
		m.sidebar.viewMenuLimit = true
	}
	menu.Separator()
	menu.Label("排序方式")
	if menu.Item("最近更新").Chosen(m.S.SortMode != "title").Clicked() {
		m.S.SetSortMode("updated")
	}
	if menu.Item("按名称").Chosen(m.S.SortMode == "title").Clicked() {
		m.S.SetSortMode("title")
	}
	menu.Separator()
	menu.Label("筛选会话")
	if menu.Item("隐藏已归档").Chosen(m.S.ArchivedFilter != "only").Clicked() {
		m.S.SetArchivedFilter("hide")
		_ = m.S.LoadThreads(ctx, true)
	}
	if menu.Item("仅显示已归档").Chosen(m.S.ArchivedFilter == "only").Clicked() {
		m.S.SetArchivedFilter("only")
		_ = m.S.LoadThreads(ctx, true)
	}
	menu.Separator()
	if menu.Item("刷新会话").Clicked() {
		_ = m.S.RefreshThreads(ctx)
	}
	if !m.sidebar.viewMenu {
		m.sidebar.viewMenuLimit = false
	}
}

// sidebarViewMenuLimit is the in-place session-limit page: the Web UI swaps
// the same 216px panel to these rows instead of opening a side submenu.
func (m *Model) sidebarViewMenuLimit(menu *vui.MenuItems) {
	menu.Label("每个工作区显示数量")
	for _, count := range []int{5, 10, 15, 20} {
		if menu.Item(fmt.Sprintf("%d 条", count)).Chosen(m.S.SessionLimitCount == count).Clicked() {
			m.S.SetSessionLimit(true, count)
		}
	}
	menu.Separator()
	if menu.Item("关闭上限").Clicked() {
		m.S.SetSessionLimit(false, m.S.SessionLimitCount)
	}
	if !m.sidebar.viewMenu {
		m.sidebar.viewMenuLimit = false
	}
}

const (
	// sidebarMenuItemHeight is .ws-menu-item: 13px type on the Web 1.55 line
	// plus the 7px top and bottom padding.
	sidebarMenuItemHeight = float32(34)
	// sidebarMenuRadius is .ws-menu's 12px corner.
	sidebarMenuRadius = float32(12)
	// sidebarMenuSurfaceInset is the difference between the Web menu's 6px
	// surface padding and the 4px Viva reserves: the rows are drawn 2px inside
	// their Viva row so they land on the Web 6px inset.
	sidebarMenuSurfaceInset = float32(2)
)

// sidebarViewMenuWidth is .ws-menu's 216px, capped to the room the sidebar
// head has (max-width: calc(100% - 8px)) in a narrow window.
func (m *Model) sidebarViewMenuWidth() float32 {
	const width = float32(216)
	if available := m.sideDisplayWidth() - 36; available < width {
		return max(available, 0)
	}
	return width
}

func (m *Model) paintSidebarViewMenuPanel(canvas *gfx.Canvas, bounds gfx.Rect, theme gfx.Theme) {
	canvas.Elevate(bounds, sidebarMenuRadius, gfx.ShadowLG)
	canvas.RoundedBorder(bounds, sidebarMenuRadius, 1, theme.Border, m.panel2())
}

func (m *Model) paintSidebarViewMenuItem(parts vui.MenuItemParts) {
	canvas, theme, bounds := parts.Canvas, parts.Theme, parts.Rect
	if parts.Separator {
		canvas.Fill(gfx.Rect{
			X: bounds.X + 6, Y: bounds.Y + (bounds.Height-1)/2,
			Width: max(bounds.Width-12, 0), Height: 1,
		}, m.borderSoft())
		return
	}
	if parts.GroupLabel {
		canvas.Label(parts.Label, gfx.Rect{
			X: bounds.X + 10, Y: bounds.Y, Width: max(bounds.Width-20, 0), Height: bounds.Height,
		}, gfx.TextStyle{Size: 10.5, Weight: gfx.WeightRegular, Color: m.muted2()})
		return
	}

	// .ws-menu-item: 8px column padding inside the panel's 6px padding, with an
	// 8px gap after the 16px leading icon (or the 15px count column).
	row := bounds.Inset(gfx.Insets{Left: sidebarMenuSurfaceInset, Right: sidebarMenuSurfaceInset})
	if parts.Active {
		canvas.Rounded(row, 8, m.sidebarMenuItemHover())
	}
	selected := parts.Checked || parts.Selected
	textColor := theme.Foreground
	iconColor := m.muted2()
	if selected {
		iconColor = textColor
	}

	labelX := row.X + 8
	if count, ok := sidebarSessionCount(parts.Label); ok {
		number := strconv.Itoa(count)
		numberWidth := canvas.TextWidth(number, 13)
		canvas.Label(number, gfx.Rect{
			X: labelX + (15-numberWidth)/2, Y: row.Y, Width: numberWidth, Height: row.Height,
		}, gfx.TextStyle{Size: 13, Weight: gfx.WeightRegular, Color: iconColor})
		labelX += 15 + 8
	} else if icon := sidebarViewMenuIcon(parts.Label); icon.HasContent() {
		box := gfx.Rect{X: labelX, Y: row.Y + (row.Height-16)/2, Width: 16, Height: 16}
		canvas.DrawIcon(icon, box, iconColor)
		if fill := sidebarViewMenuFillIcon(parts.Label); fill.HasContent() {
			canvas.DrawIcon(fill, box, iconColor)
		}
		labelX += 16 + 8
	}

	const trailingSpace = float32(20)
	canvas.LabelEllipsis(parts.Label, gfx.Rect{
		X: labelX, Y: row.Y, Width: max(row.Right()-8-trailingSpace-labelX, 0), Height: row.Height,
	}, gfx.TextStyle{Size: 13, Weight: gfx.WeightRegular, Color: textColor})

	trailing := gfx.Rect{X: row.X, Y: row.Y, Width: row.Width - 8, Height: row.Height}
	rightEdge := trailing.Right()
	trailingLabel := func(value string, style gfx.TextStyle) {
		width := canvas.TextWidth(value, style.Size)
		canvas.Label(value, gfx.Rect{X: rightEdge - width, Y: row.Y, Width: width, Height: row.Height}, style)
	}
	switch {
	case selected:
		trailingLabel("✓", gfx.TextStyle{Size: 12, Weight: gfx.WeightRegular, Color: textColor})
	case sidebarViewMenuMore(parts.Label):
		more := theme.MutedForeground
		more.Alpha *= 0.55
		trailingLabel("›", gfx.TextStyle{Size: 16, Weight: gfx.WeightRegular, Color: more})
	}
}

func (m *Model) sidebarMenuItemHover() gfx.Color {
	if m.Dark() {
		return gfx.RGBA(255, 255, 255, 0.06)
	}
	return gfx.RGBA(20, 30, 40, 0.05)
}

// sidebarSessionCount reports the number of a limit row such as "15 条".
func sidebarSessionCount(label string) (int, bool) {
	if !strings.HasSuffix(label, " 条") {
		return 0, false
	}
	count, err := strconv.Atoi(strings.TrimSuffix(label, " 条"))
	return count, err == nil
}

// sidebarViewMenuMore marks the rows that show a trailing chevron, as
// public/sidemenu.js gives .ws-menu-more to the session-limit entry.
func sidebarViewMenuMore(label string) bool {
	return label == "启用上限" || strings.HasPrefix(label, "已启用 · ")
}

func sidebarViewMenuIcon(label string) gfx.Icon {
	switch label {
	case "按工作区", "启用上限", "关闭上限":
		return sidebarMenuWorkspaceIcon
	case "按工作区树":
		return sidebarMenuTreeIcon
	case "关注":
		return sidebarMenuAttentionIcon
	case "最近更新":
		return sidebarMenuClockIcon
	case "按名称":
		return sidebarMenuSortIcon
	case "隐藏已归档", "仅显示已归档":
		return sidebarMenuArchiveIcon
	case "刷新会话":
		return sidebarMenuRefreshIcon
	}
	if strings.HasPrefix(label, "已启用 · ") {
		return sidebarMenuWorkspaceIcon
	}
	return gfx.Icon{}
}

// sidebarViewMenuFillIcon is the filled part of a menu glyph: the Web 关注
// icon paints its centre dot with fill="currentColor" inside the ring.
func sidebarViewMenuFillIcon(label string) gfx.Icon {
	if label == "关注" {
		return sidebarMenuAttentionDotIcon
	}
	return gfx.Icon{}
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
		// The tree rows sit edge to edge so their guide line is unbroken
		// (the Web UI draws .ws-threads as one bordered block). The margins of
		// .ws, .ws-children and .ws-threads become row padding: 1px around a
		// workspace header (plus its 4px .ws margin when nothing follows),
		// 3px above the first child row and 9px below the last.
		// The list spans the sidebar edge to edge; the 12px left gutter and
		// the 4px right padding the Web UI paints on .ws-tree come back here.
		el := row.Element.PadLeft(12).PadRight(4)
		switch {
		case r.kind == sidebarRowWorkspace || r.kind == sidebarRowAttentionHead:
			el = el.PadTop(1)
			if r.kind == sidebarRowWorkspace && m.workspaceExpanded(r.path) {
				el = el.PadBottom(1)
			} else {
				el = el.PadBottom(5)
			}
		case r.kind == sidebarRowThread || r.kind == sidebarRowNote:
			if r.first {
				el = el.PadTop(3)
			}
			if r.last {
				el = el.PadBottom(9)
			}
		}
		el.Children(func() { m.sidebarRowView(r) })
	}).Grow(1).PadRight(scrollbarGutter).AlwaysScrollbars()

	// 无限滚动：滚到底加载下一页，全部工作区收起时不触发。列表就在页面里
	// 声明（和右栏的懒加载一样），按游标记住已经试过的那一页：失败了不重试，
	// 游标变了才再试。
	if m.S.ThreadsHasMore && m.sidebar.list.AtEnd() && m.hasExpandedWorkspace() && m.sidebar.loadMoreFor != m.S.ThreadsCursor {
		m.sidebar.loadMoreFor = m.S.ThreadsCursor
		_ = m.S.LoadMoreThreads(m.Context())
	}
}

// sidebarRows flattens the current view's rows: the compressed workspace tree,
// the flat workspace list, or the attention groups.
func (m *Model) sidebarRows() []sidebarRow {
	switch m.S.ViewMode {
	case app.ViewModeAttention:
		return m.attentionRows()
	case app.ViewModeWorkspace:
		return m.treeWorkspaceRows(m.flatWorkspaceNodes())
	default:
		return m.treeWorkspaceRows(app.BuildWorkspaceTree(m.S.WorkspaceGroups()))
	}
}

// flatWorkspaceNodes turns the flat grouped list into depth-0 tree nodes, the
// Web UI's "按工作区" view.
func (m *Model) flatWorkspaceNodes() []app.WorkspaceTreeNode {
	groups := m.S.WorkspaceGroups()
	nodes := make([]app.WorkspaceTreeNode, 0, len(groups))
	for _, g := range groups {
		total := len(g.Threads)
		candidate := g.CandidateTotal
		if candidate < total {
			candidate = total
		}
		nodes = append(nodes, app.WorkspaceTreeNode{
			Path: g.Path, Name: app.WorkspaceName(g.Path), Pinned: g.Pinned, Exists: g.Exists,
			Threads: g.Threads, Total: total, CandidateTotal: candidate,
		})
	}
	return nodes
}

func (m *Model) treeWorkspaceRows(nodes []app.WorkspaceTreeNode) []sidebarRow {
	rows := make([]sidebarRow, 0, len(nodes)*3)
	m.appendWorkspaceRows(&rows, nodes, 0)
	return rows
}

// appendWorkspaceRows flattens one node level in the Web UI's visual order:
// the node row, then its children, then its own conversations in the threaded
// guide block.
func (m *Model) appendWorkspaceRows(rows *[]sidebarRow, nodes []app.WorkspaceTreeNode, depth int) {
	for i := range nodes {
		node := nodes[i]
		*rows = append(*rows, sidebarRow{key: "ws:" + node.Path, kind: sidebarRowWorkspace, path: node.Path, node: node, depth: depth})
		if !m.workspaceExpanded(node.Path) {
			continue
		}
		m.appendWorkspaceRows(rows, node.Children, depth+1)
		if len(node.Threads) == 0 {
			if node.Exists && len(node.Children) > 0 {
				continue
			}
			note := "还没有会话"
			if !node.Exists {
				note = "目录不存在"
			}
			*rows = append(*rows, sidebarRow{key: "note:" + node.Path, kind: sidebarRowNote, path: node.Path, note: note, depth: depth, first: true, last: true})
			continue
		}
		for j, t := range node.Threads {
			*rows = append(*rows, sidebarRow{
				key: "thread:" + t.ID, kind: sidebarRowThread, path: node.Path, thread: t, depth: depth,
				first: j == 0, last: j == len(node.Threads)-1,
			})
		}
	}
}

// attentionRows is the 「关注」 view: the four priority groups from
// public/attentionview.js, built from each workspace's full thread list.
func (m *Model) attentionRows() []sidebarRow {
	var threads []app.ThreadRow
	for _, g := range m.S.WorkspaceGroups() {
		threads = append(threads, g.AllThreads...)
	}
	groups := app.AttentionGroups(threads, m.S.CurrentID, m.S.AttentionReadQueue, m.attentionReadLimit())
	rows := make([]sidebarRow, 0, len(groups)*3)
	for _, g := range groups {
		rows = append(rows, sidebarRow{key: "attn:" + g.Key, kind: sidebarRowAttentionHead, label: g.Label, count: len(g.Items)})
		for i, item := range g.Items {
			rows = append(rows, sidebarRow{
				key: "thread:" + item.Thread.ID, kind: sidebarRowAttentionThread, thread: item.Thread,
				workspace: item.Workspace, first: i == 0, last: i == len(g.Items)-1,
			})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, sidebarRow{key: "attn:empty", kind: sidebarRowAttentionNote, note: "现在没有需要关注的会话"})
	}
	return rows
}

// attentionReadLimit is the server-side 已读条数 setting, defaulting to 3
// until the settings load.
func (m *Model) attentionReadLimit() int {
	if m.S == nil || !m.S.SettingsLoaded {
		return 3
	}
	limit := m.S.Settings.AttentionReadLimit
	if limit < 0 {
		return 0
	}
	if limit > 9 {
		return 9
	}
	return limit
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
		return "工作区 " + workspaceNodeName(r.node)
	case sidebarRowThread, sidebarRowAttentionThread:
		return app.ThreadLabel(r.thread)
	case sidebarRowAttentionHead:
		return r.label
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
	case sidebarRowAttentionHead:
		m.sidebarAttentionHeadRow(r)
	case sidebarRowAttentionThread:
		m.sidebarAttentionThreadRow(r)
	case sidebarRowAttentionNote:
		m.sidebarAttentionNoteRow(r)
	default:
		m.sidebarNoteRow(r)
	}
}

// sidebarThreadGutter is the 16px inset plus the 1px guide line the Web UI
// draws around .ws-threads' children (margin-left 16px, border-left 1px).
func (m *Model) sidebarThreadGutter(height float32) {
	vui.Row().Width(1).Height(height).Background(m.borderSoft())
}

// sidebarNoteRow is the 「还没有会话」 line under an expanded, empty
// workspace (public/style.css .ws-empty): it continues the guide line.
func (m *Model) sidebarNoteRow(r sidebarRow) {
	vui.Row().FillWidth().Height(30).Items(vui.Center).PadLeft(16 + float32(r.depth)*14).Gap(7).Children(func() {
		m.sidebarThreadGutter(30)
		vui.Text(r.note).FontSize(12).Color(m.muted2()).PadLeft(8)
	})
}

// workspaceNodeName is the label a node row shows: its basename, or the full
// path for a root.
func workspaceNodeName(node app.WorkspaceTreeNode) string {
	if node.Name != "" {
		return node.Name
	}
	return app.WorkspaceName(node.Path)
}

// workspaceExpanded reports whether a node shows its children and
// conversations: by default the current working directory and every ancestor
// on its path are open, the rest are folded.
func (m *Model) workspaceExpanded(path string) bool {
	if v, ok := m.sidebar.wsExpanded[path]; ok {
		return v
	}
	cwd := m.S.CurrentCwd()
	return path == cwd || app.WorkspacePathIsAncestor(path, cwd)
}

func (m *Model) toggleWorkspaceExpanded(path string) {
	m.setWorkspaceExpanded(path, !m.workspaceExpanded(path))
}

func (m *Model) expandWorkspace(path string) {
	m.setWorkspaceExpanded(path, true)
}

func (m *Model) setWorkspaceExpanded(path string, expanded bool) {
	if m.sidebar.wsExpanded == nil {
		m.sidebar.wsExpanded = map[string]bool{}
	}
	m.sidebar.wsExpanded[path] = expanded
	m.saveWorkspaceExpanded()
}

// expandWorkspaceAncestors opens path and every ancestor node in the built
// tree, mirroring the Web UI's state.expanded[path] = true + expandAncestors.
func (m *Model) expandWorkspaceAncestors(path string) {
	if path == "" || m.S == nil {
		return
	}
	if m.sidebar.wsExpanded == nil {
		m.sidebar.wsExpanded = map[string]bool{}
	}
	m.sidebar.wsExpanded[path] = true
	for _, ancestor := range app.WorkspaceAncestors(app.BuildWorkspaceTree(m.S.WorkspaceGroups()), path) {
		m.sidebar.wsExpanded[ancestor] = true
	}
	m.saveWorkspaceExpanded()
}

// saveWorkspaceExpanded writes the fold state to the local config, like the
// Web UI's LS.set('ws-expanded', …).
func (m *Model) saveWorkspaceExpanded() {
	if m.Local == nil {
		return
	}
	expanded := make(map[string]bool, len(m.sidebar.wsExpanded))
	for path, v := range m.sidebar.wsExpanded {
		expanded[path] = v
	}
	m.Local.WSExpanded = expanded
	_ = m.Local.Save()
}

// expandOpenedThread opens the workspace a just-opened conversation belongs to
// along with its tree ancestors (the Web UI's applyResumeSettings).
func (m *Model) expandOpenedThread() {
	if m.S == nil || m.S.Current == nil {
		return
	}
	m.expandWorkspaceAncestors(m.S.Current.Cwd)
}

// hasExpandedWorkspace reports whether any workspace shows its conversations
// (the Web UI only loads more threads when one does).
func (m *Model) hasExpandedWorkspace() bool {
	if m.S.ViewMode == app.ViewModeAttention {
		return false
	}
	var nodes []app.WorkspaceTreeNode
	if m.S.ViewMode == app.ViewModeWorkspace {
		nodes = m.flatWorkspaceNodes()
	} else {
		nodes = app.BuildWorkspaceTree(m.S.WorkspaceGroups())
	}
	var walk func([]app.WorkspaceTreeNode) bool
	walk = func(list []app.WorkspaceTreeNode) bool {
		for _, node := range list {
			if !m.workspaceExpanded(node.Path) {
				continue
			}
			if !node.Synthetic {
				return true
			}
			if walk(node.Children) {
				return true
			}
		}
		return false
	}
	return walk(nodes)
}

// sidebarWorkspaceRow is one workspace or synthetic directory row in the
// Web UI's visual order: chevron, folder (synthetic), pin, name, count, and on
// hover the menu then the new-conversation button.
func (m *Model) sidebarWorkspaceRow(r sidebarRow) {
	node := r.node
	name := workspaceNodeName(node)
	expanded := m.workspaceExpanded(node.Path)
	open := m.wsMenuOpen(node.Path)
	// The row is a Stack: content row first, then the hover action layer that
	// overlays its right edge without taking flow width. Both children stay on
	// the row's state chain (unlike Absolute, which leaves it), so StateFrom
	// keeps the actions shown while the pointer is on them.
	row := vui.Stack().FillWidth().Height(33).PadRight(2).Radius(8).
		HitWith(vui.ID(), "", gfx.HitOptions{Presentational: true})
	// The highlight follows the row's subtree (StateFrom), not just its own
	// hit: the pointer is almost always on the name button or an action, and
	// Viva's Hover look reads only the element's own state unless it follows.
	// One StateFrom means the row and its hover-revealed actions animate the
	// same timeline, so the whole row fades as a single band.
	row.StateFrom(row).Transition().Hover(vui.Look{}.Background(m.panel2()))
	row.Children(func() {
		content := vui.Row().FillWidth().Height(33).Items(vui.Center).PadLeft(9 + float32(r.depth)*14).Gap(6)
		content.Children(func() {
			// Suppress the Ghost recipe's own hover fill (a pill inside the
			// row): the row band is the only hover surface, as .ws-row:hover is.
			hdr := vui.Button("").Ghost().Small().Grow(1).Shrink(1).MinWidth(0).Hit(vui.ID(), "工作区 "+name).
				Hover(vui.Look{}.Background(gfx.Color{}))
			hdr.Children(func() {
				vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
					if expanded {
						vui.Icon(ChevronDown).Width(13).Height(13).Color(m.muted2())
					} else {
						vui.Icon(ChevronRight).Width(13).Height(13).Color(m.muted2())
					}
					if node.Synthetic {
						if expanded {
							vui.Icon(FolderOpen).Width(13).Height(13).Color(m.muted2())
						} else {
							vui.Icon(Folder).Width(13).Height(13).Color(m.muted2())
						}
					}
					if node.Pinned {
						pin := vui.Row().Items(vui.Center).Hit(vui.ID(), "已置顶："+name)
						pin.Children(func() {
							vui.Icon(Pin).Width(12).Height(12).Color(m.muted2())
						})
					}
					ink := m.textDim()
					if node.Synthetic {
						ink = m.muted2()
					}
					vui.Text(name).FontSize(12.5).Weight(gfx.WeightMedium).Ellipsis().Grow(1).Color(ink)
				})
			})
			if hdr.Clicked() {
				m.toggleWorkspaceExpanded(node.Path)
			}
		})
		// At rest the row shows the session count (shown/candidate when the
		// session limit truncated it); on hover or keyboard focus the Web UI
		// trades it for the workspace menu and the new-conversation button
		// (.ws-acts).
		content.Children(func() {
			count := app.WorkspaceSessionCount(node)
			lbl := vui.Text(count.Label).FontSize(10.5).Color(m.muted2()).Shrink(0)
			lbl.StateFrom(row).Hover(vui.Look{}.Opacity(0)).Focus(vui.Look{}.Opacity(0))
		})
	})
	// .ws-acts is display:none at rest in the Web UI, so the count stays flush
	// with the row's right edge; stack the actions over it so they take no
	// width and stay hoverable.
	row.Children(func() {
		vui.Row().Width(53).Height(33).Self(vui.End).Items(vui.Center).Gap(1).Children(func() {
			menu := iconButton("工作区操作："+name, Ellipsis)
			menu.Opacity(0).StateFrom(row).Hover(vui.Look{}.Opacity(1)).Focus(vui.Look{}.Opacity(1)).Transition()
			if menu.Clicked() {
				*open = !*open
			}
			vui.Menu(menu, open, func(mi *vui.MenuItems) { m.sidebarWorkspaceMenu(mi, node) })
			plus := iconButton("在此新建会话："+name, Plus)
			plus.Opacity(0).StateFrom(row).Hover(vui.Look{}.Opacity(1)).Focus(vui.Look{}.Opacity(1)).Transition()
			if plus.Clicked() {
				m.newThreadIn(node.Path)
			}
		})
	})
	// .ws-row is clickable as a whole: the padding and the count toggle the
	// node too, not only the name button.
	if row.Clicked() {
		m.toggleWorkspaceExpanded(node.Path)
	}
}

// sidebarAttentionHeadRow is one priority group's heading in the 关注 view.
func (m *Model) sidebarAttentionHeadRow(r sidebarRow) {
	vui.Row().FillWidth().Height(26).Items(vui.Center).PadLeft(8).PadRight(2).Gap(6).Children(func() {
		vui.Text(r.label).FontSize(11).Color(m.muted2())
		vui.Row().Height(16).PadX(5).Radius(8).Background(m.panel2()).Items(vui.Center).Children(func() {
			vui.Text(strconv.Itoa(r.count)).FontSize(10.5).Color(m.muted2())
		})
	})
}

// sidebarAttentionNoteRow is the empty 「关注」 view's message.
func (m *Model) sidebarAttentionNoteRow(r sidebarRow) {
	vui.Row().FillWidth().Height(30).Items(vui.Center).PadLeft(8).Children(func() {
		vui.Text(r.note).FontSize(12).Color(m.muted2())
	})
}

// revealWorkspaceLabel is the platform's wording for revealing a directory in
// the file manager (the Web UI's revealMenuItem).
func revealWorkspaceLabel() string {
	switch runtime.GOOS {
	case "darwin":
		return "在 Finder 中显示"
	case "windows":
		return "在资源管理器中显示"
	}
	return "在文件管理器中显示"
}

// sidebarWorkspaceMenu is the workspace's context menu (the ⋯ button).
func (m *Model) sidebarWorkspaceMenu(menu *vui.MenuItems, node app.WorkspaceTreeNode) {
	ctx := m.Context()
	if node.Pinned {
		if menu.Item("取消置顶").Clicked() {
			vui.After(func() { _ = m.S.PinWorkspace(ctx, node.Path, false) })
		}
	} else if menu.Item("置顶").Clicked() {
		vui.After(func() { _ = m.S.PinWorkspace(ctx, node.Path, true) })
	}
	if menu.Item("复制绝对路径").Clicked() {
		m.copyText(node.Path, "已复制工作区路径")
	}
	if menu.Item(revealWorkspaceLabel()).Clicked() {
		if err := m.B.Reveal(ctx, node.Path); err != nil {
			m.toast("显示工作区失败：" + err.Error())
		}
	}
	if node.Synthetic {
		return
	}
	menu.Separator()
	if menu.Item("从列表移除").Destructive().Clicked() {
		vui.After(func() { _ = m.S.RemoveWorkspace(ctx, node.Path) })
	}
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

// sidebarThreadRow is one conversation: unread dot, title, runtime state and
// the row menu.
func (m *Model) sidebarThreadRow(r sidebarRow) {
	th := r.thread
	label := app.ThreadLabel(th)
	t := vui.PageTheme()
	open := m.threadMenuOpen(th.ID)
	active := th.ID == m.S.CurrentID
	// .ws-threads .thread-item: 16px in from the sidebar content, behind a 1px
	// --border-soft guide line, 7px to the row, 12.5px text. The row is 34px
	// tall (the Web pitch of a 31px item plus 3px margins) with no outer padding
	// so the guide lines of neighbours meet.
	// The row is the guide line plus the Web UI's .thread-item box: the item is
	// a Stack (content first, then the ⋯ layer that overlays its right edge
	// without taking flow width) so the whole box — title, timestamp and the
	// hover actions — is one hover/active surface, as .thread-item is.
	row := vui.Row().FillWidth().Height(34).PadLeft(16 + float32(r.depth)*14).Gap(7)
	row.Children(func() {
		m.sidebarThreadGutter(34)
	})
	row.Children(func() {
		item := vui.Stack().Grow(1).Height(34).Radius(7).
			HitWith(vui.ID(), "", gfx.HitOptions{Presentational: true})
		item.StateFrom(item).Transition()
		if active {
			// .thread-item.active: --row-active fill, --row-active-border rim
			// (transparent in the dark sheet) and --text ink; never bold. The
			// active fill wins over :hover, as the Web UI's order does.
			item = item.Background(m.rowActive()).Border(1, m.rowActiveBorder()).
				Hover(vui.Look{}.Background(m.rowActive()))
		} else {
			item = item.Hover(vui.Look{}.Background(m.panel2()))
		}
		item.Children(func() {
			// The item's 8px side padding is the Web's .thread-item padding;
			// the title button carries no padding of its own.
			content := vui.Row().FillWidth().Height(34).Items(vui.Center).PadLeft(8).PadRight(8).Gap(7)
			content.Children(func() {
				if th.Unread && !active {
					vui.Row().Width(6).Height(6).Radius(3).Background(t.Primary)
				}
				btn := vui.Button("").Ghost().Small().Grow(1).Shrink(1).MinWidth(0).Height(32).TextStart().Radius(7).
					Hit(vui.ID(), label).
					Hover(vui.Look{}.Background(gfx.Color{}))
				if btn.Clicked() {
					m.openSidebarThread(th.ID)
				}
				ink := t.MutedForeground
				if active {
					ink = t.Foreground
				}
				btn.Children(func() {
					vui.Row().FillWidth().Items(vui.Center).Children(func() {
						vui.Text(label).FontSize(12.5).Weight(gfx.WeightRegular).Ellipsis().Grow(1).Color(ink).
							StateFrom(item).Hover(vui.Look{}.Color(t.Foreground))
					})
				})
				if th.Running {
					vui.Row().Width(6).Height(6).Radius(3).Background(t.Primary)
				} else if th.Awaiting {
					vui.Row().Width(6).Height(6).Radius(3).Background(t.Warning)
				}
			})
			// The Web UI shows the relative time at rest and trades it for the
			// ⋯ menu while the row is hovered (.thread-item:hover .when/.row-menu).
			if when := relTimeText(th.UpdatedAt, m.now()); when != "" {
				content.Children(func() {
					at := vui.Text(when).FontSize(11).Color(m.muted2()).Shrink(0)
					at.StateFrom(item).Hover(vui.Look{}.Opacity(0)).Focus(vui.Look{}.Opacity(0))
				})
			}
		})
		// .row-menu is display:none at rest, so it overlays the item instead of
		// shifting the timestamp.
		item.Children(func() {
			vui.Row().Width(26).Height(34).Self(vui.End).Items(vui.Center).Children(func() {
				menu := iconButton("会话操作："+label, Ellipsis)
				menu.Opacity(0).StateFrom(item).Hover(vui.Look{}.Opacity(1)).Focus(vui.Look{}.Opacity(1)).Transition()
				if menu.Clicked() {
					*open = !*open
				}
				vui.Menu(menu, open, func(mi *vui.MenuItems) { m.sidebarThreadMenu(mi, th) })
			})
		})
		// The item's padding belongs to the click target: a click outside the
		// title button still selects the conversation, as the whole
		// .thread-item does in the Web UI.
		if item.Clicked() {
			m.openSidebarThread(th.ID)
		}
	})
}

// sidebarAttentionThreadRow is one conversation in the 关注 view: unread dot,
// workspace name, title, runtime state, relative time and the row menu
// (public/app.js attentionItemHtml).
func (m *Model) sidebarAttentionThreadRow(r sidebarRow) {
	th := r.thread
	label := app.ThreadLabel(th)
	t := vui.PageTheme()
	open := m.threadMenuOpen(th.ID)
	active := th.ID == m.S.CurrentID
	// The whole row is the highlight surface: 8px radius, StateFrom so the
	// fill follows the pointer anywhere on the row, active fill over hover.
	row := vui.Row().FillWidth().Height(32).Items(vui.Center).PadSides(6, 8, 6, 8).Gap(7).Radius(8).
		HitWith(vui.ID(), "", gfx.HitOptions{Presentational: true})
	row.StateFrom(row).Transition()
	if active {
		row = row.Background(m.rowActive()).Border(1, m.rowActiveBorder()).
			Hover(vui.Look{}.Background(m.rowActive()))
	} else {
		row = row.Hover(vui.Look{}.Background(m.panel2()))
	}
	row.Children(func() {
		if th.Unread && !active {
			vui.Row().Width(6).Height(6).Radius(3).Background(t.Primary)
		}
		btn := vui.Button("").Ghost().Small().Grow(1).Shrink(1).MinWidth(0).Height(28).TextStart().PadX(8).Radius(7).
			Hit(vui.ID(), label).
			Hover(vui.Look{}.Background(gfx.Color{}))
		if btn.Clicked() {
			m.openSidebarThread(th.ID)
		}
		btn.Children(func() {
			vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
				if r.workspace != "" {
					vui.Text(r.workspace).FontSize(11.5).Color(m.muted2()).Ellipsis()
				}
				ink := t.MutedForeground
				if active {
					ink = t.Foreground
				}
				vui.Text(label).FontSize(12.5).Color(ink).Ellipsis().Grow(1).
					StateFrom(row).Hover(vui.Look{}.Color(t.Foreground))
			})
		})
		if th.Running {
			vui.Row().Width(6).Height(6).Radius(3).Background(t.Primary)
		} else if th.Awaiting {
			vui.Row().Width(6).Height(6).Radius(3).Background(t.Warning)
		}
	})
	if when := relTimeText(th.UpdatedAt, m.now()); when != "" {
		row.Children(func() {
			at := vui.Text(when).FontSize(11).Color(m.muted2())
			at.StateFrom(row).Hover(vui.Look{}.Opacity(0)).Focus(vui.Look{}.Opacity(0))
		})
	}
	row.Children(func() {
		menu := iconButton("会话操作："+label, Ellipsis)
		menu.Opacity(0).StateFrom(row).Hover(vui.Look{}.Opacity(1)).Focus(vui.Look{}.Opacity(1)).Transition()
		if menu.Clicked() {
			*open = !*open
		}
		vui.Menu(menu, open, func(mi *vui.MenuItems) { m.sidebarThreadMenu(mi, th) })
	})
	if row.Clicked() {
		m.openSidebarThread(th.ID)
	}
}

// now is the model's clock: the Web UI's relative timestamps follow it.
func (m *Model) now() time.Time {
	if m.S != nil && m.S.Now != nil {
		return m.S.Now()
	}
	return time.Now()
}

// relTimeText is the sidebar's relative timestamp (public/app.js relTime):
// 刚刚 / N 分钟前 / N 小时前 / M/D. Timestamps below 1e12 are seconds.
func relTimeText(ts int64, now time.Time) string {
	if ts <= 0 {
		return ""
	}
	ms := ts
	if ms < 1e12 {
		ms *= 1000
	}
	diff := now.Sub(time.UnixMilli(ms))
	switch {
	case diff < time.Minute:
		return "刚刚"
	case diff < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(diff/time.Minute))
	case diff < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(diff/time.Hour))
	}
	d := time.UnixMilli(ms)
	return fmt.Sprintf("%d/%d", int(d.Month()), d.Day())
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
	m.expandOpenedThread()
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
				m.expandOpenedThread()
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
	t := vui.PageTheme()
	vui.Column().FillWidth().Children(func() {
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
		vui.Row().FillWidth().PadTop(10).Items(vui.Center).Gap(4).Children(func() {
			vui.Text(m.codexVersionLabel()).FontSize(11).Color(m.muted2()).Grow(1).Ellipsis()
			if label, ok := m.authBadge(); ok {
				m.badgeView(label, t)
			}
			if label, ok := m.rateBadge(); ok {
				m.badgeView(label, t)
			}
			conn := m.connLabel()
			switch m.S.Conn {
			case app.ConnConnected:
				m.badgeView(conn, t)
			case app.ConnDisconnected:
				vui.Badge(conn).Ghost().FontSize(11).Color(t.Danger).Background(tint(t.Danger, 0.1)).Border(1, tint(t.Danger, 0.35))
			default:
				vui.Badge(conn).Ghost().FontSize(11).Color(t.MutedForeground).Border(1, t.Border)
			}
		})
	})
}

// badgeView is a muted pill in the footer (the Web UI's .badge).
func (m *Model) badgeView(label string, t *vui.Theme) {
	vui.Badge(label).Ghost().FontSize(11).Color(t.Primary).Background(tint(t.Primary, 0.12)).Border(1, tint(t.Primary, 0.35))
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
