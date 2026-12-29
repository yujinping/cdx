package app

import (
	"context"
	"strconv"
	"time"
)

// ConnStatus is the SSE connection state shown in the sidebar and the banner.
type ConnStatus int

const (
	ConnConnecting ConnStatus = iota
	ConnConnected
	ConnDisconnected
)

func (c ConnStatus) String() string {
	switch c {
	case ConnConnected:
		return "connected"
	case ConnDisconnected:
		return "disconnected"
	default:
		return "connecting"
	}
}

// Toast is a short-lived status message (bottom of the window).
type Toast struct {
	ID      int
	Message string
	Expires time.Time
}

// Banner is the error strip above the conversation. Retry replays the action
// that failed; the UI calls RetryBanner (or re-invokes the action itself).
type Banner struct {
	Kind    string // "error" | "info"
	Message string
	Retry   func(ctx context.Context) error
}

const (
	defaultToastTTL   = 4 * time.Second
	connLostBannerMsg = "与 cdx 守护进程的连接已断开，正在重连…"
)

// Toast shows a short message with the default lifetime.
func (s *State) Toast(msg string) { s.ToastFor(msg, defaultToastTTL) }

// ToastFor shows a message that expires after ttl.
func (s *State) ToastFor(msg string, ttl time.Duration) {
	if msg == "" {
		return
	}
	if ttl <= 0 {
		ttl = defaultToastTTL
	}
	s.toastSeq++
	s.Toasts = append(s.Toasts, Toast{ID: s.toastSeq, Message: msg, Expires: s.now().Add(ttl)})
}

// PurgeToasts drops expired toasts. The UI calls this each frame (or on a
// timer); it is also called from ApplyEvent so tests never need a timer.
func (s *State) PurgeToasts() {
	now := s.now()
	out := s.Toasts[:0]
	for _, t := range s.Toasts {
		if t.Expires.After(now) {
			out = append(out, t)
		}
	}
	s.Toasts = out
}

// DismissToast removes one toast by ID.
func (s *State) DismissToast(id int) {
	for i, t := range s.Toasts {
		if t.ID == id {
			s.Toasts = append(s.Toasts[:i], s.Toasts[i+1:]...)
			return
		}
	}
}

// PushBanner shows the error strip. A nil retry means the banner only informs.
func (s *State) PushBanner(msg string, retry func(context.Context) error) {
	if msg == "" {
		return
	}
	s.Banner = &Banner{Kind: "error", Message: msg, Retry: retry}
}

// ClearBanner hides the error strip (success, switching threads, Esc).
func (s *State) ClearBanner() { s.Banner = nil }

// RetryBanner replays the failed action. A successful retry clears the banner.
func (s *State) RetryBanner(ctx context.Context) error {
	if s.Banner == nil || s.Banner.Retry == nil {
		return nil
	}
	err := s.Banner.Retry(ctx)
	if err == nil {
		s.Banner = nil
	}
	return err
}

// SetConn records the SSE connection state. Losing the connection raises the
// banner; regaining it clears only the connection banner, never an unrelated
// error the user is looking at.
func (s *State) SetConn(status ConnStatus) {
	s.Conn = status
	switch status {
	case ConnDisconnected:
		if s.Banner == nil {
			retry := s.Reconnect
			s.PushBanner(connLostBannerMsg, retry)
			s.connBanner = true
		}
	case ConnConnected:
		if s.connBanner && s.Banner != nil {
			s.Banner = nil
		}
		s.connBanner = false
	}
}

type sentinelError string

func (e sentinelError) Error() string { return string(e) }

const (
	errNoUploadPath sentinelError = "上传失败：没有返回路径"
	errNoThreadID   sentinelError = "thread/start 没有返回会话 ID"
)

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
