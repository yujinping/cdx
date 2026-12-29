package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yujinping/cdx/internal/appserver"
	"github.com/yujinping/cdx/internal/kernel"
)

const fakeCodex = `#!/usr/bin/env python3
import json, sys, os
marker = os.environ.get("FAKE_MARKER", "/tmp/fake-marker")
def send(obj):
    sys.stdout.write(json.dumps(obj) + "\n"); sys.stdout.flush()
for line in sys.stdin:
    line = line.strip()
    if not line: continue
    msg = json.loads(line)
    if "method" not in msg:
        # a response to our server request
        if msg.get("id") == 900:
            open(marker, "w").write(json.dumps(msg))
        continue
    rid = msg.get("id")
    method = msg["method"]
    if method == "initialize":
        send({"id": rid, "result": {"userAgent": "fake-codex/1", "codexHome": "/tmp/fake-home", "platformFamily": "unix", "platformOs": "macos"}})
    elif method == "model/list":
        send({"id": rid, "result": {"data": [
            {"id": "m1", "model": "m1", "displayName": "Fake One", "description": "d", "hidden": False, "isDefault": True, "defaultReasoningEffort": "high", "supportedReasoningEfforts": [{"reasoningEffort": "high"}]},
            {"id": "m2", "model": "m2", "displayName": "Hidden", "hidden": True}
        ]}})
    elif method == "config/read":
        send({"id": rid, "result": {"config": {"model": "m1", "model_provider": "fake-provider", "model_providers": {"fake-provider": {"env_key": "FAKE_PROVIDER_KEY"}}}, "layers": [{"name": {"type": "user", "file": os.environ.get("FAKE_CONFIG_FILE", "/tmp/fake-config.toml")}, "version": "cfg-v1"}], "origins": {}}})
    elif method == "config/batchWrite":
        open(os.environ.get("FAKE_BATCH", "/tmp/fake-batch.json"), "w").write(json.dumps(msg.get("params")))
        send({"id": rid, "result": {"filePath": os.environ.get("FAKE_CONFIG_FILE", "/tmp/fake-config.toml"), "status": "ok", "version": "cfg-v2"}})
    elif method == "account/read":
        send({"id": rid, "result": {"account": None, "requiresOpenaiAuth": False}})
    elif method == "account/rateLimits/read":
        send({"id": rid, "result": {"rateLimits": None}})
    elif method == "thread/list":
        send({"id": rid, "result": {"data": [{"id": "t1", "name": "测试会话", "preview": "hi", "cwd": "/tmp", "updatedAt": 1, "createdAt": 1, "status": {"type": "idle"}}], "nextCursor": None}})
    elif method == "thread/start":
        send({"id": rid, "result": {"thread": {"id": "t1", "name": "", "preview": "", "cwd": "/tmp", "status": {"type": "idle"}, "turns": [], "createdAt": 1, "updatedAt": 1}, "model": "m1", "cwd": "/tmp", "approvalPolicy": "never", "sandbox": "danger-full-access"}})
    elif method == "turn/start":
        send({"id": rid, "result": {"turn": {"id": "turn1", "status": "inProgress", "items": []}}})
        send({"method": "turn/started", "params": {"threadId": "t1", "turn": {"id": "turn1", "status": "inProgress"}}})
        send({"method": "item/agentMessage/delta", "params": {"threadId": "t1", "turnId": "turn1", "itemId": "a1", "delta": "收到"}})
        sys.stdout.flush()
        send({"id": 900, "method": "item/commandExecution/requestApproval", "params": {"threadId": "t1", "turnId": "turn1", "itemId": "c1", "command": "curl http://example.com", "cwd": "/tmp", "reason": "network"}})
    elif method == "skills/list":
        cwd = (msg.get("params") or {}).get("cwds", ["/tmp"])[0]
        send({"id": rid, "result": {"data": [{"cwd": cwd, "skills": [
            {"name": "handoff", "description": "交接现场", "path": "/tmp/SKILL.md", "scope": "user", "enabled": True},
            {"name": "handoff", "description": "duplicate", "path": "/tmp/dup/SKILL.md", "scope": "system", "enabled": True},
            {"name": "archify", "description": "画架构图", "path": "/tmp/arch/SKILL.md", "scope": "user", "enabled": True}
        ], "errors": []}]}})
    elif method == "turn/interrupt":
        send({"id": rid, "result": {}})
    else:
        send({"id": rid, "error": {"code": -32601, "message": "unknown method " + method}})
`

func fakeBin(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "fake-codex")
	if err := os.WriteFile(p, []byte(fakeCodex), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func newServer(t *testing.T) (*Server, *httptest.Server, string) {
	t.Helper()
	bin := fakeBin(t)
	state := t.TempDir()
	cwd := t.TempDir()
	public := os.DirFS(filepath.Join("..", "..", "public"))
	client := appserver.New(bin, "0.6.0")
	s := New(Config{
		Version: "0.6.0", Token: "tok-123", SessionID: "sess-456",
		Bind: "127.0.0.1", Port: 5299, CWD: cwd, StateDir: state,
		Public: public, Client: client,
	})
	ts := httptest.NewServer(s)
	s.port = portFromURL(ts.URL)
	t.Cleanup(func() { ts.Close(); client.Close() })
	return s, ts, state
}

func portFromURL(u string) int {
	var host string
	if i := strings.LastIndex(u, ":"); i >= 0 {
		host = u[i+1:]
	}
	var p int
	fmt.Sscanf(host, "%d", &p)
	return p
}

func request(t *testing.T, ts *httptest.Server, method, path string, body any, headers map[string]string) *http.Response {
	t.Helper()
	var rdr *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	} else {
		rdr = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, ts.URL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-Auth-Token", "tok-123")
	req.Header.Set("X-Codex-Web", "1")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func decode(t *testing.T, res *http.Response) map[string]any {
	t.Helper()
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func TestSecurityAndStatic(t *testing.T) {
	_, ts, _ := newServer(t)

	// No token → 401.
	res, err := http.Get(ts.URL + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 401 {
		t.Fatalf("bootstrap without token = %d", res.StatusCode)
	}
	res.Body.Close()

	// Wrong Host → 421.
	req, _ := http.NewRequest("GET", ts.URL+"/api/health", nil)
	req.Host = "evil.example"
	req.Header.Set("X-Auth-Token", "tok-123")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 421 {
		t.Fatalf("bad host = %d", res.StatusCode)
	}
	res.Body.Close()

	// Document request with a token sets a cookie and redirects to a clean URL.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noRedirect.Get(ts.URL + "/?token=tok-123")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 302 {
		t.Fatalf("token redirect = %d", res.StatusCode)
	}
	if loc := res.Header.Get("Location"); strings.Contains(loc, "token") || (loc != "/" && loc != "./") {
		t.Fatalf("location = %q", loc)
	}
	cookie := ""
	for _, c := range res.Cookies() {
		if c.Name == "codex_web_session" {
			cookie = c.Value
		}
	}
	res.Body.Close()
	if cookie != "sess-456" {
		t.Fatalf("cookie = %q", cookie)
	}

	// Cookie auth works.
	req, _ = http.NewRequest("GET", ts.URL+"/api/health", nil)
	req.AddCookie(&http.Cookie{Name: "codex_web_session", Value: "sess-456"})
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 {
		t.Fatalf("cookie health = %d", res.StatusCode)
	}
	res.Body.Close()

	// POST without the CSRF header → 403.
	req, _ = http.NewRequest("POST", ts.URL+"/api/rpc", strings.NewReader(`{}`))
	req.Header.Set("X-Auth-Token", "tok-123")
	req.Header.Set("Content-Type", "application/json")
	res, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 403 {
		t.Fatalf("csrf = %d", res.StatusCode)
	}
	res.Body.Close()

	// Static file is served with CSP.
	res, err = http.Get(ts.URL + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 200 || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("app.js = %d csp=%q", res.StatusCode, res.Header.Get("Content-Security-Policy"))
	}
	res.Body.Close()

	// The page CSP must allow dsh-auth's inline page hook, and expose its anchor.
	res, err = http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), `data-slot="sidebar.footer.action"`) {
		t.Fatalf("index missing dsh-auth anchor: %d %q", res.StatusCode, string(body[:min(len(body), 80)]))
	}
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("index csp should allow dsh-auth inline hook: %q", csp)
	}

	// Traversal never serves server.go.
	res, err = http.Get(ts.URL + "/..%2f..%2fserver.go")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == 200 {
		t.Fatalf("traversal leaked a file")
	}
	res.Body.Close()
}

func TestManifest(t *testing.T) {
	_, ts, _ := newServer(t)

	read := func(headers map[string]string) map[string]any {
		req, _ := http.NewRequest("GET", ts.URL+"/manifest.webmanifest", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("manifest status = %d", res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/manifest+json") {
			t.Fatalf("manifest content type = %q", ct)
		}
		var m map[string]any
		if err := json.NewDecoder(res.Body).Decode(&m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	anon := read(nil)
	if anon["id"] != "./" || anon["display"] != "standalone" || anon["start_url"] != "./" {
		t.Fatalf("anonymous manifest = %v", anon)
	}
	if anon["name"] != "CDX" || anon["short_name"] != "CDX" {
		t.Fatalf("manifest product name = %v / %v, want CDX", anon["name"], anon["short_name"])
	}
	if icons, _ := anon["icons"].([]any); len(icons) != 3 {
		t.Fatalf("icons = %v", anon["icons"])
	}

	// Authenticated callers get a start_url carrying the token, so launching the
	// installed app re-seeds the session cookie.
	authed := read(map[string]string{"X-Auth-Token": "tok-123"})
	if authed["start_url"] != "./?token=tok-123" {
		t.Fatalf("authed start_url = %v", authed["start_url"])
	}

	res, err := http.Get(ts.URL + "/icon-192.png")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("icon = %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
}

func TestRequireAuthDocument(t *testing.T) {
	s, ts, _ := newServer(t)
	s.cfg.RequireAuth = true

	// A browser navigation without a session gets 401, which is the signal
	// dsh-auth uses to mint a one-time token and redirect back with ?token=.
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/", nil)
	req.Header.Set("Accept", "text/html")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("unauth document = %d, want 401", res.StatusCode)
	}

	// Static assets stay readable so a half-authenticated page can still load.
	res, err = http.Get(ts.URL + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("static = %d, want 200", res.StatusCode)
	}

	// The token bootstrap is allowed through and redirects relative to the
	// current mount point (./), which keeps dsh-auth's path prefix intact.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = noRedirect.Get(ts.URL + "/?token=tok-123")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 302 || res.Header.Get("Location") != "./" {
		t.Fatalf("token bootstrap = %d %q", res.StatusCode, res.Header.Get("Location"))
	}
}

func TestThreadUsageFromRollout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	dir := filepath.Join(home, "sessions", "2026", "12", "09")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	threadID := "0199aaaa-bbbb-cccc-dddd-eeeeffff0000"
	lines := []string{
		`{"type":"session_meta","payload":{"id":"` + threadID + `"}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":900,"cached_input_tokens":800,"output_tokens":100,"total_tokens":1000},"last_token_usage":{"input_tokens":90,"cached_input_tokens":80,"output_tokens":10,"total_tokens":100},"model_context_window":950000}}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1800,"cached_input_tokens":1600,"output_tokens":200,"total_tokens":2000},"last_token_usage":{"input_tokens":900,"cached_input_tokens":800,"output_tokens":100,"total_tokens":1000},"model_context_window":950000}}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","message":"done"}}`,
	}
	path := filepath.Join(dir, "rollout-2026-12-09T10-00-00-"+threadID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, ts, _ := newServer(t)

	res, err := http.Get(ts.URL + "/api/thread-usage?threadId=" + threadID)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("usage without auth = %d", res.StatusCode)
	}

	res = request(t, ts, "GET", "/api/thread-usage?threadId="+threadID, nil, map[string]string{"X-Auth-Token": "tok-123"})
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("usage status = %d", res.StatusCode)
	}
	var body struct {
		OK    bool `json:"ok"`
		Usage *struct {
			Total struct {
				TotalTokens       int64 `json:"totalTokens"`
				InputTokens       int64 `json:"inputTokens"`
				CachedInputTokens int64 `json:"cachedInputTokens"`
			} `json:"total"`
			ModelContextWindow int64 `json:"modelContextWindow"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || body.Usage == nil {
		t.Fatalf("usage body = %+v", body)
	}
	if body.Usage.Total.TotalTokens != 2000 || body.Usage.Total.CachedInputTokens != 1600 {
		t.Fatalf("usage total = %+v", body.Usage.Total)
	}
	if body.Usage.ModelContextWindow != 950000 {
		t.Fatalf("context window = %d", body.Usage.ModelContextWindow)
	}
}

func TestSkillsList(t *testing.T) {
	_, ts, _ := newServer(t)
	res := request(t, ts, "GET", "/api/skills?cwd=/tmp", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("skills status %d", res.StatusCode)
	}
	b := decode(t, res)
	if b["ok"] != true {
		t.Fatalf("skills = %#v", b)
	}
	list, _ := b["skills"].([]any)
	if len(list) != 2 {
		t.Fatalf("dedupe failed: %#v", b["skills"])
	}
	first, _ := list[0].(map[string]any)
	if first["name"] != "archify" {
		t.Fatalf("sort order: %#v", list)
	}
	// 第二次应命中服务端缓存。
	res = request(t, ts, "GET", "/api/skills?cwd=/tmp", nil, nil)
	b = decode(t, res)
	if b["cached"] != true {
		t.Fatalf("expected cached response: %#v", b)
	}
}

func TestBootstrapAndThreads(t *testing.T) {
	_, ts, _ := newServer(t)
	t.Setenv("FAKE_PROVIDER_KEY", "test-key")

	res := request(t, ts, "GET", "/api/bootstrap", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("bootstrap status %d", res.StatusCode)
	}
	b := decode(t, res)
	if b["version"] != "0.6.0" || b["provider"] != "fake-provider" || b["defaultModel"] != "m1" {
		t.Fatalf("bootstrap = %#v", b)
	}
	if b["keyPresent"] != true {
		t.Fatalf("provider env key should count as present: %#v", b["keyPresent"])
	}
	models, _ := b["models"].([]any)
	if len(models) != 1 {
		t.Fatalf("hidden model leaked: %#v", b["models"])
	}
	openers, _ := b["openers"].([]any)
	if len(openers) < 5 {
		t.Fatalf("openers = %#v", b["openers"])
	}
	if b["defaultOpener"] == "" {
		t.Fatalf("defaultOpener missing")
	}

	res = request(t, ts, "GET", "/api/threads?limit=5", nil, nil)
	tb := decode(t, res)
	if tb["ok"] != true {
		t.Fatalf("threads = %#v", tb)
	}
	data, _ := tb["data"].([]any)
	if len(data) != 1 {
		t.Fatalf("threads data = %#v", tb["data"])
	}
}

func TestAppIconEndpoint(t *testing.T) {
	_, ts, _ := newServer(t)

	res := request(t, ts, "GET", "/api/appicon/not-a-real-app", nil, nil)
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatalf("unknown icon status = %d", res.StatusCode)
	}

	res = request(t, ts, "GET", "/api/appicon/browser-default", nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("browser default icon status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/svg+xml") {
		t.Fatalf("browser default icon content-type = %q", ct)
	}
	if !strings.Contains(string(body), "<svg") {
		t.Fatalf("browser default icon body = %q", body)
	}

	res = request(t, ts, "GET", "/api/appicon/finder", nil, nil)
	defer res.Body.Close()
	_, sipsErr := exec.LookPath("sips")
	if runtime.GOOS != "darwin" || sipsErr != nil {
		if res.StatusCode != 404 {
			t.Fatalf("non-darwin icon status = %d", res.StatusCode)
		}
		return
	}
	if res.StatusCode != 200 {
		t.Fatalf("finder icon status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type = %q", ct)
	}
	data, err := io.ReadAll(res.Body)
	if err != nil || len(data) < 64 || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatalf("icon payload invalid: n=%d err=%v", len(data), err)
	}
}

func TestRPCWhitelistAndApprovals(t *testing.T) {
	_, ts, _ := newServer(t)

	res := request(t, ts, "POST", "/api/rpc", map[string]any{"method": "command/exec", "params": map[string]any{}}, nil)
	if res.StatusCode != 403 {
		t.Fatalf("rpc whitelist = %d", res.StatusCode)
	}
	res.Body.Close()

	res = request(t, ts, "POST", "/api/rpc", map[string]any{"method": "thread/start", "params": map[string]any{"cwd": "/tmp"}}, nil)
	r := decode(t, res)
	if r["ok"] != true {
		t.Fatalf("thread/start = %#v", r)
	}

	res = request(t, ts, "POST", "/api/rpc", map[string]any{
		"method": "turn/start",
		"params": map[string]any{"threadId": "t1", "input": []any{map[string]any{"type": "text", "text": "hi"}}},
	}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("turn/start = %#v", r)
	}

	// Wait for the fake server's approval request to reach us.
	deadline := time.Now().Add(5 * time.Second)
	var pending []any
	for time.Now().Before(deadline) {
		res = request(t, ts, "GET", "/api/pending", nil, nil)
		p := decode(t, res)
		pending, _ = p["pending"].([]any)
		if len(pending) > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(pending) != 1 {
		t.Fatalf("pending = %#v", pending)
	}
	reqObj, _ := pending[0].(map[string]any)
	if reqObj["method"] != "item/commandExecution/requestApproval" || reqObj["threadId"] != "t1" {
		t.Fatalf("request = %#v", reqObj)
	}

	res = request(t, ts, "POST", "/api/respond", map[string]any{"id": 900, "result": map[string]any{"decision": "accept"}}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("respond = %#v", r)
	}
	res = request(t, ts, "POST", "/api/respond", map[string]any{"id": 900, "result": map[string]any{}}, nil)
	if res.StatusCode != 409 {
		t.Fatalf("duplicate respond = %d", res.StatusCode)
	}
	res.Body.Close()
	res = request(t, ts, "GET", "/api/pending", nil, nil)
	if p := decode(t, res); len(p["pending"].([]any)) != 0 {
		t.Fatalf("pending after respond = %#v", p["pending"])
	}
}

func TestSSEHello(t *testing.T) {
	_, ts, _ := newServer(t)
	req, _ := http.NewRequest("GET", ts.URL+"/api/events", nil)
	req.Header.Set("X-Auth-Token", "tok-123")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}
	reader := bufio.NewReader(res.Body)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(line, "retry:") {
		t.Fatalf("first line = %q", line)
	}
	for i := 0; i < 6; i++ {
		line, _ = reader.ReadString('\n')
		if strings.Contains(line, `"type":"hello"`) {
			break
		}
	}
	if !strings.Contains(line, `"type":"hello"`) || !strings.Contains(line, `"version":"0.6.0"`) {
		t.Fatalf("hello = %q", line)
	}
}

func TestStateEndpoint(t *testing.T) {
	_, ts, _ := newServer(t)

	// No token → 401.
	res, err := http.Get(ts.URL + "/api/state")
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 401 {
		t.Fatalf("state without token = %d", res.StatusCode)
	}
	res.Body.Close()

	// app-server not ready yet → ok:false, worst unknown, no sessions.
	res = request(t, ts, "GET", "/api/state", nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("state = %d cache=%q", res.StatusCode, res.Header.Get("Cache-Control"))
	}
	st := decode(t, res)
	if st["ok"] != false || st["worst"] != "unknown" {
		t.Fatalf("state down = %#v", st)
	}
	if sessions, _ := st["sessions"].([]any); len(sessions) != 0 {
		t.Fatalf("sessions while down = %#v", sessions)
	}

	// Bring app-server up (initialize handshake).
	res = request(t, ts, "GET", "/api/bootstrap", nil, nil)
	res.Body.Close()

	res = request(t, ts, "GET", "/api/state", nil, nil)
	st = decode(t, res)
	if st["ok"] != true || st["worst"] != "idle" {
		t.Fatalf("state ready with no sessions = %#v", st)
	}
	if sessions, _ := st["sessions"].([]any); len(sessions) != 0 {
		t.Fatalf("sessions on a fresh server = %#v", sessions)
	}

	// Start a thread and a turn; the fake app-server then asks for approval.
	res = request(t, ts, "POST", "/api/rpc", map[string]any{"method": "thread/start", "params": map[string]any{"cwd": "/tmp"}}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("thread/start = %#v", r)
	}
	res = request(t, ts, "POST", "/api/rpc", map[string]any{
		"method": "turn/start",
		"params": map[string]any{"threadId": "t1", "input": []any{map[string]any{"type": "text", "text": "hi"}}},
	}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("turn/start = %#v", r)
	}

	// Poll /api/state until the approval request shows up as needs-you.
	deadline := time.Now().Add(5 * time.Second)
	var session map[string]any
	for time.Now().Before(deadline) {
		res = request(t, ts, "GET", "/api/state", nil, nil)
		st = decode(t, res)
		sessions, _ := st["sessions"].([]any)
		if len(sessions) == 1 {
			session, _ = sessions[0].(map[string]any)
			if session["state"] == "needs-you" {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if session == nil || session["id"] != "t1" || session["state"] != "needs-you" || st["worst"] != "needs-you" {
		t.Fatalf("state with approval = %#v", st)
	}

	// Answer the approval → the thread goes back to working.
	res = request(t, ts, "POST", "/api/respond", map[string]any{"id": 900, "result": map[string]any{"decision": "accept"}}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("respond = %#v", r)
	}
	res = request(t, ts, "GET", "/api/state", nil, nil)
	st = decode(t, res)
	sessions, _ := st["sessions"].([]any)
	if len(sessions) != 1 {
		t.Fatalf("sessions after respond = %#v", st)
	}
	session, _ = sessions[0].(map[string]any)
	if session["state"] != "working" || st["worst"] != "working" {
		t.Fatalf("state after respond = %#v", st)
	}
	for _, k := range []string{"id", "title", "cwd", "state", "since"} {
		if _, ok := session[k]; !ok {
			t.Fatalf("session missing %q: %#v", k, session)
		}
	}
}

func TestWorkspaceRemoveSymlinkAlias(t *testing.T) {
	_, ts, _ := newServer(t)
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	// 工作区保存的是规范化路径（/tmp -> /private/tmp），而侧栏分组用的是
	// Codex 上报的原始 cwd。移除时两种写法都要记进 hidden，否则那一行会
	// 看起来"点了没反应"。
	if w := decode(t, request(t, ts, "POST", "/api/workspaces", map[string]any{"op": "add", "path": link}, nil)); w["ok"] != true {
		t.Fatalf("add = %#v", w)
	}
	res := request(t, ts, "POST", "/api/workspaces", map[string]any{"op": "remove", "path": link}, nil)
	if w := decode(t, res); w["ok"] != true {
		t.Fatalf("remove = %#v", w)
	}

	list := decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	if ws, _ := list["workspaces"].([]any); len(ws) != 0 {
		t.Fatalf("workspaces should be empty: %#v", list)
	}
	hidden, _ := list["hidden"].([]any)
	hasRaw, hasCanonical := false, false
	for _, h := range hidden {
		if h == link {
			hasRaw = true
		}
		if h == kernel.NormalizePath(real, "") {
			hasCanonical = true
		}
	}
	if !hasRaw || !hasCanonical {
		t.Fatalf("hidden must keep both spellings (raw=%v canonical=%v): %#v", hasRaw, hasCanonical, hidden)
	}

	// 重新添加同一个目录应当把两种写法都从 hidden 里清掉。
	if w := decode(t, request(t, ts, "POST", "/api/workspaces", map[string]any{"op": "add", "path": link}, nil)); w["ok"] != true {
		t.Fatalf("re-add = %#v", w)
	}
	list = decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	if ws, _ := list["workspaces"].([]any); len(ws) != 1 {
		t.Fatalf("workspaces after re-add = %#v", list)
	}
	if hidden, _ := list["hidden"].([]any); len(hidden) != 0 {
		t.Fatalf("hidden should be cleared: %#v", hidden)
	}
}

func TestWorkspacesAndUpload(t *testing.T) {
	_, ts, state := newServer(t)
	dir := t.TempDir()

	res := request(t, ts, "POST", "/api/workspaces", map[string]any{"op": "add", "path": dir}, nil)
	w := decode(t, res)
	if w["ok"] != true {
		t.Fatalf("add workspace = %#v", w)
	}
	res = request(t, ts, "GET", "/api/workspaces", nil, nil)
	list := decode(t, res)
	ws, _ := list["workspaces"].([]any)
	if len(ws) != 1 {
		t.Fatalf("workspaces = %#v", list)
	}

	res = request(t, ts, "POST", "/api/workspaces", map[string]any{"op": "remove", "path": dir}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("remove = %#v", r)
	}
	if _, err := os.Stat(filepath.Join(state, "workspaces.json")); err != nil {
		t.Fatalf("workspaces.json missing: %v", err)
	}

	// Upload + fetch.
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 32))
	req, _ := http.NewRequest("POST", ts.URL+"/api/upload", bytes.NewReader(png))
	req.Header.Set("Content-Type", "image/png")
	req.Header.Set("X-Auth-Token", "tok-123")
	req.Header.Set("X-Codex-Web", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	up := decode(t, res)
	if up["ok"] != true {
		t.Fatalf("upload = %#v", up)
	}
	rel, _ := up["url"].(string)
	res = request(t, ts, "GET", rel, nil, nil)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("upload fetch = %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res.Body.Close()

	req, _ = http.NewRequest("POST", ts.URL+"/api/upload", strings.NewReader("nope"))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("X-Auth-Token", "tok-123")
	req.Header.Set("X-Codex-Web", "1")
	res, _ = http.DefaultClient.Do(req)
	if res.StatusCode != 415 {
		t.Fatalf("bad upload = %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestWorkspacePinLimitAndReorder(t *testing.T) {
	s, ts, _ := newServer(t)
	dirs := make([]string, 6)
	for i := range dirs {
		dirs[i] = filepath.Join(t.TempDir(), fmt.Sprintf("w%d", i+1))
		if err := os.MkdirAll(dirs[i], 0o755); err != nil {
			t.Fatal(err)
		}
		dirs[i] = kernel.NormalizePath(dirs[i], s.k.Store().Home)
	}
	post := func(body map[string]any) map[string]any {
		return decode(t, request(t, ts, "POST", "/api/workspaces", body, nil))
	}
	order := func() []string {
		w := decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
		items, _ := w["workspaces"].([]any)
		out := make([]string, 0, len(items))
		for _, it := range items {
			out = append(out, it.(map[string]any)["path"].(string))
		}
		return out
	}
	expect := func(step string, want ...string) {
		t.Helper()
		got := order()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("%s: order = %#v, want %#v", step, got, want)
		}
	}
	for _, d := range dirs {
		if w := post(map[string]any{"op": "add", "path": d}); w["ok"] != true {
			t.Fatalf("add %s = %#v", d, w)
		}
	}
	expect("initial", dirs...)

	// 置顶放到第一行，并带 pinned/pinnedAt。
	if w := post(map[string]any{"op": "pin", "path": dirs[3]}); w["ok"] != true {
		t.Fatalf("pin w4 = %#v", w)
	}
	expect("pin w4", dirs[3], dirs[0], dirs[1], dirs[2], dirs[4], dirs[5])
	list := decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	first := list["workspaces"].([]any)[0].(map[string]any)
	if first["pinned"] != true || first["pinnedAt"] == nil {
		t.Fatalf("pinned view = %#v", first)
	}

	time.Sleep(2 * time.Millisecond)
	if w := post(map[string]any{"op": "pin", "path": dirs[2]}); w["ok"] != true {
		t.Fatalf("pin w3 = %#v", w)
	}
	expect("pin w3", dirs[2], dirs[3], dirs[0], dirs[1], dirs[4], dirs[5])
	time.Sleep(2 * time.Millisecond)
	if w := post(map[string]any{"op": "pin", "path": dirs[4]}); w["ok"] != true {
		t.Fatalf("pin w5 = %#v", w)
	}
	expect("pin w5", dirs[4], dirs[2], dirs[3], dirs[0], dirs[1], dirs[5])

	// 重复置顶幂等，不挤占。
	w := post(map[string]any{"op": "pin", "path": dirs[4]})
	if w["ok"] != true || w["evicted"] != float64(0) {
		t.Fatalf("repin w5 = %#v", w)
	}
	expect("repin w5", dirs[4], dirs[2], dirs[3], dirs[0], dirs[1], dirs[5])

	// 满员：新置顶成功，最早置顶 w4 被取消并留在置顶块之后。
	time.Sleep(2 * time.Millisecond)
	w = post(map[string]any{"op": "pin", "path": dirs[1]})
	if w["ok"] != true || w["evicted"] != float64(1) {
		t.Fatalf("pin w2 at limit = %#v", w)
	}
	expect("pin w2 evicts w4", dirs[1], dirs[4], dirs[2], dirs[3], dirs[0], dirs[5])
	list = decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	for _, it := range list["workspaces"].([]any) {
		m := it.(map[string]any)
		if m["path"] == dirs[3] && m["pinned"] == true {
			t.Fatalf("evicted w4 still pinned: %#v", m)
		}
	}

	// 调高上限后可继续置顶。
	if w := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"pinnedMax": 5}, nil)); w["ok"] != true {
		t.Fatalf("set pinnedMax = %#v", w)
	}
	if w := post(map[string]any{"op": "pin", "path": dirs[0]}); w["ok"] != true {
		t.Fatalf("pin w1 after raise = %#v", w)
	}
	if w := post(map[string]any{"op": "pin", "path": dirs[5]}); w["ok"] != true {
		t.Fatalf("pin w6 after raise = %#v", w)
	}
	expect("five pinned", dirs[5], dirs[0], dirs[1], dirs[4], dirs[2], dirs[3])

	// 取消置顶回到置顶块之后的第一个位置。
	if w := post(map[string]any{"op": "unpin", "path": dirs[2]}); w["ok"] != true {
		t.Fatalf("unpin w3 = %#v", w)
	}
	expect("unpin w3", dirs[5], dirs[0], dirs[1], dirs[4], dirs[2], dirs[3])

	// reorder 按给定顺序重排，但服务端重新施加「置顶在前」的不变量。
	if w := post(map[string]any{"op": "reorder", "paths": []string{dirs[3], dirs[2], dirs[5], dirs[0], dirs[1], dirs[4]}}); w["ok"] != true {
		t.Fatalf("reorder = %#v", w)
	}
	expect("reorder", dirs[5], dirs[0], dirs[1], dirs[4], dirs[3], dirs[2])

	// 未覆盖的项按原相对顺序补在对应块末尾；未知路径忽略。
	if w := post(map[string]any{"op": "reorder", "paths": []string{dirs[2], "/definitely/missing"}}); w["ok"] != true {
		t.Fatalf("partial reorder = %#v", w)
	}
	expect("partial reorder", dirs[5], dirs[0], dirs[1], dirs[4], dirs[2], dirs[3])
}

func TestSettingsPinnedMaxClamp(t *testing.T) {
	_, ts, _ := newServer(t)
	getMax := func() any {
		w := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
		settings, _ := w["settings"].(map[string]any)
		return settings["pinnedMax"]
	}
	if got := getMax(); got != float64(3) {
		t.Fatalf("default pinnedMax = %#v", got)
	}
	post := func(v any) map[string]any {
		return decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"pinnedMax": v}, nil))
	}
	if w := post(7); w["ok"] != true {
		t.Fatalf("set 7 = %#v", w)
	}
	if got := getMax(); got != float64(7) {
		t.Fatalf("pinnedMax after 7 = %#v", got)
	}
	post(0)
	if got := getMax(); got != float64(1) {
		t.Fatalf("pinnedMax after 0 = %#v", got)
	}
	post(99)
	if got := getMax(); got != float64(9) {
		t.Fatalf("pinnedMax after 99 = %#v", got)
	}
	if res := request(t, ts, "POST", "/api/settings", map[string]any{"pinnedMax": "x"}, nil); res.StatusCode != 400 {
		t.Fatalf("bad pinnedMax status = %d", res.StatusCode)
	}
}

func TestSettingsAttentionReadLimit(t *testing.T) {
	_, ts, state := newServer(t)
	getLimit := func() any {
		w := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
		settings, _ := w["settings"].(map[string]any)
		return settings["attentionReadLimit"]
	}
	if got := getLimit(); got != float64(3) {
		t.Fatalf("default attentionReadLimit = %#v", got)
	}
	post := func(v any) map[string]any {
		return decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"attentionReadLimit": v}, nil))
	}
	if w := post(5); w["ok"] != true {
		t.Fatalf("set attentionReadLimit = %#v", w)
	}
	if got := getLimit(); got != float64(5) {
		t.Fatalf("attentionReadLimit after 5 = %#v", got)
	}
	if w := post(0); w["ok"] != true {
		t.Fatalf("set attentionReadLimit 0 = %#v", w)
	}
	if got := getLimit(); got != float64(0) {
		t.Fatalf("attentionReadLimit after 0 = %#v", got)
	}
	post(99)
	if got := getLimit(); got != float64(9) {
		t.Fatalf("attentionReadLimit after 99 = %#v", got)
	}
	post(-1)
	if got := getLimit(); got != float64(0) {
		t.Fatalf("attentionReadLimit after -1 = %#v", got)
	}
	post(4)
	raw, err := os.ReadFile(filepath.Join(state, "settings.json"))
	if err != nil {
		t.Fatalf("settings.json 未落盘：%v", err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("settings.json 解析失败：%v", err)
	}
	if disk["attentionReadLimit"] != float64(4) {
		t.Fatalf("settings.json attentionReadLimit = %#v", disk["attentionReadLimit"])
	}
	for _, bad := range []any{"x", 3.5, true, nil} {
		if res := request(t, ts, "POST", "/api/settings", map[string]any{"attentionReadLimit": bad}, nil); res.StatusCode != 400 {
			t.Fatalf("bad attentionReadLimit %#v status = %d", bad, res.StatusCode)
		}
	}
}

func TestShutdownEndpoint(t *testing.T) {
	s, ts, _ := newServer(t)
	res := request(t, ts, "POST", "/api/shutdown", map[string]any{}, nil)
	if r := decode(t, res); r["ok"] != true {
		t.Fatalf("shutdown = %#v", r)
	}
	select {
	case <-s.stop:
	case <-time.After(2 * time.Second):
		t.Fatal("stop channel was not closed")
	}
}

func TestWorkspaceImageEndpointsRemoved(t *testing.T) {
	s, ts, _ := newServer(t)
	cwd := s.cfg.CWD
	for _, path := range []string{
		"/api/workspace-images?path=" + url.QueryEscape(cwd),
		"/api/workspace-image?path=" + url.QueryEscape(filepath.Join(cwd, "a.png")),
	} {
		res := request(t, ts, "GET", path, nil, nil)
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d", path, res.StatusCode)
		}
		res.Body.Close()
	}
}

func TestLocalImage(t *testing.T) {
	_, ts, _ := newServer(t)
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 32))
	img := filepath.Join(dir, "image view.png")
	if err := os.WriteFile(img, png, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, raw := range []string{img, "file://" + filepath.ToSlash(img)} {
		res := request(t, ts, "GET", "/api/image?path="+url.QueryEscape(raw), nil, nil)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
			t.Fatalf("local image %q = %d %q", raw, res.StatusCode, res.Header.Get("Content-Type"))
		}
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
			t.Fatalf("local image %q csp = %q", raw, csp)
		}
		res.Body.Close()
	}

	// 前端 IMAGE_EXTS 认的所有格式，服务端都必须能给出正确 MIME。
	more := map[string]struct {
		body []byte
		ct   string
	}{
		"icon.svg":  {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"><rect width="8" height="8"/></svg>`), "image/svg+xml"},
		"anim.avif": {[]byte("\x00\x00\x00\x1cftypavif"), "image/avif"},
		"fav.ico":   {[]byte("\x00\x00\x01\x00"), "image/x-icon"},
		"old.bmp":   {[]byte("BM" + strings.Repeat("\x00", 30)), "image/bmp"},
	}
	for name, want := range more {
		fp := filepath.Join(dir, name)
		if err := os.WriteFile(fp, want.body, 0o644); err != nil {
			t.Fatal(err)
		}
		res := request(t, ts, "GET", "/api/image?path="+url.QueryEscape(fp), nil, nil)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != want.ct {
			t.Fatalf("%s = %d %q", name, res.StatusCode, res.Header.Get("Content-Type"))
		}
		// SVG 是可执行文档：直接打开也不能跑脚本。
		if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") || strings.Contains(csp, "allow-scripts") {
			t.Fatalf("%s csp = %q", name, csp)
		}
		res.Body.Close()
	}
	txt := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(txt, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := request(t, ts, "GET", "/api/image?path="+url.QueryEscape(txt), nil, nil)
	if res.StatusCode != 415 {
		t.Fatalf("non-image = %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestCostConfigAndApply(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "config.toml")
	orig := []byte("model = \"m1\"\n")
	if err := os.WriteFile(cfgFile, orig, 0o600); err != nil {
		t.Fatal(err)
	}
	batchFile := filepath.Join(dir, "batch.json")
	t.Setenv("FAKE_CONFIG_FILE", cfgFile)
	t.Setenv("FAKE_BATCH", batchFile)

	_, ts, stateDir := newServer(t)

	res := request(t, ts, "GET", "/api/cost", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("cost = %d", res.StatusCode)
	}
	j := decode(t, res)
	if j["ok"] != true {
		t.Fatalf("cost response = %#v", j)
	}
	items, _ := j["items"].([]any)
	if len(items) != 6 {
		t.Fatalf("items = %d", len(items))
	}
	first, _ := items[0].(map[string]any)
	if first["key"] != "tool_output_token_limit" || first["status"] != "unset" || first["apply"] != true {
		t.Fatalf("first item = %#v", first)
	}
	pricing, _ := j["pricing"].(map[string]any)
	models, _ := pricing["models"].(map[string]any)
	if _, ok := models["deepseek-v4.1-flash-1017"]; !ok {
		t.Fatalf("pricing missing default model: %#v", pricing)
	}

	res = request(t, ts, "POST", "/api/cost/apply", map[string]any{
		"keys": []string{"tool_output_token_limit", "model_verbosity"},
	}, nil)
	if res.StatusCode != 200 {
		t.Fatalf("apply = %d", res.StatusCode)
	}
	applied := decode(t, res)
	if applied["ok"] != true {
		t.Fatalf("apply response = %#v", applied)
	}
	if changed, _ := applied["changed"].([]any); len(changed) != 2 {
		t.Fatalf("changed = %#v", applied["changed"])
	}

	raw, err := os.ReadFile(batchFile)
	if err != nil {
		t.Fatal(err)
	}
	var batch struct {
		Edits []struct {
			KeyPath       string `json:"keyPath"`
			MergeStrategy string `json:"mergeStrategy"`
			Value         any    `json:"value"`
		} `json:"edits"`
		ExpectedVersion  string `json:"expectedVersion"`
		ReloadUserConfig bool   `json:"reloadUserConfig"`
	}
	if err := json.Unmarshal(raw, &batch); err != nil {
		t.Fatal(err)
	}
	if batch.ExpectedVersion != "cfg-v1" || batch.ReloadUserConfig {
		t.Fatalf("batch params = %#v", batch)
	}
	if len(batch.Edits) != 2 || batch.Edits[0].KeyPath != "tool_output_token_limit" || batch.Edits[0].MergeStrategy != "upsert" {
		t.Fatalf("edits = %#v", batch.Edits)
	}

	backups, err := os.ReadDir(filepath.Join(stateDir, "backups"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v err=%v", backups, err)
	}
	backup, _ := os.ReadFile(filepath.Join(stateDir, "backups", backups[0].Name()))
	if !bytes.Equal(backup, orig) {
		t.Fatalf("backup = %q", backup)
	}

	// Only the five cost keys are writable; arbitrary config paths are rejected.
	res = request(t, ts, "POST", "/api/cost/apply", map[string]any{
		"keys": []string{"model"},
	}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("unknown key = %d", res.StatusCode)
	}
	res.Body.Close()
}

func entryNames(t *testing.T, res *http.Response) []string {
	t.Helper()
	j := decode(t, res)
	raw, _ := j["entries"].([]any)
	names := make([]string, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			names = append(names, fmt.Sprint(m["name"]))
		}
	}
	return names
}

func hasName(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

func TestChangesTabSetting(t *testing.T) {
	_, ts, _ := newServer(t)

	j := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ := j["settings"].(map[string]any)
	if settings["changesTab"] != false {
		t.Fatalf("默认 changesTab = %v", settings["changesTab"])
	}
	if settings["gitIgnoreFilter"] != true {
		t.Fatalf("默认 gitIgnoreFilter = %v", settings["gitIgnoreFilter"])
	}

	// 只提交 changesTab 时不能把另一个开关顺手改掉。
	saved := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"changesTab": true}, nil))
	if saved["ok"] != true {
		t.Fatalf("保存失败：%v", saved)
	}
	st, _ := saved["settings"].(map[string]any)
	if st["changesTab"] != true || st["gitIgnoreFilter"] != true {
		t.Fatalf("保存后 settings = %v", st)
	}

	// 再改 gitIgnoreFilter，changesTab 仍保持开启并一起落盘。
	decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"gitIgnoreFilter": false}, nil))
	j = decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ = j["settings"].(map[string]any)
	if settings["changesTab"] != true || settings["gitIgnoreFilter"] != false {
		t.Fatalf("持久化后 settings = %v", settings)
	}

	res := request(t, ts, "POST", "/api/settings", map[string]any{"changesTab": "yes"}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("非法 changesTab = %d", res.StatusCode)
	}
	res.Body.Close()

	res = request(t, ts, "POST", "/api/settings", map[string]any{}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("空设置 = %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestKeepTitleOnShortCommandSetting(t *testing.T) {
	_, ts, _ := newServer(t)

	j := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ := j["settings"].(map[string]any)
	if settings["keepTitleOnShortCommand"] != true {
		t.Fatalf("默认 keepTitleOnShortCommand = %v", settings["keepTitleOnShortCommand"])
	}

	saved := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"keepTitleOnShortCommand": false}, nil))
	st, _ := saved["settings"].(map[string]any)
	if saved["ok"] != true || st["keepTitleOnShortCommand"] != false || st["gitIgnoreFilter"] != true {
		t.Fatalf("保存后 settings = %v", st)
	}

	j = decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ = j["settings"].(map[string]any)
	if settings["keepTitleOnShortCommand"] != false || settings["gitIgnoreFilter"] != true {
		t.Fatalf("持久化后 settings = %v", settings)
	}

	res := request(t, ts, "POST", "/api/settings", map[string]any{"keepTitleOnShortCommand": "yes"}, nil)
	if res.StatusCode != 400 {
		t.Fatalf("非法 keepTitleOnShortCommand = %d", res.StatusCode)
	}
	res.Body.Close()
}

func TestDefaultPermissionSetting(t *testing.T) {
	_, ts, state := newServer(t)
	get := func() any {
		j := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
		settings, _ := j["settings"].(map[string]any)
		return settings["defaultPermission"]
	}
	if got := get(); got != "workspace-write" {
		t.Fatalf("默认 defaultPermission = %#v", got)
	}

	saved := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"defaultPermission": "read-only"}, nil))
	if saved["ok"] != true {
		t.Fatalf("保存失败：%v", saved)
	}
	st, _ := saved["settings"].(map[string]any)
	if st["defaultPermission"] != "read-only" {
		t.Fatalf("保存后 settings = %v", st)
	}
	// 只改默认权限时不能顺手改掉其他开关。
	if st["gitIgnoreFilter"] != true || st["changesTab"] != false {
		t.Fatalf("保存后其他设置被改动：%v", st)
	}
	if got := get(); got != "read-only" {
		t.Fatalf("GET defaultPermission = %#v", got)
	}

	// 落盘并且能被新的 Store 读回（服务端重启后仍生效）。
	raw, err := os.ReadFile(filepath.Join(state, "settings.json"))
	if err != nil {
		t.Fatalf("settings.json 未落盘：%v", err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("settings.json 解析失败：%v", err)
	}
	if disk["defaultPermission"] != "read-only" {
		t.Fatalf("settings.json defaultPermission = %#v", disk["defaultPermission"])
	}
	reloaded := kernel.NewStore(state, t.TempDir(), "vi").LoadSettings()
	if reloaded.DefaultPermission != "read-only" {
		t.Fatalf("重启后 defaultPermission = %q", reloaded.DefaultPermission)
	}

	// audit 里能追溯这次变更。
	auditRaw, err := os.ReadFile(filepath.Join(state, "audit.jsonl"))
	if err != nil {
		t.Fatalf("audit.jsonl 未写入：%v", err)
	}
	var audited string
	for _, line := range strings.Split(strings.TrimSpace(string(auditRaw)), "\n") {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) != nil || row["kind"] != "settings.update" {
			continue
		}
		if v, ok := row["defaultPermission"].(string); ok {
			audited = v
		}
	}
	if audited != "read-only" {
		t.Fatalf("audit settings.update defaultPermission = %q", audited)
	}

	for _, bad := range []any{"yolo", "", 42} {
		res := request(t, ts, "POST", "/api/settings", map[string]any{"defaultPermission": bad}, nil)
		if res.StatusCode != 400 {
			t.Fatalf("非法 defaultPermission %#v = %d", bad, res.StatusCode)
		}
		msg := ""
		if e, ok := decode(t, res)["error"].(map[string]any); ok {
			msg, _ = e["message"].(string)
		}
		if !strings.Contains(msg, "defaultPermission 必须是 read-only、workspace-write 或 full-access") {
			t.Fatalf("非法 defaultPermission 错误信息 = %q", msg)
		}
	}
	if got := get(); got != "read-only" {
		t.Fatalf("非法请求后 defaultPermission = %#v", got)
	}
}

func TestDefaultPermissionUnknownFallsBack(t *testing.T) {
	for _, raw := range []string{
		`{"defaultPermission":"yolo"}`,
		`{"defaultPermission":""}`,
		`{}`,
		`not json`,
	} {
		state := t.TempDir()
		if err := os.WriteFile(filepath.Join(state, "settings.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := kernel.NewStore(state, t.TempDir(), "vi").LoadSettings().DefaultPermission; got != "workspace-write" {
			t.Fatalf("%s 的 defaultPermission = %q", raw, got)
		}
	}
}

func TestSettingsLowerPinnedMaxTrimsOldest(t *testing.T) {
	s, ts, _ := newServer(t)
	dirs := make([]string, 5)
	for i := range dirs {
		dirs[i] = filepath.Join(t.TempDir(), fmt.Sprintf("p%d", i+1))
		if err := os.MkdirAll(dirs[i], 0o755); err != nil {
			t.Fatal(err)
		}
		dirs[i] = kernel.NormalizePath(dirs[i], s.k.Store().Home)
	}
	post := func(body map[string]any) map[string]any {
		return decode(t, request(t, ts, "POST", "/api/workspaces", body, nil))
	}
	for _, d := range dirs {
		if w := post(map[string]any{"op": "add", "path": d}); w["ok"] != true {
			t.Fatalf("add %s = %#v", d, w)
		}
	}
	// 先调高上限，依次置顶 p1..p4（PinnedAt 递增），再手动把置顶块排成 p2,p4,p3,p1。
	if w := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"pinnedMax": 9}, nil)); w["ok"] != true {
		t.Fatalf("raise pinnedMax = %#v", w)
	}
	for _, d := range dirs[:4] {
		if w := post(map[string]any{"op": "pin", "path": d}); w["ok"] != true {
			t.Fatalf("pin %s = %#v", d, w)
		}
		time.Sleep(2 * time.Millisecond)
	}
	if w := post(map[string]any{"op": "reorder", "paths": []string{dirs[1], dirs[3], dirs[2], dirs[0], dirs[4]}}); w["ok"] != true {
		t.Fatalf("reorder = %#v", w)
	}

	w := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"pinnedMax": 2}, nil))
	if w["ok"] != true {
		t.Fatalf("lower pinnedMax = %#v", w)
	}
	if w["unpinned"] != float64(2) {
		t.Fatalf("unpinned = %#v", w["unpinned"])
	}
	views, _ := w["workspaces"].([]any)
	if len(views) != 5 {
		t.Fatalf("response workspaces = %#v", w["workspaces"])
	}

	// 保留最新置顶 p4、p3；p2、p1 回到置顶块之后，p5 保持最后。
	list := decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	items, _ := list["workspaces"].([]any)
	wantOrder := []string{dirs[3], dirs[2], dirs[1], dirs[0], dirs[4]}
	for i, it := range items {
		m := it.(map[string]any)
		if m["path"] != wantOrder[i] {
			t.Fatalf("order[%d] = %#v, want %s", i, m["path"], wantOrder[i])
		}
		wantPinned := i < 2
		if (m["pinned"] == true) != wantPinned {
			t.Fatalf("item %d pinned = %#v, want %v", i, m["pinned"], wantPinned)
		}
	}

	// 上限已经降低，再置顶仍然成功：挤掉当前较早的置顶。
	w = post(map[string]any{"op": "pin", "path": dirs[4]})
	if w["ok"] != true || w["evicted"] != float64(1) {
		t.Fatalf("pin at lowered limit = %#v", w)
	}
	list = decode(t, request(t, ts, "GET", "/api/workspaces", nil, nil))
	items, _ = list["workspaces"].([]any)
	if got := items[0].(map[string]any)["path"]; got != dirs[4] {
		t.Fatalf("newest pin should lead, got %#v", got)
	}
}

func TestGitIgnoreFilter(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	_, ts, state := newServer(t)
	repo := t.TempDir()
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("secret/\n*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"secret", "src"} {
		if err := os.MkdirAll(filepath.Join(repo, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"secret/a.txt", "src/main.go", "debug.log", "README.md"} {
		if err := os.WriteFile(filepath.Join(repo, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	fsPath := "/api/fs?files=1&path=" + url.QueryEscape(repo)

	// 默认开启：被忽略的文件夹和文件都不出现。
	names := entryNames(t, request(t, ts, "GET", fsPath, nil, nil))
	if hasName(names, "secret") || hasName(names, "debug.log") {
		t.Fatalf("默认应隐藏被忽略项，实际 %v", names)
	}
	if !hasName(names, "src") || !hasName(names, "README.md") {
		t.Fatalf("未忽略项应保留，实际 %v", names)
	}

	// 默认值也要能从 /api/settings 读到。
	j := decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ := j["settings"].(map[string]any)
	if settings["gitIgnoreFilter"] != true {
		t.Fatalf("默认 gitIgnoreFilter = %v", settings["gitIgnoreFilter"])
	}

	// 目录选择器（不带 files=1）不过滤，否则选不到被忽略的目录。
	pick := decode(t, request(t, ts, "GET", "/api/fs?path="+url.QueryEscape(repo), nil, nil))
	dirs, _ := pick["dirs"].([]any)
	found := false
	for _, d := range dirs {
		if m, ok := d.(map[string]any); ok && m["name"] == "secret" {
			found = true
		}
	}
	if !found {
		t.Fatalf("目录选择器不应过滤，实际 %v", dirs)
	}

	// 关掉开关后回到不过滤的列表，并且写进状态目录。
	saved := decode(t, request(t, ts, "POST", "/api/settings", map[string]any{"gitIgnoreFilter": false}, nil))
	if saved["ok"] != true {
		t.Fatalf("保存失败：%v", saved)
	}
	if _, err := os.Stat(filepath.Join(state, "settings.json")); err != nil {
		t.Fatalf("settings.json 未落盘：%v", err)
	}
	names = entryNames(t, request(t, ts, "GET", fsPath, nil, nil))
	if !hasName(names, "secret") || !hasName(names, "debug.log") {
		t.Fatalf("关闭后应显示全部，实际 %v", names)
	}

	// 重新读也应该是关闭状态（服务端持久化，不是 localStorage）。
	j = decode(t, request(t, ts, "GET", "/api/settings", nil, nil))
	settings, _ = j["settings"].(map[string]any)
	if settings["gitIgnoreFilter"] != false {
		t.Fatalf("持久化后 gitIgnoreFilter = %v", settings["gitIgnoreFilter"])
	}

	// 非 git 目录不受影响。
	plain := t.TempDir()
	if err := os.WriteFile(filepath.Join(plain, "app.log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	names = entryNames(t, request(t, ts, "GET", "/api/fs?files=1&path="+url.QueryEscape(plain), nil, nil))
	if !hasName(names, "app.log") {
		t.Fatalf("非 git 目录应显示全部，实际 %v", names)
	}
}
