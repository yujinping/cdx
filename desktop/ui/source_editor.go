package ui

import (
	"strings"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/window"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

const (
	filePromptOpen    = "open"
	filePromptMode    = "mode"
	filePromptTab     = "tab"
	filePromptClose   = "close"
	filePromptDiscard = "discard"
)

// filePromptState remembers the operation that was blocked because the source
// editor contains unsaved text. Open is owned by vui.Modal so cancellation and
// Escape keep the same semantics as the other dialogs.
type filePromptState struct {
	Open  bool
	Kind  string
	Path  string
	TabID string
	Mode  string
}

func isMarkdownFilePath(path string) bool {
	ext := strings.ToLower(path)
	return strings.HasSuffix(ext, ".md") || strings.HasSuffix(ext, ".markdown")
}

func (m *Model) fileViewIsSource(v *app.FileViewState) bool {
	return !isMarkdownFilePath(v.Path) || v.Mode == "source"
}

func (m *Model) sourceFileEditable(v *app.FileViewState) bool {
	return v != nil && v.Editable && !v.Degraded && !v.Loading && v.Error == ""
}

func normalizeSourceText(value string) (body, eol string) {
	eol = "\n"
	if strings.Contains(value, "\r\n") {
		eol = "\r\n"
		value = strings.ReplaceAll(value, "\r\n", "\n")
	}
	return value, eol
}

func encodeSourceText(body, eol string) string {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if eol == "\r\n" {
		return strings.ReplaceAll(body, "\n", "\r\n")
	}
	return body
}

func (m *Model) prepareSourceEditor(v *app.FileViewState) {
	if !m.fileViewIsSource(v) || !m.sourceFileEditable(v) {
		return
	}
	m.syncPanelCaches()
	ed := m.panel.source
	if ed == nil || m.panel.srcPath != v.Path || m.panel.srcRevision != v.Revision {
		body, eol := normalizeSourceText(v.Text)
		document := text.NewEditor(body)
		document.SetCode(text.CodeOptions{TabWidth: 4, AutoIndent: true})
		ed = codeeditor.New(document)
		ed.Snapshot.LineNumbers = true
		ed.Snapshot.CurrentLine = true
		ed.Snapshot.MatchBrackets = true
		ed.Snapshot.ShowCaret = true
		ed.Snapshot.FontSize = 12
		ed.Snapshot.TabWidth = 4
		ed.Snapshot.ReadOnly = false
		ed.Key = m.sourceEditorKey
		ed.Text = func(window.TextInputContext) *window.TextInput {
			return &window.TextInput{Editor: document}
		}
		m.panel.source = ed
		m.panel.srcPath = v.Path
		m.panel.srcRevision = v.Revision
		m.panel.srcEOL = eol
	}
	value := ed.Document.String()
	ed.Snapshot.Language = syntax.LanguageForPath(v.Path)
	ed.Snapshot.Highlight = nil
	ed.Snapshot.HighlightLine = syntax.NewLine(syntax.PaletteFor(m.Dark()), value)
	m.S.SetFileViewDraft(encodeSourceText(value, m.panel.srcEOL))
}

func (m *Model) sourceEditorKey(event gfx.KeyEvent) gfx.EventResult {
	if ed := m.panel.source; ed == nil || ed.Document == nil {
		return gfx.EventResult{}
	}
	if event.Modifiers&vui.Primary != 0 && strings.EqualFold(event.Text, "s") {
		if !event.Release {
			_, _ = m.saveSourceEditor()
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	ed := m.panel.source
	if command, ok := components.CodeEditorCommandForKey(event); ok && command.Apply(ed.Document) {
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	value := ed.Document.String()
	to := ed.Code.Move(value, ed.Document.ByteOffset(ed.Document.Caret()), movement)
	ed.Document.MoveTo(utf8.RuneCountInString(value[:to]), extend)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *Model) sourceEditorView(v *app.FileViewState) bool {
	m.prepareSourceEditor(v)
	// A buffer left over from another file (or from an editable file when the
	// current one is degraded or not lossless UTF-8) must never be shown.
	if m.panel.source == nil || m.panel.srcPath != v.Path || !m.sourceFileEditable(v) {
		return false
	}
	m.panel.source.Snapshot.ScrollbarID = vui.ID()
	m.panel.source.Snapshot.HorizontalScrollbarID = vui.ID()
	codeeditor.View("文件源码", m.panel.source).FillWidth().Grow(1)
	return true
}

func (m *Model) sourceEditorSaveText() string {
	if m.panel.source == nil || m.panel.source.Document == nil {
		return ""
	}
	return encodeSourceText(m.panel.source.Document.String(), m.panel.srcEOL)
}

func (m *Model) sourceBufferDirty() bool {
	v := &m.S.Panel.View
	if m.panel.source == nil || m.panel.srcPath != v.Path || !m.sourceFileEditable(v) {
		return v.Dirty
	}
	m.S.SetFileViewDraft(m.sourceEditorSaveText())
	return v.Dirty
}

func (m *Model) saveSourceEditor() (bool, error) {
	v := &m.S.Panel.View
	if m.panel.source == nil || m.panel.srcPath != v.Path || !m.sourceFileEditable(v) {
		return false, nil
	}
	value := m.sourceEditorSaveText()
	m.S.SetFileViewDraft(value)
	if !v.Dirty {
		return true, nil
	}
	err := m.S.SaveFileView(m.Context(), value)
	if err != nil {
		m.toast("保存失败：" + err.Error())
		return false, err
	}
	m.panel.srcPath = v.Path
	m.panel.srcRevision = v.Revision
	m.panel.srcEOL = "\n"
	if strings.Contains(v.Text, "\r\n") {
		m.panel.srcEOL = "\r\n"
	}
	m.toast("已保存")
	return true, nil
}

func (m *Model) discardSourceEditorChanges() {
	m.S.DiscardFileViewChanges()
	m.panel.source = nil
	m.panel.srcPath = ""
	m.panel.srcRevision = ""
	m.panel.srcEOL = ""
}

func (m *Model) askFilePrompt(kind, path, tabID, mode string) {
	m.filePrompt = filePromptState{Open: true, Kind: kind, Path: path, TabID: tabID, Mode: mode}
}

func (m *Model) performFilePrompt(p filePromptState) {
	switch p.Kind {
	case filePromptOpen:
		m.openFileNow(p.Path)
	case filePromptMode:
		m.S.SetFileViewMode(p.Mode)
	case filePromptTab:
		m.mainTab = p.TabID
	case filePromptClose:
		m.closeMainTabNow(p.TabID)
	case filePromptDiscard:
		// The discard already happened before this method was called.
	}
}

func (m *Model) requestFileViewMode(mode string) {
	if mode != "source" && m.fileViewIsSource(&m.S.Panel.View) && m.sourceBufferDirty() {
		m.askFilePrompt(filePromptMode, "", "", mode)
		return
	}
	m.S.SetFileViewMode(mode)
}

func (m *Model) requestMainTab(tab *app.Tab) {
	if tab == nil {
		return
	}
	if tab.Kind == app.TabKindView && tab.Path != m.S.Panel.View.Path && m.sourceBufferDirty() {
		m.askFilePrompt(filePromptTab, tab.Path, tab.ID, "")
		return
	}
	m.mainTab = tab.ID
}

func (m *Model) filePromptModal() {
	if m.fileReloadConfirm {
		vui.Modal(&m.fileReloadConfirm, "放弃并重新载入？", vui.ModalSpec{Width: 420}, func() {
			vui.Wrap("磁盘上的文件已被修改。重新载入会丢弃当前编辑器里的未保存内容。")
		}, func() {
			if vui.Button("取消").Small().Clicked() {
				m.fileReloadConfirm = false
			}
			if vui.Button("放弃并重新载入").Small().Danger().Clicked() {
				m.fileReloadConfirm = false
				m.panel.source = nil
				m.panel.srcPath = ""
				m.panel.srcRevision = ""
				m.panel.srcEOL = ""
				if err := m.S.ReloadFileView(m.Context()); err != nil {
					m.toast("重新载入失败：" + err.Error())
				}
			}
		})
		return
	}
	if !m.filePrompt.Open {
		return
	}
	prompt := m.filePrompt
	vui.Modal(&m.filePrompt.Open, "未保存的更改", vui.ModalSpec{Width: 420}, func() {
		vui.Wrap("当前文件有尚未保存的更改。保存后会继续刚才的操作，或放弃这些更改。")
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.filePrompt = filePromptState{}
		}
		if vui.Button("放弃更改").Small().Danger().Clicked() {
			m.filePrompt = filePromptState{}
			m.discardSourceEditorChanges()
			m.prepareSourceEditor(&m.S.Panel.View)
			m.performFilePrompt(prompt)
		}
		if vui.Button("保存并继续").Small().Primary().Clicked() {
			m.filePrompt = filePromptState{}
			if saved, _ := m.saveSourceEditor(); saved {
				m.performFilePrompt(prompt)
			}
		}
	})
}
