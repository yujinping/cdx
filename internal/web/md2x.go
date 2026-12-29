package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/yujinping/cdx/internal/kernel"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// md2x preview knobs. Variables (not consts) so tests can shorten the timeout
// and the output cap without shipping multi-megabyte fixtures.
var (
	md2xTimeout           = 8 * time.Second
	md2xMaxBytes    int64 = 16 << 20
	md2xStderrBytes int64 = 64 << 10
	md2xSem               = make(chan struct{}, 2)
)

// md2xFrameCSP is the policy of the embedded document itself, not the app.
// Inline scripts/styles are required by md2x's bridge and Mermaid runtime; the
// real boundary is the sandboxed opaque origin (no allow-same-origin) plus
// connect-src 'none' and an 8s server-side timeout.
const md2xFrameCSP = "default-src 'none'; img-src data: blob: https: http:; " +
	"style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval' blob:; " +
	"font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// md2xMeta mirrors the stable --meta=stderr contract (docs/spec
// 2026-12-13-embed-api.md §5). Only the fields cdx consumes are decoded.
type md2xMeta struct {
	OK       bool     `json:"ok"`
	Version  string   `json:"version"`
	Bytes    int64    `json:"bytes"`
	SHA256   string   `json:"sha256"`
	Warnings []string `json:"warnings"`
	Embed    bool     `json:"embed"`
	LinkMode string   `json:"link_mode"`
}

// md2xPaletteVar 是 md2x embed 模板变量到 cdx 主题 token 的映射。
// md2x 的暗色默认按 GitHub 深色画布 #0d1117 调：canvas-subtle(#161b22) 比画布略亮、
// 边框(#30363d) 也比画布亮。cdx 的 iframe 背景透明，实际画布是面板色 #33333b（更亮），
// 照搬会让"抬升面"变成更暗的洞（1.38:1）、边框几乎消失（1.03:1）。这里换成 cdx 的
// 同名语义 token：--panel-2 当抬升面、--border 当分隔线，方向与亮色主题一致。
type md2xPaletteVar struct {
	Name   string // md2x 1.8.12+ 的模板变量名：--var dark.<Name>=<Value>
	CSSVar string // 旧版兜底注入时用的 CSS 变量名
	Token  string // public/style.css 里的暗色 token（测试会查，防漂移）
	Value  string // 该 token 的暗色值
}

var md2xDarkPalette = []md2xPaletteVar{
	{"fg", "--fg", "--text", "#ededef"},
	{"fg_dim", "--fg-dim", "--text-dim", "#c9c9cf"},
	{"border", "--border", "--border", "#4d4d58"},
	{"accent", "--accent", "--accent", "#4f8cff"},
	{"code_bg", "--code-bg", "--panel-2", "#393942"},
}

// md2xPaletteVarsMin 是第一个支持 --var dark.key=value 的 md2x 版本。
var md2xPaletteVarsMin = [3]int{1, 8, 12}

// md2xSupportsPaletteVars 比较 meta 里的版本号；解析失败（空串 / dev）保守返回
// false，让调用方继续走 HTML 注入，旧版 md2x 的暗色不会退化。
func md2xSupportsPaletteVars(version string) bool {
	var maj, min, patch int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d", &maj, &min, &patch); n != 3 {
		return false
	}
	got := [3]int{maj, min, patch}
	for i := range got {
		if got[i] != md2xPaletteVarsMin[i] {
			return got[i] > md2xPaletteVarsMin[i]
		}
	}
	return true
}

// md2xDarkPaletteCSS 覆盖 md2x embed 的暗色默认值。只挂 html[data-theme="dark"]：
// 父页 postMessage 切到 light 时选择器自然失效，不需要重新渲染。
var md2xDarkPaletteCSS = func() []byte {
	var b strings.Builder
	b.WriteString("<style data-cdx-palette>\n")
	b.WriteString("/* cdx 暗色调色板：md2x 默认按 GitHub 深色 #0d1117 调，宿主画布是 #33333b */\n")
	b.WriteString(`html[data-theme="dark"]{`)
	for i, v := range md2xDarkPalette {
		if i > 0 {
			b.WriteString(";")
		}
		b.WriteString(v.CSSVar + ":" + v.Value)
	}
	b.WriteString("}\n</style>")
	return []byte(b.String())
}()

const md2xFrameCSS = `<style data-cdx-frame>html{overflow-y:hidden}</style>`

func injectMd2xFrameCSS(html []byte) []byte {
	i := bytes.LastIndex(html, []byte("</head>"))
	if i < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(md2xFrameCSS))
	out = append(out, html[:i]...)
	out = append(out, md2xFrameCSS...)
	out = append(out, html[i:]...)
	return out
}

// injectMd2xPalette 在 </head> 前插入 cdx 调色板；亮色与畸形输出原样返回。
func injectMd2xPalette(html []byte, theme string) []byte {
	if theme != "dark" {
		return html
	}
	i := bytes.LastIndex(html, []byte("</head>"))
	if i < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(md2xDarkPaletteCSS))
	out = append(out, html[:i]...)
	out = append(out, md2xDarkPaletteCSS...)
	out = append(out, html[i:]...)
	return out
}

type md2xCacheEntry struct {
	html []byte
	meta md2xMeta
	at   time.Time
}

var (
	errPathOutside = errors.New("path outside workspace")
	errPathMissing = errors.New("path missing")
	errPathNotFile = errors.New("not a regular file")
)

// resolveWorkspaceFile resolves raw (absolute or cwd-relative) inside cwd and
// rejects symlink escapes. Shared by /api/file and /api/md2x/preview.
func resolveWorkspaceFile(cwd, raw string) (string, string, os.FileInfo, error) {
	abs := raw
	if !filepath.IsAbs(abs) {
		abs = cwd + string(filepath.Separator) + raw
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", nil, errPathOutside
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", "", nil, errPathMissing
	}
	if !st.Mode().IsRegular() {
		return "", "", nil, errPathNotFile
	}
	return abs, rel, st, nil
}

func failCode(w http.ResponseWriter, status int, code, message string) {
	sendJSON(w, status, map[string]any{
		"ok":    false,
		"error": map[string]any{"message": message, "code": code},
	})
}

// cappedBuffer keeps a hard ceiling on how many bytes we accept from a child
// process; overflowing fails the write so os/exec closes the pipe and the
// child gets EPIPE instead of filling our heap.
type cappedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	overflow bool
}

var errBufferFull = errors.New("buffer limit exceeded")

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit > 0 && int64(c.buf.Len())+int64(len(p)) > c.limit {
		c.overflow = true
		return 0, errBufferFull
	}
	return c.buf.Write(p)
}

// handleMd2xPreview renders one workspace Markdown file through md2x --embed.
// Success is text/html with a frame-friendly CSP; every failure is JSON with a
// machine-readable code so the front end can silently fall back.
func (s *Server) handleMd2xPreview(w http.ResponseWriter, r *http.Request) {
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd == "" {
		failCode(w, 400, "bad_request", "缺少工作区目录")
		return
	}
	cwd = kernel.NormalizePath(cwd, s.store.Home)
	if !kernel.IsDir(cwd) {
		failCode(w, 400, "bad_request", "目录不存在")
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" || strings.ContainsRune(raw, 0) {
		failCode(w, 400, "bad_request", "缺少文件路径")
		return
	}
	theme := strings.TrimSpace(r.URL.Query().Get("theme"))
	if theme == "" {
		theme = "dark"
	}
	if theme != "light" && theme != "dark" {
		failCode(w, 400, "bad_request", "theme 只能是 light 或 dark")
		return
	}

	abs, _, st, err := resolveWorkspaceFile(cwd, raw)
	switch err {
	case nil:
	case errPathOutside:
		failCode(w, 400, "bad_request", "只能预览工作区内的文件")
		return
	case errPathMissing:
		failCode(w, 404, "not_found", "文件不存在")
		return
	default:
		failCode(w, 400, "bad_request", "目标不是普通文件")
		return
	}
	if st.Size() > maxFileViewBytes {
		failCode(w, 413, "too_large", "文件超过 2MB，请用编辑器打开")
		return
	}

	key := fmt.Sprintf("%s|%d|%d|%s", abs, st.ModTime().UnixNano(), st.Size(), theme)
	if html, meta, ok := s.md2xCacheGet(key); ok {
		sendMd2xHTML(w, html, meta)
		return
	}

	bin, ok := s.md2xBinPath()
	if !ok {
		failCode(w, 503, "md2x_unavailable", "未找到 md2x，回退基础渲染")
		return
	}
	d2, chrome := s.md2xDiagramBackends()

	ctx, cancel := context.WithTimeout(r.Context(), md2xTimeout)
	defer cancel()
	select {
	case md2xSem <- struct{}{}:
		defer func() { <-md2xSem }()
	case <-ctx.Done():
		failCode(w, 504, "timeout", "md2x 渲染超时")
		return
	}

	args := []string{"render", abs, "-o", "-",
		"--embed", "--theme", theme, "--meta=stderr", "--no-config",
		"--root", cwd, "--max-output", "16MiB",
		"--diagram", md2xDiagramMode(d2, chrome)}
	// 暗色调色板走 md2x 1.8.12 的 --var dark.key=value（只写暗色块）。亮色也带上：
	// iframe 不重渲染就切主题，暗块必须已经在文档里。旧版会静默忽略这些未知 key。
	for _, v := range md2xDarkPalette {
		args = append(args, "--var", "dark."+v.Name+"="+v.Value)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = md2xRenderEnvironment(d2, chrome)
	var out cappedBuffer
	out.limit = md2xMaxBytes
	var errOut cappedBuffer
	errOut.limit = md2xStderrBytes
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		failCode(w, 504, "timeout", "md2x 渲染超时")
		return
	}
	if out.overflow || errOut.overflow {
		failCode(w, 413, "too_large", "md2x 产物超过 16MiB")
		return
	}
	if runErr != nil || out.buf.Len() == 0 {
		failCode(w, 500, "render_failed", "md2x 渲染失败："+md2xFirstLine(errOut.buf.String()))
		return
	}
	meta, err := parseMd2xMeta(errOut.buf.String())
	if err != nil {
		failCode(w, 500, "render_failed", "md2x 元数据非法："+err.Error())
		return
	}

	html := append([]byte(nil), out.buf.Bytes()...)
	html = injectMd2xFrameCSS(html)
	// 1.8.12 起 --var dark.* 已经写进 html[data-theme="dark"]，不用再注入；
	// 更早的版本忽略未知 key，靠注入兜底。
	if theme == "dark" && !md2xSupportsPaletteVars(meta.Version) {
		html = injectMd2xPalette(html, theme)
	}
	// 缓存存最终字节：否则第二次（缓存命中）会退回未处理的样子。
	s.md2xCachePut(key, html, meta)
	sendMd2xHTML(w, html, meta)
}

func parseMd2xMeta(s string) (md2xMeta, error) {
	var meta md2xMeta
	line := ""
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			line = strings.TrimSpace(l)
		}
	}
	if line == "" {
		return meta, errors.New("stderr 为空")
	}
	if err := json.Unmarshal([]byte(line), &meta); err != nil {
		return meta, err
	}
	if !meta.OK || meta.SHA256 == "" || meta.Bytes <= 0 {
		return meta, errors.New("缺少 ok/sha256/bytes")
	}
	return meta, nil
}

func md2xFirstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			if len(t) > 300 {
				t = t[:300]
			}
			return t
		}
	}
	return "无输出"
}

func sendMd2xHTML(w http.ResponseWriter, html []byte, meta md2xMeta) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", md2xFrameCSP)
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Md2x-Version", meta.Version)
	h.Set("X-Md2x-Warnings", strconv.Itoa(len(meta.Warnings)))
	if meta.SHA256 != "" {
		h.Set("ETag", `"`+meta.SHA256+`"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(html)
}

var md2xPathExists = func(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// md2xBinPath probes MD2X_BIN first, then PATH. Results (including misses) are
// cached for the process lifetime so requests only read the startup snapshot.
func (s *Server) md2xBinPath() (string, bool) {
	s.md2xCapMu.Lock()
	defer s.md2xCapMu.Unlock()
	if !s.md2xBinLoaded {
		s.md2xBin = ""
		if p := strings.TrimSpace(os.Getenv("MD2X_BIN")); p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				s.md2xBin = p
			}
		} else if p, err := kernel.LookPath("md2x"); err == nil {
			s.md2xBin = p
		}
		s.md2xBinLoaded = true
	}
	return s.md2xBin, s.md2xBin != ""
}

func (s *Server) md2xDiagramBackends() (string, string) {
	s.md2xCapMu.Lock()
	defer s.md2xCapMu.Unlock()
	if !s.md2xToolsReady {
		s.md2xD2 = probeMd2xD2()
		s.md2xChrome = probeMd2xChrome()
		s.md2xToolsReady = true
	}
	return s.md2xD2, s.md2xChrome
}

func (s *Server) warmMd2xCapabilities() {
	s.md2xBinPath()
	s.md2xDiagramBackends()
}

func (s *Server) resetMd2xCapabilitiesForTest() {
	s.md2xCapMu.Lock()
	s.md2xBinLoaded = false
	s.md2xBin = ""
	s.md2xToolsReady = false
	s.md2xD2 = ""
	s.md2xChrome = ""
	s.md2xCapMu.Unlock()
}

func probeMd2xD2() string {
	if p := strings.TrimSpace(os.Getenv("MD2X_D2")); p != "" {
		return p
	}
	if p, err := kernel.LookPath("d2"); err == nil {
		return p
	}
	return ""
}

func probeMd2xChrome() string {
	if p := strings.TrimSpace(os.Getenv("MD2X_CHROME")); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome", "msedge"} {
		if p, err := kernel.LookPath(name); err == nil {
			return p
		}
	}
	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		paths = []string{
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		}
	}
	for _, path := range paths {
		if md2xPathExists(path) {
			return path
		}
	}
	return ""
}

func md2xDiagramMode(d2, chrome string) string {
	switch {
	case d2 != "" && chrome != "":
		return "auto"
	case d2 != "":
		return "d2"
	case chrome != "":
		return "svg"
	default:
		return "mermaid"
	}
}

func md2xRenderEnvironment(d2, chrome string) []string {
	env := os.Environ()
	if d2 != "" {
		env = setEnvValue(env, "MD2X_D2", d2)
	}
	if chrome != "" {
		env = setEnvValue(env, "MD2X_CHROME", chrome)
	}
	return env
}

func setEnvValue(env []string, key, value string) []string {
	prefix := key + "="
	for i, item := range env {
		if strings.HasPrefix(item, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func (s *Server) md2xCacheGet(key string) ([]byte, md2xMeta, bool) {
	s.md2xMu.Lock()
	defer s.md2xMu.Unlock()
	e, ok := s.md2xCache[key]
	if !ok {
		return nil, md2xMeta{}, false
	}
	return e.html, e.meta, true
}

// md2xCachePut stores one render, evicting the oldest entries until both the
// count and byte budgets fit. Cache misses are cheap (15-80ms), so a small
// budget is enough to keep tab switching instant.
func (s *Server) md2xCachePut(key string, html []byte, meta md2xMeta) {
	const maxEntries = 16
	const maxBytes = 64 << 20
	s.md2xMu.Lock()
	defer s.md2xMu.Unlock()
	if s.md2xCache == nil {
		s.md2xCache = map[string]md2xCacheEntry{}
	}
	if old, ok := s.md2xCache[key]; ok {
		s.md2xCacheBytes -= int64(len(old.html))
	}
	s.md2xCache[key] = md2xCacheEntry{html: html, meta: meta, at: time.Now()}
	s.md2xCacheBytes += int64(len(html))
	for len(s.md2xCache) > maxEntries || s.md2xCacheBytes > maxBytes {
		oldestKey, oldestAt := "", time.Time{}
		for k, e := range s.md2xCache {
			if oldestKey == "" || e.at.Before(oldestAt) {
				oldestKey, oldestAt = k, e.at
			}
		}
		if oldestKey == "" {
			break
		}
		s.md2xCacheBytes -= int64(len(s.md2xCache[oldestKey].html))
		delete(s.md2xCache, oldestKey)
	}
}
