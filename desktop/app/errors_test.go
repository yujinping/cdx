package app

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestToastLifecycle(t *testing.T) {
	s, _ := testState()
	now := time.Unix(1000, 0)
	s.Now = func() time.Time { return now }

	s.Toast("")
	if len(s.Toasts) != 0 {
		t.Fatalf("empty toast added: %+v", s.Toasts)
	}
	s.Toast("a")
	if len(s.Toasts) != 1 || !s.Toasts[0].Expires.Equal(now.Add(defaultToastTTL)) {
		t.Fatalf("default expiry = %+v", s.Toasts)
	}
	s.ToastFor("b", 10*time.Second)
	s.ToastFor("c", -1) // falls back to default TTL
	if len(s.Toasts) != 3 {
		t.Fatalf("toasts = %+v", s.Toasts)
	}
	if !s.Toasts[1].Expires.Equal(now.Add(10 * time.Second)) {
		t.Fatalf("custom ttl = %+v", s.Toasts[1])
	}
	if !s.Toasts[2].Expires.Equal(now.Add(defaultToastTTL)) {
		t.Fatalf("negative ttl should use default = %+v", s.Toasts[2])
	}
	// IDs are unique and increasing.
	if s.Toasts[0].ID == s.Toasts[1].ID || s.Toasts[1].ID == s.Toasts[2].ID {
		t.Fatalf("duplicate toast ids: %+v", s.Toasts)
	}

	now = now.Add(5 * time.Second)
	s.PurgeToasts()
	if len(s.Toasts) != 1 || s.Toasts[0].Message != "b" {
		t.Fatalf("purged = %+v", s.Toasts)
	}
	now = now.Add(6 * time.Second)
	s.PurgeToasts()
	if len(s.Toasts) != 0 {
		t.Fatalf("all should be expired: %+v", s.Toasts)
	}

	s.Toast("x")
	s.Toast("y")
	id := s.Toasts[0].ID
	s.DismissToast(id)
	if len(s.Toasts) != 1 || s.Toasts[0].Message != "y" {
		t.Fatalf("dismiss = %+v", s.Toasts)
	}
	s.DismissToast(99999)
	if len(s.Toasts) != 1 {
		t.Fatal("dismiss missing changed toasts")
	}
}

func TestBannerRetry(t *testing.T) {
	s, _ := testState()
	s.PushBanner("", nil)
	if s.Banner != nil {
		t.Fatal("empty banner pushed")
	}
	// RetryBanner with no banner is a no-op.
	if err := s.RetryBanner(context.Background()); err != nil {
		t.Fatal(err)
	}

	calls := 0
	fail := true
	s.PushBanner("加载失败", func(context.Context) error {
		calls++
		if fail {
			return errTest
		}
		return nil
	})
	if s.Banner == nil || s.Banner.Kind != "error" || s.Banner.Message != "加载失败" {
		t.Fatalf("banner = %+v", s.Banner)
	}
	err := s.RetryBanner(context.Background())
	if err != errTest || calls != 1 {
		t.Fatalf("retry fail = %v calls=%d", err, calls)
	}
	if s.Banner == nil {
		t.Fatal("failed retry cleared banner")
	}
	fail = false
	if err := s.RetryBanner(context.Background()); err != nil || calls != 2 {
		t.Fatalf("retry success = %v calls=%d", err, calls)
	}
	if s.Banner != nil {
		t.Fatalf("successful retry kept banner: %+v", s.Banner)
	}

	// Banner without retry: retry is a no-op and keeps the banner.
	s.PushBanner("仅提示", nil)
	if err := s.RetryBanner(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Banner == nil {
		t.Fatal("nil-retry banner cleared")
	}
	s.ClearBanner()
	if s.Banner != nil {
		t.Fatal("clear banner failed")
	}
}

func TestSetConn(t *testing.T) {
	s, _ := testState()
	if ConnConnecting.String() != "connecting" || ConnConnected.String() != "connected" || ConnDisconnected.String() != "disconnected" {
		t.Fatal("conn strings wrong")
	}
	if ConnStatus(99).String() != "connecting" {
		t.Fatal("unknown conn should render connecting")
	}

	reconnectCalls := 0
	s.Reconnect = func(context.Context) error {
		reconnectCalls++
		return nil
	}
	s.SetConn(ConnDisconnected)
	if s.Conn != ConnDisconnected {
		t.Fatalf("conn = %v", s.Conn)
	}
	if s.Banner == nil || !strings.Contains(s.Banner.Message, "连接已断开") || s.Banner.Retry == nil {
		t.Fatalf("disconnect banner = %+v", s.Banner)
	}
	if err := s.RetryBanner(context.Background()); err != nil || reconnectCalls != 1 {
		t.Fatalf("reconnect = %v calls=%d", err, reconnectCalls)
	}
	// Simulate reconnection: the banner was cleared by a successful retry.
	s.SetConn(ConnConnected)
	if s.Banner != nil {
		t.Fatalf("banner after connect = %+v", s.Banner)
	}

	// Disconnect then connect clears only the connection banner.
	s.SetConn(ConnDisconnected)
	if s.Banner == nil {
		t.Fatal("missing disconnect banner")
	}
	s.SetConn(ConnConnected)
	if s.Banner != nil {
		t.Fatalf("connected kept conn banner: %+v", s.Banner)
	}

	// An unrelated banner is not overwritten by a disconnect nor cleared by connect.
	s.PushBanner("读取会话失败", nil)
	s.SetConn(ConnDisconnected)
	if s.Banner == nil || s.Banner.Message != "读取会话失败" {
		t.Fatalf("disconnect overwrote unrelated banner: %+v", s.Banner)
	}
	s.SetConn(ConnConnected)
	if s.Banner == nil || s.Banner.Message != "读取会话失败" {
		t.Fatalf("connect cleared unrelated banner: %+v", s.Banner)
	}
}
