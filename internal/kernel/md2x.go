package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// md2x preview knobs. Variables (not consts) so tests can shorten the timeout
// and the output cap without shipping multi-megabyte fixtures.
var (
	Md2xTimeout           = 8 * time.Second
	Md2xMaxBytes    int64 = 16 << 20
	md2xStderrBytes int64 = 64 << 10
	md2xSem               = make(chan struct{}, 2)
)

// Md2xFrameCSP is the policy of the embedded document itself, not the app.
// Inline scripts/styles are required by md2x's bridge and Mermaid runtime; the
// real boundary is the sandboxed opaque origin (no allow-same-origin) plus
// connect-src 'none' and an 8s server-side timeout.
const Md2xFrameCSP = "default-src 'none'; img-src data: blob: https: http:; " +
	"style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval' blob:; " +
	"font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// Md2xMeta mirrors the stable --meta=stderr contract (docs/spec
// 2026-12-13-embed-api.md §5). Only the fields cdx consumes are decoded.
type Md2xMeta struct {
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
type Md2xPaletteVar struct {
	Name   string // md2x 1.8.12+ 的模板变量名：--var dark.<Name>=<Value>
	CSSVar string // 旧版兜底注入时用的 CSS 变量名
	Token  string // public/style.css 里的暗色 token（测试会查，防漂移）
	Value  string // 该 token 的暗色值
}

var Md2xDarkPalette = []Md2xPaletteVar{
	{"fg", "--fg", "--text", "#ededef"},
	{"fg_dim", "--fg-dim", "--text-dim", "#c9c9cf"},
	{"border", "--border", "--border", "#4d4d58"},
	{"accent", "--accent", "--accent", "#4f8cff"},
	{"code_bg", "--code-bg", "--panel-2", "#393942"},
}

// Md2xPaletteVarsMin 是第一个支持 --var dark.key=value 的 md2x 版本。
var Md2xPaletteVarsMin = [3]int{1, 8, 12}

// Md2xSupportsPaletteVars 比较 meta 里的版本号；解析失败（空串 / dev）保守返回
// false，让调用方继续走 HTML 注入，旧版 md2x 的暗色不会退化。
func Md2xSupportsPaletteVars(version string) bool {
	var maj, min, patch int
	if n, _ := fmt.Sscanf(version, "%d.%d.%d", &maj, &min, &patch); n != 3 {
		return false
	}
	got := [3]int{maj, min, patch}
	for i := range got {
		if got[i] != Md2xPaletteVarsMin[i] {
			return got[i] > Md2xPaletteVarsMin[i]
		}
	}
	return true
}

// Md2xDarkPaletteCSS 覆盖 md2x embed 的暗色默认值。只挂 html[data-theme="dark"]：
// 父页 postMessage 切到 light 时选择器自然失效，不需要重新渲染。
var Md2xDarkPaletteCSS = func() []byte {
	var b strings.Builder
	b.WriteString("<style data-cdx-palette>\n")
	b.WriteString("/* cdx 暗色调色板：md2x 默认按 GitHub 深色 #0d1117 调，宿主画布是 #33333b */\n")
	b.WriteString(`html[data-theme="dark"]{`)
	for i, v := range Md2xDarkPalette {
		if i > 0 {
			b.WriteString(";")
		}
		b.WriteString(v.CSSVar + ":" + v.Value)
	}
	b.WriteString("}\n</style>")
	return []byte(b.String())
}()

const md2xFrameCSS = `<style data-cdx-frame>html{overflow-y:hidden}</style>`

func InjectMd2xFrameCSS(html []byte) []byte {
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

// Md2xCanvasDark / Md2xCanvasLight 是 md2x 文档画布用的 cdx --panel token 值
// （public/style.css 的深色 :root 与浅色覆盖），测试会对照 style.css 防漂移。
const (
	Md2xCanvasDark  = "#33333b"
	Md2xCanvasLight = "#ffffff"
)

// Md2xCanvasCSS 让 md2x 文档自带随 data-theme 翻转的不透明画布。md2x embed 模板的
// html/body 是 transparent，原本靠 iframe 透明露出宿主面板；而 WebKit（WKWebView 与
// Safari）在 iframe 的 used color-scheme 与系统外观不一致时会给 iframe 画不透明默认
// 画布（系统浅色 → 白，深色 → #1e1e1e），盖住宿主面板，深色文档就变成白底浅字。
// 文档自己画 --panel 的颜色后，任何组合下都不再依赖 iframe 透明。
var Md2xCanvasCSS = []byte(`<style data-cdx-canvas>html,body{background:` + Md2xCanvasLight +
	`}html[data-theme="dark"],html[data-theme="dark"] body{background:` + Md2xCanvasDark + `}</style>`)

// InjectMd2xCanvasCSS 在 </head> 前插入画布样式；已有则原样返回，缺 </head> 也原样返回。
func InjectMd2xCanvasCSS(html []byte) []byte {
	if bytes.Contains(html, []byte("data-cdx-canvas")) {
		return html
	}
	i := bytes.LastIndex(html, []byte("</head>"))
	if i < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(Md2xCanvasCSS))
	out = append(out, html[:i]...)
	out = append(out, Md2xCanvasCSS...)
	out = append(out, html[i:]...)
	return out
}

// injectMd2xPalette 在 </head> 前插入 cdx 调色板；亮色与畸形输出原样返回。
func InjectMd2xPalette(html []byte, theme string) []byte {
	if theme != "dark" {
		return html
	}
	i := bytes.LastIndex(html, []byte("</head>"))
	if i < 0 {
		return html
	}
	out := make([]byte, 0, len(html)+len(Md2xDarkPaletteCSS))
	out = append(out, html[:i]...)
	out = append(out, Md2xDarkPaletteCSS...)
	out = append(out, html[i:]...)
	return out
}

// Error is a domain error carrying a stable machine-readable code. HTTP
// adapters map the code to a status; the kernel never decides status codes.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

// ErrorCode extracts the stable code of a kernel error ("" when unknown).
func ErrorCode(err error) string {
	var ke *Error
	if errors.As(err, &ke) {
		return ke.Code
	}
	return ""
}

func codedErr(code, message string) error { return &Error{Code: code, Message: message} }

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

// Md2xResult is one rendered Markdown preview.
type Md2xResult struct {
	HTML []byte
	Meta Md2xMeta
}

// Md2xPreview renders one workspace Markdown file through md2x --embed.
func (k *Kernel) Md2xPreview(ctx context.Context, store *Store, cwd, raw, theme string) (*Md2xResult, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return nil, codedErr("bad_request", "缺少工作区目录")
	}
	cwd = NormalizePath(cwd, store.Home)
	if !IsDir(cwd) {
		return nil, codedErr("bad_request", "目录不存在")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return nil, codedErr("bad_request", "缺少文件路径")
	}
	theme = strings.TrimSpace(theme)
	if theme == "" {
		theme = "dark"
	}
	if theme != "light" && theme != "dark" {
		return nil, codedErr("bad_request", "theme 只能是 light 或 dark")
	}

	abs, _, st, err := ResolveWorkspaceFile(cwd, raw)
	switch err {
	case nil:
	case ErrPathOutside:
		return nil, codedErr("bad_request", "只能预览工作区内的文件")
	case ErrPathMissing:
		return nil, codedErr("not_found", "文件不存在")
	default:
		return nil, codedErr("bad_request", "目标不是普通文件")
	}
	if st.Size() > MaxFileViewBytes {
		return nil, codedErr("too_large", "文件超过 2MB，请用编辑器打开")
	}

	key := fmt.Sprintf("%s|%d|%d|%s", abs, st.ModTime().UnixNano(), st.Size(), theme)
	if html, meta, ok := k.md2xCacheGet(key); ok {
		return &Md2xResult{HTML: html, Meta: meta}, nil
	}

	bin, ok := k.Md2xBinPath()
	if !ok {
		return nil, codedErr("md2x_unavailable", "未找到 md2x，回退基础渲染")
	}
	d2, chrome := k.Md2xDiagramBackends()

	ctx, cancel := context.WithTimeout(ctx, Md2xTimeout)
	defer cancel()
	select {
	case md2xSem <- struct{}{}:
		defer func() { <-md2xSem }()
	case <-ctx.Done():
		return nil, codedErr("timeout", "md2x 渲染超时")
	}

	args := []string{"render", abs, "-o", "-",
		"--embed", "--theme", theme, "--meta=stderr", "--no-config",
		"--root", cwd, "--max-output", "16MiB",
		"--diagram", md2xDiagramMode(d2, chrome)}
	// 暗色调色板走 md2x 1.8.12 的 --var dark.key=value（只写暗色块）。亮色也带上：
	// iframe 不重渲染就切主题，暗块必须已经在文档里。旧版会静默忽略这些未知 key。
	for _, v := range Md2xDarkPalette {
		args = append(args, "--var", "dark."+v.Name+"="+v.Value)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = md2xRenderEnvironment(d2, chrome)
	var out cappedBuffer
	out.limit = Md2xMaxBytes
	var errOut cappedBuffer
	errOut.limit = md2xStderrBytes
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		return nil, codedErr("timeout", "md2x 渲染超时")
	}
	if out.overflow || errOut.overflow {
		return nil, codedErr("too_large", "md2x 产物超过 16MiB")
	}
	if runErr != nil || out.buf.Len() == 0 {
		return nil, codedErr("render_failed", "md2x 渲染失败："+md2xFirstLine(errOut.buf.String()))
	}
	meta, err := parseMd2xMeta(errOut.buf.String())
	if err != nil {
		return nil, codedErr("render_failed", "md2x 元数据非法："+err.Error())
	}

	html := append([]byte(nil), out.buf.Bytes()...)
	html = InjectMd2xFrameCSS(html)
	html = InjectMd2xCanvasCSS(html)
	// 1.8.12 起 --var dark.* 已经写进 html[data-theme="dark"]，不用再注入；
	// 更早的版本忽略未知 key，靠注入兜底。
	if theme == "dark" && !Md2xSupportsPaletteVars(meta.Version) {
		html = InjectMd2xPalette(html, theme)
	}
	// 缓存存最终字节：否则第二次（缓存命中）会退回未处理的样子。
	k.md2xCachePut(key, html, meta)
	return &Md2xResult{HTML: html, Meta: meta}, nil
}

func parseMd2xMeta(s string) (Md2xMeta, error) {
	var meta Md2xMeta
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

// Md2xPathExists is a seam for tests: whether a candidate binary path exists.
var Md2xPathExists = func(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Md2xBinPath probes MD2X_BIN first, then PATH. Results (including misses) are
// cached for the process lifetime so requests only read the startup snapshot.
func (k *Kernel) Md2xBinPath() (string, bool) {
	k.md2xCapMu.Lock()
	defer k.md2xCapMu.Unlock()
	if !k.md2xBinLoaded {
		k.md2xBin = ""
		if p := strings.TrimSpace(os.Getenv("MD2X_BIN")); p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				k.md2xBin = p
			}
		} else if p, err := LookPath("md2x"); err == nil {
			k.md2xBin = p
		}
		k.md2xBinLoaded = true
	}
	return k.md2xBin, k.md2xBin != ""
}

// Md2xDiagramBackends returns the cached d2 and chrome paths.
func (k *Kernel) Md2xDiagramBackends() (string, string) {
	k.md2xCapMu.Lock()
	defer k.md2xCapMu.Unlock()
	if !k.md2xToolsReady {
		k.md2xD2 = probeMd2xD2()
		k.md2xChrome = probeMd2xChrome()
		k.md2xToolsReady = true
	}
	return k.md2xD2, k.md2xChrome
}

// WarmMd2xCapabilities probes both md2x and its diagram backends up front.
func (k *Kernel) WarmMd2xCapabilities() {
	k.Md2xBinPath()
	k.Md2xDiagramBackends()
}

// ResetMd2xCapabilitiesForTest clears the capability cache.
func (k *Kernel) ResetMd2xCapabilitiesForTest() {
	k.md2xCapMu.Lock()
	k.md2xBinLoaded = false
	k.md2xBin = ""
	k.md2xToolsReady = false
	k.md2xD2 = ""
	k.md2xChrome = ""
	k.md2xCapMu.Unlock()
}

func probeMd2xD2() string {
	if p := strings.TrimSpace(os.Getenv("MD2X_D2")); p != "" {
		return p
	}
	if p, err := LookPath("d2"); err == nil {
		return p
	}
	return ""
}

func probeMd2xChrome() string {
	if p := strings.TrimSpace(os.Getenv("MD2X_CHROME")); p != "" {
		return p
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome", "msedge"} {
		if p, err := LookPath(name); err == nil {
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
		if Md2xPathExists(path) {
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

type md2xCacheEntry struct {
	html []byte
	meta Md2xMeta
	at   time.Time
}

func (k *Kernel) md2xCacheGet(key string) ([]byte, Md2xMeta, bool) {
	k.md2xMu.Lock()
	defer k.md2xMu.Unlock()
	e, ok := k.md2xCache[key]
	if !ok {
		return nil, Md2xMeta{}, false
	}
	return e.html, e.meta, true
}

// md2xCachePut stores one render, evicting the oldest entries until both the
// count and byte budgets fit. Cache misses are cheap (15-80ms), so a small
// budget is enough to keep tab switching instant.
func (k *Kernel) md2xCachePut(key string, html []byte, meta Md2xMeta) {
	const maxEntries = 16
	const maxBytes = 64 << 20
	k.md2xMu.Lock()
	defer k.md2xMu.Unlock()
	if k.md2xCache == nil {
		k.md2xCache = map[string]md2xCacheEntry{}
	}
	if old, ok := k.md2xCache[key]; ok {
		k.md2xCacheBytes -= int64(len(old.html))
	}
	k.md2xCache[key] = md2xCacheEntry{html: html, meta: meta, at: time.Now()}
	k.md2xCacheBytes += int64(len(html))
	for len(k.md2xCache) > maxEntries || k.md2xCacheBytes > maxBytes {
		oldestKey, oldestAt := "", time.Time{}
		for kk, e := range k.md2xCache {
			if oldestKey == "" || e.at.Before(oldestAt) {
				oldestKey, oldestAt = kk, e.at
			}
		}
		if oldestKey == "" {
			break
		}
		k.md2xCacheBytes -= int64(len(k.md2xCache[oldestKey].html))
		delete(k.md2xCache, oldestKey)
	}
}
