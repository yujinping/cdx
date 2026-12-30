package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// verticalScrollbars returns the vertical scrollbar hits of a snapshot.
func verticalScrollbars(snap vapp.Snapshot) []gfx.Hit {
	out := make([]gfx.Hit, 0, 2)
	for _, h := range snap.Hits {
		if h.Label == "Vertical scrollbar" && !h.Container {
			out = append(out, h)
		}
	}
	return out
}

// scrollbarInX reports a vertical scrollbar whose track lies inside [left,right]:
// the hit covers the 12px track, the thumb is painted 4px inside it.
func scrollbarInX(snap vapp.Snapshot, left, right float32) (gfx.Hit, bool) {
	for _, h := range verticalScrollbars(snap) {
		if h.Bounds.X >= left-0.5 && h.Bounds.X+h.Bounds.Width <= right+0.5 {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

// scrollbarThumb finds the rounded rect a scrollbar painted inside its track:
// with the Web UI's 12px track and 4px inset the thumb is 4px wide.
func scrollbarThumb(snap vapp.Snapshot, track gfx.Rect) (gfx.Rect, bool) {
	for _, p := range snap.Primitives {
		b := p.Bounds
		if p.Kind != vapp.RectanglePrimitive || p.Radius <= 0 {
			continue
		}
		if b.Width != 4 {
			continue
		}
		if b.X < track.X-0.5 || b.X+b.Width > track.X+track.Width+0.5 {
			continue
		}
		if b.Y < track.Y-0.5 || b.Y+b.Height > track.Y+track.Height+0.5 {
			continue
		}
		return b, true
	}
	return gfx.Rect{}, false
}

// manyThreads builds one workspace with enough conversations to overflow the
// sidebar at the driver's 1200x800 window.
func manyThreads(m *Model, cwd string, n int) {
	m.S.WorkDir = cwd
	m.S.Workspaces = []api.WorkspaceView{{Path: cwd, Exists: true}}
	for i := 0; i < n; i++ {
		m.S.Threads = append(m.S.Threads, app.ThreadRow{
			ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("会话 %d", i), Cwd: cwd, UpdatedAt: int64(1000 - i),
		})
	}
}

// TestSidebarTreeShowsScrollbar: the sidebar tree is a scroll area, and like
// the Web UI its bar is always drawn (12px track, 4px inset thumb, flush right).
func TestSidebarTreeShowsScrollbar(t *testing.T) {
	m, _ := newTestModel(t)
	manyThreads(m, "/work/a", 40)
	d := openDriver(t, m)

	snap := d.Snapshot()
	edge := m.sideWidth()
	bar, ok := scrollbarInX(snap, 0, edge)
	if !ok {
		t.Fatalf("sidebar tree has no vertical scrollbar (%d hits)", len(snap.Hits))
	}
	if bar.Bounds.Width != 12 {
		t.Fatalf("scrollbar track width = %v, want 12", bar.Bounds.Width)
	}
	if got := bar.Bounds.X + bar.Bounds.Width; got != edge {
		t.Fatalf("scrollbar right edge = %v, want the sidebar edge %v", got, edge)
	}
	thumb, ok := scrollbarThumb(snap, bar.Bounds)
	if !ok {
		t.Fatalf("no 4px thumb painted in the track %+v", bar.Bounds)
	}
	if thumb.X != bar.Bounds.X+4 || thumb.Width != 4 {
		t.Fatalf("thumb = %+v, want 4px wide inset 4px in the track %+v", thumb, bar.Bounds)
	}
}

// TestScrollAreasHaveScrollbars: every scroll area the Web UI draws a bar on
// gets the same always-visible bar in the Desktop UI.
func TestScrollAreasHaveScrollbars(t *testing.T) {
	t.Run("chat", func(t *testing.T) {
		cur := &app.Conversation{ThreadID: "t1", Cwd: "/work"}
		for i := 0; i < 30; i++ {
			cur.Turns = append(cur.Turns, app.Turn{ID: fmt.Sprintf("turn%d", i), Items: []app.Item{
				{ID: fmt.Sprintf("i%d", i), Type: "userMessage", Text: fmt.Sprintf("问题 %d", i)},
			}})
		}
		m, _, d := newChatModel(t, cur)
		snap := d.Snapshot()
		if _, ok := scrollbarInX(snap, m.sideWidth(), float32(snap.Width)); !ok {
			t.Fatalf("chat list has no vertical scrollbar (%d hits)", len(snap.Hits))
		}
	})

	t.Run("settings", func(t *testing.T) {
		m, _ := newTestModel(t)
		d := openDriver(t, m)
		clickHit(t, d, "设置")
		if _, ok := scrollbarInX(d.Snapshot(), 0, 1200); !ok {
			t.Fatalf("settings scroll area has no vertical scrollbar (%d hits)", len(d.Snapshot().Hits))
		}
	})

	t.Run("directory picker", func(t *testing.T) {
		m, f := newTestModel(t)
		f.FSFn = func(_ context.Context, dir string, _ bool) (api.FSResponse, error) {
			dirs := make([]api.DirEntry, 0, 35)
			for i := 0; i < 35; i++ {
				name := fmt.Sprintf("d%d", i)
				dirs = append(dirs, api.DirEntry{Name: name, Path: dir + "/" + name, Type: "dir"})
			}
			return api.FSResponse{OK: true, Path: dir, Root: "/", Home: "/Users/edy", Dirs: dirs}, nil
		}
		d := openDriver(t, m)
		clickHit(t, d, "添加目录")
		if _, ok := scrollbarInX(d.Snapshot(), 0, 1200); !ok {
			t.Fatalf("directory list has no vertical scrollbar (%d hits)", len(d.Snapshot().Hits))
		}
	})

	t.Run("right panel file tree", func(t *testing.T) {
		m, f := newTestModel(t)
		f.FSFn = func(_ context.Context, dir string, _ bool) (api.FSResponse, error) {
			entries := make([]api.DirEntry, 0, 60)
			for i := 0; i < 60; i++ {
				name := fmt.Sprintf("file%02d.go", i)
				entries = append(entries, api.DirEntry{Name: name, Path: dir + "/" + name, Type: "file"})
			}
			return api.FSResponse{OK: true, Path: dir, Entries: entries}, nil
		}
		m.S.WorkDir = "/work"
		m.S.Panel.Open = true
		if err := m.S.RefreshFileTree(context.Background()); err != nil {
			t.Fatal(err)
		}
		d := openDriver(t, m)
		snap := d.Snapshot()
		left := float32(snap.Width) - m.rightWidth()
		if _, ok := scrollbarInX(snap, left, float32(snap.Width)); !ok {
			t.Fatalf("file tree has no vertical scrollbar (%d hits)", len(snap.Hits))
		}
	})

	t.Run("command palette", func(t *testing.T) {
		m, _ := newTestModel(t)
		for i := 0; i < 40; i++ {
			m.S.Threads = append(m.S.Threads, app.ThreadRow{
				ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("会话 %d", i), Cwd: "/work/a",
			})
		}
		d := openDriver(t, m)
		if _, err := d.ShortcutChord(vui.Primary, 'k'); err != nil {
			t.Fatal(err)
		}
		if _, ok := scrollbarInX(d.Snapshot(), 0, 1200); !ok {
			t.Fatalf("palette list has no vertical scrollbar (%d hits)", len(d.Snapshot().Hits))
		}
	})
}

// TestScrollbarHiddenWithoutOverflow: a scroll area whose content fits paints
// no bar at all (matching the Web UI's overflow-only scrollbar).
func TestScrollbarHiddenWithoutOverflow(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.WorkDir = "/work/a"
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work/a", Exists: true}}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "唯一会话", Cwd: "/work/a"}}
	d := openDriver(t, m)
	if bars := verticalScrollbars(d.Snapshot()); len(bars) != 0 {
		t.Fatalf("a short sidebar painted scrollbars: %+v", bars)
	}
	if strings.Contains(fmt.Sprint(d.Snapshot().Hits), "Vertical scrollbar") {
		t.Fatal("unexpected scrollbar hit")
	}
}

// TestPageConfigScrollbarGeometry: the page sets the Web UI's scrollbar geometry
// once (12px track, 4px inset) so every declared scroll area shares it.
func TestPageConfigScrollbarGeometry(t *testing.T) {
	m, _ := newTestModel(t)
	cfg := m.PageConfig()
	if cfg.ScrollbarSize != 12 {
		t.Fatalf("PageConfig.ScrollbarSize = %v, want 12", cfg.ScrollbarSize)
	}
	if cfg.BarStyle.Inset != 4 {
		t.Fatalf("PageConfig.BarStyle.Inset = %v, want 4", cfg.BarStyle.Inset)
	}
}

// labelIn reports whether a label sits inside the given bounds (within half a
// pixel, as layout rounds).
func labelIn(l vapp.Label, v string, b gfx.Rect) bool {
	return l.Value == v &&
		absf(l.Bounds.X-b.X) <= 0.5 && absf(l.Bounds.Y-b.Y) <= 0.5 &&
		absf(l.Bounds.Width-b.Width) <= 0.5 && absf(l.Bounds.Height-b.Height) <= 0.5
}

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// labelsEnteringTrack returns the labels painted into a scrollbar's 12px track:
// content laid out over the whole scroll area instead of leaving the bar's
// width out, as the Web UI's classic scrollbar does. Labels that the base
// snapshot already held are the content behind a dialog, not the dialog's.
func labelsEnteringTrack(snap vapp.Snapshot, track gfx.Rect, base []vapp.Label) []string {
	out := make([]string, 0, 4)
	for i, tx := range snap.Texts {
		// A label's Bounds is the box it sits in — a centered button's box is
		// the whole button — so the glyphs end at X plus the painted width.
		b := tx.Bounds
		if i < len(snap.TextWidths) && snap.TextWidths[i] > 0 {
			b.Width = snap.TextWidths[i]
		}
		if b.Width <= 0 || b.Height <= 0 {
			continue
		}
		if b.Y+b.Height <= track.Y || b.Y >= track.Y+track.Height {
			continue
		}
		if b.X+b.Width <= track.X+0.5 || b.X >= track.X+track.Width {
			continue
		}
		behind := false
		for _, bl := range base {
			if labelIn(bl, tx.Value, tx.Bounds) {
				behind = true
				break
			}
		}
		if behind {
			continue
		}
		out = append(out, fmt.Sprintf("%q at %.0f..%.0f (track %.0f..%.0f)", tx.Value, b.X, b.X+b.Width, track.X, track.X+track.Width))
	}
	return out
}

// TestScrollbarContentStaysOutOfTrack: the Viva scrollbar is painted over the
// scroll area's right edge, so the content must leave its 12px track free —
// text ends at the track's left edge, never under the thumb.
func TestScrollbarContentStaysOutOfTrack(t *testing.T) {
	check := func(t *testing.T, snap vapp.Snapshot, base []vapp.Label, left, right float32) {
		t.Helper()
		bar, ok := scrollbarInX(snap, left, right)
		if !ok {
			t.Fatalf("no vertical scrollbar in [%v,%v]", left, right)
		}
		if bad := labelsEnteringTrack(snap, bar.Bounds, base); len(bad) > 0 {
			t.Fatalf("content reaches into the scrollbar track %+v: %v", bar.Bounds, bad)
		}
	}

	t.Run("sidebar", func(t *testing.T) {
		m, _ := newTestModel(t)
		manyThreads(m, "/work/a", 40)
		d := openDriver(t, m)
		snap := d.Snapshot()
		check(t, snap, nil, 0, m.sideWidth())
	})

	t.Run("chat", func(t *testing.T) {
		cur := &app.Conversation{ThreadID: "t1", Cwd: "/work"}
		for i := 0; i < 30; i++ {
			cur.Turns = append(cur.Turns, app.Turn{ID: fmt.Sprintf("turn%d", i), Items: []app.Item{
				{ID: fmt.Sprintf("i%d", i), Type: "userMessage", Text: fmt.Sprintf("问题 %d", i)},
			}})
		}
		m, _, d := newChatModel(t, cur)
		snap := d.Snapshot()
		check(t, snap, nil, m.sideWidth(), float32(snap.Width))
	})

	t.Run("settings", func(t *testing.T) {
		m, _ := newTestModel(t)
		d := openDriver(t, m)
		base := d.Snapshot().Labels
		clickHit(t, d, "设置")
		snap := d.Snapshot()
		check(t, snap, base, 0, 1200)
	})

	t.Run("directory picker", func(t *testing.T) {
		m, f := newTestModel(t)
		f.FSFn = func(_ context.Context, dir string, _ bool) (api.FSResponse, error) {
			dirs := make([]api.DirEntry, 0, 35)
			for i := 0; i < 35; i++ {
				name := fmt.Sprintf("d%d", i)
				dirs = append(dirs, api.DirEntry{Name: name, Path: dir + "/" + name, Type: "dir"})
			}
			return api.FSResponse{OK: true, Path: dir, Root: "/", Home: "/Users/edy", Dirs: dirs}, nil
		}
		d := openDriver(t, m)
		base := d.Snapshot().Labels
		clickHit(t, d, "添加目录")
		snap := d.Snapshot()
		check(t, snap, base, 0, 1200)
	})

	t.Run("right panel file tree", func(t *testing.T) {
		m, f := newTestModel(t)
		f.FSFn = func(_ context.Context, dir string, _ bool) (api.FSResponse, error) {
			entries := make([]api.DirEntry, 0, 60)
			for i := 0; i < 60; i++ {
				name := fmt.Sprintf("file%02d.go", i)
				entries = append(entries, api.DirEntry{Name: name, Path: dir + "/" + name, Type: "file"})
			}
			return api.FSResponse{OK: true, Path: dir, Entries: entries}, nil
		}
		m.S.WorkDir = "/work"
		m.S.Panel.Open = true
		if err := m.S.RefreshFileTree(context.Background()); err != nil {
			t.Fatal(err)
		}
		d := openDriver(t, m)
		snap := d.Snapshot()
		check(t, snap, nil, float32(snap.Width)-m.rightWidth(), float32(snap.Width))
	})

	t.Run("right panel changes", func(t *testing.T) {
		m, _ := newTestModel(t)
		f := rightPanelFake()
		f.GitStatusFn = func(_ context.Context, cwd string) (api.GitStatusResponse, error) {
			files := make([]api.GitFile, 0, 60)
			for i := 0; i < 60; i++ {
				files = append(files, api.GitFile{Path: fmt.Sprintf("file%02d.txt", i), Worktree: "M", Additions: 1})
			}
			return api.GitStatusResponse{OK: true, Repo: true, CWD: cwd, Branch: "main", Files: files}, nil
		}
		m.S.Backend = f
		m.B = f
		m.S.WorkDir = "/work"
		m.S.Panel.Open = true
		m.S.Settings.ChangesTab = true
		m.S.Panel.SyncFixedTabs(true)
		if err := m.S.RefreshChanges(context.Background()); err != nil {
			t.Fatal(err)
		}
		d := openDriver(t, m)
		clickHit(t, d, "变更")
		snap := d.Snapshot()
		// The 变更 view lives in the conversation column now: its scrollbar
		// sits between the sidebar and the right panel.
		check(t, snap, nil, m.sideWidth(), float32(snap.Width)-m.rightWidth())
	})

	t.Run("right panel file preview", func(t *testing.T) {
		m, _ := newTestModel(t)
		f := rightPanelFake()
		long := strings.Repeat("段落内容，用来撑高预览区域。", 40) + "\n\n"
		f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
			return api.FileViewResponse{OK: true, Path: path, Size: 1024, Text: "# 标题\n\n" + strings.Repeat(long, 30)}, nil
		}
		m.S.Backend = f
		m.B = f
		m.S.WorkDir = "/work"
		m.S.Panel.Open = true
		if err := m.S.OpenFileTab(context.Background(), "/work/README.md"); err != nil {
			t.Fatal(err)
		}
		d := openDriver(t, m)
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		clickHit(t, d, "README.md")
		snap := d.Snapshot()
		check(t, snap, nil, m.sideWidth(), float32(snap.Width))
	})

	t.Run("right panel file source", func(t *testing.T) {
		m, _ := newTestModel(t)
		f := rightPanelFake()
		lines := make([]string, 0, 200)
		lines = append(lines, "package main")
		for i := 0; i < 200; i++ {
			lines = append(lines, fmt.Sprintf("func f%d() { /* 很长的一行注释用来撑满内容宽度 */ }", i))
		}
		f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
			return api.FileViewResponse{OK: true, Path: path, Size: 4096, Text: strings.Join(lines, "\n") + "\n"}, nil
		}
		m.S.Backend = f
		m.B = f
		m.S.WorkDir = "/work"
		m.S.Panel.Open = true
		if err := m.S.OpenFileTab(context.Background(), "/work/src/main.go"); err != nil {
			t.Fatal(err)
		}
		d := openDriver(t, m)
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		clickHit(t, d, "main.go")
		snap := d.Snapshot()
		check(t, snap, nil, m.sideWidth(), float32(snap.Width))
	})

	t.Run("command palette", func(t *testing.T) {
		m, _ := newTestModel(t)
		for i := 0; i < 40; i++ {
			m.S.Threads = append(m.S.Threads, app.ThreadRow{
				ID: fmt.Sprintf("t%d", i), Name: fmt.Sprintf("会话 %d", i), Cwd: "/work/a",
			})
		}
		d := openDriver(t, m)
		base := d.Snapshot().Labels
		if _, err := d.ShortcutChord(vui.Primary, 'k'); err != nil {
			t.Fatal(err)
		}
		snap := d.Snapshot()
		check(t, snap, base, 0, 1200)
	})

}

// TestSettingsOptimizeTabScrollsAndClips: the 优化 tab's 配置体检 list is long;
// like the 常规 tab it must sit in a scroll area (12px gutter, always-visible
// bar) and be clipped to the view instead of spilling over the dialog panel.
func TestSettingsOptimizeTabScrollsAndClips(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	f.CostFn = func(context.Context) (api.CostResponse, error) {
		items := make([]api.CostConfigItem, 0, 40)
		for i := 0; i < 40; i++ {
			items = append(items, api.CostConfigItem{
				Key: fmt.Sprintf("k%d", i), Label: fmt.Sprintf("项目 %d", i),
				Current: json.RawMessage(`1`), Why: "说明文字", Status: "ok", Editable: true,
			})
		}
		return api.CostResponse{OK: true, Items: items}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "设置")
	clickRole(t, d, gfx.RoleTab, "优化")
	snap := d.Snapshot()
	bar, ok := scrollbarInX(snap, 0, 1200)
	if !ok {
		t.Fatal("optimize tab has no vertical scrollbar")
	}
	actions, ok := hitByLabel(snap, "重新检查")
	if !ok {
		t.Fatal("no 重新检查 button")
	}
	if bar.Bounds.Y+bar.Bounds.Height > actions.Bounds.Y {
		t.Fatalf("scroll viewport %+v runs into the action bar at %v", bar.Bounds, actions.Bounds.Y)
	}
	drawn := 0
	for _, l := range snap.Labels {
		if !strings.HasPrefix(l.Value, "项目 ") {
			continue
		}
		drawn++
		if l.Bounds.Y+l.Bounds.Height > bar.Bounds.Y+bar.Bounds.Height {
			t.Fatalf("label %q at %+v was drawn below the scroll viewport %+v", l.Value, l.Bounds, bar.Bounds)
		}
		if l.Bounds.X+l.Bounds.Width > bar.Bounds.X {
			t.Fatalf("label %q at %+v reaches into the scrollbar track %+v", l.Value, l.Bounds, bar.Bounds)
		}
	}
	if drawn == 0 || drawn >= 40 {
		t.Fatalf("drawn rows = %d, want a clipped subset of 40", drawn)
	}
}
