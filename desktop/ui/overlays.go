package ui

import (
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/command"
)

// overlaysView declares everything that floats above the three-pane shell.
// The full settings panel, approval cards, image preview and diagnostics body
// arrive with the overlays task; the palette and search work already.
func (m *Model) overlaysView() {
	m.paletteModal()
	m.searchBar()
	m.settingsModal()
	m.diagModal()
}

// paletteModal is the Cmd+K thread switcher.
func (m *Model) paletteModal() {
	vui.Modal(&m.paletteOpen, "切换会话", vui.ModalSpec{Width: 560}, func() {
		command.View("Command", &m.palette).Height(320)
	}, nil)
}

// searchBar is the in-conversation search (Cmd+F).
func (m *Model) searchBar() {
	if !m.searchOpen {
		return
	}
	t := vui.PageTheme()
	vui.Row().FillWidth().PadX(12).PadY(6).Gap(8).Background(t.Card).Children(func() {
		field := vui.TextField(&m.S.Search.Query, "会话内搜索", "搜索当前会话…").Grow(1)
		if field.Changed() || field.Submitted() {
			_ = m.S.SearchThread(m.Context(), m.S.Search.Query)
		}
		if vui.Button("关闭搜索").Small().Clicked() {
			m.toggleSearch()
		}
	})
}

// openSettings shows the settings panel.
func (m *Model) openSettings() {
	m.settingsOpen = true
	_ = m.S.LoadSettings(m.Context())
}

func (m *Model) settingsModal() {
	vui.Modal(&m.settingsOpen, "设置", vui.ModalSpec{Width: 640}, func() {
		vui.Text("设置面板")
	}, nil)
}

// openDiag shows runtime diagnostics.
func (m *Model) openDiag() {
	m.diagOpen = true
	_ = m.S.LoadDiag(m.Context())
}

func (m *Model) diagModal() {
	vui.Modal(&m.diagOpen, "诊断", vui.ModalSpec{Width: 560}, func() {
		if m.S.Diag == nil {
			vui.Text("加载中…")
			return
		}
		vui.Text("诊断数据已加载")
	}, nil)
}
