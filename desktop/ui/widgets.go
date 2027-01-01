package ui

import (
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
)

// iconButton is a borderless square icon button with an accessible name: the
// building block of the top bar, the sidebar brand row and the panel toolbar
// (public/style.css .mini). Height 26 matches the Web icon boxes; the ink is
// --muted and rises to --text on hover, as .mini:hover does.
func iconButton(label string, icon gfx.Icon) vui.Box {
	return iconButtonSized(label, icon, 26)
}

// iconButtonSized is iconButton at another square size: the Web UI's 26px
// sidebar rail buttons (.ws-head-acts .icon-btn) against the 30px window
// buttons in the top bar (#btn-settings, #btn-files).
func iconButtonSized(label string, icon gfx.Icon, size float32) vui.Box {
	t := vui.PageTheme()
	return vui.Button("").Icon(icon).IconOnly().Ghost().Height(size).Width(size).Label(label).Tooltip(label).
		Color(t.MutedForeground).Hover(vui.Look{}.Color(t.Foreground)).Transition()
}

// sidebarHeadIconButton is the workspace header's compact action button. It is
// deliberately separate from iconButtonSized: the top bar and panel actions
// have their own Web radii and open treatments.
func (m *Model) sidebarHeadIconButton(label string, icon gfx.Icon, open bool) vui.Box {
	t := vui.PageTheme()
	foreground := m.muted2()
	if open {
		foreground = t.Foreground
	}
	btn := vui.Button("").Icon(icon).IconOnly().Ghost().Height(26).Width(26).Radius(6).
		Label(label).Tooltip(label).Color(foreground).
		Hover(vui.Look{}.Color(t.Foreground).Background(m.panel2())).Transition()
	if open {
		btn = btn.Background(m.panel2())
	}
	return btn
}

// sidebarBg is the sidebar's fill: --panel in the dark palette and #fbfcfd in
// the light one (public/style.css light #sidebar), which is not the theme's
// white card.
func (m *Model) sidebarBg() gfx.Color {
	if m.Dark() {
		return vui.PageTheme().Card
	}
	return gfx.RGB24(0xfbfcfd)
}

// panelBg is the Web UI's --panel surface: file preview chrome and rendered
// content sit on this layer rather than on the app background.
func (m *Model) panelBg() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0x33333b)
	}
	return gfx.RGB24(0xffffff)
}

// codeBg is the background Web CodeMirror paints behind a file preview. The
// light palette overrides --code-bg with this slightly brighter surface.
func (m *Model) codeBg() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0x35353d)
	}
	return gfx.RGB24(0xfbfcfd)
}

// The design tokens of public/style.css that gfx.Theme does not carry. Each
// follows the light/dark pair of the Web sheet: --muted-2, --text-dim,
// --border-soft, --panel-2 and the active-row pair (--row-active and
// --row-active-border).
func (m *Model) muted2() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0x6b6b75)
	}
	return gfx.RGB24(0xa1a1aa)
}

func (m *Model) textDim() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0xc9c9cf)
	}
	return gfx.RGB24(0x3f3f46)
}

func (m *Model) borderSoft() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0x43434d)
	}
	return gfx.RGB24(0xededf0)
}

func (m *Model) panel2() gfx.Color {
	if m.Dark() {
		return gfx.RGB24(0x393942)
	}
	return gfx.RGB24(0xf4f4f5)
}

type filePreviewColors struct {
	panel      gfx.Color
	code       gfx.Color
	lineNumber gfx.Color
	text       gfx.Color
	selection  gfx.Color
}

func (m *Model) filePreviewColors() filePreviewColors {
	return filePreviewColors{
		panel:      m.panelBg(),
		code:       m.codeBg(),
		lineNumber: m.muted2(),
		text:       m.textDim(),
		selection:  m.theme.Selection,
	}
}

func (m *Model) rowActive() gfx.Color {
	if m.Dark() {
		return gfx.RGBA(255, 255, 255, 0.045)
	}
	return gfx.RGB24(0xeceff3)
}

func (m *Model) rowActiveBorder() gfx.Color {
	if m.Dark() {
		return gfx.Color{}
	}
	return gfx.RGB24(0xd5dbe2)
}

// tint is c with a replaced alpha: the translucent accent fills the Web UI
// uses for chips and the connected badge (--accent-dim).
func tint(c gfx.Color, alpha float32) gfx.Color {
	c.Alpha = alpha
	return c
}

// underlineTab is a tab drawn in the Web UI's style (a text label with a 3px
// accent line under the active one) on top of Viva's TabBase, which keeps the
// tab role, the focus order and the click that writes *value.
func underlineTab[T comparable](value *T, tab T, label string) vui.Box {
	t := vui.PageTheme()
	active := *value == tab
	fg := t.MutedForeground
	line := gfx.Color{}
	if active {
		fg = t.Foreground
		line = t.Primary
	}
	col := vui.TabBase(value, tab, label).Column().Height(32).Shrink(0)
	col.Children(func() {
		vui.Row().Height(29).Items(vui.Center).Justify(vui.Center).PadX(12).Children(func() {
			vui.Text(label).FontSize(13).Color(fg)
		})
		vui.Row().Height(3).FillWidth().Children(func() {
			vui.Row().FillWidth().Height(3).Background(line)
		})
	})
	return col
}

// pickerButton is a composer dropdown trigger, the Web UI's .dd-trigger: an
// optional leading icon, the label, then the chevron. The label stays the
// button's accessible name so hit tests still address the control.
func pickerButton(label string, icon gfx.Icon) vui.Box {
	return pickerButtonColored(label, icon, gfx.Color{})
}

// pickerButtonColored is pickerButton with an explicit ink colour (the Web
// UI's .dd.danger .dd-trigger); a zero colour keeps the muted default.
func pickerButtonColored(label string, icon gfx.Icon, fg gfx.Color) vui.Box {
	t := vui.PageTheme()
	if fg == (gfx.Color{}) {
		fg = t.MutedForeground
	}
	btn := vui.Button(label).Ghost().Height(28).PadLeft(8).PadRight(6).Gap(4)
	btn.Children(func() {
		if icon.HasContent() {
			vui.Icon(icon).Width(14).Height(14).Color(fg)
		}
		vui.Text(label).FontSize(13).Weight(gfx.WeightMedium).Color(fg).Ellipsis()
		vui.Icon(ChevronDown).Width(12).Height(12).Color(fg)
	})
	return btn
}

// pickerIconButton is the icon-only composer picker (the Web UI's
// #dd-perm .dd-trigger on narrow screens): the glyph and the chevron without a
// visible label. label stays the button's accessible name and hit label.
// The chevron keeps the Web .dd-chev muted-2 so a danger trigger's glyph is
// red without painting its caret red too.
func (m *Model) pickerIconButton(label string, icon gfx.Icon, fg gfx.Color) vui.Box {
	t := vui.PageTheme()
	if fg == (gfx.Color{}) {
		fg = t.MutedForeground
	}
	btn := vui.Button(label).Ghost().Height(28).PadLeft(8).PadRight(4).Gap(4)
	btn.Children(func() {
		if icon.HasContent() {
			vui.Icon(icon).Width(14).Height(14).Color(fg)
		}
		vui.Icon(ChevronDown).Width(12).Height(12).Color(m.muted2())
	})
	return btn
}

// cmdBg is the fill of the approval card's command line (.approval .cmd-line):
// a translucent black in the dark theme, #f2f5f8 in the light one.
func (m *Model) cmdBg() gfx.Color {
	if m.Dark() {
		return gfx.RGBA(0, 0, 0, 0.35)
	}
	return gfx.RGB24(0xf2f5f8)
}
