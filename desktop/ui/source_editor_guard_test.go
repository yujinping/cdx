package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

func TestSourceEditorDegradedFileStaysReadOnlyAfterEditableFile(t *testing.T) {
	big := strings.Repeat("line\n", 15001)
	f := &apptest.Fake{}
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		switch path {
		case "/work/README.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 9, Text: "# README\n", Revision: "r1", Editable: true}, nil
		case "/work/big.txt":
			return api.FileViewResponse{OK: true, Path: path, Size: int64(len(big)), Text: big, Revision: "r2", Editable: true}, nil
		}
		return api.FileViewResponse{}, errors.New("not found")
	}
	m, d := openEditableSource(t, f)
	if m.panel.source == nil {
		t.Fatal("eligible file did not build an editable code editor")
	}
	m.openFile("/work/big.txt")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasHit(d.Snapshot(), "文件源码") {
		t.Fatal("degraded file reused the previous editable code editor")
	}
	if !hasTextContaining(d.Snapshot(), "文件过大，只读") {
		t.Fatalf("degraded read-only notice is missing: %v", labelValues(d.Snapshot()))
	}
	if !m.S.Panel.View.Degraded || m.S.Panel.View.Editable {
		t.Fatalf("degraded view = %+v", m.S.Panel.View)
	}
}

func TestSourceEditorBlocksClosingDirtyTab(t *testing.T) {
	f := editableFileFake("# README\n", "r1", nil)
	m, d := openEditableSource(t, f)
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("draft"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "关闭 README.md")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.TabByID(app.TabKindView+":/work/README.md") == nil {
		t.Fatal("dirty tab closed without asking")
	}
	if !hasText(d.Snapshot(), "未保存的更改") {
		t.Fatalf("unsaved prompt is missing: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "放弃更改")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.TabByID(app.TabKindView+":/work/README.md") != nil {
		t.Fatal("tab stayed open after discarding")
	}
}

func TestSourceEditorSaveAndContinueAfterPrompt(t *testing.T) {
	original := "# README\n"
	saved := ""
	f := editableFileFake(original, "r1", func(value string) (string, error) {
		saved = value
		return value, nil
	})
	m, d := openEditableSource(t, f)
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("draft"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "预览")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "保存并继续")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if saved != original+"draft" {
		t.Fatalf("save-and-continue saved %q", saved)
	}
	if m.S.Panel.View.Mode != "preview" || m.S.Panel.View.Dirty {
		t.Fatalf("after save-and-continue view = %+v", m.S.Panel.View)
	}
}

func TestSourceEditorFailedSaveKeepsDraft(t *testing.T) {
	original := "# README\n"
	f := editableFileFake(original, "r1", nil)
	f.SaveFileFn = func(context.Context, string, string, string, string) (api.FileViewResponse, error) {
		return api.FileViewResponse{}, errors.New("network down")
	}
	m, d := openEditableSource(t, f)
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("draft"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "保存")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Panel.View.Dirty || m.S.Panel.View.SaveError == "" {
		t.Fatalf("failed save dropped dirty state: %+v", m.S.Panel.View)
	}
	if got := m.panel.source.Document.String(); got != original+"draft" {
		t.Fatalf("failed save changed editor text: %q", got)
	}
	if m.S.Panel.View.Revision != "r1" {
		t.Fatalf("failed save changed revision to %q", m.S.Panel.View.Revision)
	}
}

func TestMarkdownPreviewLoadingPlaceholderUsesThemePanel(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
			m := openMDPreviewModel(t, f, "/work/README.md")
			if dark {
				m.SetTheme("dark")
			} else {
				m.SetTheme("light")
			}
			host := &fakeMDHost{view: &fakeMDView{id: 7}}
			m.withWebHost(host, true)
			d := openDriverWithDelivery(t, m)
			showPreviewTab(t, d, "README.md")
			waitPaint(t, d, func() bool { return m.md.ready })

			snap := d.Snapshot()
			label, ok := paintedTextContaining(snap, "正在加载预览…")
			if !ok {
				t.Fatalf("loading placeholder is missing: %v", textValues(snap))
			}
			point := gfx.Point{X: label.Bounds.X + label.Bounds.Width/2, Y: label.Bounds.Y + label.Bounds.Height/2}
			color, ok := topFillAt(snap, point)
			if !ok {
				t.Fatal("loading placeholder painted no surface under its label")
			}
			want := m.filePreviewColors().panel
			if !sameFill(color, want) {
				t.Fatalf("loading placeholder surface = %+v, want panel %+v", color, want)
			}
		})
	}
}

func TestSourceEditorSaveReloadsMarkdownPreview(t *testing.T) {
	doc := "# 标题\n"
	mdCalls := 0
	f := md2xFake("")
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		if path != "/work/README.md" {
			return api.FileViewResponse{}, errors.New("not found")
		}
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(doc)), Text: doc, Revision: "r1", Editable: true}, nil
	}
	f.SaveFileFn = func(_ context.Context, _, path, body, _ string) (api.FileViewResponse, error) {
		doc = body
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(body)), Text: body, Revision: "r2", Editable: true}, nil
	}
	f.Md2xPreviewFn = func(context.Context, string, string, string) (app.Md2xPreview, error) {
		mdCalls++
		return app.Md2xPreview{HTML: []byte(`<!doctype html><html><body><p>hi</p></body></html>`), Version: "1.8.12"}, nil
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	if mdCalls != 1 {
		t.Fatalf("initial md2x calls = %d, want 1", mdCalls)
	}
	oldGen := m.md.gen
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(oldGen) + `"}`)
	waitPaint(t, d, func() bool { return m.md.painted })

	clickHit(t, d, "源码")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("改"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "保存")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Dirty || m.S.Panel.View.Revision != "r2" {
		t.Fatalf("save state = %+v", m.S.Panel.View)
	}

	clickHit(t, d, "预览")
	waitPaint(t, d, func() bool { return m.md.gen != oldGen && m.md.ready })
	if mdCalls != 2 {
		t.Fatalf("md2x calls after save = %d, want 2", mdCalls)
	}
	if m.md.key != mdDocKey("/work", "/work/README.md", doc) {
		t.Fatalf("preview key = %q, want the saved document", m.md.key)
	}
	// The old generation's painted signal must not clear the new loading state.
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(oldGen) + `"}`)
	if m.md.painted {
		t.Fatal("stale painted signal from the previous generation was accepted")
	}
	if !m.mdPreviewPrepare(&m.S.Panel.View).loading {
		t.Fatal("saved markdown preview skipped its loading state")
	}
}
