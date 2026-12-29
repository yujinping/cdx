package ui

import (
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

	vui.Column().Fill().Children(func() {
		m.topBarView()
		m.bannerView()
		vui.Row().FillWidth().Grow(1).Children(func() {
			m.sidebarView()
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
// the panel takes the rest.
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
		m.searchBarView()
		m.chatView()
		m.approvalCardsView()
		m.composerView()
	})
}

// topBarView is the window toolbar: the product name, the conversation title,
// the connection state and the switches for everything the window can show.
func (m *Model) topBarView() {
	t := vui.PageTheme()
	vui.Row().FillWidth().Height(44).PadX(10).Gap(6).Background(t.Background).Children(func() {
		vui.Text("CDX").Bold().FontSize(15)
		vui.Text(m.S.CurrentTitle()).Color(t.MutedForeground).Ellipsis().Grow(1)
		vui.Badge(m.connLabel())
		if vui.Button("新对话").Small().Clicked() {
			m.newThread()
		}
		if vui.Button("主题").Small().Clicked() {
			m.ToggleTheme()
		}
		if vui.Button("侧栏开关").Small().Clicked() {
			_ = m.S.ToggleSidebar()
		}
		if vui.Button("搜索").Small().Clicked() {
			m.toggleSearch()
		}
		if vui.Button("命令面板").Small().Clicked() {
			m.togglePalette()
		}
		if vui.Button("右栏开关").Small().Clicked() {
			_ = m.S.ToggleRightPanel()
		}
		if vui.Button("设置").Small().Clicked() {
			m.openSettings()
		}
		if vui.Button("诊断").Small().Clicked() {
			m.openDiag()
		}
	})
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
