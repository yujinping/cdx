package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/internal/appserver"
	"github.com/yujinping/cdx/internal/kernel"
)

const sessionCookieName = "codex_web_session"

// Config is everything the HTTP server needs. All fields are set by cmd/cdx.
type Config struct {
	Version   string
	Token     string
	SessionID string
	Bind      string
	Port      int
	CWD       string
	StateDir  string
	Public    fs.FS
	Client    *appserver.Client
	// RequireAuth makes unauthenticated HTML document requests return 401.
	// dsh-auth uses that 401 to mint a web token and redirect the browser to
	// ?token=..., which then seeds the normal session cookie.
	RequireAuth bool
	// OnListen is called once the listener is bound, before the banner is
	// printed. cmd/cdx uses it to publish the port for status/start.
	OnListen func(port int)
}

type Server struct {
	cfg    Config
	k      *kernel.Kernel
	store  *kernel.Store
	port   int
	start  time.Time
	http   *http.Server
	stop   chan struct{}
	stopMu sync.Once

	skillsMu sync.Mutex
	skills   map[string]skillsCacheEntry

	usageMu    sync.Mutex
	usageCache map[string]usageCacheEntry

	md2xMu         sync.Mutex
	md2xCache      map[string]md2xCacheEntry
	md2xCacheBytes int64

	md2xCapMu      sync.Mutex
	md2xBinLoaded  bool
	md2xBin        string
	md2xToolsReady bool
	md2xD2         string
	md2xChrome     string

	terminalLauncher terminalLauncher

	changesMu    sync.Mutex
	changesCache map[string]threadChangesCache
	rpcCall      func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error)

	staticMu     sync.Mutex
	staticAssets map[string]*staticAsset
}

// staticAsset 是嵌入静态资源的进程内缓存（资源只读，哈希与 gzip 惰性生成）。
type staticAsset struct {
	data        []byte
	etag        string
	contentType string
	gzMu        sync.Mutex
	gz          []byte
	gzReady     bool
}

type skillsCacheEntry struct {
	at     time.Time
	skills []map[string]any
}

func New(cfg Config) *Server {
	if cfg.Bind == "" {
		cfg.Bind = "127.0.0.1"
	}
	s := &Server{
		cfg: cfg,
		k: kernel.New(kernel.Config{
			Version:  cfg.Version,
			CWD:      cfg.CWD,
			StateDir: cfg.StateDir,
			Client:   cfg.Client,
		}),
		store:            kernel.NewStore(cfg.StateDir, cfg.CWD, kernel.DetectEditor()),
		start:            time.Now(),
		stop:             make(chan struct{}),
		skills:           map[string]skillsCacheEntry{},
		terminalLauncher: launchSystemTerminal,
		changesCache:     map[string]threadChangesCache{},
		staticAssets:     map[string]*staticAsset{},
	}
	if cfg.Client != nil {
		s.rpcCall = cfg.Client.Call
		cfg.Client.Sink = func(ev any) {
			if m, ok := ev.(map[string]any); ok {
				method, _ := m["method"].(string)
				if method == "skills/changed" {
					s.skillsMu.Lock()
					s.skills = map[string]skillsCacheEntry{}
					s.skillsMu.Unlock()
				}
				if id := eventThreadID(m); id != "" && (strings.HasPrefix(method, "turn/") || strings.HasPrefix(method, "item/")) {
					s.invalidateThreadChanges(id)
				}
			}
			s.k.Hub().Broadcast(ev)
		}
	}
	return s
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; connect-src 'self'; font-src 'self'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// pageCSP is used for index.html only. dsh-auth injects an inline <script> page
// hook (instance badge/switch menu) before </head>, so the document must allow
// inline scripts. The inline theme boot script needs the same allowance.
const pageCSP = "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; connect-src 'self'; font-src 'self'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

func securityHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", csp)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
}

func sendJSON(w http.ResponseWriter, status int, obj any) {
	body, err := json.Marshal(obj)
	if err != nil {
		body = []byte(`{"ok":false,"error":{"message":"序列化失败"}}`)
		status = 500
	}
	securityHeaders(w)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func sendText(w http.ResponseWriter, status int, text, contentType string) {
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	securityHeaders(w)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

func fail(w http.ResponseWriter, status int, message string) {
	sendJSON(w, status, map[string]any{"ok": false, "error": map[string]any{"message": message}})
}

var mimeTypes = map[string]string{
	".html":        "text/html; charset=utf-8",
	".js":          "text/javascript; charset=utf-8",
	".mjs":         "text/javascript; charset=utf-8",
	".css":         "text/css; charset=utf-8",
	".svg":         "image/svg+xml",
	".png":         "image/png",
	".jpg":         "image/jpeg",
	".jpeg":        "image/jpeg",
	".gif":         "image/gif",
	".webp":        "image/webp",
	".ico":         "image/x-icon",
	".json":        "application/json; charset=utf-8",
	".map":         "application/json; charset=utf-8",
	".webmanifest": "application/manifest+json; charset=utf-8",
}

type httpError struct {
	status int
	msg    string
}

func (e *httpError) Error() string { return e.msg }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			if r.Header.Get("Upgrade") == "" {
				fail(w, 500, fmt.Sprintf("内部错误: %v", rec))
			}
		}
	}()
	if !hostAllowed(r.Host, s.port) {
		sendText(w, 421, "Misdirected request", "")
		return
	}

	// A token in the URL is only accepted for an HTML document: it seeds an
	// HttpOnly cookie and redirects to the clean URL so the token stays out of
	// history, screenshots and referrers.
	if tok := r.URL.Query().Get("token"); tok != "" && timingSafeEqualStr(tok, s.cfg.Token) {
		accept := r.Header.Get("Accept")
		isDoc := (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			!strings.HasPrefix(r.URL.Path, "/api/") &&
			(strings.Contains(accept, "text/html") || accept == "*/*" || r.URL.Path == "/" || r.URL.Path == "/index.html")
		if isDoc {
			q := r.URL.Query()
			q.Del("token")
			// Relative redirect: when the app is mounted under a path prefix
			// (dsh-auth's /<user>/<slug>/) the browser resolves "./" against
			// the prefixed URL, while a root mount still lands on "/".
			loc := "./"
			if enc := q.Encode(); enc != "" {
				loc += "?" + enc
			}
			securityHeaders(w)
			w.Header().Set("Location", loc)
			w.Header().Set("Set-Cookie", sessionCookieFor(r, s.cfg.SessionID))
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusFound)
			return
		}
	}

	if s.cfg.RequireAuth && isDocumentRequest(r) && !s.authed(r) {
		securityHeaders(w)
		w.Header().Set("Cache-Control", "no-store")
		sendText(w, 401, "需要登录 dsh-auth 后访问", "")
		return
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(r.URL.Path, "/api/") {
		s.serveStatic(w, r)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		sendText(w, 404, "Not found", "")
		return
	}
	if !s.authed(r) {
		fail(w, 401, "access token 无效或会话已过期")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if !originAllowed(r.Header.Get("Origin"), s.port) {
			fail(w, 403, "Origin 不被允许")
			return
		}
		if r.Header.Get("X-Codex-Web") != "1" {
			fail(w, 403, "缺少 X-Codex-Web 请求头")
			return
		}
	}

	p := r.URL.Path
	switch {
	case r.Method == http.MethodGet && p == "/api/events":
		s.handleEvents(w, r)
	case r.Method == http.MethodGet && p == "/api/bootstrap":
		s.handleBootstrap(w, r)
	case r.Method == http.MethodGet && p == "/api/codex-version":
		s.handleCodexVersion(w, r)
	case r.Method == http.MethodGet && p == "/api/health":
		s.handleHealth(w, r)
	case r.Method == http.MethodGet && p == "/api/diag":
		s.handleDiag(w, r)
	case r.Method == http.MethodGet && p == "/api/thread-changes":
		s.handleThreadChanges(w, r)
	case r.Method == http.MethodGet && p == "/api/pending":
		pending := s.cfg.Client.PendingRequests()
		sendJSON(w, 200, map[string]any{"ok": true, "pending": pending})
	case r.Method == http.MethodGet && p == "/api/state":
		s.handleState(w, r)
	case r.Method == http.MethodGet && p == "/api/fs":
		s.handleFS(w, r)
	case r.Method == http.MethodGet && p == "/api/files":
		s.handleFiles(w, r)
	case r.Method == http.MethodGet && p == "/api/file":
		s.handleFileView(w, r)
	case r.Method == http.MethodPost && p == "/api/files/resolve":
		s.handleFileLinksResolve(w, r)
	case r.Method == http.MethodGet && p == "/api/md2x/preview":
		s.handleMd2xPreview(w, r)
	case r.Method == http.MethodGet && p == "/api/git/status":
		s.handleGitStatus(w, r)
	case r.Method == http.MethodGet && p == "/api/git/diff":
		s.handleGitDiff(w, r)
	case r.Method == http.MethodGet && p == "/api/git/branches":
		s.handleGitBranches(w, r)
	case r.Method == http.MethodPost && p == "/api/git/checkout":
		s.handleGitCheckout(w, r)
	case r.Method == http.MethodGet && p == "/api/skills":
		s.handleSkills(w, r)
	case r.Method == http.MethodGet && p == "/api/cost":
		s.handleCostConfig(w, r)
	case r.Method == http.MethodPost && p == "/api/cost/apply":
		s.handleCostApply(w, r)
	case p == "/api/workspaces" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		s.handleWorkspaces(w, r)
	case p == "/api/settings" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		s.handleSettings(w, r)
	case r.Method == http.MethodGet && p == "/api/threads":
		s.handleThreads(w, r)
	case r.Method == http.MethodGet && p == "/api/thread-usage":
		s.handleThreadUsage(w, r)
	case r.Method == http.MethodGet && p == "/api/thread-search":
		s.handleThreadSearch(w, r)
	case r.Method == http.MethodPost && strings.HasPrefix(p, "/api/threads/"):
		s.handleThreadAction(w, r)
	case r.Method == http.MethodPost && p == "/api/rpc":
		s.handleRPC(w, r)
	case r.Method == http.MethodPost && p == "/api/respond":
		s.handleRespond(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/api/appicon/"):
		s.handleAppIcon(w, r)
	case r.Method == http.MethodPost && p == "/api/open":
		s.handleOpen(w, r)
	case r.Method == http.MethodPost && p == "/api/open-terminal":
		s.handleOpenTerminal(w, r)
	case r.Method == http.MethodPost && p == "/api/openers/default":
		s.handleOpenPreference(w, r)
	case r.Method == http.MethodPost && p == "/api/reveal":
		s.handleReveal(w, r)
	case r.Method == http.MethodGet && p == "/api/image":
		s.handleLocalImage(w, r)
	case r.Method == http.MethodPost && p == "/api/upload":
		s.handleUpload(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/api/uploads/"):
		s.handleUploadGet(w, r)
	case r.Method == http.MethodGet && p == "/api/audit":
		limit := clampInt(queryInt(r, "limit", 100), 1, 500)
		sendJSON(w, 200, map[string]any{"ok": true, "entries": s.store.AuditTail(limit)})
	case r.Method == http.MethodPost && p == "/api/shutdown":
		sendJSON(w, 200, map[string]any{"ok": true})
		go func() {
			time.Sleep(50 * time.Millisecond)
			s.requestStop()
		}()
	default:
		fail(w, 404, "Not found")
	}
}

func sessionCookieFor(r *http.Request, sessionID string) string {
	c := sessionCookieName + "=" + sessionID + "; Path=/; HttpOnly; SameSite=Lax; Max-Age=604800"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		c += "; Secure"
	}
	return c
}

// isDocumentRequest identifies a browser navigation (as opposed to XHR/SSE or
// a static asset), which is what dsh-auth turns into a login redirect.
func isDocumentRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		return true
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func (s *Server) authed(r *http.Request) bool {
	cookies := parseCookies(r.Header.Get("Cookie"))
	if c, ok := cookies[sessionCookieName]; ok && timingSafeEqualStr(c, s.cfg.SessionID) {
		return true
	}
	return timingSafeEqualStr(r.Header.Get("X-Auth-Token"), s.cfg.Token)
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	name = path.Clean(name)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") || !fs.ValidPath(name) {
		sendText(w, 404, "Not found", "")
		return
	}
	if name == "manifest.webmanifest" {
		s.serveManifest(w, r)
		return
	}
	asset, err := s.staticAsset(name)
	if err != nil {
		sendText(w, 404, "Not found", "")
		return
	}
	securityHeaders(w)
	if name == "index.html" {
		w.Header().Set("Content-Security-Policy", pageCSP)
	}
	h := w.Header()
	h.Set("Content-Type", asset.contentType)
	h.Set("Cache-Control", "no-cache")
	h.Set("ETag", asset.etag)
	h.Set("Vary", "Accept-Encoding")
	if etagMatches(r.Header.Get("If-None-Match"), asset.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := asset.data
	if len(body) >= 1024 && compressibleType(asset.contentType) && acceptsGzip(r.Header.Get("Accept-Encoding")) {
		if gz := s.gzipped(asset); gz != nil {
			body = gz
			h.Set("Content-Encoding", "gzip")
		}
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// staticAsset 首次访问时读取嵌入资源并计算内容哈希，之后复用。
func (s *Server) staticAsset(name string) (*staticAsset, error) {
	s.staticMu.Lock()
	if a, ok := s.staticAssets[name]; ok {
		s.staticMu.Unlock()
		return a, nil
	}
	s.staticMu.Unlock()

	data, err := fs.ReadFile(s.cfg.Public, name)
	if err != nil {
		return nil, err
	}
	ct := mimeTypes[strings.ToLower(path.Ext(name))]
	if ct == "" {
		ct = "application/octet-stream"
	}
	sum := sha256.Sum256(data)
	a := &staticAsset{
		data:        data,
		etag:        `W/"` + hex.EncodeToString(sum[:8]) + `"`,
		contentType: ct,
	}
	s.staticMu.Lock()
	defer s.staticMu.Unlock()
	if s.staticAssets == nil {
		s.staticAssets = map[string]*staticAsset{}
	}
	if existing, ok := s.staticAssets[name]; ok {
		return existing, nil
	}
	s.staticAssets[name] = a
	return a, nil
}

func (s *Server) gzipped(asset *staticAsset) []byte {
	asset.gzMu.Lock()
	defer asset.gzMu.Unlock()
	if asset.gzReady {
		return asset.gz
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(asset.data); err == nil {
		if err := zw.Close(); err == nil {
			asset.gz = buf.Bytes()
		}
	}
	asset.gzReady = true
	return asset.gz
}

func etagMatches(header, etag string) bool {
	if header == "" {
		return false
	}
	target := strings.TrimPrefix(strings.TrimSpace(etag), "W/")
	for _, part := range strings.Split(header, ",") {
		p := strings.TrimSpace(part)
		if p == "*" {
			return true
		}
		if strings.TrimPrefix(p, "W/") == target {
			return true
		}
	}
	return false
}

func compressibleType(ct string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if strings.HasPrefix(base, "text/") {
		return true
	}
	switch base {
	case "application/javascript", "application/json", "application/xml",
		"application/manifest+json", "image/svg+xml":
		return true
	}
	return false
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		if name != "gzip" && name != "*" {
			continue
		}
		q := 1.0
		for _, p := range fields[1:] {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "q=") {
				if v, err := strconv.ParseFloat(strings.TrimSpace(p[2:]), 64); err == nil {
					q = v
				}
			}
		}
		if q > 0 {
			return true
		}
	}
	return false
}

// serveManifest renders the PWA manifest so Chrome can install the page as a
// standalone app. start_url carries the access token whenever the caller is
// already authenticated (Chrome fetches manifests with credentials); the app
// then re-seeds its session cookie on every launch instead of dying once the
// 7-day cookie expires. Unauthenticated callers get a clean start_url so a
// local process cannot harvest the token from this endpoint. id stays "./" so
// token rotation never registers as a different app.
func (s *Server) serveManifest(w http.ResponseWriter, r *http.Request) {
	startURL := "./"
	if s.authed(r) {
		startURL = "./?token=" + url.QueryEscape(s.cfg.Token)
	}
	icon := func(src string, size int, purpose string) map[string]any {
		m := map[string]any{"src": src, "sizes": strconv.Itoa(size) + "x" + strconv.Itoa(size), "type": "image/png"}
		if purpose != "" {
			m["purpose"] = purpose
		}
		return m
	}
	manifest := map[string]any{
		"id":               "./",
		"name":             "CDX",
		"short_name":       "CDX",
		"description":      "本机 Codex 的浏览器控制台",
		"lang":             "zh-CN",
		"start_url":        startURL,
		"scope":            "./",
		"display":          "standalone",
		"background_color": "#0b0c0e",
		"theme_color":      "#0b0c0e",
		"icons": []any{
			icon("./icon-192.png", 192, ""),
			icon("./icon-512.png", 512, ""),
			icon("./icon-maskable-512.png", 512, "maskable"),
		},
	}
	body, err := json.Marshal(manifest)
	if err != nil {
		fail(w, 500, "manifest 序列化失败")
		return
	}
	securityHeaders(w)
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	securityHeaders(w)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	flusher, _ := w.(http.Flusher)
	_, _ = io.WriteString(w, "retry: 2000\n\n")

	pending := s.cfg.Client.PendingRequests()
	if pending == nil {
		pending = []appserver.Request{}
	}
	hello, _ := json.Marshal(map[string]any{"type": "hello", "version": s.cfg.Version, "pending": pending})
	_, _ = fmt.Fprintf(w, "data: %s\n\n", hello)
	if flusher != nil {
		flusher.Flush()
	}

	client := s.k.Hub().Add()
	defer s.k.Hub().Remove(client)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-client.Done():
			return
		case payload := <-client.Events():
			if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	info, err := s.cfg.Client.EnsureReady(ctx)
	if err != nil {
		fail(w, 502, "codex app-server 启动失败: "+err.Error())
		return
	}

	type callResult struct {
		raw json.RawMessage
	}
	results := make([]callResult, 4)
	methods := []string{"model/list", "config/read", "account/read", "account/rateLimits/read"}
	var wg sync.WaitGroup
	for i, method := range methods {
		wg.Add(1)
		go func(i int, method string) {
			defer wg.Done()
			cctx, ccancel := context.WithTimeout(ctx, 20*time.Second)
			defer ccancel()
			raw, err := s.cfg.Client.Call(cctx, method, map[string]any{}, 20*time.Second)
			if err == nil {
				results[i].raw = raw
			}
		}(i, method)
	}
	wg.Wait()

	var modelsRes, cfgRes, acctRes, rateRes map[string]any
	_ = json.Unmarshal(results[0].raw, &modelsRes)
	_ = json.Unmarshal(results[1].raw, &cfgRes)
	_ = json.Unmarshal(results[2].raw, &acctRes)
	_ = json.Unmarshal(results[3].raw, &rateRes)

	models := []map[string]any{}
	if data, ok := modelsRes["data"].([]any); ok {
		for _, item := range data {
			m, ok := item.(map[string]any)
			if !ok || truthy(m["hidden"]) {
				continue
			}
			value := str(m["model"])
			if value == "" {
				value = str(m["id"])
			}
			label := str(m["displayName"])
			if label == "" {
				label = value
			}
			efforts := []string{}
			if list, ok := m["supportedReasoningEfforts"].([]any); ok {
				for _, e := range list {
					if em, ok := e.(map[string]any); ok {
						if v := str(em["reasoningEffort"]); v != "" {
							efforts = append(efforts, v)
						}
					}
				}
			}
			models = append(models, map[string]any{
				"value": value, "label": label, "description": str(m["description"]),
				"isDefault": truthy(m["isDefault"]), "defaultEffort": str(m["defaultReasoningEffort"]),
				"efforts": efforts,
			})
		}
	}

	cfg := cfgRes
	if inner, ok := cfgRes["config"].(map[string]any); ok {
		cfg = inner
	}
	account := acctRes["account"]
	var requires any
	if v, ok := acctRes["requiresOpenaiAuth"]; ok {
		requires = v
	}

	provider := str(cfg["model_provider"])
	providerKeyPresent := false
	if providers, ok := cfg["model_providers"].(map[string]any); ok {
		if pc, ok := providers[provider].(map[string]any); ok {
			if envKey := str(pc["env_key"]); envKey != "" && os.Getenv(envKey) != "" {
				providerKeyPresent = true
			}
		}
	}

	keyPresent := providerKeyPresent || os.Getenv("CODEX_API_KEY") != "" || appserver.ReadZshrcKey() != ""
	codexHome := str(info["codexHome"])
	if codexHome == "" {
		codexHome = os.Getenv("CODEX_HOME")
	}
	if codexHome == "" {
		home, _ := os.UserHomeDir()
		codexHome = filepath.Join(home, ".codex")
	}
	st := s.store.LoadWorkspaces()
	views, hidden := s.store.WorkspaceViews(st)
	pending := s.cfg.Client.PendingRequests()
	if pending == nil {
		pending = []appserver.Request{}
	}
	var rate any
	if rateRes != nil {
		rate = rateRes["rateLimits"]
	}

	sendJSON(w, 200, map[string]any{
		"ok":                 true,
		"version":            s.cfg.Version,
		"node":               runtime.Version(),
		"platform":           runtime.GOOS + " " + runtime.GOARCH,
		"home":               s.store.Home,
		"codexHome":          codexHome,
		"cwd":                s.cfg.CWD,
		"keyPresent":         keyPresent,
		"account":            account,
		"requiresOpenaiAuth": requires,
		"models":             models,
		"defaultModel":       str(cfg["model"]),
		"pricing":            s.store.LoadCostPricing(),
		"provider":           provider,
		"rateLimits":         rate,
		"workspaces":         map[string]any{"workspaces": views, "hidden": hidden},
		"pending":            pending,
		"uploads":            true,
		"openers":            kernel.AvailableOpeners(),
		"defaultOpener":      kernel.DefaultOpener(),
		"openPreferences":    s.store.LoadOpenPreferences(),
	})
}

var versionRe = regexp.MustCompile(`(\d+\.\d+\.\d+(?:[-+][\w.]+)?)`)

func (s *Server) handleCodexVersion(w http.ResponseWriter, r *http.Request) {
	bin := os.Getenv("CODEX_BIN")
	if strings.TrimSpace(bin) == "" {
		bin = "codex"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "version": "", "raw": ""})
		return
	}
	raw := strings.TrimSpace(string(out))
	v := versionRe.FindString(raw)
	if v == "" {
		v = raw
	}
	sendJSON(w, 200, map[string]any{"ok": true, "version": v, "raw": raw})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, 200, map[string]any{
		"ok": true, "version": s.cfg.Version, "appServer": s.cfg.Client.Status(),
		"pending": len(s.cfg.Client.PendingRequests()), "uptimeSec": int(time.Since(s.start).Seconds()),
	})
}

func (s *Server) handleFS(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("path")
	if target == "" {
		target = s.store.Home
	}
	withFiles := r.URL.Query().Get("files") == "1"
	// 只过滤右栏文件树；目录选择器要能走进任何文件夹，被忽略的也算。
	hideIgnored := withFiles && s.store.LoadSettings().GitIgnoreFilter
	res, err := s.store.ListDirs(target, withFiles, hideIgnored)
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": "打不开 " + target + "：" + err.Error()}})
		return
	}
	sendJSON(w, 200, mergeOK(res))
}

// handleSettings 读写 cdx 自己的开关。值存在状态目录里，整个工作区一份，
// 所以所有标签页、所有浏览器看到的都是同一个值。
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		sendJSON(w, 200, map[string]any{"ok": true, "settings": s.store.LoadSettings()})
		return
	}
	body, err := readJSONBody(r, 8<<10)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	st := s.store.LoadSettings()
	changed := false
	if raw, ok := body["gitIgnoreFilter"]; ok {
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			fail(w, 400, "gitIgnoreFilter 必须是布尔值")
			return
		}
		st.GitIgnoreFilter = on
		changed = true
	}
	if raw, ok := body["changesTab"]; ok {
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			fail(w, 400, "changesTab 必须是布尔值")
			return
		}
		st.ChangesTab = on
		changed = true
	}
	if raw, ok := body["keepTitleOnShortCommand"]; ok {
		var on bool
		if err := json.Unmarshal(raw, &on); err != nil {
			fail(w, 400, "keepTitleOnShortCommand 必须是布尔值")
			return
		}
		st.KeepTitleOnShortCommand = on
		changed = true
	}
	if raw, ok := body["defaultPermission"]; ok {
		var v string
		if err := json.Unmarshal(raw, &v); err != nil || !kernel.ValidDefaultPermission(v) {
			fail(w, 400, "defaultPermission 必须是 read-only、workspace-write 或 full-access")
			return
		}
		st.DefaultPermission = v
		changed = true
	}
	unpinned := 0
	var trimmed kernel.WorkspaceState
	if raw, ok := body["pinnedMax"]; ok {
		var n int
		if err := json.Unmarshal(raw, &n); err != nil {
			fail(w, 400, "pinnedMax 必须是整数")
			return
		}
		st.PinnedMax = kernel.ClampPinnedMax(n)
		changed = true
		wsState := s.store.LoadWorkspaces()
		next, n := kernel.TrimPinnedToMax(wsState.Workspaces, st.PinnedMax)
		if n > 0 {
			wsState.Workspaces = next
			trimmed = wsState
			unpinned = n
		}
	}
	if raw, ok := body["attentionReadLimit"]; ok {
		var n *int
		if err := json.Unmarshal(raw, &n); err != nil || n == nil {
			fail(w, 400, "attentionReadLimit 必须是整数")
			return
		}
		st.AttentionReadLimit = kernel.ClampAttentionReadLimit(*n)
		changed = true
	}
	if !changed {
		fail(w, 400, "缺少设置项")
		return
	}
	if err := s.store.SaveSettings(st); err != nil {
		fail(w, 500, "保存设置失败："+err.Error())
		return
	}
	if unpinned > 0 {
		if err := s.store.SaveWorkspaces(trimmed); err != nil {
			fail(w, 500, "保存工作区置顶失败："+err.Error())
			return
		}
		s.store.Audit("workspace.pinmax.trim", map[string]any{"count": unpinned, "pinnedMax": st.PinnedMax})
	}
	s.store.Audit("settings.update", map[string]any{
		"gitIgnoreFilter":         st.GitIgnoreFilter,
		"changesTab":              st.ChangesTab,
		"keepTitleOnShortCommand": st.KeepTitleOnShortCommand,
		"pinnedMax":               st.PinnedMax,
		"attentionReadLimit":      st.AttentionReadLimit,
		"defaultPermission":       st.DefaultPermission,
	})
	resp := map[string]any{"ok": true, "settings": st, "unpinned": unpinned}
	if unpinned > 0 {
		views, hidden := s.store.WorkspaceViews(trimmed)
		resp["workspaces"] = views
		resp["hidden"] = hidden
	}
	sendJSON(w, 200, resp)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	res, err := s.store.ListFiles(r.Context(), r.URL.Query().Get("cwd"), r.URL.Query().Get("q"))
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	sendJSON(w, 200, mergeOK(res))
}

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	cwd, ok := kernel.GitCwd(r.URL.Query().Get("cwd"), s.store)
	if !ok {
		fail(w, 400, "目录不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res, err := kernel.GitStatus(ctx, cwd)
	if err != nil {
		fail(w, 500, "读取 Git 变更失败："+err.Error())
		return
	}
	sendJSON(w, 200, res)
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	cwd, ok := kernel.GitCwd(r.URL.Query().Get("cwd"), s.store)
	if !ok {
		fail(w, 400, "目录不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res, err := kernel.GitFileDiff(ctx, cwd, r.URL.Query().Get("path"), r.URL.Query().Get("old"),
		r.URL.Query().Get("staged") == "1", r.URL.Query().Get("untracked") == "1")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sendJSON(w, 200, res)
}

func (s *Server) handleGitBranches(w http.ResponseWriter, r *http.Request) {
	cwd, ok := kernel.GitCwd(r.URL.Query().Get("cwd"), s.store)
	if !ok {
		fail(w, 400, "目录不存在")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res, err := kernel.GitBranches(ctx, cwd)
	if err != nil {
		fail(w, 500, "读取 Git 分支失败："+err.Error())
		return
	}
	sendJSON(w, 200, res)
}

func (s *Server) handleGitCheckout(w http.ResponseWriter, r *http.Request) {
	cwd, ok := kernel.GitCwd(r.URL.Query().Get("cwd"), s.store)
	if !ok {
		fail(w, 400, "目录不存在")
		return
	}
	body, err := readJSONBody(r, 64<<10)
	if err != nil {
		fail(w, 400, "读取请求失败："+err.Error())
		return
	}
	var p struct {
		Branch string `json:"branch"`
	}
	if raw, ok := body["branch"]; ok {
		_ = json.Unmarshal(raw, &p.Branch)
	}
	if p.Branch == "" {
		fail(w, 400, "请求格式不正确")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := kernel.GitCheckout(ctx, cwd, p.Branch)
	if err != nil {
		fail(w, 400, "切换分支失败："+err.Error())
		return
	}
	sendJSON(w, 200, res)
}

// handleSkills 把 app-server 的技能列表按工作区缓存一分钟；技能文件变化时
// app-server 会发 skills/changed，Sink 会清空缓存。
func (s *Server) handleSkills(w http.ResponseWriter, r *http.Request) {
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd == "" {
		cwd = s.store.DefaultCWD
	}
	cwd = kernel.NormalizePath(cwd, s.store.Home)
	if !kernel.IsDir(cwd) {
		cwd = s.store.DefaultCWD
	}
	s.skillsMu.Lock()
	hit, ok := s.skills[cwd]
	s.skillsMu.Unlock()
	if ok && time.Since(hit.at) < time.Minute {
		sendJSON(w, 200, map[string]any{"ok": true, "skills": hit.skills, "cwd": cwd, "cached": true})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	raw, err := s.cfg.Client.Call(ctx, "skills/list", map[string]any{"cwds": []string{cwd}}, 20*time.Second)
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	var parsed struct {
		Data []struct {
			Cwd    string `json:"cwd"`
			Skills []struct {
				Name             string `json:"name"`
				Description      string `json:"description"`
				ShortDescription string `json:"shortDescription"`
				Path             string `json:"path"`
				Scope            string `json:"scope"`
				Enabled          *bool  `json:"enabled"`
			} `json:"skills"`
			Errors []any `json:"errors"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": "解析技能列表失败：" + err.Error()}})
		return
	}
	seen := map[string]bool{}
	out := make([]map[string]any, 0, 64)
	var errs []any
	for _, entry := range parsed.Data {
		errs = append(errs, entry.Errors...)
		for _, sk := range entry.Skills {
			if sk.Name == "" || seen[sk.Name] || (sk.Enabled != nil && !*sk.Enabled) {
				continue
			}
			seen[sk.Name] = true
			out = append(out, map[string]any{
				"name":             sk.Name,
				"description":      sk.Description,
				"shortDescription": sk.ShortDescription,
				"path":             sk.Path,
				"scope":            sk.Scope,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return str(out[i]["name"]) < str(out[j]["name"]) })
	s.skillsMu.Lock()
	s.skills[cwd] = skillsCacheEntry{at: time.Now(), skills: out}
	s.skillsMu.Unlock()
	sendJSON(w, 200, map[string]any{"ok": true, "skills": out, "errors": errs, "cwd": cwd})
}

func (s *Server) handleWorkspaces(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		st := s.store.LoadWorkspaces()
		views, hidden := s.store.WorkspaceViews(st)
		sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hidden})
		return
	}
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	op := str(body["op"])
	st := s.store.LoadWorkspaces()
	targetOf := func() (string, bool) {
		rawPath := str(body["path"])
		if rawPath == "" {
			fail(w, 400, "缺少 path")
			return "", false
		}
		return kernel.NormalizePath(rawPath, s.store.Home), true
	}
	save := func() bool {
		if err := s.store.SaveWorkspaces(st); err != nil {
			sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": "操作失败：" + err.Error()}})
			return false
		}
		return true
	}
	replyPath := func(path string) {
		views, hiddenOut := s.store.WorkspaceViews(st)
		sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hiddenOut, "path": path})
	}
	switch op {
	case "add":
		target, ok := targetOf()
		if !ok {
			return
		}
		if !kernel.IsDir(target) {
			sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": "操作失败：不是一个存在的目录"}})
			return
		}
		found := false
		for _, existing := range st.Workspaces {
			if kernel.SameWorkspace(existing.Path, target, s.store.Home) {
				found = true
			}
		}
		if !found {
			st.Workspaces = append(st.Workspaces, kernel.Workspace{Path: target, AddedAt: time.Now().UnixMilli()})
		}
		hidden := st.Hidden[:0]
		for _, h := range st.Hidden {
			if !kernel.SameWorkspace(h, target, s.store.Home) {
				hidden = append(hidden, h)
			}
		}
		st.Hidden = hidden
		if !save() {
			return
		}
		s.store.Audit("workspace.add", map[string]any{"path": target})
		replyPath(target)
	case "remove":
		target, ok := targetOf()
		if !ok {
			return
		}
		kept := st.Workspaces[:0]
		for _, existing := range st.Workspaces {
			if !kernel.SameWorkspace(existing.Path, target, s.store.Home) {
				kept = append(kept, existing)
			}
		}
		st.Workspaces = kept
		// Remember every spelling the UI may show for this directory. The
		// sidebar groups sessions by the raw cwd reported by Codex, which can
		// be /tmp while the picker hands us the canonical /private/tmp (and
		// vice versa); storing only one form left the row visibly stuck.
		alias := kernel.CleanAbs(str(body["path"]), s.store.Home)
		for _, h := range []string{target, alias} {
			if h == "" {
				continue
			}
			seen := false
			for _, existing := range st.Hidden {
				if existing == h {
					seen = true
				}
			}
			if !seen {
				st.Hidden = append(st.Hidden, h)
			}
		}
		if !save() {
			return
		}
		s.store.Audit("workspace.remove", map[string]any{"path": target})
		replyPath(target)
	case "pin":
		target, ok := targetOf()
		if !ok {
			return
		}
		if !kernel.IsDir(target) {
			sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": "操作失败：不是一个存在的目录"}})
			return
		}
		max := s.store.LoadSettings().PinnedMax
		count := 0
		found := -1
		var foundWS kernel.Workspace
		for i, existing := range st.Workspaces {
			if existing.Pinned {
				count++
			}
			if found < 0 && kernel.SameWorkspace(existing.Path, target, s.store.Home) {
				found = i
				foundWS = existing
			}
		}
		if found >= 0 && foundWS.Pinned {
			views, hiddenOut := s.store.WorkspaceViews(st)
			sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hiddenOut, "path": target, "evicted": 0})
			return
		}
		evicted := 0
		victim := -1
		if count >= max {
			var oldest int64
			for i, existing := range st.Workspaces {
				if !existing.Pinned {
					continue
				}
				if victim < 0 || existing.PinnedAt <= oldest {
					victim = i
					oldest = existing.PinnedAt
				}
			}
			if victim >= 0 {
				evicted = 1
			}
		}
		now := time.Now().UnixMilli()
		addedAt := foundWS.AddedAt
		if addedAt == 0 {
			addedAt = now
		}
		pinnedRest := make([]kernel.Workspace, 0, len(st.Workspaces))
		unpinnedRest := make([]kernel.Workspace, 0, len(st.Workspaces))
		var victimWS kernel.Workspace
		for i, existing := range st.Workspaces {
			if kernel.SameWorkspace(existing.Path, target, s.store.Home) {
				continue
			}
			if i == victim && evicted == 1 {
				victimWS = existing
				victimWS.Pinned = false
				victimWS.PinnedAt = 0
				continue
			}
			if existing.Pinned {
				pinnedRest = append(pinnedRest, existing)
			} else {
				unpinnedRest = append(unpinnedRest, existing)
			}
		}
		st.Workspaces = append([]kernel.Workspace{{Path: target, AddedAt: addedAt, Pinned: true, PinnedAt: now}}, pinnedRest...)
		if evicted == 1 {
			st.Workspaces = append(st.Workspaces, victimWS)
		}
		st.Workspaces = append(st.Workspaces, unpinnedRest...)
		if !save() {
			return
		}
		s.store.Audit("workspace.pin", map[string]any{"path": target, "evicted": evicted})
		views, hiddenOut := s.store.WorkspaceViews(st)
		sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hiddenOut, "path": target, "evicted": evicted})
	case "unpin":
		target, ok := targetOf()
		if !ok {
			return
		}
		idx := -1
		for i, existing := range st.Workspaces {
			if kernel.SameWorkspace(existing.Path, target, s.store.Home) {
				idx = i
				break
			}
		}
		if idx < 0 || !st.Workspaces[idx].Pinned {
			views, hiddenOut := s.store.WorkspaceViews(st)
			sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hiddenOut, "path": target})
			return
		}
		removed := st.Workspaces[idx]
		removed.Pinned = false
		removed.PinnedAt = 0
		rest := append(st.Workspaces[:idx:idx], st.Workspaces[idx+1:]...)
		pinnedCount := 0
		for _, existing := range rest {
			if existing.Pinned {
				pinnedCount++
			}
		}
		ordered := make([]kernel.Workspace, 0, len(st.Workspaces))
		ordered = append(ordered, rest[:pinnedCount]...)
		ordered = append(ordered, removed)
		ordered = append(ordered, rest[pinnedCount:]...)
		st.Workspaces = ordered
		if !save() {
			return
		}
		s.store.Audit("workspace.unpin", map[string]any{"path": target})
		replyPath(target)
	case "reorder":
		var paths []string
		raw, ok := body["paths"]
		if !ok || json.Unmarshal(raw, &paths) != nil {
			fail(w, 400, "缺少 paths")
			return
		}
		used := make([]bool, len(st.Workspaces))
		ordered := make([]kernel.Workspace, 0, len(st.Workspaces))
		for _, p := range paths {
			if p == "" {
				continue
			}
			for i, existing := range st.Workspaces {
				if used[i] || !kernel.SameWorkspace(existing.Path, p, s.store.Home) {
					continue
				}
				used[i] = true
				ordered = append(ordered, existing)
				break
			}
		}
		for i, existing := range st.Workspaces {
			if !used[i] {
				ordered = append(ordered, existing)
			}
		}
		st.Workspaces = kernel.PartitionPinned(ordered)
		if !save() {
			return
		}
		s.store.Audit("workspace.reorder", map[string]any{"count": len(st.Workspaces)})
		views, hiddenOut := s.store.WorkspaceViews(st)
		sendJSON(w, 200, map[string]any{"ok": true, "workspaces": views, "hidden": hiddenOut})
	default:
		fail(w, 400, "未知 op: "+op)
	}
}

// handleState exposes the attention state of the threads observed in this
// cdx instance for the dsh-auth portal (see
// docs/superpowers/specs/2026-12-16-cdx-attention-state.md).
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UnixMilli()
	if s.cfg.Client.Status() != "ready" {
		sendJSON(w, 200, map[string]any{
			"ok": false, "worst": "unknown", "updated_at": now,
			"sessions": []appserver.ThreadState{},
		})
		return
	}
	sessions := s.cfg.Client.ThreadStates()
	worst := appserver.StateIdle
	if len(sessions) > 0 {
		worst = sessions[0].State
	}
	sendJSON(w, 200, map[string]any{
		"ok": true, "worst": worst, "updated_at": now, "sessions": sessions,
	})
}

func (s *Server) handleThreads(w http.ResponseWriter, r *http.Request) {
	limit := clampInt(queryInt(r, "limit", 50), 1, 200)
	archivedRaw := r.URL.Query().Get("archived")
	archived := archivedRaw == "1" || archivedRaw == "true"
	cursor := r.URL.Query().Get("cursor")
	search := r.URL.Query().Get("search")
	params := map[string]any{
		"limit": limit, "sortKey": "updated_at", "sortDirection": "desc", "archived": archived,
	}
	if cursor != "" {
		params["cursor"] = cursor
	} else {
		params["cursor"] = nil
	}
	if search != "" {
		params["searchTerm"] = search
	} else {
		params["searchTerm"] = nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if _, err := s.cfg.Client.EnsureReady(ctx); err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	raw, err := s.cfg.Client.Call(ctx, "thread/list", params, 30*time.Second)
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	var res map[string]any
	_ = json.Unmarshal(raw, &res)
	data := res["data"]
	if data == nil {
		data = []any{}
	}
	sendJSON(w, 200, map[string]any{
		"ok": true, "data": data, "nextCursor": res["nextCursor"],
		"backwardsCursor": res["backwardsCursor"], "readStates": orEmptyMap(res["readStates"]),
	})
}

func (s *Server) handleThreadAction(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, "/api/threads/")
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	threadID := str(body["threadId"])
	if threadID == "" {
		fail(w, 400, "缺少 threadId")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	_, err = s.cfg.Client.EnsureReady(ctx)
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	var result json.RawMessage
	switch action {
	case "rename":
		name := strings.TrimSpace(str(body["name"]))
		if name == "" {
			fail(w, 400, "名称不能为空")
			return
		}
		result, err = s.cfg.Client.Call(ctx, "thread/name/set", map[string]any{"threadId": threadID, "name": name}, 20*time.Second)
		s.store.Audit("thread.rename", map[string]any{"threadId": threadID, "name": name})
	case "archive":
		archived := truthy(body["archived"])
		method := "thread/unarchive"
		if archived {
			method = "thread/archive"
		}
		result, err = s.cfg.Client.Call(ctx, method, map[string]any{"threadId": threadID}, 20*time.Second)
		kind := "thread.unarchive"
		if archived {
			kind = "thread.archive"
		}
		s.store.Audit(kind, map[string]any{"threadId": threadID})
	case "delete":
		result, err = s.cfg.Client.Call(ctx, "thread/delete", map[string]any{"threadId": threadID}, 30*time.Second)
		s.store.Audit("thread.delete", map[string]any{"threadId": threadID})
	case "fork":
		params := map[string]any{"threadId": threadID, "lastTurnId": body["lastTurnId"]}
		if v, ok := body["lastTurnId"]; !ok || string(v) == "null" {
			params["lastTurnId"] = nil
		}
		result, err = s.cfg.Client.Call(ctx, "thread/fork", params, 60*time.Second)
		newID := ""
		var forked map[string]any
		if json.Unmarshal(result, &forked) == nil {
			if th, ok := forked["thread"].(map[string]any); ok {
				newID = str(th["id"])
			}
		}
		s.store.Audit("thread.fork", map[string]any{"threadId": threadID, "newThreadId": newID})
	case "compact":
		result, err = s.cfg.Client.Call(ctx, "thread/compact/start", map[string]any{"threadId": threadID}, 60*time.Second)
		s.store.Audit("thread.compact", map[string]any{"threadId": threadID})
	default:
		fail(w, 404, "未知操作: "+action)
		return
	}
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error()}})
		return
	}
	sendJSON(w, 200, map[string]any{"ok": true, "result": result})
}

var rpcAllow = map[string]bool{
	"thread/list": true, "thread/read": true, "thread/resume": true, "thread/start": true,
	"thread/fork": true, "thread/name/set": true, "thread/archive": true, "thread/unarchive": true,
	"thread/delete": true, "thread/compact/start": true, "thread/turns/list": true, "thread/items/list": true,
	"turn/start": true, "turn/steer": true, "turn/interrupt": true,
	"model/list": true, "config/read": true, "account/read": true, "account/rateLimits/read": true,
	"skills/list": true,
}

func (s *Server) handleRPC(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	method := str(body["method"])
	if method == "" {
		fail(w, 400, "缺少 method")
		return
	}
	if !rpcAllow[method] {
		fail(w, 403, "不允许的 method: "+method)
		return
	}
	timeout := 120000
	if v, ok := body["timeoutMs"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(string(v))); err == nil {
			timeout = clampInt(n, 5000, 600000)
		} else {
			var f float64
			if json.Unmarshal(v, &f) == nil {
				timeout = clampInt(int(f), 5000, 600000)
			}
		}
	}
	params := body["params"]
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Millisecond)
	defer cancel()
	if _, err := s.cfg.Client.EnsureReady(ctx); err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error(), "method": method}})
		return
	}
	raw, err := s.callRPC(ctx, method, params, time.Duration(timeout)*time.Millisecond)
	if err != nil {
		sendJSON(w, 200, map[string]any{"ok": false, "error": map[string]any{"message": err.Error(), "method": method}})
		return
	}
	sendJSON(w, 200, map[string]any{"ok": true, "result": raw})
}

// callRPC 兜底处理 app-server 重启后的 turn/start：
// 新进程还没把旧会话加载进内存时，先 thread/resume 再重试一次。
// 这样即使浏览器仍缓存着旧前端，也不会再报 thread not found。
func (s *Server) callRPC(ctx context.Context, method string, params json.RawMessage, timeout time.Duration) (json.RawMessage, error) {
	raw, err := s.cfg.Client.Call(ctx, method, params, timeout)
	if err == nil || method != "turn/start" || !strings.Contains(err.Error(), "thread not found") {
		return raw, err
	}
	var p map[string]any
	if json.Unmarshal(params, &p) != nil {
		return raw, err
	}
	threadID := str(p["threadId"])
	if threadID == "" {
		return raw, err
	}
	if _, rerr := s.cfg.Client.Call(ctx, "thread/resume", map[string]any{"threadId": threadID}, 30*time.Second); rerr != nil {
		return raw, err
	}
	return s.cfg.Client.Call(ctx, method, params, timeout)
}

func (s *Server) handleRespond(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	id, ok := body["id"]
	if !ok || len(id) == 0 || string(id) == "null" {
		fail(w, 400, "缺少 id")
		return
	}
	req, err := s.cfg.Client.Respond(id, body["result"], body["error"])
	if err != nil {
		fail(w, 409, err.Error())
		return
	}
	params := map[string]any{}
	_ = json.Unmarshal(req.Params, &params)
	s.store.Audit("approval", map[string]any{
		"id": json.RawMessage(id), "method": req.Method, "threadId": req.ThreadID,
		"decision": summarizeDecision(body["result"], body["error"]),
		"command":  params["command"], "cwd": firstNonNil(params["cwd"], params["grantRoot"]),
		"reason": params["reason"],
	})
	sendJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleOpen(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	raw := strings.TrimSpace(str(body["path"]))
	if raw == "" {
		fail(w, 400, "缺少文件路径")
		return
	}
	cwd := ""
	if c := str(body["cwd"]); c != "" {
		cwd = kernel.NormalizePath(c, s.store.Home)
	} else {
		wd, _ := os.Getwd()
		cwd = wd
	}
	file := kernel.ExpandHome(raw, s.store.Home)
	if !filepath.IsAbs(file) {
		file = filepath.Join(cwd, file)
	}
	st, err := os.Stat(file)
	if err != nil {
		fail(w, 404, "文件不存在："+raw)
		return
	}
	if !st.Mode().IsRegular() {
		fail(w, 400, "不是文件")
		return
	}
	line := clampInt(intOf(body["line"]), 1, 10_000_000)
	target := fmt.Sprintf("%s:%d", file, line)
	app := strings.TrimSpace(str(body["app"]))
	var command string
	var args []string
	if strings.HasPrefix(app, "browser-") {
		entryInfo := kernel.OpenerInfo{Kind: "browser"}
		if !kernel.OpenerCompatibleWithFile(entryInfo, file) {
			fail(w, 400, "浏览器只能打开 HTML 文件")
			return
		}
		entry, ok := kernel.FindBrowser(app)
		if !ok {
			fail(w, 409, "该浏览器已不可用，请刷新页面后重试")
			return
		}
		command, args, err = kernel.BrowserLaunch(entry, file)
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
	} else if app != "" {
		spec, ok := kernel.Openers[app]
		if !ok {
			fail(w, 400, "不支持的应用："+app)
			return
		}
		command = spec[0]
		for _, a := range spec[1:] {
			a = strings.ReplaceAll(a, "{target}", target)
			a = strings.ReplaceAll(a, "{file}", file)
			args = append(args, a)
		}
	} else if s.store.Editor != "" {
		command = s.store.Editor
		switch s.store.Editor {
		case "zed":
			args = []string{target}
		case "code", "cursor":
			args = []string{"-g", target}
		default:
			args = []string{file}
		}
	} else {
		command, args = "open", []string{file}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, command, args...).Run(); err != nil {
		fail(w, 500, "打开失败："+err.Error())
		return
	}
	s.store.Audit("file.open", map[string]any{"path": file, "line": line, "app": firstNonNilStr(app, s.store.Editor, "default")})
	sendJSON(w, 200, map[string]any{"ok": true, "path": file, "line": line, "editor": firstNonNilStr(app, s.store.Editor, "default")})
}

func (s *Server) handleOpenTerminal(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	raw := strings.TrimSpace(str(body["path"]))
	if raw == "" {
		fail(w, 400, "缺少目标路径")
		return
	}
	cwd := ""
	if c := str(body["cwd"]); c != "" {
		cwd = kernel.NormalizePath(c, s.store.Home)
	} else {
		cwd, _ = os.Getwd()
	}
	target := kernel.ExpandHome(raw, s.store.Home)
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	target = filepath.Clean(target)
	st, err := os.Stat(target)
	if err != nil {
		fail(w, 404, "目标不存在："+raw)
		return
	}
	var dir string
	switch {
	case st.IsDir():
		dir = target
	case st.Mode().IsRegular():
		dir = filepath.Dir(target)
	default:
		fail(w, 400, "目标既不是文件也不是目录")
		return
	}
	launch := s.terminalLauncher
	if launch == nil {
		launch = launchSystemTerminal
	}
	if err := launch(dir); err != nil {
		fail(w, 500, "打开终端失败："+err.Error())
		return
	}
	s.store.Audit("file.open_terminal", map[string]any{"path": target, "cwd": dir})
	sendJSON(w, 200, map[string]any{"ok": true, "path": dir})
}

func (s *Server) handleOpenPreference(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 1<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	kind := strings.TrimSpace(str(body["kind"]))
	id := strings.TrimSpace(str(body["id"]))
	if kind != "html" && kind != "files" {
		fail(w, 400, "不支持的文件类型")
		return
	}
	if id == "" {
		if err := s.store.SaveOpenPreference(kind, ""); err != nil {
			fail(w, 500, "保存默认打开方式失败："+err.Error())
			return
		}
		sendJSON(w, 200, map[string]any{"ok": true, "preferences": s.store.LoadOpenPreferences()})
		return
	}
	found := false
	for _, opener := range kernel.AvailableOpeners() {
		if opener.ID != id || !opener.Available {
			continue
		}
		if kernel.OpenerCompatibleWithKind(opener, kind) {
			found = true
			break
		}
	}
	if !found {
		fail(w, 409, "该应用不适用于这类文件")
		return
	}
	if err := s.store.SaveOpenPreference(kind, id); err != nil {
		fail(w, 500, "保存默认打开方式失败："+err.Error())
		return
	}
	sendJSON(w, 200, map[string]any{"ok": true, "preferences": s.store.LoadOpenPreferences()})
}

// handleReveal reveals a file or directory in the OS file manager.
func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 2<<20)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	raw := strings.TrimSpace(str(body["path"]))
	if raw == "" {
		fail(w, 400, "缺少路径")
		return
	}
	cwd := ""
	if c := str(body["cwd"]); c != "" {
		cwd = kernel.NormalizePath(c, s.store.Home)
	} else {
		cwd, _ = os.Getwd()
	}
	file := kernel.ExpandHome(raw, s.store.Home)
	if !filepath.IsAbs(file) {
		file = filepath.Join(cwd, file)
	}
	st, err := os.Stat(file)
	if err != nil {
		fail(w, 404, "路径不存在："+raw)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		err = exec.CommandContext(ctx, "open", "-R", file).Run()
	case "windows":
		err = exec.CommandContext(ctx, "explorer", "/select,"+file).Run()
	default:
		target := file
		if st.Mode().IsRegular() {
			target = filepath.Dir(file)
		}
		err = exec.CommandContext(ctx, "xdg-open", target).Run()
	}
	if err != nil {
		fail(w, 500, "显示失败："+err.Error())
		return
	}
	sendJSON(w, 200, map[string]any{"ok": true, "path": file})
}

var uploadNameRe = regexp.MustCompile(`^[a-f0-9]{64}\.(png|jpg|gif|webp)$`)

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	ct := strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0])
	data, err := io.ReadAll(io.LimitReader(r.Body, 20<<20+1))
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	if len(data) > 20<<20 {
		fail(w, 413, "请求体过大")
		return
	}
	if _, ok := kernel.UploadExt[strings.ToLower(ct)]; !ok {
		fail(w, 415, "只支持 PNG/JPEG/GIF/WebP 图片")
		return
	}
	name, file, err := s.store.SaveUpload(data, ct)
	if err != nil {
		status := 400
		if err.Error() == "只支持 PNG/JPEG/GIF/WebP 图片" {
			status = 415
		}
		fail(w, status, err.Error())
		return
	}
	sendJSON(w, 200, map[string]any{"ok": true, "path": file, "url": "/api/uploads/" + name, "name": name})
}

func (s *Server) handleUploadGet(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/uploads/")
	if !uploadNameRe.MatchString(name) {
		fail(w, 404, "Not found")
		return
	}
	data, err := os.ReadFile(s.store.UploadPath(name))
	if err != nil {
		fail(w, 404, "Not found")
		return
	}
	securityHeaders(w)
	w.Header().Set("Content-Type", mimeTypes[strings.ToLower(path.Ext(name))])
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func (s *Server) requestStop() {
	s.stopMu.Do(func() { close(s.stop) })
}

// ---------------------------------------------------------------- helpers

func readJSONBody(r *http.Request, limit int64) (map[string]json.RawMessage, error) {
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.Contains(ct, "application/json") {
		return nil, &httpError{415, "Content-Type 必须是 application/json"}
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, &httpError{400, err.Error()}
	}
	if int64(len(data)) > limit {
		return nil, &httpError{413, "请求体过大"}
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	var body map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.UseNumber()
	if err := dec.Decode(&body); err != nil {
		return nil, &httpError{400, "请求体不是合法 JSON"}
	}
	return body, nil
}

func statusOf(err error) int {
	var he *httpError
	if errors.As(err, &he) {
		return he.status
	}
	return 400
}

func str(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.RawMessage:
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
		return strings.Trim(string(v), `"`)
	case []byte:
		var s string
		if json.Unmarshal(v, &s) == nil {
			return s
		}
		return strings.Trim(string(v), `"`)
	default:
		return fmt.Sprint(v)
	}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.RawMessage:
		return string(x) == "true"
	case string:
		return x == "true"
	default:
		return false
	}
}

func intOf(v any) int {
	switch x := v.(type) {
	case json.RawMessage:
		var f float64
		if json.Unmarshal(x, &f) == nil {
			return int(f)
		}
		var n int
		if json.Unmarshal(x, &n) == nil {
			return n
		}
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

func queryInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func clampInt(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}

func mergeOK(m map[string]any) map[string]any {
	out := map[string]any{"ok": true}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func orEmptyMap(v any) any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

func firstNonNil(v ...any) any {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}

func firstNonNilStr(v ...string) string {
	for _, x := range v {
		if x != "" {
			return x
		}
	}
	return ""
}

func summarizeDecision(result, errRaw json.RawMessage) string {
	if len(errRaw) > 0 && string(errRaw) != "null" {
		return "error"
	}
	var obj map[string]any
	if err := json.Unmarshal(result, &obj); err != nil || obj == nil {
		return "empty"
	}
	if v, ok := obj["decision"]; ok && v != nil {
		b, _ := json.Marshal(v)
		return "decision:" + string(b)
	}
	if v, ok := obj["action"]; ok && v != nil {
		return "action:" + str(v)
	}
	if _, ok := obj["answers"]; ok {
		return "answered"
	}
	if _, ok := obj["permissions"]; ok {
		scope := "turn"
		if s := str(obj["scope"]); s != "" {
			scope = s
		}
		return "permissions:" + scope
	}
	return "responded"
}

// ---------------------------------------------------------------- lifecycle

// Run listens on the first free port at or after cfg.Port, serves until ctx is
// cancelled or /api/shutdown is called, then tears everything down.
func Run(ctx context.Context, cfg Config) error {
	warmProcessCapabilities()
	s := New(cfg)
	s.warmMd2xCapabilities()
	port := cfg.Port
	var ln net.Listener
	var err error
	samePortTries := 0
	for attempt := 0; attempt < 60; attempt++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("%s:%d", cfg.Bind, port))
		if err == nil {
			break
		}
		if !strings.Contains(err.Error(), "address already in use") {
			return err
		}
		// A just-stopped server may still be releasing the socket; retry the
		// same port briefly before moving on.
		if samePortTries < 8 {
			samePortTries++
			time.Sleep(120 * time.Millisecond)
			continue
		}
		fmt.Fprintf(os.Stderr, "[codex-web] 端口 %d 被占用，尝试 %d\n", port, port+1)
		port++
		samePortTries = 0
	}
	if err != nil {
		return err
	}
	s.port = port
	if cfg.OnListen != nil {
		cfg.OnListen(port)
	}
	s.http = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 60 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	url := fmt.Sprintf("http://%s:%d/?token=%s", cfg.Bind, port, cfg.Token)
	fmt.Printf("\n  CDX v%s 已启动\n  → %s\n\n", cfg.Version, url)
	fmt.Println("  提示：网址里带访问令牌，不要分享给别人。Ctrl+C 退出。")
	fmt.Println()
	if os.Getenv("CODEX_WEB_NO_OPEN") != "1" && os.Getenv("CDX_NO_OPEN") != "1" {
		openBrowser(url)
	}

	select {
	case <-ctx.Done():
	case <-s.stop:
	case err := <-errCh:
		s.shutdown()
		return err
	}
	s.shutdown()
	return nil
}

func warmProcessCapabilities() {
	kernel.WarmBrowserCatalog()
	kernel.WarmLocalCapabilities()
}

func (s *Server) shutdown() {
	s.k.Hub().CloseAll()
	if s.http != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		_ = s.http.Shutdown(ctx)
		cancel()
	}
	s.cfg.Client.Close()
}

func (s *Server) handleAppIcon(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/appicon/")
	if id == "" || strings.ContainsAny(id, "/\\") {
		fail(w, 404, "Not found")
		return
	}
	data, contentType, err := appIconFor(id)
	if err != nil {
		fail(w, 404, "Not found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

// RandomToken returns 18 random bytes as hex (the same shape the old cdx.sh
// stored in ~/.codex-web/token).
func RandomToken() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

// RandomSessionID returns 24 random bytes as hex.
func RandomSessionID() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return RandomToken() + RandomToken()
	}
	return hex.EncodeToString(b)
}

// SortedKeys is a tiny helper used by tests and diagnostics.
func SortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
