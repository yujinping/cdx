package ui

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

const mdAssetDoc = `<!doctype html>
<html><head><meta charset="utf-8">
<meta http-equiv="refresh" content="0;url=https://evil.example">
<base href="https://evil.example/">
<link rel="stylesheet" href="https://evil.example/a.css">
<style>.x{background:url(https://evil.example/b.png)}</style>
</head><body>
<article class="markdown-body">
<h1>标题</h1>
<table width="100%"><tr><td><img src="https://img.shields.io/badge/x.svg" width="120" align="center" onerror="alert(1)"><br><sub>图注</sub></td></tr></table>
<p><img src="data:image/png;base64,AAAA" width="100%"></p>
<p><img src="docs/local.png"><img src="file:///etc/passwd"><img src="javascript:alert(1)"><img src="data:text/html,<b>x</b>"></p>
<svg viewBox="0 0 10 10"><text x="1" y="9">徽章</text></svg>
<p><a href="https://example.com/page">外链</a></p>
<script>md2x()</script>
</article>
</body></html>`

func TestRewriteMDDocumentPreservesLayoutAndTokens(t *testing.T) {
	assets := newMDDocAssets()
	out, err := rewriteMDDocument([]byte(mdAssetDoc), assets)
	if err != nil {
		t.Fatalf("rewriteMDDocument: %v", err)
	}
	doc := string(out)

	for _, want := range []string{
		`<table width="100%">`,
		`<br/>`,
		`<sub>图注</sub>`,
		`width="120"`,
		`width="100%"`,
		`<svg viewBox="0 0 10 10"><text x="1" y="9">徽章</text></svg>`,
		`src="data:image/png;base64,AAAA"`,
		`<a href="https://example.com/page" data-md2x-href="https://example.com/page">外链</a>`,
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("rewritten doc lost %q:\n%s", want, doc)
		}
	}
	if strings.Contains(doc, "https://img.shields.io") || strings.Contains(doc, `href="https://evil.example`) {
		t.Errorf("external resource URL survived in document: %s", doc)
	}
	if !strings.Contains(doc, mdSchemeOrigin+mdImagePrefix) {
		t.Fatalf("external image was not rewritten to a token:\n%s", doc)
	}
	if strings.Contains(doc, `onerror=`) {
		t.Errorf("event handler attribute was not stripped: %s", doc)
	}
	if strings.Contains(doc, `http-equiv="refresh"`) || strings.Contains(doc, "<base") {
		t.Errorf("navigation construct survived: %s", doc)
	}
	if strings.Contains(doc, `src="docs/local.png"`) || strings.Contains(doc, `file:///etc/passwd`) || strings.Contains(doc, `javascript:alert`) || strings.Contains(doc, `data:text/html`) {
		t.Errorf("disallowed image source survived: %s", doc)
	}
	if !strings.Contains(doc, "md2x:anchor") {
		t.Errorf("anchor listener script missing: %s", doc)
	}
	if len(assets.byToken) != 1 {
		t.Fatalf("tokens = %v, want exactly the one remote image", assets.byToken)
	}
	for token, raw := range assets.byToken {
		if raw != "https://img.shields.io/badge/x.svg" {
			t.Errorf("token %s -> %q", token, raw)
		}
		if !strings.Contains(doc, `src="cdx-md://preview/img/`+token+`"`) {
			t.Errorf("token URL missing from document: %s", doc)
		}
		if len(token) < 16 {
			t.Errorf("token %q is guessable", token)
		}
	}
}

// md2x 文档自己画的 --panel 画布（data-cdx-canvas）与 data-theme 必须在改写后逐字
// 保留：桌面端不自带第二份画布配色，只靠这份注入样式随主题翻转。
func TestRewriteMDDocumentKeepsCanvasStyle(t *testing.T) {
	canvas := `<style data-cdx-canvas>html,body{background:#ffffff}html[data-theme="dark"],html[data-theme="dark"] body{background:#33333b}</style>`
	doc := `<!doctype html><html lang="zh-CN" data-theme="dark" data-md2x-embed="1"><head><meta charset="utf-8">` + canvas + `</head><body><article class="markdown-body">ok</article></body></html>`
	out, err := rewriteMDDocument([]byte(doc), newMDDocAssets())
	if err != nil {
		t.Fatalf("rewriteMDDocument: %v", err)
	}
	got := string(out)
	if n := strings.Count(got, "data-cdx-canvas"); n != 1 {
		t.Fatalf("canvas style count = %d, want 1:\n%s", n, got)
	}
	if !strings.Contains(got, `html[data-theme="dark"],html[data-theme="dark"] body{background:#33333b}`) {
		t.Fatalf("canvas selectors were rewritten:\n%s", got)
	}
	if !strings.Contains(got, `data-theme="dark"`) || !strings.Contains(got, "background:#ffffff") {
		t.Fatalf("theme attribute or light canvas missing:\n%s", got)
	}
}

func TestRewriteMDDocumentMakesTheWrapperTheOnlyScrollContainer(t *testing.T) {
	out, err := rewriteMDDocument([]byte(mdAssetDoc), newMDDocAssets())
	if err != nil {
		t.Fatalf("rewriteMDDocument: %v", err)
	}
	doc := string(out)
	for _, want := range []string{
		`<style data-cdx-embed-scroll="">`,
		"html,body{overflow:hidden!important;scrollbar-width:none!important}",
		"html::-webkit-scrollbar,body::-webkit-scrollbar{display:none!important;width:0!important;height:0!important}",
		"type:'md2x:scroll'",
		"type:'md2x:scrollTo'",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("embedded document lost root scroll guard %q:\n%s", want, doc)
		}
	}
	if strings.Index(doc, "data-cdx-embed-scroll") > strings.Index(doc, "</head>") {
		t.Fatalf("root scroll guard was not placed in head:\n%s", doc)
	}
}

func TestMDDocAssetsReuseTokenPerURL(t *testing.T) {
	assets := newMDDocAssets()
	a := assets.tokenFor("https://example.com/a.png")
	b := assets.tokenFor("https://example.com/a.png")
	if a != b {
		t.Fatalf("same URL got different tokens: %q vs %q", a, b)
	}
	if got, ok := assets.urlFor(a); !ok || got != "https://example.com/a.png" {
		t.Fatalf("urlFor = %q, %v", got, ok)
	}
}

func TestMDAssetStoreDedupesAndCaches(t *testing.T) {
	f := &apptest.Fake{}
	var calls atomic.Int32
	release := make(chan struct{})
	f.RemoteImageFn = func(ctx context.Context, rawURL string) (app.RemoteImage, error) {
		calls.Add(1)
		<-release
		return app.RemoteImage{Data: []byte("png-bytes"), Ext: ".png"}, nil
	}
	store := newMDAssetStore()
	var wg sync.WaitGroup
	var doneWG sync.WaitGroup
	results := make([]mdImage, 2)
	errs := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		doneWG.Add(1)
		go func(i int) {
			defer wg.Done()
			store.load(context.Background(), "https://example.com/a.png", f, func(img mdImage, err error) {
				results[i], errs[i] = img, err
				doneWG.Done()
			})
		}(i)
	}
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	wg.Wait()
	doneWG.Wait()
	for i := range results {
		if errs[i] != nil || string(results[i].Data) != "png-bytes" || results[i].MIME != "image/png" {
			t.Fatalf("result[%d] = %q %q %v", i, results[i].Data, results[i].MIME, errs[i])
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("backend calls = %d, want 1 shared fetch", calls.Load())
	}

	store.load(context.Background(), "https://example.com/a.png", f, func(img mdImage, err error) {
		if err != nil {
			t.Fatalf("cached load: %v", err)
		}
	})
	if calls.Load() != 1 {
		t.Fatalf("backend calls after cache = %d, want 1", calls.Load())
	}
}

func TestRewriteMDDocumentRejectsMalformed(t *testing.T) {
	// A malformed tag must not escape the HTML parser, and an unsupported
	// image type must lose its src.
	out, err := rewriteMDDocument([]byte(`<img src="https://example.com/a.svg" alt="<script>alert(1)</script>">`), newMDDocAssets())
	if err != nil {
		t.Fatalf("rewriteMDDocument: %v", err)
	}
	if strings.Contains(string(out), "<script>alert(1)</script>") {
		t.Fatalf("attribute injection leaked a script tag: %s", out)
	}
	if !strings.Contains(string(out), mdSchemeOrigin+mdImagePrefix) {
		t.Fatalf("valid image was not tokenized: %s", out)
	}
}
