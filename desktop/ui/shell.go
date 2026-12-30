package ui

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
)

// page is the root of the Viva page. Viva runs it on every frame: it declares
// the whole window from the model, and nothing declared here is kept past the
// frame.
func (m *Model) page() {
	m.syncRightSplit()
	m.shortcuts()
	// The /export slash command asks for the open conversation to be saved as
	// Markdown; there is no menu for it, so the page consumes the request.
	if m.S != nil && m.S.ExportRequested {
		m.S.ExportRequested = false
		m.exportThreadMarkdown(m.S.CurrentID)
	}

	vui.Row().Fill().Children(func() {
		m.sidebarView()
		vui.Column().FillHeight().Grow(1).Children(func() {
			m.topBarView()
			m.bannerView()
			vui.Row().FillWidth().Grow(1).Children(func() {
				m.conversationColumn()
				m.rightPanelView()
			})
		})
	})
	m.overlaysView()
	vui.Toasts(&m.toaster)
}

// conversationColumn is the middle pane. While the right panel is open the
// right splitter sizes this pane (its Pos is the pane before the divider), and
// the panel takes the rest. It shows the message stream, or the file/diff tab
// selected in the tab strip, and the composer below both.
func (m *Model) conversationColumn() {
	col := vui.Column().FillHeight().Shrink(0)
	if m.S.Panel.Open && m.rightSplit.Pos > 0 {
		col = col.Width(m.rightSplit.Pos)
	} else {
		// A zero basis keeps the pane's content from deciding its width before
		// the splitter has a span to place it in.
		col = col.Width(0).Grow(1)
	}
	col.Children(func() {
		m.tabStripRow()
		if m.mainTabActive() != nil {
			m.mainTabBodyView()
		} else {
			m.searchBarView()
			m.chatView()
			m.approvalCardsView()
		}
		m.composerView()
	})
}

// mainTabActive is the file or diff tab the conversation column is showing,
// or nil when the conversation itself is active.
func (m *Model) mainTabActive() *app.Tab {
	if m.mainTab == "" || m.S == nil {
		return nil
	}
	tab := m.S.Panel.TabByID(m.mainTab)
	if tab == nil || !isFileTab(*tab) {
		return nil
	}
	return tab
}

// mainTabBodyView declares the open file preview or diff in place of the
// message list (the Web UI keeps these in the conversation column).
func (m *Model) mainTabBodyView() {
	tab := m.mainTabActive()
	if tab == nil {
		return
	}
	m.ensureTabLoaded(tab)
	vui.Column().FillWidth().Grow(1).Children(func() {
		switch tab.Kind {
		case app.TabKindView:
			m.filePreviewView()
		case app.TabKindDiff:
			m.panelDiffView()
		}
	})
}

// isFileTab reports whether a tab is a closable file or diff tab rather than
// one of the right panel's fixed tabs.
func isFileTab(tab app.Tab) bool {
	return tab.Kind == app.TabKindView || tab.Kind == app.TabKindDiff
}

// topBarView is the first row of #topbar in public/index.html: the 12px top
// air, the 22px conversation title line (row 34) and the two window icon
// actions (设置, 右栏开关) that stay pinned to the window's top right. The
// right panel begins under this row — margin-top: topbar-h - convo-tabs-h in
// style.css — so its tab row lines up with the conversation tab strip below.
func (m *Model) topBarView() {
	vui.Row().FillWidth().Height(34).PadTop(12).PadLeft(20).PadRight(9).Items(vui.Center).Gap(2).Children(func() {
		vui.Text(m.S.CurrentTitle()).Weight(gfx.WeightSemibold).FontSize(14).Grow(1).Ellipsis()
		if iconButtonSized("设置", Settings, 30).Clicked() {
			m.openSettings()
		}
		if iconButtonSized("右栏开关", PanelRight, 30).Clicked() {
			_ = m.S.ToggleRightPanel()
		}
	})
}

// tabStripRow is the second #topbar row: the 30px tab strip (会话 plus open
// file tabs) with 6px air above and below (row 42) and the hairline under it.
// It belongs to the conversation column so the right panel's own tab row sits
// beside it at the same height.
func (m *Model) tabStripRow() {
	t := vui.PageTheme()
	vui.Column().FillWidth().Shrink(0).Children(func() {
		vui.Row().FillWidth().Height(42).PadTop(6).PadLeft(20).Gap(2).Children(func() {
			m.tabStripView()
		})
		vui.Row().FillWidth().Height(1).Background(t.Border)
	})
}

// tabStripView is the conversation area's tab row: 会话 plus a closable tab for
// every open file preview or diff.
func (m *Model) tabStripView() {
	m.chatTabButton()
	for i := range m.S.Panel.Tabs {
		tab := m.S.Panel.Tabs[i]
		if !isFileTab(tab) {
			continue
		}
		vui.KeyInt(i)
		m.fileTabButton(tab)
	}
}

// chatTabButton is the 会话 tab: active while the message list is showing.
func (m *Model) chatTabButton() {
	t := vui.PageTheme()
	active := m.mainTabActive() == nil
	fg := t.MutedForeground
	line := gfx.Color{}
	if active {
		fg = t.Foreground
		line = t.Primary
	}
	tab := vui.Column().Height(30).Shrink(0).Hit(vui.ID(), "会话").Tooltip("会话").Children(func() {
		vui.Row().Height(27).Items(vui.Center).PadX(10).Gap(5).Children(func() {
			vui.Text("会话").FontSize(12.5).Color(fg)
			if n := m.turnCountText(); n != "" {
				vui.Text(n).FontSize(11).Color(t.MutedForeground)
			}
		})
		tabUnderline(line)
	})
	if tab.Clicked() {
		m.mainTab = ""
	}
}

// fileTabButton is one open file/diff tab: click to show it in the conversation
// column, click its ✕ or middle-click to close it.
func (m *Model) fileTabButton(tab app.Tab) {
	t := vui.PageTheme()
	active := m.mainTab == tab.ID
	fg := t.MutedForeground
	line := gfx.Color{}
	if active {
		fg = t.Foreground
		line = t.Primary
	}
	col := vui.Column().Height(30).Shrink(0).Hit(vui.ID(), tab.Title).Tooltip(tab.Path).Children(func() {
		vui.Row().Height(27).Items(vui.Center).PadLeft(10).PadRight(3).Gap(2).Children(func() {
			vui.Text(tab.Title).FontSize(12.5).Color(fg).MaxWidth(170).Ellipsis()
			if iconButton("关闭 "+tab.Title, X).Clicked() {
				vui.After(func() { m.closeMainTab(tab.ID) })
			}
		})
		tabUnderline(line)
	})
	if col.Clicked() {
		m.mainTab = tab.ID
	}
	if col.Shortcut(0, "mouse_middle") {
		vui.After(func() { m.closeMainTab(tab.ID) })
	}
}

// tabUnderline is the 3px indicator line at the bottom of a tab: accent when
// the tab is active, transparent otherwise so the row height never moves.
func tabUnderline(c gfx.Color) {
	vui.Row().Height(3).FillWidth().PadX(8).Children(func() {
		vui.Row().FillWidth().Height(3).Background(c)
	})
}

// turnCountText is the count beside 会话: the loaded turns with a trailing +
// when older pages exist (turnCountText in public/threadpage.js).
func (m *Model) turnCountText() string {
	cur := m.S.Current
	if cur == nil || len(cur.Turns) == 0 {
		return ""
	}
	n := strconv.Itoa(len(cur.Turns))
	if cur.HasEarlier {
		n += "+"
	}
	return n
}

// closeMainTab closes a file/diff tab and moves the conversation column to the
// neighbour (the next tab first, else the previous, else back to the
// conversation), the rule convoTabAfterClose uses in public/convo-tabs.js.
func (m *Model) closeMainTab(id string) {
	index := -1
	for i := range m.S.Panel.Tabs {
		if m.S.Panel.Tabs[i].ID == id {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	m.S.Panel.CloseTab(id)
	if m.mainTab != id {
		return
	}
	remaining := m.S.Panel.Tabs
	switch {
	case index < len(remaining) && isFileTab(remaining[index]):
		m.mainTab = remaining[index].ID
	case index-1 >= 0 && index-1 < len(remaining) && isFileTab(remaining[index-1]):
		m.mainTab = remaining[index-1].ID
	default:
		m.mainTab = ""
	}
}

// mainColumnWidth is the width of the conversation column, where file and diff
// tabs are rendered: the window minus the sidebar and, when open, the right
// panel and its divider.
func (m *Model) mainColumnWidth() float32 {
	w := float32(vui.PageBounds().Width)
	if m.S.Local != nil && m.S.Local.SidebarCollapsed {
		w -= 44
	} else {
		w -= m.sideWidth()
	}
	if m.S.Panel.Open {
		w -= m.rightWidth() + rightDividerWidth
	}
	if w < 200 {
		w = 200
	}
	return w
}

// connLabel is the daemon connection state in words.
func (m *Model) connLabel() string {
	switch m.S.Conn {
	case app.ConnConnected:
		return "已连接"
	case app.ConnDisconnected:
		return "已断开"
	default:
		return "连接中"
	}
}

// bannerView is the error strip above the conversation: the message, a retry
// when the failed action has one, and a way to dismiss it.
func (m *Model) bannerView() {
	b := m.S.Banner
	if b == nil {
		return
	}
	t := vui.PageTheme()
	vui.Row().FillWidth().PadX(12).PadY(6).Gap(8).Background(t.Danger).Children(func() {
		vui.Text(b.Message).Color(t.DangerForeground).Grow(1)
		if b.Retry != nil {
			if vui.Button("重试").Small().Clicked() {
				_ = m.S.RetryBanner(m.Context())
			}
		}
		if vui.Button("关闭").Small().Clicked() {
			m.S.ClearBanner()
		}
	})
}
