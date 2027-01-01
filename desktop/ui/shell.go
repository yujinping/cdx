package ui

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
)

// page is the root of the Viva page. Viva runs it on every frame: it declares
// the whole window from the model, and nothing declared here is kept past the
// frame.
func (m *Model) page() {
	// A NativeView is declared by each paint. A paint that stops declaring a
	// WebView that was showing (panel closed, another tab) detaches it: showing
	// it again must cover the re-attach with the loading surface.
	showing := m.md.viewID != 0 && m.md.declared == m.md.viewID
	if m.md.showing && !showing {
		m.md.detached = true
	}
	m.md.showing = showing
	// Clear last frame's declaration so leaving the preview hides it immediately.
	m.md.declared = 0
	if w := vui.PageBounds().Width; w > 0 {
		m.pageW = w
	}
	// The 变更 tab vanishes when its setting is turned off; a conversation
	// column still pointing at it falls back to the conversation.
	if m.mainTab != "" && m.mainTabActive() == nil {
		m.mainTab = ""
	}
	m.shortcuts()
	// The /export slash command asks for the open conversation to be saved as
	// Markdown; there is no menu for it, so the page consumes the request.
	if m.S != nil && m.S.ExportRequested {
		m.S.ExportRequested = false
		m.exportThreadMarkdown(m.S.CurrentID)
	}
	platform.SetWindowBackground(mdColorHex(vui.PageTheme().Background))

	vui.Row().Fill().Background(vui.PageTheme().Background).Children(func() {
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

// conversationColumn is the middle pane. It takes whatever room the sidebar
// and the right panel (when docked) leave. It shows the message stream, or
// the file/diff tab selected in the tab strip, and the composer below both.
func (m *Model) conversationColumn() {
	col := vui.Column().FillHeight().Shrink(0).Width(0).Grow(1)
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

// mainTabActive is the tab the conversation column is showing: 变更 (while its
// tab exists), a file or diff preview, or nil when the conversation itself is
// active.
func (m *Model) mainTabActive() *app.Tab {
	if m.mainTab == "" || m.S == nil {
		return nil
	}
	tab := m.S.Panel.TabByID(m.mainTab)
	if tab == nil {
		return nil
	}
	if tab.Kind != app.TabKindChanges && !isFileTab(*tab) {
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
		case app.TabKindChanges:
			m.changesView()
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

// tabStripView is the conversation area's tab row: 会话, 变更 (when its setting
// is on), then a closable tab for every open file preview or diff.
func (m *Model) tabStripView() {
	m.chatTabButton()
	m.changesTabButton()
	for i := range m.S.Panel.Tabs {
		tab := m.S.Panel.Tabs[i]
		if !isFileTab(tab) {
			continue
		}
		vui.KeyInt(i)
		m.fileTabButton(tab)
	}
}

// changesTabButton is the fixed 变更 tab right of 会话: it shows the workspace
// changes view in the conversation column (moved out of the right panel by the
// 2026-12-30 spec). It exists only while the setting has added the changes tab
// and, like 会话, it cannot be closed.
func (m *Model) changesTabButton() {
	tab := m.S.Panel.TabByID(app.TabChanges)
	if tab == nil {
		return
	}
	// Load the changes once so the tab can show its count before it is opened.
	m.ensureTabLoaded(tab)

	t := vui.PageTheme()
	active := false
	if cur := m.mainTabActive(); cur != nil {
		active = cur.Kind == app.TabKindChanges
	}
	fg := t.MutedForeground
	line := gfx.Color{}
	if active {
		fg = t.Foreground
		line = t.Primary
	}
	btn := vui.Column().Height(30).Shrink(0).Hit(vui.ID(), "变更").Tooltip("变更").Children(func() {
		vui.Row().Height(27).Items(vui.Center).PadX(10).Gap(5).Children(func() {
			vui.Text("变更").FontSize(12.5).Color(fg)
			if n := m.changeCountText(); n != "" {
				vui.Text(n).FontSize(11).Color(t.MutedForeground)
			}
		})
		tabUnderline(line)
	})
	if btn.Clicked() {
		m.mainTab = app.TabChanges
	}
}

// changeCountText is the change count beside 变更: the loaded workspace total,
// empty until the git status has arrived.
func (m *Model) changeCountText() string {
	c := m.S.Panel.Changes
	if c.Data == nil || c.Data.Counts.Total <= 0 {
		return ""
	}
	return strconv.Itoa(c.Data.Counts.Total)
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
		m.requestMainTab(&tab)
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
	if id == app.TabKindView+":"+m.S.Panel.View.Path && m.sourceBufferDirty() {
		m.askFilePrompt(filePromptClose, "", id, "")
		return
	}
	m.closeMainTabNow(id)
}

func (m *Model) closeMainTabNow(id string) {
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
	w := m.pageWidth()
	if m.S.Local != nil && m.S.Local.SidebarCollapsed {
		w -= sidebarRailWidth
	} else {
		w -= m.sideDisplayWidth() + dividerWidth
	}
	if m.rightDocked() {
		w -= m.rightDisplayWidth() + dividerWidth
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
