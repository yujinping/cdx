package ui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
)

func TestFilePreviewColorsMatchWebTokens(t *testing.T) {
	m, _ := newTestModel(t)
	tests := []struct {
		name string
		dark bool
		want wantFilePreviewColors
	}{
		{
			name: "light",
			want: wantFilePreviewColors{
				panel:      gfx.RGB24(0xffffff),
				code:       gfx.RGB24(0xfbfcfd),
				lineNumber: gfx.RGB24(0xa1a1aa),
				text:       gfx.RGB24(0x3f3f46),
				selection:  gfx.RGBA(107, 63, 242, 0.18),
			},
		},
		{
			name: "dark",
			dark: true,
			want: wantFilePreviewColors{
				panel:      gfx.RGB24(0x33333b),
				code:       gfx.RGB24(0x35353d),
				lineNumber: gfx.RGB24(0x6b6b75),
				text:       gfx.RGB24(0xc9c9cf),
				selection:  gfx.RGBA(164, 139, 255, 0.28),
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m.themeMode = map[bool]string{false: "light", true: "dark"}[tc.dark]
			m.theme = webTheme(tc.dark)
			got := m.filePreviewColors()
			assertPreviewColor(t, "panel", got.panel, tc.want.panel)
			assertPreviewColor(t, "code", got.code, tc.want.code)
			assertPreviewColor(t, "line number", got.lineNumber, tc.want.lineNumber)
			assertPreviewColor(t, "text", got.text, tc.want.text)
			assertPreviewColor(t, "selection", got.selection, tc.want.selection)
		})
	}
}

func TestFileSourcePreviewPaintsWebColors(t *testing.T) {
	m, snap := renderFilePreview(t, "/work/plain.txt", "plain source\nsecond line\n")

	hit, ok := hitByLabel(snap, "文件预览")
	if !ok {
		t.Fatalf("source preview has no accessible file view: %v", labelValues(snap))
	}
	center := gfx.Point{X: hit.Bounds.X + hit.Bounds.Width/2, Y: hit.Bounds.Y + hit.Bounds.Height/2}
	if !hasFillAt(snap, m.panelBg(), center, 200, 200) {
		t.Fatal("file preview panel does not paint the Web --panel background")
	}
	if !hasFillAt(snap, m.codeBg(), center, 200, 200) {
		t.Fatal("source preview does not paint the Web CodeMirror background")
	}

	text, ok := paintedTextContaining(snap, "plain source")
	if !ok {
		t.Fatalf("plain source line was not painted: %v", textValues(snap))
	}
	assertPreviewColor(t, "default text", text.Style.Color, m.textDim())
	runs := snap.TextRuns(text)
	if !hasTextRunColor(runs, m.muted2()) {
		t.Fatalf("line number has no --muted-2 run: %+v", runs)
	}
}

type wantFilePreviewColors struct {
	panel      gfx.Color
	code       gfx.Color
	lineNumber gfx.Color
	text       gfx.Color
	selection  gfx.Color
}

func assertPreviewColor(t *testing.T, name string, got, want gfx.Color) {
	t.Helper()
	if !sameRGB(got, want) || got.Alpha-want.Alpha > 0.01 || want.Alpha-got.Alpha > 0.01 {
		t.Fatalf("%s = %+v, want %+v", name, got, want)
	}
}

func hasFillAt(s vapp.Snapshot, color gfx.Color, point gfx.Point, minWidth, minHeight float32) bool {
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive || !sameFill(p.Color, color) {
			continue
		}
		b := p.Bounds
		if b.Width >= minWidth && b.Height >= minHeight &&
			point.X >= b.X && point.X < b.X+b.Width && point.Y >= b.Y && point.Y < b.Y+b.Height {
			return true
		}
	}
	return false
}

func paintedTextContaining(s vapp.Snapshot, want string) (gfx.Text, bool) {
	for _, text := range s.Texts {
		if strings.Contains(text.Value, want) {
			return text, true
		}
	}
	return gfx.Text{}, false
}

func textValues(s vapp.Snapshot) []string {
	values := make([]string, len(s.Texts))
	for i, text := range s.Texts {
		values[i] = text.Value
	}
	return values
}

func hasTextRunColor(runs []gfx.TextRun, want gfx.Color) bool {
	for _, run := range runs {
		if sameFill(run.Color, want) {
			return true
		}
	}
	return false
}

func renderFilePreview(t *testing.T, path, contents string) (*Model, vapp.Snapshot) {
	t.Helper()
	m, _ := newTestModel(t)
	f := rightPanelFake()
	baseFile := f.FileFn
	f.FileFn = func(ctx context.Context, cwd, p string) (api.FileViewResponse, error) {
		if p == path {
			return api.FileViewResponse{OK: true, Path: p, Size: int64(len(contents)), Text: contents}, nil
		}
		if baseFile != nil {
			return baseFile(ctx, cwd, p)
		}
		return api.FileViewResponse{}, errors.New("not found")
	}
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, filepath.Base(path))
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	return m, d.Snapshot()
}
