package ui

import (
	"context"
	"testing"

	vapp "github.com/vivaui/viva/app"
)

func openFileTreeModel(t *testing.T) (*Model, *vapp.Driver) {
	t.Helper()
	m, _ := newTestModel(t)
	f := rightPanelFake()
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.RefreshFileTree(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	return m, d
}

func labelBounds(t *testing.T, snap vapp.Snapshot, value string) (float32, float32) {
	t.Helper()
	for _, l := range snap.Labels {
		if l.Value == value {
			return l.Bounds.X, l.Bounds.Y
		}
	}
	t.Fatalf("label %q not found in %v", value, labelValues(snap))
	return 0, 0
}

func rowBounds(t *testing.T, snap vapp.Snapshot, name string) (float32, float32) {
	t.Helper()
	for _, h := range snap.Hits {
		if h.Label == name && !h.Container && h.Bounds.Width > 100 {
			return h.Bounds.X, h.Bounds.Width
		}
	}
	t.Fatalf("row hit %q not found", name)
	return 0, 0
}

func TestFileTreeRootFileIconAlignedWithDirectoryIcon(t *testing.T) {
	if fileTreeRowInset < 8 {
		t.Fatalf("file tree row inset = %v, want at least the Web 8px", fileTreeRowInset)
	}
	_, d := openFileTreeModel(t)
	snap := d.Snapshot()

	fileX, _ := labelBounds(t, snap, "README.md")
	dirX, _ := labelBounds(t, snap, "src")
	if fileX != dirX {
		t.Fatalf("root file icon column %v != root directory icon column %v", fileX, dirX)
	}
	rowX, _ := rowBounds(t, snap, "README.md")
	if gap := fileX - rowX; gap <= fileTreeDisclosureSlot {
		t.Fatalf("root file icon offset from row edge = %v, want the disclosure slot %v plus row gap", gap, fileTreeDisclosureSlot)
	}
}

func TestFileTreeLeafSpacerDoesNotGrow(t *testing.T) {
	_, d := openFileTreeModel(t)
	snap := d.Snapshot()
	fileX, _ := labelBounds(t, snap, "README.md")
	rowX, rowW := rowBounds(t, snap, "README.md")
	// A growing spacer would push the label to the row's right edge.
	if fileX >= rowX+rowW/2 {
		t.Fatalf("root file label x=%v sits in the right half of row %v..%v; the leaf spacer grew", fileX, rowX, rowX+rowW)
	}
}

func TestFileTreeNestedFileIconIndentedByDepth(t *testing.T) {
	m, d := openFileTreeModel(t)
	clickHit(t, d, "src")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Panel.Files.Expanded["/work/src"] {
		t.Fatalf("src did not expand: %+v", m.S.Panel.Files.Expanded)
	}
	snap := d.Snapshot()
	dirX, _ := labelBounds(t, snap, "src")
	childX, _ := labelBounds(t, snap, "main.go")
	if childX <= dirX {
		t.Fatalf("nested file icon column %v did not indent past its directory %v", childX, dirX)
	}
	// Collapsing restores the root rows to their original columns.
	clickHit(t, d, "src")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	if again, _ := labelBounds(t, snap, "src"); again != dirX {
		t.Fatalf("src icon column moved on collapse: %v -> %v", dirX, again)
	}
}
