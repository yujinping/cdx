package ui

import (
	"fmt"
	"path/filepath"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"

	"github.com/yujinping/cdx/desktop/platform"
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
	InstallCLI       func()
	UninstallCLI     func()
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
		InstallCLI:       m.InstallCLI,
		UninstallCLI:     m.UninstallCLI,
	}
}

// InstallCLI links the cdx binary bundled with the app into a directory on the
// user's PATH and toasts the outcome.
func (m *Model) InstallCLI() {
	fn := m.installCLI
	if fn == nil {
		fn = platform.InstallCLI
	}
	res, err := fn()
	m.toast(cliInstallMessage(res, err, true))
}

// UninstallCLI removes the cdx symlink the app created and toasts the outcome.
func (m *Model) UninstallCLI() {
	fn := m.uninstallCLI
	if fn == nil {
		fn = platform.UninstallCLI
	}
	res, err := fn()
	m.toast(cliInstallMessage(res, err, false))
}

// cliInstallMessage is the toast text for an install/uninstall outcome.
func cliInstallMessage(res platform.CLIInstallResult, err error, install bool) string {
	if install {
		switch {
		case err != nil:
			return "安装命令行工具失败：" + err.Error()
		case res.AlreadyInstalled:
			return "命令行工具已安装：" + res.Link
		case !res.InPATH:
			return fmt.Sprintf("已安装命令行工具：%s（该目录不在 PATH，请执行 export PATH=\"%s:$PATH\" 后重开终端）",
				res.Link, filepath.Dir(res.Link))
		default:
			return "已安装命令行工具：" + res.Link
		}
	}
	switch {
	case err != nil:
		return "卸载命令行工具失败：" + err.Error()
	case !res.Removed:
		return "未安装命令行工具"
	default:
		return "已卸载命令行工具：" + res.Link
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
	m.S.OpenThreadAsync(ctx, id, func(fn func()) {
		m.post(ctx, func() {
			fn()
			if m.S.CurrentID == id {
				m.expandOpenedThread()
			}
		})
	})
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
