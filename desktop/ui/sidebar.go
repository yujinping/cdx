package ui

import (
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/platform"
)

// sidebarView declares the left column: a narrow rail when collapsed, the
// thread list otherwise. The workspace tree, search and view options are added
// here by the sidebar task; this is the layout and the width persistence.
func (m *Model) sidebarView() {
	t := vui.PageTheme()
	if m.S.Local != nil && m.S.Local.SidebarCollapsed {
		vui.Column().Width(44).FillHeight().Background(t.Muted).Pad(6).Gap(6).Children(func() {
			vui.Text("侧栏").Muted().FontSize(11)
			if vui.Button("展开侧栏").Small().Clicked() {
				_ = m.S.ToggleSidebar()
			}
		})
		return
	}

	// A drag leaves the new width in Pos. The same Pos also moves when the
	// window gets too narrow (the splitter clamps it), so only a change inside
	// the same span is taken as the user's choice and persisted.
	if m.sideSplit.Span > 0 {
		if m.sideSplit.Span == m.sideSpan && m.sideSplit.Pos != m.sideWidth() {
			_ = m.S.SetSidebarWidth(m.sideSplit.Pos)
		}
		m.sideSpan = m.sideSplit.Span
	}
	m.sideSplit.Pos = m.sideWidth()

	vui.Column().Width(m.sideSplit.Pos).FillHeight().Background(t.Muted).Pad(10).Gap(8).Children(func() {
		vui.Text("侧栏").Bold()
	})
	vui.Splitter(&m.sideSplit).Mins(platform.MinSidebarWidth, 420).Label("调整侧栏宽度")
}

// sidebarState is the sidebar's widget state (list scroll, search box).
type sidebarState struct{}
