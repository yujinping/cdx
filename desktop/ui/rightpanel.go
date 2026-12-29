package ui

import (
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/platform"
)

// rightPanelView declares the resizable right column. The tab bar, the file
// tree, the changes list and the file/diff previews arrive with the right
// panel task; this is the pane, its width and the splitter.
func (m *Model) rightPanelView() {
	if !m.S.Panel.Open {
		return
	}
	t := vui.PageTheme()

	// The splitter's Pos is the pane before it (the conversation), while the
	// panel keeps the width the user chose: convert between the two.
	if m.rightSplit.Span > 0 {
		if m.rightSplit.Span == m.rightSpan {
			if w := m.rightSplit.Span - m.rightSplit.Pos; w >= platform.MinRightPanelWidth && w != m.rightWidth() {
				_ = m.S.SetRightPanelWidth(w)
			}
		}
		m.rightSpan = m.rightSplit.Span
		m.rightSplit.Pos = m.rightSplit.Span - m.rightWidth()
	}

	vui.Splitter(&m.rightSplit).Mins(420, platform.MinRightPanelWidth).Label("调整右栏宽度")
	vui.Column().Width(m.rightWidth()).FillHeight().Background(t.Muted).Pad(10).Gap(8).Children(func() {
		vui.Text("右栏").Bold()
	})
}

// panelState is the right panel's widget state (tree, preview, diff).
type panelState struct{}
