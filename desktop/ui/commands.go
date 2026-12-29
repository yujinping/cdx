package ui

import (
	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
)

// Commands are the page-level actions the native menu bar runs. Each runs on
// the window thread, where menu selections and window callbacks arrive.
type Commands struct {
	NewThread        func()
	ToggleSearch     func()
	TogglePalette    func()
	ToggleSidebar    func()
	ToggleRightPanel func()
	ToggleTheme      func()
	OpenSettings     func()
	OpenDiag         func()
	Edit             func(command string)
	OpenThread       func(threadID string)
}

// Commands returns this model's menu commands.
func (m *Model) Commands() Commands {
	return Commands{
		NewThread:        m.newThread,
		ToggleSearch:     m.toggleSearch,
		TogglePalette:    m.togglePalette,
		ToggleSidebar:    func() { _ = m.S.ToggleSidebar() },
		ToggleRightPanel: func() { _ = m.S.ToggleRightPanel() },
		ToggleTheme:      m.ToggleTheme,
		OpenSettings:     m.openSettings,
		OpenDiag:         m.openDiag,
		Edit:             m.EditCommand,
		OpenThread:       m.OpenThread,
	}
}

// OpenThread switches to a thread from outside a click handler — a completion
// notification's click — and wakes the window so the new thread is painted.
// The fetch runs off the window thread; OpenThread blocks on the daemon round
// trips and a notification click arrives inside the window's event loop.
func (m *Model) OpenThread(id string) {
	if m.S == nil || id == "" {
		return
	}
	ctx := m.Context()
	m.S.OpenThreadAsync(ctx, id, func(fn func()) { m.post(ctx, fn) })
}

// ShowAbout reports the desktop version and the daemon's in a toast.
func (m *Model) ShowAbout(version string) {
	msg := "CDX Desktop " + version
	if m.S != nil && m.S.Version != "" {
		msg += " · 守护进程 " + m.S.Version
	}
	m.toast(msg)
}

// EditCommand runs one standard edit command ("undo", "redo", "cut", "copy",
// "paste", "select-all") on the composer's text editor. The native Edit menu
// calls it for a mouse selection; the same chords reach the editor directly
// from the keyboard.
func (m *Model) EditCommand(command string) {
	ed := m.draftField.GetEditor()
	if ed == nil {
		return
	}
	switch command {
	case "undo":
		ed.Undo()
		m.syncDraft()
	case "redo":
		ed.Redo()
		m.syncDraft()
	case "select-all":
		ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
	case "copy", "cut":
		sel := ed.Selection()
		if sel.Start >= sel.End {
			return
		}
		runes := []rune(ed.String())
		if sel.Start < 0 {
			sel.Start = 0
		}
		if sel.End > len(runes) {
			sel.End = len(runes)
		}
		if sel.Start >= sel.End {
			return
		}
		if err := m.clipboardWrite(string(runes[sel.Start:sel.End])); err != nil {
			return
		}
		if command == "cut" {
			ed.Insert("")
			m.syncDraft()
		}
	case "paste":
		value, err := m.clipboardRead()
		if err != nil || value == "" {
			return
		}
		ed.Paste(value)
		m.syncDraft()
	}
}

// clipboardRead and clipboardWrite go through the app's system clipboard by
// default; tests and E2E runs point the model's seams at a private clipboard
// instead, since a menu command can run outside any page paint (where
// ui.SetClipboardText has no page to ask).
func (m *Model) clipboardRead() (string, error) {
	if m.readClipboard != nil {
		return m.readClipboard()
	}
	return vapp.ClipboardText()
}

func (m *Model) clipboardWrite(value string) error {
	if m.writeClipboard != nil {
		return m.writeClipboard(value)
	}
	return vapp.SetClipboardText(value)
}
