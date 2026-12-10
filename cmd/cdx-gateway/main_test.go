package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProxyInjectsTokenAndRewritesHostOrigin(t *testing.T) {
	var gotToken, gotHost, gotOrigin, gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.Header.Get("X-Auth-Token")
		gotHost = r.Host
		gotOrigin = r.Header.Get("Origin")
		gotPath = r.URL.Path
		io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	const token = "local-cdx-token"
	proxy := newProxy(
		func() string { return upstream.Listener.Addr().String() },
		func() string { return token },
	)
	gw := httptest.NewServer(newHandler(proxy, func() string { return token }, "unused"))
	defer gw.Close()

	req, _ := http.NewRequest("GET", gw.URL+"/api/threads?x=1", nil)
	req.Header.Set("X-Auth-Token", "client-supplied")
	req.Header.Set("Origin", "https://dsh.example.test")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if gotToken != token {
		t.Fatalf("上游 X-Auth-Token = %q，期望网关注入 %q", gotToken, token)
	}
	if gotHost != upstream.Listener.Addr().String() {
		t.Fatalf("上游 Host = %q，期望 %q", gotHost, upstream.Listener.Addr().String())
	}
	if gotOrigin != "http://"+upstream.Listener.Addr().String() {
		t.Fatalf("上游 Origin = %q", gotOrigin)
	}
	if gotPath != "/api/threads" {
		t.Fatalf("上游 Path = %q", gotPath)
	}
}

func TestMissingTokenReturnsBadGateway(t *testing.T) {
	called := false
	h := newHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}), func() string { return "" }, "/tmp/none")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d，期望 502", rec.Code)
	}
	if called {
		t.Fatal("token 缺失时不应转发到上游")
	}
}

func TestUpstreamUnavailableReturnsBadGateway(t *testing.T) {
	proxy := newProxy(
		func() string { return "127.0.0.1:1" }, // 无人监听
		func() string { return "tok" },
	)
	gw := httptest.NewServer(newHandler(proxy, func() string { return "tok" }, "unused"))
	defer gw.Close()

	resp, err := http.Get(gw.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d，期望 502", resp.StatusCode)
	}
}
