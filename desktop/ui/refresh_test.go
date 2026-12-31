package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
)

// iconSignature serialises the primitives painted inside the bounds of the hit
// labelled label, so a test can tell a turned icon from a resting one.
func iconSignature(snap vapp.Snapshot, label string) string {
	var hit gfx.Hit
	found := false
	for _, h := range snap.Hits {
		if h.Label == label && !h.Container {
			hit, found = h, true
			break
		}
	}
	if !found {
		return ""
	}
	// Vector icons paint as triangle primitives whose geometry lives in
	// Points (Bounds is empty); a transformed icon moves those points.
	inside := func(pt gfx.Point) bool {
		return pt.X >= hit.Bounds.X-1 && pt.X <= hit.Bounds.X+hit.Bounds.Width+1 &&
			pt.Y >= hit.Bounds.Y-1 && pt.Y <= hit.Bounds.Y+hit.Bounds.Height+1
	}
	var b strings.Builder
	for _, p := range snap.Primitives {
		if !inside(p.Points[0]) && !inside(p.Points[1]) && !inside(p.Points[2]) {
			continue
		}
		fmt.Fprintf(&b, "%d:%v;", p.Kind, p.Points)
	}
	return b.String()
}

// The 刷新 button really refetches, and it turns its icon for the feedback
// window so a fast local refresh does not look like a dead button; a repeat
// click inside the window is ignored, like the Web UI's .spinning guard.
func TestPanelRefreshButtonSpinsForFeedback(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	calls := 0
	inner := f.FSFn
	f.FSFn = func(ctx context.Context, dir string, files bool) (api.FSResponse, error) {
		calls++
		return inner(ctx, dir, files)
	}
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	rest := iconSignature(d.Snapshot(), "刷新")
	if rest == "" {
		t.Fatal("刷新 button paints nothing")
	}
	before := calls

	clickHit(t, d, "刷新")
	if calls != before+1 {
		t.Fatalf("刷新 did not refetch the file tree: calls %d → %d", before, calls)
	}
	if !m.panel.refreshSpin {
		t.Fatal("刷新 did not start its spin feedback")
	}
	// A click inside the feedback window does not refetch again.
	clickHit(t, d, "刷新")
	if calls != before+1 {
		t.Fatalf("clicking 刷新 while it spins refetched again: calls %d", calls)
	}

	// A third of the way in the icon has turned: the painted geometry moved.
	if err := d.Advance(refreshSpinWindow / 3); err != nil {
		t.Fatal(err)
	}
	turned := iconSignature(d.Snapshot(), "刷新")
	if turned == rest {
		t.Fatal("刷新 icon did not rotate while the spin window was open")
	}

	// Once the window is over the spin stops and the icon is back at rest.
	if err := d.Advance(refreshSpinWindow); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.panel.refreshSpin {
		t.Fatal("spin feedback outlived its window")
	}
	if got := iconSignature(d.Snapshot(), "刷新"); got != rest {
		t.Fatal("刷新 icon did not come back to rest after the window")
	}
	// After the window a click refreshes again.
	clickHit(t, d, "刷新")
	if calls != before+2 {
		t.Fatalf("刷新 did not refetch after the spin ended: calls %d", calls)
	}
}

// With the conversation column on the 变更 view, 刷新 refreshes the git status
// instead of the file tree.
func TestPanelRefreshRefreshesChangesOnChangesView(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	statusCalls := 0
	inner := f.GitStatusFn
	f.GitStatusFn = func(ctx context.Context, cwd string) (api.GitStatusResponse, error) {
		statusCalls++
		return inner(ctx, cwd)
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
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	before := statusCalls
	clickHit(t, d, "刷新")
	if statusCalls != before+1 {
		t.Fatalf("刷新 on the 变更 view did not reload git status: calls %d → %d", before, statusCalls)
	}
}

// A failed refresh says so instead of looking like a dead button.
func TestPanelRefreshFailureToasts(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	f.FSFn = func(context.Context, string, bool) (api.FSResponse, error) {
		return api.FSResponse{}, errors.New("挂载点不可用")
	}
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	m.S.Panel.Files.Root = "/work"
	m.S.Panel.Files.Nodes = map[string][]api.DirEntry{"/work": {}}
	d := openDriver(t, m)

	clickHit(t, d, "刷新")
	if !hasToastContaining(m, "刷新失败") || !hasToastContaining(m, "挂载点不可用") {
		t.Fatalf("failed 刷新 did not toast: %+v", m.S.Toasts)
	}
}
