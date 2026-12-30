package ui

import (
	"context"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
	"github.com/yujinping/cdx/desktop/platform"
)

// newTestModel builds the page model on top of the fake backend, with an
// in-memory local config so nothing touches the user's disk.
func newTestModel(t *testing.T) (*Model, *apptest.Fake) {
	t.Helper()
	f := &apptest.Fake{}
	local := platform.DefaultLocalConfig()
	s := app.New(f, local)
	return New(s, f, new(vapp.Delivery), local), f
}

// openDriver mounts the page in the headless driver at the real window size.
func openDriver(t *testing.T, m *Model) *vapp.Driver {
	t.Helper()
	page := vui.NewPage(m.PageConfig())
	cfg := desktop.Configure(page, vapp.Config{
		Title: "CDX", Width: 1200, Height: 800, MinWidth: 640, MinHeight: 480,
	})
	d, err := vapp.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver: %v", err)
	}
	t.Cleanup(d.Close)
	return d
}

func hasText(s vapp.Snapshot, want string) bool {
	for _, l := range s.Labels {
		if l.Value == want {
			return true
		}
	}
	return false
}

func hasTextContaining(s vapp.Snapshot, want string) bool {
	for _, l := range s.Labels {
		if strings.Contains(l.Value, want) {
			return true
		}
	}
	return false
}

// hasTextWrapped matches a run of text the layout broke into per-line labels.
func hasTextWrapped(s vapp.Snapshot, want string) bool {
	strip := func(v string) string { return strings.Join(strings.Fields(v), "") }
	want = strip(want)
	var all strings.Builder
	for _, l := range s.Labels {
		all.WriteString(strip(l.Value))
	}
	return strings.Contains(all.String(), want)
}

func hasHit(s vapp.Snapshot, label string) bool {
	for _, h := range s.Hits {
		if h.Label == label && !h.Container {
			return true
		}
	}
	return false
}

func clickHit(t *testing.T, d *vapp.Driver, label string) {
	t.Helper()
	for _, h := range d.Snapshot().Hits {
		if h.Label == label && !h.Container {
			b := h.Bounds
			if err := d.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("click %q: %v", label, err)
			}
			return
		}
	}
	t.Fatalf("hit %q not found", label)
}

// hoverHit moves the pointer over a hit and repaints. Hover-gated controls
// (the sidebar row actions) are only declared while the pointer is on the row.
func hoverHit(t *testing.T, d *vapp.Driver, label string) {
	t.Helper()
	for _, h := range d.Snapshot().Hits {
		if h.Label == label && !h.Container {
			b := h.Bounds
			if err := d.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("hover %q: %v", label, err)
			}
			if err := d.Paint(); err != nil {
				t.Fatalf("paint after hover %q: %v", label, err)
			}
			return
		}
	}
	t.Fatalf("hit %q not found to hover", label)
}

// The first frame is the three-pane shell: top bar, sidebar, conversation and
// the right panel.
func TestShellInitialFrame(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	snap := d.Snapshot()
	for _, want := range []string{"CDX", "会话"} {
		if !hasText(snap, want) {
			t.Errorf("first frame is missing text %q", want)
		}
	}
	// The top bar holds 设置 and 右栏开关; the rest of the chrome lives in the
	// sidebar (the brand row, 新对话 and the workspace header).
	for _, want := range []string{
		"新对话", "设置", "右栏开关",
		"切换深浅色", "收起侧栏", "搜索会话", "视图选项", "添加目录",
	} {
		if !hasHit(snap, want) {
			t.Errorf("first frame is missing button %q", want)
		}
	}
	// The right panel is closed on first launch, like the Web UI; the toolbar
	// switch opens it on its fixed 文件 tab.
	if hasHit(snap, "关闭侧栏") {
		t.Fatal("right panel should start closed")
	}
	clickHit(t, d, "右栏开关")
	if !m.S.Panel.Open {
		t.Fatal("右栏开关 did not open the right panel")
	}
	snap = d.Snapshot()
	for _, want := range []string{"文件", "刷新", "铺满", "关闭侧栏"} {
		if !hasHit(snap, want) {
			t.Errorf("right panel did not show its header after opening: missing %q", want)
		}
	}
	clickHit(t, d, "右栏开关")
	if m.S.Panel.Open {
		t.Fatal("右栏开关 did not close the right panel")
	}
}

// Cmd+K opens the command palette modal and Escape closes it again.
func TestCmdKOpensPalette(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	if _, err := d.ShortcutChord(vui.Primary, 'k'); err != nil {
		t.Fatal(err)
	}
	if !m.paletteOpen {
		t.Fatal("Cmd+K did not open the palette")
	}
	if !hasTextContaining(d.Snapshot(), "快速切换会话") {
		t.Fatal("palette query placeholder is missing")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if m.paletteOpen {
		t.Fatal("Escape did not close the palette")
	}
}

// Cmd+N returns to a fresh conversation.
func TestCmdNStartsNewThread(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.CurrentID = "t-1"
	m.S.Current = &app.Conversation{ThreadID: "t-1", Title: "第一个会话"}
	d := openDriver(t, m)
	if !hasText(d.Snapshot(), "第一个会话") {
		t.Fatal("open conversation title is not shown")
	}

	if _, err := d.ShortcutChord(vui.Primary, 'n'); err != nil {
		t.Fatal(err)
	}
	if m.S.CurrentID != "" || m.S.Current != nil {
		t.Fatalf("Cmd+N did not clear the conversation: id=%q", m.S.CurrentID)
	}
}

// The theme button flips the page background and persists the choice.
func TestThemeButtonFlipsBackground(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	before := d.Snapshot().Primitives[0].Color
	clickHit(t, d, "切换深浅色")
	after := d.Snapshot().Primitives[0].Color
	if before == after {
		t.Fatalf("page background did not change on theme toggle: %+v", before)
	}
	if !m.Dark() {
		t.Fatal("theme did not switch to dark")
	}
	if m.Local.Theme != "dark" {
		t.Fatalf("local theme = %q, want dark", m.Local.Theme)
	}
}

// The error banner offers retry (when the action has one) and dismiss.
func TestBannerRetryAndDismiss(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	retried := 0
	m.S.PushBanner("加载失败：boom", func(context.Context) error {
		retried++
		m.S.ClearBanner()
		return nil
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "加载失败：boom") {
		t.Fatal("banner message is not shown")
	}
	clickHit(t, d, "重试")
	if retried != 1 {
		t.Fatalf("retry called %d times, want 1", retried)
	}
	if m.S.Banner != nil {
		t.Fatal("successful retry did not clear the banner")
	}

	m.S.PushBanner("再失败一次", nil)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasHit(d.Snapshot(), "重试") {
		t.Fatal("banner without a retry action should not offer 重试")
	}
	clickHit(t, d, "关闭")
	if m.S.Banner != nil {
		t.Fatal("dismiss did not clear the banner")
	}
}

// The theme and search toggles keep their state across frames in the model.
func TestToggleSearchAndTheme(t *testing.T) {
	m, _ := newTestModel(t)
	if m.searchOpen {
		t.Fatal("search starts closed")
	}
	m.toggleSearch()
	if !m.searchOpen {
		t.Fatal("toggleSearch did not open search")
	}
	m.toggleSearch()
	if m.searchOpen || m.S.Search.Query != "" {
		t.Fatal("closing search must reset the query")
	}
}
