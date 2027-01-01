package ui

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app/apptest"
	"github.com/yujinping/cdx/desktop/cdxclient"
)

func editableFileFake(text, revision string, save func(string) (string, error)) *apptest.Fake {
	f := &apptest.Fake{}
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(text)), Text: text, Revision: revision, Editable: true}, nil
	}
	f.SaveFileFn = func(_ context.Context, _, path, value, _ string) (api.FileViewResponse, error) {
		if save != nil {
			var err error
			value, err = save(value)
			if err != nil {
				return api.FileViewResponse{}, err
			}
		}
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(value)), Text: value, Revision: "r2", Editable: true}, nil
	}
	return f
}

func openEditableSource(t *testing.T, f *apptest.Fake) (*Model, *vapp.Driver) {
	t.Helper()
	m, _ := newTestModel(t)
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), "/work/README.md"); err != nil {
		t.Fatal(err)
	}
	m.S.SetFileViewMode("source")
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "README.md")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	return m, d
}

func focusSourceEditorEnd(t *testing.T, m *Model, d *vapp.Driver) {
	t.Helper()
	clickHit(t, d, "文件源码")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	n := utf8.RuneCountInString(m.panel.source.Document.String())
	m.panel.source.Document.SetSelection(text.Range{Start: n, End: n})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
}

func TestSourceEditorEditsAndSavesMarkdown(t *testing.T) {
	original := "# README\n<div align=\"center\">hello</div>\n"
	var saved string
	f := editableFileFake(original, "r1", func(value string) (string, error) {
		saved = value
		return value, nil
	})
	m, d := openEditableSource(t, f)
	if m.panel.source == nil || m.panel.source.Document == nil {
		t.Fatal("eligible source file did not build an editable code editor")
	}
	if got := m.panel.source.Document.String(); got != original {
		t.Fatalf("editor text = %q, want %q", got, original)
	}
	if m.panel.source.Snapshot.ReadOnly || !m.panel.source.Snapshot.LineNumbers {
		t.Fatalf("editor snapshot = ReadOnly:%v LineNumbers:%v", m.panel.source.Snapshot.ReadOnly, m.panel.source.Snapshot.LineNumbers)
	}

	focusSourceEditorEnd(t, m, d)
	if err := d.Type("tail"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Panel.View.Dirty || !hasText(d.Snapshot(), "未保存") {
		t.Fatal("editing did not mark the source as dirty")
	}
	before := m.panel.source
	clickHit(t, d, "保存")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if saved != original+"tail" {
		t.Fatalf("saved text = %q", saved)
	}
	if m.S.Panel.View.Dirty || m.S.Panel.View.Revision != "r2" {
		t.Fatalf("saved state = dirty:%v revision:%q", m.S.Panel.View.Dirty, m.S.Panel.View.Revision)
	}
	if m.panel.source != before {
		t.Fatal("save rebuilt the code editor instead of keeping cursor and undo history")
	}
}

func TestSourceEditorPreservesCRLFAndPrimarySave(t *testing.T) {
	original := "line one\r\nline two\r\n"
	var saved string
	f := editableFileFake(original, "r1", func(value string) (string, error) {
		saved = value
		return value, nil
	})
	m, d := openEditableSource(t, f)
	if got := m.panel.source.Document.String(); got != "line one\nline two\n" {
		t.Fatalf("editor text = %q", got)
	}
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("中文"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ShortcutChord(vui.Primary, 's'); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if want := "line one\r\nline two\r\n中文"; saved != want {
		t.Fatalf("primary-S saved %q, want %q", saved, want)
	}
}

func TestSourceEditorBlocksPreviewUntilDiscard(t *testing.T) {
	original := "# README\n"
	f := editableFileFake(original, "r1", nil)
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
	if m.S.Panel.View.Mode != "source" {
		t.Fatalf("dirty source switched to %q without asking", m.S.Panel.View.Mode)
	}
	if !hasText(d.Snapshot(), "未保存的更改") {
		t.Fatalf("discard prompt is missing: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "放弃更改")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Mode != "preview" {
		t.Fatalf("preview did not continue after discard: mode=%q", m.S.Panel.View.Mode)
	}
	if got := m.panel.source.Document.String(); got != original {
		t.Fatalf("discard left editor text %q", got)
	}
}

func TestSourceEditorConflictKeepsDraftAndReloadsOnlyAfterConfirm(t *testing.T) {
	original := "# README\n"
	external := "# README\n\nexternal\n"
	loads := 0
	f := editableFileFake(original, "r1", nil)
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		loads++
		textValue, revision := original, "r1"
		if loads > 1 {
			textValue, revision = external, "r3"
		}
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(textValue)), Text: textValue, Revision: revision, Editable: true}, nil
	}
	f.SaveFileFn = func(context.Context, string, string, string, string) (api.FileViewResponse, error) {
		return api.FileViewResponse{}, &cdxclient.Error{Status: 409, Code: "file_conflict", Message: "文件已被外部修改，请重新载入"}
	}
	m, d := openEditableSource(t, f)
	focusSourceEditorEnd(t, m, d)
	if err := d.Type("local"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "保存")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Panel.View.Conflict || !strings.Contains(m.S.Panel.View.SaveError, "外部修改") {
		t.Fatalf("conflict state = %+v", m.S.Panel.View)
	}
	if got := m.panel.source.Document.String(); !strings.HasSuffix(got, "local") {
		t.Fatalf("conflict discarded local draft: %q", got)
	}
	clickHit(t, d, "重新载入…")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "放弃并重新载入？") {
		t.Fatalf("reload confirmation is missing: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "放弃并重新载入")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Panel.View.Text != external || m.panel.source.Document.String() != external {
		t.Fatalf("reload left text = state %q editor %q", m.S.Panel.View.Text, m.panel.source.Document.String())
	}
}
