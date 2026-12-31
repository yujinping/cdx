package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"github.com/yujinping/cdx/desktop/platform"
)

// composerModel builds the page model with a private clipboard so the edit
// commands never touch the system one.
func composerModel(t *testing.T) (*Model, *string) {
	t.Helper()
	m, _ := newTestModel(t)
	clip := ""
	m.readClipboard = func() (string, error) { return clip, nil }
	m.writeClipboard = func(v string) error { clip = v; return nil }
	return m, &clip
}

func TestEditCommandWorksOnTheComposerField(t *testing.T) {
	m, clip := composerModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("hello world"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.draft != "hello world" {
		t.Fatalf("draft = %q", m.draft)
	}

	m.EditCommand("select-all")
	m.EditCommand("copy")
	if *clip != "hello world" {
		t.Fatalf("clipboard = %q, want the whole draft", *clip)
	}

	m.EditCommand("cut")
	if got := m.draftField.Text(); got != "" {
		t.Fatalf("draft after cut = %q", got)
	}

	m.EditCommand("paste")
	if got := m.draftField.Text(); got != "hello world" {
		t.Fatalf("draft after paste = %q", got)
	}
	if m.draft != "hello world" {
		t.Fatalf("mirror draft after paste = %q", m.draft)
	}

	m.EditCommand("undo")
	if got := m.draftField.Text(); got == "hello world" {
		t.Fatalf("undo did not change the draft: %q", got)
	}
	m.EditCommand("redo")
	if got := m.draftField.Text(); got != "hello world" {
		t.Fatalf("draft after redo = %q", got)
	}
}

func TestEditCommandCopyWithoutSelectionIsANoOp(t *testing.T) {
	m, clip := composerModel(t)
	openDriver(t, m)
	m.draftField.SetText("abc")
	m.EditCommand("copy")
	if *clip != "" {
		t.Fatalf("clipboard = %q, want empty", *clip)
	}
	m.EditCommand("select-all")
	m.EditCommand("copy")
	if *clip != "abc" {
		t.Fatalf("clipboard = %q, want abc", *clip)
	}
}

func TestCommandsWireTheModelActions(t *testing.T) {
	m, _ := composerModel(t)
	cmds := m.Commands()
	if cmds.NewThread == nil || cmds.ToggleSearch == nil || cmds.TogglePalette == nil ||
		cmds.ToggleSidebar == nil || cmds.ToggleRightPanel == nil || cmds.ToggleTheme == nil ||
		cmds.OpenSettings == nil || cmds.OpenDiag == nil || cmds.Edit == nil || cmds.OpenThread == nil {
		t.Fatalf("Commands returned a nil action: %+v", cmds)
	}
	cmds.TogglePalette()
	if !m.paletteOpen {
		t.Fatal("TogglePalette did not open the palette")
	}
	cmds.ToggleSearch()
	if !m.searchOpen {
		t.Fatal("ToggleSearch did not open the search bar")
	}
	cmds.ToggleTheme()
	if !m.Dark() {
		t.Fatal("ToggleTheme did not switch to dark")
	}
}

func TestShowAboutNamesDesktopAndDaemonVersions(t *testing.T) {
	m, _ := composerModel(t)
	m.S.Version = "1.2.3"
	m.ShowAbout("0.9.0")
	if len(m.S.Toasts) == 0 {
		t.Fatal("ShowAbout did not toast")
	}
	last := m.S.Toasts[len(m.S.Toasts)-1]
	if last.Message != "CDX Desktop 0.9.0 · 守护进程 1.2.3" {
		t.Fatalf("about toast = %q", last.Message)
	}
}

func TestOpenThreadDoesNotBlockTheWindowThread(t *testing.T) {
	m, f := newTestModel(t)
	ctx, cancel := context.WithCancel(context.Background())
	m.ctx = ctx
	t.Cleanup(cancel)

	release := make(chan struct{})
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			<-release
			return json.RawMessage(`{"thread":{"id":"t9","name":"会话九","cwd":"/repo"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, fmt.Errorf("unexpected rpc %s", method)
	}

	// A bound Delivery so the background OpenThread can hand its wake-up to
	// this test's window loop (d.Paint drains it).
	page := vui.NewPage(m.PageConfig())
	cfg := desktop.Configure(page, vapp.Config{Title: "CDX", Width: 1200, Height: 800, Delivery: m.D})
	d, err := vapp.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver: %v", err)
	}
	t.Cleanup(d.Close)

	done := make(chan struct{})
	go func() {
		m.OpenThread("t9")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("OpenThread blocked its caller on the daemon round trip")
	}

	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for m.S.CurrentID != "t9" {
		if time.Now().After(deadline) {
			t.Fatalf("OpenThread did not switch the conversation (id=%q)", m.S.CurrentID)
		}
		if err := d.Paint(); err != nil {
			t.Fatalf("Paint: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCommandsWireCLIInstall(t *testing.T) {
	m, _ := composerModel(t)
	cmds := m.Commands()
	if cmds.InstallCLI == nil || cmds.UninstallCLI == nil {
		t.Fatalf("Commands returned a nil CLI action: %+v", cmds)
	}
	m.installCLI = func() (platform.CLIInstallResult, error) {
		return platform.CLIInstallResult{Link: "/Users/me/.local/bin/cdx", Target: "/Applications/cdx-desktop.app/Contents/MacOS/cdx", InPATH: true}, nil
	}
	m.uninstallCLI = func() (platform.CLIInstallResult, error) {
		return platform.CLIInstallResult{Link: "/Users/me/.local/bin/cdx", Removed: true}, nil
	}
	cmds.InstallCLI()
	if got := lastToast(m); got != "已安装命令行工具：/Users/me/.local/bin/cdx" {
		t.Fatalf("install toast = %q", got)
	}
	cmds.UninstallCLI()
	if got := lastToast(m); got != "已卸载命令行工具：/Users/me/.local/bin/cdx" {
		t.Fatalf("uninstall toast = %q", got)
	}
}

func TestCLIInstallToastMessages(t *testing.T) {
	for _, tc := range []struct {
		name    string
		res     platform.CLIInstallResult
		err     error
		install bool
		want    string // exact, or a substring when prefixed with "~"
	}{
		{
			name: "install off PATH explains how to add it",
			res:  platform.CLIInstallResult{Link: "/Users/me/.local/bin/cdx", InPATH: false},
			install: true,
			want: "~不在 PATH",
		},
		{
			name: "install off PATH names the export line",
			res:  platform.CLIInstallResult{Link: "/Users/me/.local/bin/cdx", InPATH: false},
			install: true,
			want: `~export PATH="/Users/me/.local/bin:$PATH"`,
		},
		{
			name:    "already installed",
			res:     platform.CLIInstallResult{Link: "/usr/local/bin/cdx", AlreadyInstalled: true, InPATH: true},
			install: true,
			want:    "命令行工具已安装：/usr/local/bin/cdx",
		},
		{
			name:    "install failure",
			err:     errors.New("已存在同名文件 /usr/local/bin/cdx，未覆盖"),
			install: true,
			want:    "安装命令行工具失败：已存在同名文件 /usr/local/bin/cdx，未覆盖",
		},
		{
			name:    "nothing to uninstall",
			install: false,
			want:    "未安装命令行工具",
		},
		{
			name:    "uninstall failure",
			err:     errors.New("permission denied"),
			install: false,
			want:    "卸载命令行工具失败：permission denied",
		},
	} {
		got := cliInstallMessage(tc.res, tc.err, tc.install)
		if strings.HasPrefix(tc.want, "~") {
			if !strings.Contains(got, tc.want[1:]) {
				t.Errorf("%s: message = %q, want it to contain %q", tc.name, got, tc.want[1:])
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s: message = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func lastToast(m *Model) string {
	if len(m.S.Toasts) == 0 {
		return ""
	}
	return m.S.Toasts[len(m.S.Toasts)-1].Message
}
