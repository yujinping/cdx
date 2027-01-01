package ui

import (
	"strings"
	"testing"
)

func TestMDWrapperSandboxHasNoSameOrigin(t *testing.T) {
	want := `next.setAttribute('sandbox', 'allow-scripts allow-popups allow-popups-to-escape-sandbox')`
	if !strings.Contains(mdWrapperHTML, want) {
		t.Fatalf("wrapper iframe sandbox missing: %s", mdWrapperHTML)
	}
	if strings.Contains(mdWrapperHTML, "allow-same-origin") {
		t.Fatal("wrapper sandbox must never allow same-origin")
	}
	if !strings.Contains(mdWrapperHTML, "crypto.getRandomValues") {
		t.Fatal("wrapper must keep its nonce in a closure")
	}
	if !strings.Contains(mdWrapperHTML, "paint(m.bg)") {
		t.Fatal("wrapper must paint the host panel colour behind the transparent document")
	}
}

func TestMDDocumentCSPHasNoNetworkOrNestedFrames(t *testing.T) {
	for _, want := range []string{
		"default-src 'none'",
		"img-src data: blob: cdx-md:",
		"connect-src 'none'",
		"frame-src 'none'",
		"object-src 'none'",
		"form-action 'none'",
	} {
		if !strings.Contains(mdDocCSP, want) {
			t.Errorf("mdDocCSP missing %q: %s", want, mdDocCSP)
		}
	}
	for _, banned := range []string{"http:", "https:"} {
		if strings.Contains(mdDocCSP, banned) {
			t.Errorf("mdDocCSP must not allow %q: %s", banned, mdDocCSP)
		}
	}
	for _, want := range []string{"frame-src cdx-md:", "connect-src 'none'", "object-src 'none'", "form-action 'none'"} {
		if !strings.Contains(mdWrapperCSP, want) {
			t.Errorf("mdWrapperCSP missing %q: %s", want, mdWrapperCSP)
		}
	}
}

func TestDecodeMDPageMessage(t *testing.T) {
	const nonce = "0123456789abcdef0123456789abcdef"
	cases := []struct {
		name  string
		text  string
		nonce string
		want  bool
	}{
		{"hello", `{"type":"hello","nonce":"` + nonce + `"}`, "", true},
		{"hello with bad nonce", `{"type":"hello","nonce":"xyz"}`, "", false},
		{"second hello rejected", `{"type":"hello","nonce":"` + nonce + `"}`, nonce, false},
		{"ready", `{"type":"ready","nonce":"` + nonce + `"}`, nonce, true},
		{"ready without nonce", `{"type":"ready"}`, nonce, false},
		{"ready wrong nonce", `{"type":"ready","nonce":"aaaaaaaaaaaaaaaa"}`, nonce, false},
		{"unknown type", `{"type":"eval","nonce":"` + nonce + `"}`, nonce, false},
		{"height", `{"type":"height","nonce":"` + nonce + `","height":120}`, nonce, true},
		{"height negative", `{"type":"height","nonce":"` + nonce + `","height":-1}`, nonce, false},
		{"height huge", `{"type":"height","nonce":"` + nonce + `","height":999999}`, nonce, false},
		{"link", `{"type":"link","nonce":"` + nonce + `","href":"./other.md"}`, nonce, true},
		{"link empty", `{"type":"link","nonce":"` + nonce + `","href":""}`, nonce, false},
		{"link control", `{"type":"link","nonce":"` + nonce + `","href":"a\u0000b.md"}`, nonce, false},
		{"not json", `hello`, nonce, false},
		{"too long", `{"type":"link","nonce":"` + nonce + `","href":"` + strings.Repeat("a", 9000) + `"}`, nonce, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, ok := decodeMDPageMessage(tc.text, tc.nonce)
			if ok != tc.want {
				t.Fatalf("ok = %v, want %v (msg=%+v)", ok, tc.want, msg)
			}
		})
	}
}

func TestResolveMDLink(t *testing.T) {
	roots := []string{"/work", "/other"}
	from := "/work/docs/guide.md"
	cases := []struct {
		name   string
		href   string
		kind   string
		path   string
		url    string
		anchor string
	}{
		{"relative doc", "./other.md", mdLinkDoc, "/work/docs/other.md", "", ""},
		{"parent doc", "../README.md", mdLinkDoc, "/work/README.md", "", ""},
		{"absolute inside", "/other/x.mdx", mdLinkDoc, "/other/x.mdx", "", ""},
		{"anchor inside doc", "../README.md#install", mdLinkDoc, "/work/README.md", "", "install"},
		{"dbml", "schema.dbml", mdLinkDoc, "/work/docs/schema.dbml", "", ""},
		{"anchor only", "#section-1", mdLinkAnchor, "", "", "section-1"},
		{"escape root", "../../etc/passwd.md", mdLinkNone, "", "", ""},
		{"absolute escape", "/etc/passwd.md", mdLinkNone, "", "", ""},
		{"forged abs outside", "/private/secret.md", mdLinkNone, "", "", ""},
		{"non-doc extension", "./notes.txt", mdLinkNone, "", "", ""},
		{"file scheme", "file:///etc/passwd.md", mdLinkNone, "", "", ""},
		{"javascript scheme", "javascript:alert(1)", mdLinkNone, "", "", ""},
		{"protocol relative", "//evil.example/x.md", mdLinkNone, "", "", ""},
		{"https", "https://example.com/x", mdLinkExternal, "", "https://example.com/x", ""},
		{"mailto", "mailto:a@example.com", mdLinkExternal, "", "mailto:a@example.com", ""},
		{"http no host", "http://", mdLinkNone, "", "", ""},
		{"empty", "", mdLinkNone, "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveMDLink(tc.href, from, roots)
			if got.Kind != tc.kind || got.Path != tc.path || got.URL != tc.url || got.Anchor != tc.anchor {
				t.Fatalf("resolveMDLink(%q) = %+v, want kind=%q path=%q url=%q anchor=%q", tc.href, got, tc.kind, tc.path, tc.url, tc.anchor)
			}
		})
	}
}

// wrapper 与 Web 版同一套滚动模型：iframe 撑到文档高度，由 wrapper 自己滚动。macOS
// 原生 overlay 滚动条不能主题化，因此不保留可滚动系统槽，避免露出浅色竖线。
func TestMDWrapperScrollsLikeTheWebUIAndFollowsTheTheme(t *testing.T) {
	for _, want := range []string{
		"color-scheme:dark",
		"document.documentElement.dataset.theme = m.theme",
		"frame.style.height = h + 'px'",
		"#scroll{position:absolute;inset:0;overflow:hidden",
		"function setScrollOffset(pixels)",
		"frame.style.transform = 'translate3d(0,-' + scrollY + 'px,0)'",
		"d.type === 'md2x:scroll'",
		"d.type === 'md2x:scrollTo'",
		"frame.style.height = '100%'",
		"m.action === 'repaint'",
	} {
		if !strings.Contains(mdWrapperHTML, want) {
			t.Errorf("wrapper missing %q", want)
		}
	}
}

func TestMDWrapperSwitchKeepsThemedLoadingInsteadOfBlankDocument(t *testing.T) {
	for _, want := range []string{
		`id="loading"`,
		`class="spinner"`,
		"正在加载预览…",
		`data-loading="1"`,
		"--md-bg:__MD_WRAPPER_BG__",
		"background:var(--md-bg)",
		"setProperty('--md-bg', color)",
		"showLoading()",
		"hideLoading()",
		"function loadDoc(doc)",
		"document.createElement('iframe')",
		"next.setAttribute('scrolling', 'no')",
		"frame.remove()",
		"e.source !== frame.contentWindow",
		"document.documentElement.dataset.loading = '0'",
		"#scroll{position:absolute;inset:0;overflow:hidden",
		"function setScrollOffset(pixels)",
		"d.type === 'md2x:scroll'",
	} {
		if !strings.Contains(mdWrapperHTML, want) {
			t.Errorf("wrapper missing loading contract %q", want)
		}
	}
	if strings.Contains(mdWrapperHTML, "about:blank") {
		t.Fatal("clearing a preview must not navigate the visible frame to the browser's white blank document")
	}
	clearAt := strings.Index(mdWrapperHTML, "if (m.action === 'clear')")
	if clearAt < 0 {
		t.Fatal("wrapper clear handler is missing")
	}
	clearTail := mdWrapperHTML[clearAt:]
	clearEnd := strings.Index(clearTail, "return;")
	if clearEnd < 0 {
		t.Fatal("wrapper clear handler does not return")
	}
	clearBlock := clearTail[:clearEnd]
	if !strings.Contains(clearBlock, "showLoading()") || strings.Contains(clearBlock, "frame.src") {
		t.Fatalf("clear must show the themed loading surface without navigating the frame: %s", clearBlock)
	}
	if strings.Index(clearBlock, "showLoading()") > strings.Index(clearBlock, "removeFrame()") {
		t.Fatal("clear must cover the old frame before removing it")
	}
}
