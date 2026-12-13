package web

import (
	"bytes"
	"io"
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
	old := md2xTimeout
	md2xTimeout = d
	t.Cleanup(func() { md2xTimeout = old })
}

func setSmallMaxBytes(t *testing.T, n int64) {
	t.Helper()
	old := md2xMaxBytes
	md2xMaxBytes = n
	t.Cleanup(func() { md2xMaxBytes = old })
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
	big := writeDoc(t, cwd, "big.md", strings.Repeat("x", maxFileViewBytes+1))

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
