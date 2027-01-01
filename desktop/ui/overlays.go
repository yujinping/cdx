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
	m.fileSearchModal()
	m.settingsModal()
	m.diagModal()
	m.sidebarOverlays()
	m.imagePreviewView()
	m.filePromptModal()
}

// paletteModal is the Cmd+K thread switcher. The query is a real TextField so
// the filter takes the keyboard; Enter opens the highlighted thread and Escape
// closes the layer.
//
// It is an application Overlay rather than vui.Modal because the Web UI's
// #quick-switch is not a titled dialog: no heading, no close button, 12vh from
// the top edge rather than centered, a 620px panel over a dimmed window, and a
// press on the dimmed area closes it. Viva's Dialog always draws a title row,
// so the layer is declared here with the backdrop, the placement and the keys.
func (m *Model) paletteModal() {
	if !m.paletteOpen {
		return
	}
	t := vui.PageTheme()
	bounds := vui.PageBounds()
	// #quick-switch: padding 12vh 20px 20px, .quick-switch-panel width min(620px, 100%).
	top := bounds.Height * 0.12
	side := (bounds.Width - 620) / 2
	if side < 20 {
		side = 20
	}
	maxList := bounds.Height * 0.52
	if maxList > 420 {
		maxList = 420
	}

	vui.Overlay(vui.OverlaySpec{Band: vui.LayerPaneChrome, Bounds: bounds}).Children(func() {
		// The dimmed window: rgba(0,0,0,.32) over everything, a press closes.
		// The panel declared after it wins the hits on its own area.
		backdrop := vui.Row().Fill().Background(gfx.RGBA(0, 0, 0, 0.32)).Hit(vui.ID(), "快速切换遮罩")
		if backdrop.Clicked() {
			m.paletteOpen = false
		}
		// .quick-switch-panel: 10px padding, 8px gap, 14px radius, 620px wide.
		vui.Column().Absolute().Top(top).Left(side).Right(side).Gap(8).Pad(10).
			Background(t.Card).Border(1, t.Border).Radius(14).Shadow(gfx.ShadowLG).Children(func() {
			field := vui.TextField(&m.paletteQuery, "切换会话", "输入标题或路径快速切换会话…").
				Height(42).FontSize(14).AutoFocus().
				OnKey(func(event gfx.KeyEvent) gfx.EventResult {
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
					case gfx.KeyEscape:
						m.paletteOpen = false
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
			if field.Changed() {
				m.paletteSelected = 0
				m.fillPalette(m.paletteQuery)
			}
			if len(m.paletteThreads) == 0 {
				vui.Row().FillWidth().PadSides(18, 10, 18, 10).Justify(vui.Center).Children(func() {
					vui.Text("没有匹配的会话").FontSize(12).Color(t.MutedForeground)
				})
				return
			}
			vui.Scroll().FillWidth().MaxHeight(maxList).Children(func() {
				vui.Column().FillWidth().Gap(2).Children(func() {
					for i := range m.paletteThreads {
						vui.KeyInt(i)
						thread := m.paletteThreads[i]
						label := app.ThreadLabel(thread)
						row := vui.Button(label).Ghost().FillWidth().Gap(12).PadSides(8, 10, 8, 10)
						if i == m.paletteSelected {
							row = row.Secondary()
						}
						row.Children(func() {
							vui.Text(label).FontSize(13).Grow(1).Ellipsis()
							if thread.Cwd != "" {
								vui.Text(thread.Cwd).FontSize(11).Color(t.MutedForeground).MaxWidth(260).Ellipsis()
							}
						})
						if row.Clicked() {
							m.choosePalette(i)
						}
					}
				})
			}).PadRight(scrollbarGutter).AlwaysScrollbars()
		})
	})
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
