package ui

import (
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/imagepreview"

	"github.com/yujinping/cdx/desktop/app"
)

// overlaysView declares everything that floats above the three-pane shell.
func (m *Model) overlaysView() {
	m.paletteModal()
	m.settingsModal()
	m.diagModal()
	m.sidebarOverlays()
	m.imagePreviewView()
}

// paletteModal is the Cmd+K thread switcher. The query is a real TextField so
// the modal's first control is the filter itself; Enter opens the highlighted
// thread and Escape closes the modal through the shared Modal behavior.
func (m *Model) paletteModal() {
	vui.Modal(&m.paletteOpen, "切换会话", vui.ModalSpec{Width: 560, Height: 430}, func() {
		vui.Column().FillWidth().Height(320).Gap(6).Children(func() {
			field := vui.TextField(&m.paletteQuery, "Command", "搜索会话…").OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				switch event.Key {
				case gfx.KeyDown:
					m.movePaletteSelection(1)
					return gfx.EventResult{Handled: true, Repaint: true}
				case gfx.KeyUp:
					m.movePaletteSelection(-1)
					return gfx.EventResult{Handled: true, Repaint: true}
				case gfx.KeyEnter:
					m.choosePaletteSelected()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			if field.Changed() {
				m.paletteSelected = 0
				m.fillPalette(m.paletteQuery)
			}
			if len(m.paletteThreads) == 0 {
				vui.Text("没有匹配的会话").Muted()
				return
			}
			for i := range m.paletteThreads {
				vui.KeyInt(i)
				thread := m.paletteThreads[i]
				button := vui.Button(app.ThreadLabel(thread)).Ghost().Small().FillWidth()
				if i == m.paletteSelected {
					button = button.Secondary()
				}
				if button.Clicked() {
					m.choosePalette(i)
				}
			}
		})
	}, nil)
}

// imagePreviewView keeps the imagepreview control's own modal alive. The
// component owns Escape/close and remembers zoom and pan in its Preview.
func (m *Model) imagePreviewView() {
	if m.viewer.preview == nil || !m.viewer.preview.IsOpen() {
		return
	}
	m.viewer.preview.View(imagepreview.Spec{
		Bitmap: m.viewer.bitmap,
		Title:  m.viewer.title,
		Width:  640,
		Height: 420,
	})
}
