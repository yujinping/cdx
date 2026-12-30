package ui

import (
	"math"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/platform"
)

// The pane dividers draw the Web UI's own geometry: the pane's 1px border is
// the line, and the pointer's grab strip is the transparent 7px .resizer
// centred on it (.side-resizer{right:-4px}, .fp-resizer{left:-4px}). Viva's
// Splitter cannot be used here because its paint hard-codes a 3px ring on hover
// and a 3px primary bar while pressed (R-59, R-60).
const (
	// dividerWidth is the room the divider takes in layout: the hairline.
	dividerWidth = 1
	// dividerGrab is how far the pointer strip reaches past the hairline on
	// each side: 7px in all, as the Web UI's .resizer.
	dividerGrab = 3
	// minConversationWidth is the least room the conversation column keeps
	// when the window is too narrow for the saved pane widths; the saved
	// widths come back when the window grows (R-61, R-62).
	minConversationWidth = 420
)

// dividerState is a divider's drag bookkeeping between frames.
type dividerState struct {
	dragging bool
	startX   float32
	startW   float32
}

// dividerSpec describes one pane divider: the hairline it paints, the way a
// drag changes its pane's width, and the limits and actions it keeps.
type dividerSpec struct {
	label string
	line  gfx.Color
	// sign turns a horizontal drag into a width change: +1 for the sidebar
	// (dragging right widens it), -1 for the right panel (dragging left
	// widens it).
	sign float32
	lo   float32
	// width is the pane's displayed width now; it is what a drag starts from.
	width func() float32
	// max is the widest the pane may be shown with the room the window has.
	max   func() float32
	set   func(float32)
	reset func()
}

// clampPaneWidth rounds a dragged width and keeps it inside the pane's limits.
func clampPaneWidth(w, lo, hi float32) float32 {
	w = float32(math.Round(float64(w)))
	if hi < lo {
		hi = lo
	}
	if w > hi {
		w = hi
	}
	if w < lo {
		w = lo
	}
	return w
}

// paneDivider declares one pane divider: a 1px hairline that stays one pixel
// and one colour at rest, under the pointer and while dragged — the Web UI's
// .resizer paints nothing and only the pane's own border shows. It keeps the
// drag, the double-click reset, the arrow keys (±16) and Home, the focus ring
// and the slider semantics the Splitter had.
func (m *Model) paneDivider(st *dividerState, spec dividerSpec) vui.Box {
	id := vui.ID()
	box := vui.Row().Width(dividerWidth).FillHeight().Shrink(0).
		HitWith(id, spec.label, gfx.HitOptions{Role: gfx.RoleSlider, Cursor: gfx.PointerCursorResizeHorizontal}).
		HitOutset(0, dividerGrab, 0, dividerGrab)
	if box.Shortcut(0, "left") {
		spec.set(clampPaneWidth(spec.width()-16*spec.sign, spec.lo, spec.max()))
	}
	if box.Shortcut(0, "right") {
		spec.set(clampPaneWidth(spec.width()+16*spec.sign, spec.lo, spec.max()))
	}
	if box.Shortcut(0, "home") {
		spec.reset()
	}
	return box.Draw(func(d *vui.DrawContext) {
		canvas := d.Canvas
		if ev, ok := canvas.PointerOn(id); ok {
			switch {
			case ev.Kind == gfx.PointerDown && ev.Button <= gfx.PointerButtonPrimary:
				if ev.DoubleClick() {
					st.dragging = false
					spec.reset()
				} else {
					st.dragging, st.startX, st.startW = true, ev.X, spec.width()
				}
				canvas.Consume()
			case ev.Kind == gfx.PointerMove && st.dragging:
				w := st.startW + (ev.X-st.startX)*spec.sign
				spec.set(clampPaneWidth(w, spec.lo, spec.max()))
				canvas.Consume()
			case ev.Kind == gfx.PointerUp && st.dragging:
				st.dragging = false
				canvas.Consume()
			}
		}
		// :focus-visible: the same 50% ring the Splitter paints, around the
		// hairline, and only when the keyboard put the focus here.
		if canvas.FocusVisible() == id {
			ring := d.Theme.Ring
			ring.Alpha *= 0.5
			canvas.Rounded(gfx.Rect{X: d.Rect.X - 1, Y: d.Rect.Y - 1, Width: d.Rect.Width + 2, Height: d.Rect.Height + 2}, 2, ring)
		}
		canvas.Fill(d.Rect, d.Fade(spec.line))
	})
}

// paneDisplayWidths returns the sidebar's and the right panel's displayed
// widths for the room the window has now. The saved widths are the user's
// choice and are not touched: when the window is too narrow the panes give up
// room to keep the conversation 420px, and get it back when the window grows
// (R-62). A pane never goes below its own minimum, even if that leaves the
// conversation less than 420 (R-61).
func (m *Model) paneDisplayWidths() (side, right float32) {
	side, right = m.sideWidth(), m.rightWidth()
	room := m.pageWidth() - dividerWidth - minConversationWidth
	if !m.rightDocked() {
		if side > room {
			side = room
		}
		if side < platform.MinSidebarWidth {
			side = platform.MinSidebarWidth
		}
		return side, right
	}
	// Two dividers: sidebar | 1 | conversation | 1 | right panel.
	room -= dividerWidth
	if side+right > room {
		// The right panel gives up room first, then the sidebar.
		right = room - side
		if right < platform.MinRightPanelWidth {
			right = platform.MinRightPanelWidth
			side = room - right
		}
	}
	if side < platform.MinSidebarWidth {
		side = platform.MinSidebarWidth
	}
	if right < platform.MinRightPanelWidth {
		right = platform.MinRightPanelWidth
	}
	return side, right
}

func (m *Model) sideDisplayWidth() float32 {
	side, _ := m.paneDisplayWidths()
	return side
}

func (m *Model) rightDisplayWidth() float32 {
	_, right := m.paneDisplayWidths()
	return right
}

// sideMaxWidth is the widest the sidebar may be dragged to: what is left of
// the window after the hairline, the conversation's 420px and, when the right
// panel is docked, the panel and its hairline.
func (m *Model) sideMaxWidth() float32 {
	w := m.pageWidth() - dividerWidth - minConversationWidth
	if m.rightDocked() {
		w -= m.rightDisplayWidth() + dividerWidth
	}
	return w
}

// rightMaxWidth is the widest the right panel may be dragged to.
func (m *Model) rightMaxWidth() float32 {
	return m.pageWidth() - m.sideDisplayWidth() - 2*dividerWidth - minConversationWidth
}

// rightDocked reports whether the right panel sits beside the conversation.
func (m *Model) rightDocked() bool {
	return m.S != nil && m.S.Panel.Open
}

// pageWidth is the window's width as the page lays out.
func (m *Model) pageWidth() float32 {
	return m.pageW
}
