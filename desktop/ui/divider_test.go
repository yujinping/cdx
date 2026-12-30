package ui

import (
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/desktop/platform"
)

// dividerHairline finds the 1px vertical line painted at x: the pane's border.
func dividerHairline(s vapp.Snapshot, x float32) (vapp.Primitive, bool) {
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive {
			continue
		}
		if p.Bounds.X == x && p.Bounds.Width == 1 && p.Bounds.Height > 100 {
			return p, true
		}
	}
	return vapp.Primitive{}, false
}

// dividerBand returns the tall rectangles that reach into the few pixels around
// a divider: what a hover or a drag highlight would paint there.
func dividerBand(s vapp.Snapshot, x float32) []vapp.Primitive {
	var out []vapp.Primitive
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive || p.Bounds.Height <= 100 {
			continue
		}
		if p.Bounds.X >= x+5 || p.Bounds.X+p.Bounds.Width <= x-4 {
			continue
		}
		out = append(out, p)
	}
	return out
}

// sameRGB compares two colors without their alpha.
func sameRGB(a, b gfx.Color) bool {
	diff := func(x, y float32) float32 {
		if x > y {
			return x - y
		}
		return y - x
	}
	return diff(a.Red, b.Red) < 0.01 && diff(a.Green, b.Green) < 0.01 && diff(a.Blue, b.Blue) < 0.01
}

// assertHairline checks the divider at x is still the single 1px hairline in
// line, and that nothing 3px wide or blue was painted in its band.
func assertHairline(t *testing.T, s vapp.Snapshot, x float32, line, ring, primary gfx.Color) {
	t.Helper()
	h, ok := dividerHairline(s, x)
	if !ok {
		t.Fatalf("no 1px hairline at x=%v", x)
	}
	if !sameFill(h.Color, line) {
		t.Fatalf("hairline at x=%v is %+v, want %+v", x, h.Color, line)
	}
	for _, p := range dividerBand(s, x) {
		if p.Bounds.Width == 3 {
			t.Fatalf("a 3px bar %+v was painted at the divider x=%v", p.Bounds, x)
		}
		if sameRGB(p.Color, ring) || sameRGB(p.Color, primary) {
			t.Fatalf("a blue highlight %+v (%+v) was painted at the divider x=%v", p.Bounds, p.Color, x)
		}
	}
}

// TestPaneDividersAreOnePixelHairlines: the sidebar's hairline is --border-soft
// and the right panel's is --border, each 1px from top to bottom, each with the
// Web UI's 7px transparent grab strip centred on it (.resizer).
func TestPaneDividersAreOnePixelHairlines(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.Theme = "light"
	m.Local.RightPanelOpen = true
	m.S.Panel.Open = true
	d := openDriver(t, m)
	snap := d.Snapshot()

	side := m.sideWidth()
	left, ok := hitByLabel(snap, "调整侧栏宽度")
	if !ok {
		t.Fatal("the sidebar divider has no hit")
	}
	if left.Bounds.X != side-dividerGrab || left.Bounds.Width != 2*dividerGrab+1 {
		t.Fatalf("sidebar grab strip = %+v, want 7px centred on x=%v", left.Bounds, side)
	}
	h, ok := dividerHairline(snap, side)
	if !ok {
		t.Fatalf("no 1px sidebar hairline at x=%v", side)
	}
	if !sameFill(h.Color, m.borderSoft()) {
		t.Fatalf("sidebar hairline color = %+v, want --border-soft %+v", h.Color, m.borderSoft())
	}
	if h.Bounds.Y != 0 || h.Bounds.Height != float32(snap.Height) {
		t.Fatalf("sidebar hairline = %+v, want the full height", h.Bounds)
	}

	edge := float32(snap.Width) - m.rightWidth() // the panel's left edge
	right, ok := hitByLabel(snap, "调整右栏宽度")
	if !ok {
		t.Fatal("the right divider has no hit")
	}
	if right.Bounds.X != edge-dividerGrab-1 || right.Bounds.Width != 2*dividerGrab+1 {
		t.Fatalf("right grab strip = %+v, want 7px centred on the hairline at x=%v", right.Bounds, edge-1)
	}
	rh, ok := dividerHairline(snap, edge-1)
	if !ok {
		t.Fatalf("no 1px right hairline at x=%v", edge-1)
	}
	if !sameFill(rh.Color, gfx.RGB24(0xe4e4e7)) {
		t.Fatalf("right hairline color = %+v, want --border #e4e4e7", rh.Color)
	}
	if rh.Bounds.Y <= 0 || rh.Bounds.Y+rh.Bounds.Height != float32(snap.Height) {
		t.Fatalf("right hairline = %+v, want the full column height", rh.Bounds)
	}
}

// TestPaneDividerHoverAndDragStayHairline: hovering, pressing and dragging the
// divider never paints the old 3px ring / 3px primary bar — the Web UI only
// changes the cursor.
func TestPaneDividerHoverAndDragStayHairline(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.Theme = "light"
	d := openDriver(t, m)
	snap := d.Snapshot()
	line, ring, primary := m.borderSoft(), m.theme.Ring, m.theme.Primary
	side := m.sideWidth()

	left, ok := hitByLabel(snap, "调整侧栏宽度")
	if !ok {
		t.Fatal("the sidebar divider has no hit")
	}
	cx := left.Bounds.X + left.Bounds.Width/2
	paint := func(stage string) {
		t.Helper()
		if err := d.Paint(); err != nil {
			t.Fatalf("%s: %v", stage, err)
		}
		assertHairline(t, d.Snapshot(), side, line, ring, primary)
	}

	if err := d.Move(cx, 400); err != nil {
		t.Fatalf("hover: %v", err)
	}
	paint("hover")
	if err := d.Press(cx, 400, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("press: %v", err)
	}
	paint("press")
	if err := d.Move(cx+25, 400); err != nil {
		t.Fatalf("drag: %v", err)
	}
	if err := d.Paint(); err != nil {
		t.Fatalf("paint after drag: %v", err)
	}
	moved := m.sideWidth()
	if moved != side+25 {
		t.Fatalf("sidebar width while dragging = %v, want %v", moved, side+25)
	}
	// The pointer has left the strip, but the drag goes on: no line at the old
	// seam, still the hairline at the new one.
	assertHairline(t, d.Snapshot(), moved, line, ring, primary)
	if err := d.Release(cx+25, 400, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := d.Paint(); err != nil {
		t.Fatalf("paint after release: %v", err)
	}
	assertHairline(t, d.Snapshot(), moved, line, ring, primary)
}

// TestSidebarDividerDragResizesAndPersists: dragging the sidebar's grab strip
// sets and saves the width (rounded); past the limits it clamps to 240 and to
// the widest that leaves the conversation 420.
func TestSidebarDividerDragResizesAndPersists(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.Theme = "light"
	d := openDriver(t, m)
	h, ok := hitByLabel(d.Snapshot(), "调整侧栏宽度")
	if !ok {
		t.Fatal("the sidebar divider has no hit")
	}
	// Grab the strip 2px left of the hairline, as the Web UI's resizer lets one.
	x := h.Bounds.X + 1
	if err := d.Press(x, 300, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("press: %v", err)
	}
	if err := d.Move(x+40, 300); err != nil {
		t.Fatalf("move: %v", err)
	}
	if got := m.Local.SidebarWidth; got != 328 {
		t.Fatalf("SidebarWidth after +40 drag = %v, want 328", got)
	}
	if got := m.sideDisplayWidth(); got != 328 {
		t.Fatalf("displayed sidebar width = %v, want 328", got)
	}

	if err := d.Move(x-600, 300); err != nil {
		t.Fatalf("drag past the minimum: %v", err)
	}
	if got := m.Local.SidebarWidth; got != platform.MinSidebarWidth {
		t.Fatalf("SidebarWidth past the minimum = %v, want %v", got, platform.MinSidebarWidth)
	}
	if err := d.Move(x+2000, 300); err != nil {
		t.Fatalf("drag past the maximum: %v", err)
	}
	max := float32(d.Snapshot().Width) - dividerWidth - minConversationWidth
	if got := m.Local.SidebarWidth; got != max {
		t.Fatalf("SidebarWidth past the maximum = %v, want %v", got, max)
	}
	if err := d.Release(x+2000, 300, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("release: %v", err)
	}

	// A window too narrow for the saved width shows less, without saving the
	// clamp; the saved width returns when the window grows again.
	if err := d.Resize(800, 800); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if got, want := m.sideDisplayWidth(), float32(800)-dividerWidth-minConversationWidth; got != want {
		t.Fatalf("displayed sidebar width in an 800px window = %v, want %v", got, want)
	}
	if got := m.Local.SidebarWidth; got != max {
		t.Fatalf("narrow window changed the saved SidebarWidth: %v, want %v", got, max)
	}
	if err := d.Resize(1200, 800); err != nil {
		t.Fatalf("resize back: %v", err)
	}
	if got := m.sideDisplayWidth(); got != max {
		t.Fatalf("displayed sidebar width after growing = %v, want %v", got, max)
	}
}

// TestRightDividerDragResizesPanel: dragging the right divider's strip sets the
// panel width the other way round, keeps the panel's left edge at
// window - width, and clamps to 280 and to what leaves the conversation 420.
func TestRightDividerDragResizesPanel(t *testing.T) {
	m, _ := newTestModel(t)
	m.Local.Theme = "light"
	m.Local.RightPanelOpen = true
	m.S.Panel.Open = true
	d := openDriver(t, m)
	h, ok := hitByLabel(d.Snapshot(), "调整右栏宽度")
	if !ok {
		t.Fatal("the right divider has no hit")
	}
	cx := h.Bounds.X + h.Bounds.Width/2
	if err := d.Press(cx, 300, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("press: %v", err)
	}
	if err := d.Move(cx-30, 300); err != nil {
		t.Fatalf("move: %v", err)
	}
	if got := m.Local.RightPanelWidth; got != 330 {
		t.Fatalf("RightPanelWidth after -30 drag = %v, want 330", got)
	}
	if err := d.Paint(); err != nil {
		t.Fatalf("paint: %v", err)
	}
	snap := d.Snapshot()
	got, _ := hitByLabel(snap, "调整右栏宽度")
	if want := float32(snap.Width) - 330 - 1 - dividerGrab; got.Bounds.X != want {
		t.Fatalf("right divider at %v, want %v (panel left edge %v)", got.Bounds.X, want, float32(snap.Width)-330)
	}

	if err := d.Move(cx-2000, 300); err != nil {
		t.Fatalf("drag past the maximum: %v", err)
	}
	max := float32(snap.Width) - m.sideWidth() - 2*dividerWidth - minConversationWidth
	if got := m.Local.RightPanelWidth; got != max {
		t.Fatalf("RightPanelWidth past the maximum = %v, want %v", got, max)
	}
	if err := d.Move(cx+2000, 300); err != nil {
		t.Fatalf("drag past the minimum: %v", err)
	}
	if got := m.Local.RightPanelWidth; got != platform.MinRightPanelWidth {
		t.Fatalf("RightPanelWidth past the minimum = %v, want %v", got, platform.MinRightPanelWidth)
	}
	if err := d.Release(cx+2000, 300, gfx.PointerButtonPrimary); err != nil {
		t.Fatalf("release: %v", err)
	}
}

// TestPaneDividerDoubleClickResetsWidths: a double click on either divider
// restores its default width (288 for the sidebar, 300 for the right panel).
func TestPaneDividerDoubleClickResetsWidths(t *testing.T) {
	t.Run("sidebar", func(t *testing.T) {
		m, _ := newTestModel(t)
		m.Local.SidebarWidth = 400
		d := openDriver(t, m)
		h, ok := hitByLabel(d.Snapshot(), "调整侧栏宽度")
		if !ok {
			t.Fatal("the sidebar divider has no hit")
		}
		cx := h.Bounds.X + h.Bounds.Width/2
		if err := d.DoubleClick(cx, 300); err != nil {
			t.Fatalf("double click: %v", err)
		}
		if m.Local.SidebarWidth != platform.DefaultSidebarWidth {
			t.Fatalf("SidebarWidth after double click = %v, want %v", m.Local.SidebarWidth, platform.DefaultSidebarWidth)
		}
		if err := d.Paint(); err != nil {
			t.Fatalf("paint: %v", err)
		}
		assertHairline(t, d.Snapshot(), platform.DefaultSidebarWidth, m.borderSoft(), m.theme.Ring, m.theme.Primary)
	})

	t.Run("right panel", func(t *testing.T) {
		m, _ := newTestModel(t)
		m.Local.RightPanelOpen = true
		m.S.Panel.Open = true
		m.Local.RightPanelWidth = 420
		d := openDriver(t, m)
		h, ok := hitByLabel(d.Snapshot(), "调整右栏宽度")
		if !ok {
			t.Fatal("the right divider has no hit")
		}
		cx := h.Bounds.X + h.Bounds.Width/2
		if err := d.DoubleClick(cx, 300); err != nil {
			t.Fatalf("double click: %v", err)
		}
		if m.Local.RightPanelWidth != platform.DefaultRightPanelWidth {
			t.Fatalf("RightPanelWidth after double click = %v, want %v", m.Local.RightPanelWidth, platform.DefaultRightPanelWidth)
		}
	})
}

// focusByTab Tabs until the hit labelled label has the focus.
func focusByTab(t *testing.T, d *vapp.Driver, label string) gfx.Hit {
	t.Helper()
	h, ok := hitByLabel(d.Snapshot(), label)
	if !ok {
		t.Fatalf("hit %q not found", label)
	}
	for i := 0; i < 120; i++ {
		if err := d.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("tab: %v", err)
		}
		if d.Snapshot().Focused == h.ID {
			return h
		}
	}
	t.Fatalf("Tab never reached %q", label)
	return gfx.Hit{}
}

// TestPaneDividerKeyboardSteps: a focused divider moves 16px per arrow key and
// Home restores the default; the direction follows the pane (sidebar: right
// widens, right panel: left widens).
func TestPaneDividerKeyboardSteps(t *testing.T) {
	t.Run("sidebar", func(t *testing.T) {
		m, _ := newTestModel(t)
		d := openDriver(t, m)
		focusByTab(t, d, "调整侧栏宽度")
		if err := d.Key(gfx.KeyRight, 0); err != nil {
			t.Fatalf("right: %v", err)
		}
		if got := m.Local.SidebarWidth; got != 288+16 {
			t.Fatalf("SidebarWidth after → = %v, want 304", got)
		}
		if err := d.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatalf("left: %v", err)
		}
		if got := m.Local.SidebarWidth; got != 288 {
			t.Fatalf("SidebarWidth after ← = %v, want 288", got)
		}
		m.Local.SidebarWidth = 400
		if err := d.Key(gfx.KeyHome, 0); err != nil {
			t.Fatalf("home: %v", err)
		}
		if got := m.Local.SidebarWidth; got != platform.DefaultSidebarWidth {
			t.Fatalf("SidebarWidth after Home = %v, want %v", got, platform.DefaultSidebarWidth)
		}
	})

	t.Run("right panel", func(t *testing.T) {
		m, _ := newTestModel(t)
		m.Local.RightPanelOpen = true
		m.S.Panel.Open = true
		d := openDriver(t, m)
		focusByTab(t, d, "调整右栏宽度")
		if err := d.Key(gfx.KeyLeft, 0); err != nil {
			t.Fatalf("left: %v", err)
		}
		if got := m.Local.RightPanelWidth; got != 300+16 {
			t.Fatalf("RightPanelWidth after ← = %v, want 316", got)
		}
		if err := d.Key(gfx.KeyRight, 0); err != nil {
			t.Fatalf("right: %v", err)
		}
		if got := m.Local.RightPanelWidth; got != 300 {
			t.Fatalf("RightPanelWidth after → = %v, want 300", got)
		}
	})
}

// dividerRing finds the focus ring: the 3px half-transparent rounded rect the
// Splitter painted at the hairline.
func dividerRing(s vapp.Snapshot, x float32, ring gfx.Color) (vapp.Primitive, bool) {
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive || p.Radius <= 0 || p.Bounds.Width != 3 || p.Bounds.Height <= 100 {
			continue
		}
		if p.Bounds.X < x-2 || p.Bounds.X > x+1 {
			continue
		}
		if !sameRGB(p.Color, ring) || p.Color.Alpha >= 0.99 {
			continue
		}
		return p, true
	}
	return vapp.Primitive{}, false
}

// TestPaneDividerFocusRing: the ring appears when the keyboard moves the focus
// to the divider (:focus-visible) and not when the pointer puts it there.
func TestPaneDividerFocusRing(t *testing.T) {
	t.Run("keyboard", func(t *testing.T) {
		m, _ := newTestModel(t)
		d := openDriver(t, m)
		focusByTab(t, d, "调整侧栏宽度")
		if err := d.Paint(); err != nil {
			t.Fatalf("paint: %v", err)
		}
		if _, ok := dividerRing(d.Snapshot(), m.sideWidth(), m.theme.Ring); !ok {
			t.Fatal("no focus ring at the keyed divider")
		}
	})

	t.Run("pointer", func(t *testing.T) {
		m, _ := newTestModel(t)
		d := openDriver(t, m)
		h, ok := hitByLabel(d.Snapshot(), "调整侧栏宽度")
		if !ok {
			t.Fatal("the sidebar divider has no hit")
		}
		cx := h.Bounds.X + h.Bounds.Width/2
		if err := d.Click(cx, 300); err != nil {
			t.Fatalf("click: %v", err)
		}
		if err := d.Paint(); err != nil {
			t.Fatalf("paint: %v", err)
		}
		if _, ok := dividerRing(d.Snapshot(), m.sideWidth(), m.theme.Ring); ok {
			t.Fatal("a pointer click painted the keyboard focus ring")
		}
	})
}
