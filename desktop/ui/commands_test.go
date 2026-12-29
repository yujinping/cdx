package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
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
