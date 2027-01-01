package cdxclient

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestValidateRemoteImageURL(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		ok   bool
	}{
		{"https", "https://cdn.example.com/a.png", true},
		{"http", "http://cdn.example.com/a.png", true},
		{"query preserved", "https://cdn.example.com/a.png?token=abc", true},
		{"fragment stripped", "https://cdn.example.com/a.png#preview", true},
		{"file", "file:///tmp/a.png", false},
		{"data", "data:image/png;base64,AAAA", false},
		{"javascript", "javascript:alert(1)", false},
		{"protocol relative", "//cdn.example.com/a.png", false},
		{"userinfo", "https://user:pass@cdn.example.com/a.png", false},
		{"empty host", "https:///a.png", false},
		{"localhost", "http://localhost/a.png", false},
		{"localhost suffix", "http://dev.localhost/a.png", false},
		{"control", "https://cdn.example.com/a\n.png", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := validateRemoteImageURL(tc.raw)
			if (err == nil) != tc.ok {
				t.Fatalf("validate(%q) error = %v, ok=%v", tc.raw, err, tc.ok)
			}
			if tc.name == "query preserved" && !strings.HasSuffix(got, "?token=abc") {
				t.Fatalf("query was lost: %q", got)
			}
			if tc.name == "fragment stripped" && strings.Contains(got, "#") {
				t.Fatalf("fragment was retained: %q", got)
			}
		})
	}
}

func TestBlockedRemoteImageIP(t *testing.T) {
	for _, raw := range []string{
		"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.1.1",
		"100.64.0.1", "0.0.0.0", "224.0.0.1", "::1", "fc00::1", "fe80::1", "ff02::1",
	} {
		if !blockedRemoteImageIP(net.ParseIP(raw)) {
			t.Errorf("%s should be blocked", raw)
		}
	}
	for _, raw := range []string{"8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"} {
		if blockedRemoteImageIP(net.ParseIP(raw)) {
			t.Errorf("%s should be allowed", raw)
		}
	}
}

func TestBlockedRemoteImageIPAllowsFakeIPProxyRange(t *testing.T) {
	// 198.18.0.0/15 是代理软件 fake-IP 的常用网段，不属于内网或环回，
	// 真实拨号由本机代理接管；阻断它会让公网图片在代理环境下全部失败。
	if blockedRemoteImageIP(net.ParseIP("198.18.1.89")) {
		t.Fatal("198.18.0.0/15 should be allowed for proxy fake-IP addresses")
	}
}

func TestRemoteImageFetcherLoadsDeclaredImageWithoutCredentials(t *testing.T) {
	var sawCookie, sawAuth atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawCookie.Store(r.Header.Get("Cookie") != "")
		sawAuth.Store(r.Header.Get("Authorization") != "")
		if got := r.URL.Query().Get("token"); got != "abc" {
			t.Errorf("query token = %q", got)
		}
		w.Header().Set("Content-Type", "image/png; charset=binary")
		_, _ = w.Write([]byte("png bytes"))
	}))
	defer srv.Close()

	f := newRemoteImageFetcher()
	f.blocked = func(net.IP) bool { return false }
	got, err := f.fetch(context.Background(), srv.URL+"/a.png?token=abc#preview")
	if err != nil {
		t.Fatal(err)
	}
	if string(got.Data) != "png bytes" || got.Ext != ".png" {
		t.Fatalf("remote image = %+v", got)
	}
	if sawCookie.Load() || sawAuth.Load() {
		t.Fatal("remote image request carried credentials")
	}
}

func TestRemoteImageFetcherRejectsNonImageMIME(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html>not an image</html>"))
	}))
	defer srv.Close()
	f := newRemoteImageFetcher()
	f.blocked = func(net.IP) bool { return false }
	if _, err := f.fetch(context.Background(), srv.URL+"/a.png"); err == nil || !strings.Contains(err.Error(), "Content-Type") {
		t.Fatalf("MIME error = %v", err)
	}
}

func TestRemoteImageFetcherRevalidatesRedirectsAndLimitsHops(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/final") {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("ok"))
			return
		}
		if strings.Contains(r.URL.Path, "bad") {
			http.Redirect(w, r, "file:///tmp/a.png", http.StatusFound)
			return
		}
		http.Redirect(w, r, srv.URL+"/next", http.StatusFound)
	}))
	defer srv.Close()
	f := newRemoteImageFetcher()
	f.blocked = func(net.IP) bool { return false }
	if _, err := f.fetch(context.Background(), srv.URL+"/bad.png"); err == nil {
		t.Fatalf("redirect scheme error = %v", err)
	}
	if _, err := f.fetch(context.Background(), srv.URL+"/next"); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect limit error = %v", err)
	}
}

func TestRemoteImageFetcherBlocksResolvedPrivateIP(t *testing.T) {
	f := newRemoteImageFetcher()
	f.resolver = func(context.Context, string) ([]net.IPAddr, error) {
		return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
	}
	_, err := f.fetch(context.Background(), "http://images.example.test/a.png")
	if err == nil || !strings.Contains(err.Error(), "blocked address") {
		t.Fatalf("private DNS error = %v", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestRemoteImageFetcherRejectsOversizedBody(t *testing.T) {
	if maxRemoteImageBytes != 20<<20 {
		t.Fatalf("max remote image bytes = %d", maxRemoteImageBytes)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Content-Length", "20971521")
		_, _ = io.CopyN(w, zeroReader{}, maxRemoteImageBytes+1)
	}))
	defer srv.Close()
	f := newRemoteImageFetcher()
	f.blocked = func(net.IP) bool { return false }
	if _, err := f.fetch(context.Background(), srv.URL+"/huge.png"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("size error = %v", err)
	}
}

func TestRemoteImageFetcherHonorsTimeoutAndCancellation(t *testing.T) {
	started := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}))
	defer srv.Close()
	f := newRemoteImageFetcher()
	f.client.Timeout = 30 * time.Millisecond
	f.blocked = func(net.IP) bool { return false }
	if _, err := f.fetch(context.Background(), srv.URL+"/slow.png"); err == nil {
		t.Fatal("timeout request unexpectedly succeeded")
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timeout request did not reach the server")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.fetch(ctx, srv.URL+"/slow.png"); err == nil {
		t.Fatal("canceled request unexpectedly succeeded")
	}
}
