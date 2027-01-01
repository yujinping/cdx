package web

import (
	"bytes"
	"github.com/yujinping/cdx/internal/kernel"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeMd2x 写一个假 md2x；body 是脚本主体（stdout/stderr/退出码由测试决定）。
func fakeMd2x(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "md2x")
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func writeDoc(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

const okMeta = `{"ok":true,"command":"render","version":"1.8.11","bytes":42,"sha256":"deadbeef","warnings":["w1"],"embed":true,"link_mode":"message"}`

func md2xResultScript(html string) string {
	return "cat <<'HTML'\n" + html + "\nHTML\n" +
		"printf '%s\\n' '" + okMeta + "' >&2\n"
}

func previewURL(cwd, path, theme string) string {
	u := "/api/md2x/preview?cwd=" + url.QueryEscape(cwd) + "&path=" + url.QueryEscape(path)
	if theme != "" {
		u += "&theme=" + url.QueryEscape(theme)
	}
	return u
}

func setShortTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	old := kernel.Md2xTimeout
	kernel.Md2xTimeout = d
	t.Cleanup(func() { kernel.Md2xTimeout = old })
}

func setSmallMaxBytes(t *testing.T, n int64) {
	t.Helper()
	old := kernel.Md2xMaxBytes
	kernel.Md2xMaxBytes = n
	t.Cleanup(func() { kernel.Md2xMaxBytes = old })
}

func TestMd2xPreviewSuccess(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "docs/guide.md", "# 标题")
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("MD2X_ARGS_FILE", argsFile)
	bin := fakeMd2x(t, `printf '%s\n' "$@" > "$MD2X_ARGS_FILE"`+"\n"+md2xResultScript(`<!doctype html><html data-md2x-embed="1"><body>ok</body></html>`))
	t.Setenv("MD2X_BIN", bin)

	res := request(t, ts, "GET", previewURL(cwd, doc, "light"), nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content-type = %q", ct)
	}
	if got := res.Header.Get("X-Frame-Options"); got != "SAMEORIGIN" {
		t.Fatalf("x-frame-options = %q", got)
	}
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp = %q", csp)
	}
	if got := res.Header.Get("X-Md2x-Version"); got != "1.8.11" {
		t.Fatalf("x-md2x-version = %q", got)
	}
	if got := res.Header.Get("ETag"); got != `"deadbeef"` {
		t.Fatalf("etag = %q", got)
	}
	if got := res.Header.Get("X-Md2x-Warnings"); got != "1" {
		t.Fatalf("warnings header = %q", got)
	}
	if !bytes.Contains(body, []byte(`data-md2x-embed="1"`)) {
		t.Fatalf("body = %s", body)
	}

	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{"render", "--embed", "--meta=stderr", "--no-config", "--root", "--max-output", "16MiB", "light", doc} {
		if !strings.Contains(args, want) {
			t.Fatalf("missing %q in args: %s", want, args)
		}
	}
}

func TestMd2xRenderCapabilitiesAreCachedAndForwarded(t *testing.T) {
	cases := []struct {
		name       string
		hasD2      bool
		hasChrome  bool
		wantMode   string
		wantD2     string
		wantChrome string
	}{
		{name: "both", hasD2: true, hasChrome: true, wantMode: "auto", wantD2: "/fake/d2", wantChrome: "/fake/chrome"},
		{name: "d2 only", hasD2: true, wantMode: "d2", wantD2: "/fake/d2"},
		{name: "chrome only", hasChrome: true, wantMode: "svg", wantChrome: "/fake/chrome"},
		{name: "neither", wantMode: "mermaid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, ts, cwd := newServer(t)
			writeDoc(t, cwd, "a.md", "# a")
			writeDoc(t, cwd, "b.md", "# b")
			argsFile := filepath.Join(t.TempDir(), "args")
			d2File := filepath.Join(t.TempDir(), "d2")
			chromeFile := filepath.Join(t.TempDir(), "chrome")
			t.Setenv("MD2X_ARGS_FILE", argsFile)
			t.Setenv("MD2X_D2_FILE", d2File)
			t.Setenv("MD2X_CHROME_FILE", chromeFile)
			t.Setenv("MD2X_D2", "")
			t.Setenv("MD2X_CHROME", "")
			t.Setenv("MD2X_BIN", fakeMd2x(t,
				`printf '%s\n' "$@" > "$MD2X_ARGS_FILE"`+"\n"+
					`printf '%s' "${MD2X_D2-}" > "$MD2X_D2_FILE"`+"\n"+
					`printf '%s' "${MD2X_CHROME-}" > "$MD2X_CHROME_FILE"`+"\n"+
					md2xResultScript(`<!doctype html><html><body>ok</body></html>`)))

			oldLookPath := kernel.LookPath
			calls := 0
			kernel.LookPath = func(name string) (string, error) {
				calls++
				if tc.hasD2 && name == "d2" {
					return "/fake/d2", nil
				}
				if tc.hasChrome && name == "chrome" {
					return "/fake/chrome", nil
				}
				return "", os.ErrNotExist
			}
			t.Cleanup(func() { kernel.LookPath = oldLookPath })
			oldExists := kernel.Md2xPathExists
			kernel.Md2xPathExists = func(string) bool { return false }
			t.Cleanup(func() { kernel.Md2xPathExists = oldExists })

			s.k.WarmMd2xCapabilities()
			warmedCalls := calls
			for _, doc := range []string{"a.md", "b.md"} {
				res := request(t, ts, "GET", previewURL(cwd, doc, "light"), nil, nil)
				res.Body.Close()
				if res.StatusCode != http.StatusOK {
					t.Fatalf("preview %s status = %d", doc, res.StatusCode)
				}
			}
			if _, ok := s.k.Md2xBinPath(); !ok {
				t.Fatal("cached md2x path disappeared")
			}
			_, _ = s.k.Md2xDiagramBackends()
			if calls != warmedCalls {
				t.Fatalf("LookPath calls after warmup = %d, want %d", calls, warmedCalls)
			}

			args, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(args), "--diagram\n"+tc.wantMode+"\n") {
				t.Fatalf("md2x args = %s, want --diagram %s", args, tc.wantMode)
			}
			d2, err := os.ReadFile(d2File)
			if err != nil {
				t.Fatal(err)
			}
			chrome, err := os.ReadFile(chromeFile)
			if err != nil {
				t.Fatal(err)
			}
			if string(d2) != tc.wantD2 || string(chrome) != tc.wantChrome {
				t.Fatalf("md2x env d2=%q chrome=%q, want %q %q", d2, chrome, tc.wantD2, tc.wantChrome)
			}
		})
	}
}

func TestMd2xBinPathCachesMissAndCanReset(t *testing.T) {
	s, _, _ := newServer(t)
	t.Setenv("MD2X_BIN", "")
	oldLookPath := kernel.LookPath
	calls := 0
	kernel.LookPath = func(name string) (string, error) {
		if name == "md2x" {
			calls++
		}
		return "", os.ErrNotExist
	}
	t.Cleanup(func() { kernel.LookPath = oldLookPath })

	for i := 0; i < 3; i++ {
		if _, ok := s.k.Md2xBinPath(); ok {
			t.Fatal("missing md2x should not be available")
		}
	}
	if calls != 1 {
		t.Fatalf("LookPath(md2x) calls = %d, want 1", calls)
	}
	s.k.ResetMd2xCapabilitiesForTest()
	if _, ok := s.k.Md2xBinPath(); ok {
		t.Fatal("missing md2x should remain unavailable after reset")
	}
	if calls != 2 {
		t.Fatalf("LookPath(md2x) calls after reset = %d, want 2", calls)
	}
}

func TestMd2xPreviewUnavailable(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	t.Setenv("MD2X_BIN", filepath.Join(t.TempDir(), "missing"))
	t.Setenv("PATH", "")

	res := request(t, ts, "GET", previewURL(cwd, doc, ""), nil, nil)
	body := decode(t, res)
	if res.StatusCode != 503 {
		t.Fatalf("status = %d body=%#v", res.StatusCode, body)
	}
	if codeOf(body) != "md2x_unavailable" {
		t.Fatalf("code = %v", codeOf(body))
	}
}

func TestMd2xPreviewTimeout(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	t.Setenv("MD2X_BIN", fakeMd2x(t, "sleep 5"))
	setShortTimeout(t, 80*time.Millisecond)

	res := request(t, ts, "GET", previewURL(cwd, doc, ""), nil, nil)
	body := decode(t, res)
	if res.StatusCode != 504 || codeOf(body) != "timeout" {
		t.Fatalf("status = %d body=%#v", res.StatusCode, body)
	}
}

func TestMd2xPreviewRenderFailed(t *testing.T) {
	cases := map[string]string{
		"非零退出":          md2xResultScript("<html></html>") + "exit 3\n",
		"stderr 非 JSON": "printf '%s\\n' '<html></html>'\nprintf '%s\\n' 'boom' >&2\n",
		"stdout 为空":     "printf '%s\\n' '" + okMeta + "' >&2\n",
		"meta ok=false": "printf '%s\\n' '<html></html>'\nexit 0\n",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			_, ts, cwd := newServer(t)
			doc := writeDoc(t, cwd, "a.md", "# a")
			if name == "非零退出" {
				t.Setenv("MD2X_BIN", fakeMd2x(t, script))
			} else {
				t.Setenv("MD2X_BIN", fakeMd2x(t, script))
			}
			res := request(t, ts, "GET", previewURL(cwd, doc, ""), nil, nil)
			body := decode(t, res)
			if res.StatusCode != 500 || codeOf(body) != "render_failed" {
				t.Fatalf("status = %d body=%#v", res.StatusCode, body)
			}
		})
	}
}

func TestMd2xPreviewTooLargeOutput(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	t.Setenv("MD2X_BIN", fakeMd2x(t, `i=0; while [ $i -lt 200 ]; do printf 'a'; i=$((i+1)); done; printf '\n'`+"\nprintf '%s\\n' '"+okMeta+"' >&2\n"))
	setSmallMaxBytes(t, 64)

	res := request(t, ts, "GET", previewURL(cwd, doc, ""), nil, nil)
	body := decode(t, res)
	if res.StatusCode != 413 || codeOf(body) != "too_large" {
		t.Fatalf("status = %d body=%#v", res.StatusCode, body)
	}
}

func TestMd2xPreviewBadRequests(t *testing.T) {
	_, ts, cwd := newServer(t)
	t.Setenv("MD2X_BIN", fakeMd2x(t, md2xResultScript("<html>x</html>")))
	writeDoc(t, cwd, "a.md", "# a")
	writeDoc(t, cwd, "dir/b.md", "# b")
	if err := os.MkdirAll(filepath.Join(cwd, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := writeDoc(t, cwd, "big.md", strings.Repeat("x", kernel.MaxFileViewBytes+1))

	cases := []struct {
		name string
		url  string
		want int
	}{
		{"缺 cwd", "/api/md2x/preview?path=a.md", 400},
		{"缺 path", "/api/md2x/preview?cwd=" + url.QueryEscape(cwd), 400},
		{"theme 非法", previewURL(cwd, "a.md", "blue"), 400},
		{"路径越界", previewURL(cwd, "../etc/hosts", ""), 400},
		{"文件不存在", previewURL(cwd, "nope.md", ""), 404},
		{"目标是目录", previewURL(cwd, "folder", ""), 400},
		{"源文件超限", previewURL(cwd, big, ""), 413},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := request(t, ts, "GET", c.url, nil, nil)
			res.Body.Close()
			if res.StatusCode != c.want {
				t.Fatalf("status = %d want %d", res.StatusCode, c.want)
			}
		})
	}
}

func TestMd2xPreviewCachesByContent(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	count := filepath.Join(t.TempDir(), "count")
	t.Setenv("MD2X_COUNT_FILE", count)
	t.Setenv("MD2X_BIN", fakeMd2x(t, `printf 'x\n' >> "$MD2X_COUNT_FILE"`+"\n"+md2xResultScript("<html>v</html>")))

	for i := 0; i < 2; i++ {
		res := request(t, ts, "GET", previewURL(cwd, doc, "dark"), nil, nil)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("status = %d", res.StatusCode)
		}
	}
	if n := countLines(t, count); n != 1 {
		t.Fatalf("runs = %d want 1", n)
	}

	writeDoc(t, cwd, "a.md", "# a changed")
	res := request(t, ts, "GET", previewURL(cwd, doc, "dark"), nil, nil)
	res.Body.Close()
	if n := countLines(t, count); n != 2 {
		t.Fatalf("runs after edit = %d want 2", n)
	}
}

func countLines(t *testing.T, p string) int {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

func codeOf(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

// ---------------------------------------------------------------- 暗色调色板

// md2x 的 embed 暗色按 GitHub 深色画布 #0d1117 调；宿主面板是 #33333b，
// 直接沿用会让代码块变成更暗的洞、边框消失。服务端注入 cdx 的调色板覆盖。
const md2xPaletteSample = `<!doctype html><html lang="zh-CN" data-theme="dark" data-md2x-embed="1"><head><meta charset="utf-8"><style>md2x-own</style></head><body><article class="markdown-body">ok</article></body></html>`

const wantMd2xFrameStyle = `<style data-cdx-frame>html{overflow-y:hidden}</style>`

// md2xHTMLWithInjectedStyles 是 cdx 装配后的完整输出：frame 样式在前，画布样式在后，
// 都在 </head> 之前。
func md2xHTMLWithInjectedStyles(html string) string {
	injected := wantMd2xFrameStyle + string(kernel.Md2xCanvasCSS)
	return strings.Replace(html, "</head>", injected+"</head>", 1)
}

// md2xResultScriptMeta 同 md2xResultScript，但可指定 --meta 里的 version。
func md2xResultScriptMeta(version, html string) string {
	meta := strings.Replace(okMeta, `"version":"1.8.11"`, `"version":"`+version+`"`, 1)
	return "cat <<'HTML'\n" + html + "\nHTML\n" +
		"printf '%s\\n' '" + meta + "' >&2\n"
}

// 1.8.12 起支持 --var dark.key=value，不再需要 HTML 注入。
func TestMd2xPreviewPassesPaletteVars(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("MD2X_ARGS_FILE", argsFile)
	t.Setenv("MD2X_BIN", fakeMd2x(t, `printf '%s\n' "$@" > "$MD2X_ARGS_FILE"`+"\n"+md2xResultScriptMeta("1.8.12", md2xPaletteSample)))

	res := request(t, ts, "GET", previewURL(cwd, doc, "dark"), nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	if bytes.Contains(body, []byte("data-cdx-palette")) {
		t.Fatalf("md2x 1.8.12 不该再注入：%s", body)
	}
	if n := bytes.Count(body, []byte("data-cdx-frame")); n != 1 {
		t.Fatalf("frame 样式注入 %d 次，want 1：%s", n, body)
	}
	own, frame, head := strings.Index(string(body), "md2x-own"), strings.Index(string(body), "data-cdx-frame"), strings.Index(string(body), "</head>")
	if !(own >= 0 && frame > own && frame < head) {
		t.Fatalf("frame 样式位置不对：md2x 自带样式 %d / frame %d / </head> %d", own, frame, head)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := string(raw)
	for _, want := range []string{
		"dark.fg=#ededef", "dark.fg_dim=#c9c9cf", "dark.border=#4d4d58",
		"dark.code_bg=#393942", "dark.accent=#4f8cff",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("argv 缺少 %q：%s", want, args)
		}
	}
	if n := strings.Count(args, "--var"); n != 5 {
		t.Fatalf("--var 出现 %d 次，want 5：%s", n, args)
	}
}

// 亮色也带 dark.*：iframe 不重渲染就切暗色时，暗块必须已经就位；除 frame 与画布样式外原样返回。
func TestMd2xPreviewLightKeepsVarsAndAddsInjectedStyles(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	argsFile := filepath.Join(t.TempDir(), "args")
	out := strings.Replace(md2xPaletteSample, `data-theme="dark"`, `data-theme="light"`, 1)
	t.Setenv("MD2X_ARGS_FILE", argsFile)
	t.Setenv("MD2X_BIN", fakeMd2x(t, `printf '%s\n' "$@" > "$MD2X_ARGS_FILE"`+"\n"+md2xResultScriptMeta("1.8.12", out)))

	res := request(t, ts, "GET", previewURL(cwd, doc, "light"), nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	if got, want := string(body), md2xHTMLWithInjectedStyles(out)+"\n"; got != want {
		t.Fatalf("亮色响应被改动\n got: %q\nwant: %q", got, want)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "dark.code_bg=#393942") {
		t.Fatalf("亮色渲染也要带 dark.* 参数：%s", raw)
	}
}

func TestMd2xSupportsPaletteVars(t *testing.T) {
	cases := map[string]bool{
		"1.8.11":     false,
		"1.8.12":     true,
		"1.8.13":     true,
		"1.10.0":     true,
		"2.0.0":      true,
		"1.8.12-rc1": true,
		"1.8":        false,
		"":           false,
		"dev":        false,
	}
	for v, want := range cases {
		if got := kernel.Md2xSupportsPaletteVars(v); got != want {
			t.Fatalf("kernel.Md2xSupportsPaletteVars(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestMd2xPreviewInjectsCdxDarkPalette(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	t.Setenv("MD2X_BIN", fakeMd2x(t, md2xResultScript(md2xPaletteSample)))

	res := request(t, ts, "GET", previewURL(cwd, doc, "dark"), nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	s := string(body)
	if n := strings.Count(s, "data-cdx-frame"); n != 1 {
		t.Fatalf("frame 样式注入 %d 次，want 1\n%s", n, s)
	}
	if n := strings.Count(s, "data-cdx-palette"); n != 1 {
		t.Fatalf("palette 注入 %d 次，want 1\n%s", n, s)
	}
	for _, want := range []string{"--fg:#ededef", "--fg-dim:#c9c9cf", "--border:#4d4d58", "--accent:#4f8cff", "--code-bg:#393942"} {
		if !strings.Contains(s, want) {
			t.Fatalf("缺少 %q\n%s", want, s)
		}
	}
	own, frame, palette, head := strings.Index(s, "md2x-own"), strings.Index(s, "data-cdx-frame"), strings.Index(s, "data-cdx-palette"), strings.Index(s, "</head>")
	if !(own >= 0 && frame > own && palette > frame && palette < head) {
		t.Fatalf("注入位置不对：md2x 自带样式 %d / frame %d / palette %d / </head> %d", own, frame, palette, head)
	}
}

func TestMd2xPreviewLightAddsInjectedStyles(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	out := strings.Replace(md2xPaletteSample, `data-theme="dark"`, `data-theme="light"`, 1)
	t.Setenv("MD2X_BIN", fakeMd2x(t, md2xResultScript(out)))

	res := request(t, ts, "GET", previewURL(cwd, doc, "light"), nil, nil)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d body=%s", res.StatusCode, body)
	}
	if got, want := string(body), md2xHTMLWithInjectedStyles(out)+"\n"; got != want {
		t.Fatalf("亮色响应被改动\n got: %q\nwant: %q", got, want)
	}
}

func TestInjectMd2xFrameCSS(t *testing.T) {
	got := string(kernel.InjectMd2xFrameCSS([]byte(md2xPaletteSample)))
	if n := strings.Count(got, "data-cdx-frame"); n != 1 {
		t.Fatalf("frame 样式注入 %d 次，want 1", n)
	}
	own, frame, head := strings.Index(got, "md2x-own"), strings.Index(got, "data-cdx-frame"), strings.Index(got, "</head>")
	if !(own >= 0 && frame > own && frame < head) {
		t.Fatalf("注入位置不对：md2x 自带样式 %d / frame %d / </head> %d", own, frame, head)
	}
	if restored := strings.Replace(got, wantMd2xFrameStyle, "", 1); restored != md2xPaletteSample {
		t.Fatalf("除 frame 样式外还改动了输出\n got: %q\nwant: %q", restored, md2xPaletteSample)
	}

	for _, input := range [][]byte{
		nil,
		[]byte(`<html><body>x</body></html>`),
		[]byte(`<html><head><style>md2x-own</style><body>x</body></html>`),
	} {
		if got := kernel.InjectMd2xFrameCSS(input); !bytes.Equal(got, input) {
			t.Fatalf("缺失完整 head 时应原样返回，got %q", got)
		}
	}
}

func TestInjectMd2xCanvasCSS(t *testing.T) {
	got := string(kernel.InjectMd2xCanvasCSS([]byte(md2xPaletteSample)))
	if n := strings.Count(got, "data-cdx-canvas"); n != 1 {
		t.Fatalf("画布样式注入 %d 次，want 1", n)
	}
	own, canvas, head := strings.Index(got, "md2x-own"), strings.Index(got, "data-cdx-canvas"), strings.Index(got, "</head>")
	if !(own >= 0 && canvas > own && canvas < head) {
		t.Fatalf("画布注入位置不对：md2x 自带样式 %d / canvas %d / </head> %d", own, canvas, head)
	}
	if restored := strings.Replace(got, string(kernel.Md2xCanvasCSS), "", 1); restored != md2xPaletteSample {
		t.Fatalf("除画布样式外还改动了输出\n got: %q\nwant: %q", restored, md2xPaletteSample)
	}
	if again := kernel.InjectMd2xCanvasCSS([]byte(got)); string(again) != got {
		t.Fatalf("重复注入不幂等\n got: %q\nwant: %q", again, got)
	}
	for _, input := range [][]byte{
		nil,
		[]byte(`<html><body>x</body></html>`),
		[]byte(`<html><head><style>md2x-own</style><body>x</body></html>`),
	} {
		if got := kernel.InjectMd2xCanvasCSS(input); !bytes.Equal(got, input) {
			t.Fatalf("缺失完整 head 时应原样返回，got %q", got)
		}
	}
}

func TestMd2xCanvasCSSPaintsPanelForBothThemes(t *testing.T) {
	css := string(kernel.Md2xCanvasCSS)
	for _, want := range []string{
		"html,body{background:" + kernel.Md2xCanvasLight + "}",
		`html[data-theme="dark"],html[data-theme="dark"] body{background:` + kernel.Md2xCanvasDark + "}",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("画布样式缺少 %q：%s", want, css)
		}
	}
}

func TestMd2xCanvasMatchesCdxTheme(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("..", "..", "public", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	for _, value := range []string{kernel.Md2xCanvasDark, kernel.Md2xCanvasLight} {
		if !strings.Contains(s, "--panel: "+value+";") {
			t.Fatalf("画布颜色 %s 不是 style.css 的 --panel（token 漂移）", value)
		}
	}
}

func TestMd2xPreviewInjectsCanvasInBothThemes(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			_, ts, cwd := newServer(t)
			doc := writeDoc(t, cwd, "a.md", "# a")
			out := md2xPaletteSample
			if theme == "light" {
				out = strings.Replace(md2xPaletteSample, `data-theme="dark"`, `data-theme="light"`, 1)
			}
			t.Setenv("MD2X_BIN", fakeMd2x(t, md2xResultScriptMeta("1.8.12", out)))

			res := request(t, ts, "GET", previewURL(cwd, doc, theme), nil, nil)
			body, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != 200 {
				t.Fatalf("status = %d body=%s", res.StatusCode, body)
			}
			s := string(body)
			if n := strings.Count(s, "data-cdx-canvas"); n != 1 {
				t.Fatalf("画布样式注入 %d 次，want 1\n%s", n, s)
			}
			frame, canvas, head := strings.Index(s, "data-cdx-frame"), strings.Index(s, "data-cdx-canvas"), strings.Index(s, "</head>")
			if !(frame >= 0 && canvas > frame && canvas < head) {
				t.Fatalf("注入位置不对：frame %d / canvas %d / </head> %d", frame, canvas, head)
			}
			if got, want := s, md2xHTMLWithInjectedStyles(out)+"\n"; got != want {
				t.Fatalf("响应与预期不一致\n got: %q\nwant: %q", got, want)
			}
		})
	}
}

func TestInjectMd2xPalette(t *testing.T) {
	noHead := []byte(`<html><body>x</body></html>`)
	if got := kernel.InjectMd2xPalette(noHead, "dark"); string(got) != string(noHead) {
		t.Fatalf("缺 </head> 应原样返回，got %q", got)
	}
	if got := kernel.InjectMd2xPalette([]byte(md2xPaletteSample), "light"); string(got) != md2xPaletteSample {
		t.Fatalf("light 应原样返回，got %q", got)
	}
	got := string(kernel.InjectMd2xPalette([]byte(md2xPaletteSample), "dark"))
	if n := strings.Count(got, "data-cdx-palette"); n != 1 {
		t.Fatalf("dark 注入 %d 次，want 1", n)
	}
	if head := strings.Index(got, "</head>"); strings.Contains(got[head:], "data-cdx-palette") {
		t.Fatalf("palette 落在 </head> 之后：%s", got)
	}
}

func TestMd2xPreviewCachesInjectedHTML(t *testing.T) {
	_, ts, cwd := newServer(t)
	doc := writeDoc(t, cwd, "a.md", "# a")
	count := filepath.Join(t.TempDir(), "count")
	t.Setenv("MD2X_COUNT_FILE", count)
	t.Setenv("MD2X_BIN", fakeMd2x(t, `printf 'x\n' >> "$MD2X_COUNT_FILE"`+"\n"+md2xResultScript(md2xPaletteSample)))

	var first []byte
	for i := 0; i < 2; i++ {
		res := request(t, ts, "GET", previewURL(cwd, doc, "dark"), nil, nil)
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 {
			t.Fatalf("第 %d 次 status = %d", i+1, res.StatusCode)
		}
		if !bytes.Contains(body, []byte("data-cdx-palette")) {
			t.Fatalf("第 %d 次响应缺少调色板（缓存存了未注入的字节？）", i+1)
		}
		if n := bytes.Count(body, []byte("data-cdx-frame")); n != 1 {
			t.Fatalf("第 %d 次响应 frame 样式 %d 份，want 1", i+1, n)
		}
		if i == 0 {
			first = append([]byte(nil), body...)
		} else if !bytes.Equal(body, first) {
			t.Fatalf("缓存命中响应与首次不同\n got: %q\nwant: %q", body, first)
		}
	}
	if n := countLines(t, count); n != 1 {
		t.Fatalf("md2x 执行 %d 次，want 1", n)
	}
}

func TestMd2xPaletteMatchesCdxTheme(t *testing.T) {
	css, err := os.ReadFile(filepath.Join("..", "..", "public", "style.css"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(css)
	for _, v := range kernel.Md2xDarkPalette {
		want := v.Token + ": " + v.Value + ";"
		if !strings.Contains(s, want) {
			t.Fatalf("palette %s=%s 依赖的 %q 不在 style.css 里（token 漂移）", v.CSSVar, v.Value, want)
		}
	}
}
