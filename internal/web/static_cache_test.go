package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func getRaw(t *testing.T, url string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestStaticETag304AndGzip(t *testing.T) {
	_, ts, _ := newServer(t)
	original := getRaw(t, ts.URL+"/app.js", map[string]string{"Accept-Encoding": "identity"})
	defer original.Body.Close()
	if original.StatusCode != 200 {
		t.Fatalf("app.js status = %d", original.StatusCode)
	}
	raw, err := io.ReadAll(original.Body)
	if err != nil {
		t.Fatal(err)
	}
	etag := original.Header.Get("ETag")
	if !strings.HasPrefix(etag, `W/"`) || len(etag) < 8 {
		t.Fatalf("ETag = %q", etag)
	}
	if got := original.Header.Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", got)
	}
	if got := original.Header.Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Fatalf("Vary = %q", got)
	}

	notModified := getRaw(t, ts.URL+"/app.js", map[string]string{"If-None-Match": etag})
	defer notModified.Body.Close()
	if notModified.StatusCode != 304 {
		t.Fatalf("If-None-Match status = %d, want 304", notModified.StatusCode)
	}
	body304, _ := io.ReadAll(notModified.Body)
	if len(body304) != 0 {
		t.Fatalf("304 正文应为空，got %d bytes", len(body304))
	}
	if notModified.Header.Get("ETag") == "" || notModified.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("304 缺少 ETag/Cache-Control: %v", notModified.Header)
	}

	// 支持列表形式的 If-None-Match
	listed := getRaw(t, ts.URL+"/app.js", map[string]string{"If-None-Match": `W/"other", ` + etag})
	listed.Body.Close()
	if listed.StatusCode != 304 {
		t.Fatalf("If-None-Match 列表 status = %d, want 304", listed.StatusCode)
	}

	gz := getRaw(t, ts.URL+"/app.js", map[string]string{"Accept-Encoding": "gzip"})
	defer gz.Body.Close()
	if gz.StatusCode != 200 {
		t.Fatalf("gzip status = %d", gz.StatusCode)
	}
	if got := gz.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	unzipped, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(unzipped, raw) {
		t.Fatalf("解压内容与原文不一致: %d vs %d bytes", len(unzipped), len(raw))
	}
}

func TestStaticNoAuthAndCSPAndManifest(t *testing.T) {
	_, ts, _ := newServer(t)

	// 未认证也可以加载静态资源
	res := getRaw(t, ts.URL+"/app.js", nil)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("unauth app.js = %d, want 200", res.StatusCode)
	}

	index := getRaw(t, ts.URL+"/", nil)
	index.Body.Close()
	csp := index.Header.Get("Content-Security-Policy")
	if index.StatusCode != 200 || !strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("index status=%d csp=%q", index.StatusCode, csp)
	}

	manifest := getRaw(t, ts.URL+"/manifest.webmanifest", nil)
	manifest.Body.Close()
	if got := manifest.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("manifest Cache-Control = %q, want no-store", got)
	}
}

func TestAPIRemainsNoStore(t *testing.T) {
	s, ts, _ := newServer(t)
	res := request(t, ts, "GET", "/api/files?cwd="+url.QueryEscape(s.cfg.CWD)+"&q=", nil, nil)
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("/api/files status = %d", res.StatusCode)
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("API Cache-Control = %q, want no-store", got)
	}
}
