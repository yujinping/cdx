package platform

import (
	"testing"

	vapp "github.com/vivaui/viva/app"
)

type fakeHost struct {
	badges   []string
	notes    []vapp.Notification
	events   []vapp.NotificationEvents
	onReopen func()
	onQuit   func(func())
}

func (h *fakeHost) SetDockBadge(text string) { h.badges = append(h.badges, text) }
func (h *fakeHost) ShowNotification(n vapp.Notification, e vapp.NotificationEvents) (*vapp.NotificationHandle, error) {
	h.notes = append(h.notes, n)
	h.events = append(h.events, e)
	return nil, nil
}
func (h *fakeHost) OnReopen(f func())            { h.onReopen = f }
func (h *fakeHost) OnQuitRequest(f func(func())) { h.onQuit = f }

type fakeWindow struct {
	titles    []string
	shows     int
	attention int
}

func (w *fakeWindow) SetTitle(title string) error { w.titles = append(w.titles, title); return nil }
func (w *fakeWindow) Show()                       { w.shows++ }
func (w *fakeWindow) RequestAttention() error     { w.attention++; return nil }

func TestChromeSyncWritesTitleAndBadgeOnChangeOnly(t *testing.T) {
	host := &fakeHost{}
	win := &fakeWindow{}
	c := NewChrome(host, DefaultLocalConfig())
	c.SetWindow(win)
	c.Sync("● CDX", "●")
	c.Sync("● CDX", "●")
	c.Sync("CDX", "")
	if len(win.titles) != 2 || win.titles[0] != "● CDX" || win.titles[1] != "CDX" {
		t.Fatalf("titles = %q", win.titles)
	}
	if len(host.badges) != 2 || host.badges[0] != "●" || host.badges[1] != "" {
		t.Fatalf("badges = %q", host.badges)
	}
}

func TestChromeShouldNotify(t *testing.T) {
	local := DefaultLocalConfig()
	c := NewChrome(&fakeHost{}, local)
	if c.ShouldNotify() {
		t.Fatal("notifications are off by default")
	}
	local.Notify = true
	if c.ShouldNotify() {
		t.Fatal("the foreground window needs no notification")
	}
	c.SetActive(false)
	if !c.ShouldNotify() {
		t.Fatal("a background window with the setting on should notify")
	}
	c.SetActive(true)
	c.SetMinimized(true)
	if !c.ShouldNotify() {
		t.Fatal("a minimized window should notify")
	}
}

func TestChromeTurnCompletedShowsNotificationAndActivates(t *testing.T) {
	local := DefaultLocalConfig()
	local.Notify = true
	host := &fakeHost{}
	win := &fakeWindow{}
	c := NewChrome(host, local)
	c.SetWindow(win)
	c.SetActive(false)
	opened := ""
	c.OpenThread = func(id string) { opened = id }
	c.TurnCompleted(Notice{ThreadID: "t1", Title: "会话一", Preview: "做完了"})
	if len(host.notes) != 1 {
		t.Fatalf("notifications = %d, want 1", len(host.notes))
	}
	if n := host.notes[0]; n.Title != "会话一" || n.Body != "做完了" {
		t.Fatalf("notification = %+v", n)
	}
	host.events[0].OnActivate()
	if opened != "t1" {
		t.Fatalf("OpenThread = %q, want t1", opened)
	}
	if win.shows != 1 || win.attention != 1 {
		t.Fatalf("shows=%d attention=%d", win.shows, win.attention)
	}
}

func TestChromeTurnCompletedSilentWhenForeground(t *testing.T) {
	local := DefaultLocalConfig()
	local.Notify = true
	host := &fakeHost{}
	c := NewChrome(host, local)
	c.TurnCompleted(Notice{ThreadID: "t1", Preview: "x"})
	if len(host.notes) != 0 {
		t.Fatalf("foreground notifications = %d", len(host.notes))
	}
}

func TestChromeAttachWiresReopenAndQuit(t *testing.T) {
	path := t.TempDir() + "/cdx-desktop/config.json"
	local := LoadLocalConfig(path)
	local.Theme = "dark"
	host := &fakeHost{}
	win := &fakeWindow{}
	c := NewChrome(host, local)
	c.SetWindow(win)
	c.Attach()
	if host.onReopen == nil || host.onQuit == nil {
		t.Fatal("Attach should wire OnReopen and OnQuitRequest")
	}
	host.onReopen()
	if win.shows != 1 {
		t.Fatalf("reopen shows = %d", win.shows)
	}
	allowed := false
	host.onQuit(func() { allowed = true })
	if !allowed {
		t.Fatal("quit request should be allowed after saving")
	}
	if loaded := LoadLocalConfig(path); loaded.Theme != "dark" {
		t.Fatalf("quit did not save the config: theme = %q", loaded.Theme)
	}
}
