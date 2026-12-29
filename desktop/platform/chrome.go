package platform

import (
	vapp "github.com/vivaui/viva/app"
)

// Host is the part of the Viva application the OS chrome drives: the Dock
// badge, notifications, the reopen (Dock click) and quit requests.
type Host interface {
	SetDockBadge(text string)
	ShowNotification(vapp.Notification, vapp.NotificationEvents) (*vapp.NotificationHandle, error)
	OnReopen(func())
	OnQuitRequest(func(allow func()))
}

// Window is the part of the Viva window the OS chrome drives: its title bar
// text and bringing it in front of the user.
type Window interface {
	SetTitle(string) error
	Show()
	RequestAttention() error
}

// Notice is a finished turn ready for the OS notification sink.
type Notice struct {
	ThreadID string
	Title    string
	Preview  string
}

// Chrome keeps the OS-level chrome in step with the page: the window title
// and Dock badge follow the unread badge, a finished turn raises a system
// notification when the app is in the background and the user asked for one,
// and the Dock click / second launch brings the window back.
//
// Every method runs on the window thread (paint, delivery updates, window
// callbacks), so it holds no lock.
type Chrome struct {
	host  Host
	win   Window
	local *LocalConfig

	// active is whether the window has the keyboard; minimized is whether the
	// user sent it to the Dock. Together they stand in for the Web UI's
	// document.hidden check: a notification is only worth showing while the
	// user is looking at something else.
	active    bool
	minimized bool

	lastTitle string
	lastBadge string

	// OpenThread, when set, switches the page to a thread — a notification
	// click does that before bringing the window forward.
	OpenThread func(threadID string)
}

// NewChrome starts with the window assumed active: the app opens in front.
func NewChrome(host Host, local *LocalConfig) *Chrome {
	return &Chrome{host: host, local: local, active: true}
}

// SetWindow hands over the window once it exists.
func (c *Chrome) SetWindow(win Window) { c.win = win }

// Attach registers the OS-level callbacks: a Dock click shows the window again
// and a quit request saves the local config before the app exits.
func (c *Chrome) Attach() {
	if c.host == nil {
		return
	}
	c.host.OnReopen(func() { c.BringForward() })
	c.host.OnQuitRequest(func(allow func()) {
		c.Save()
		allow()
	})
}

// Save writes the local config (theme, window frame, widths, toggles).
func (c *Chrome) Save() {
	if c.local != nil {
		_ = c.local.Save()
	}
}

// SetActive records whether the window has the keyboard.
func (c *Chrome) SetActive(active bool) { c.active = active }

// SetMinimized records whether the window is in the Dock.
func (c *Chrome) SetMinimized(minimized bool) { c.minimized = minimized }

// Foreground reports whether the user is looking at the window right now.
func (c *Chrome) Foreground() bool { return c.active && !c.minimized }

// Sync mirrors the model's window title and attention badge onto the OS: the
// title bar text always, the Dock badge when it changes ("●2" or "").
func (c *Chrome) Sync(title, badge string) {
	if c.win != nil && title != c.lastTitle {
		if err := c.win.SetTitle(title); err == nil {
			c.lastTitle = title
		}
	}
	if c.host != nil && badge != c.lastBadge {
		c.host.SetDockBadge(badge)
		c.lastBadge = badge
	}
}

// BringForward shows the window and asks the desktop to draw attention to it
// when it is in the background: a Dock bounce for a second launch.
func (c *Chrome) BringForward() {
	if c.win == nil {
		return
	}
	c.win.Show()
	_ = c.win.RequestAttention()
}

// ShouldNotify decides whether a finished turn is worth a system notification:
// the user turned notifications on and the window is not in front of them,
// mirroring the Web UI's notifyEnabled() && document.hidden check.
func (c *Chrome) ShouldNotify() bool {
	if c.local == nil || !c.local.Notify {
		return false
	}
	return !c.Foreground()
}

// TurnCompleted raises the system notification for a finished turn. Clicking
// it switches to the thread and brings the window forward; an error from the
// platform is ignored because notifications are advisory (a missing bundle id
// or a denied permission must not break the turn).
func (c *Chrome) TurnCompleted(n Notice) {
	if !c.ShouldNotify() || c.host == nil {
		return
	}
	title := n.Title
	if title == "" {
		title = "CDX"
	}
	body := n.Preview
	if body == "" {
		body = "回合已完成"
	}
	_, _ = c.host.ShowNotification(vapp.Notification{Title: title, Body: body}, vapp.NotificationEvents{
		OnActivate: func() {
			if c.OpenThread != nil && n.ThreadID != "" {
				c.OpenThread(n.ThreadID)
			}
			c.BringForward()
		},
	})
}
