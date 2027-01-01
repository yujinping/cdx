package ui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

const testMDNonce = "0123456789abcdef0123456789abcdef"

type fakeMDView struct {
	id gfx.NativeViewID

	mu     sync.Mutex
	msgs   []string
	closed bool
}

func (v *fakeMDView) ID() gfx.NativeViewID { return v.id }

func (v *fakeMDView) PostMessage(text string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.msgs = append(v.msgs, text)
}

func (v *fakeMDView) Close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.closed = true
}

func (v *fakeMDView) saw(substr string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, m := range v.msgs {
		if strings.Contains(m, substr) {
			return true
		}
	}
	return false
}

func (v *fakeMDView) count(substr string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := 0
	for _, m := range v.msgs {
		if strings.Contains(m, substr) {
			n++
		}
	}
	return n
}

type fakeMDHost struct {
	mu      sync.Mutex
	opens   int
	configs []vapp.WebViewConfig
	view    *fakeMDView
	err     error
}

func (h *fakeMDHost) Open(cfg vapp.WebViewConfig) (mdWebView, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.opens++
	h.configs = append(h.configs, cfg)
	if h.err != nil {
		return nil, h.err
	}
	if h.view == nil {
		h.view = &fakeMDView{id: 7}
	}
	return h.view, nil
}

func (h *fakeMDHost) config() (vapp.WebViewConfig, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.configs) == 0 {
		return vapp.WebViewConfig{}, h.opens
	}
	return h.configs[len(h.configs)-1], h.opens
}

func openMDPreviewModel(t *testing.T, f *apptest.Fake, path string) *Model {
	t.Helper()
	m, _ := newTestModel(t)
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Boot = &api.Bootstrap{OK: true, CWD: "/work"}
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work", Exists: true}}
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	return m
}

// showPreviewTab clicks the file tab in the strip, which sets mainTab and
// paints the preview body.
func showPreviewTab(t *testing.T, d *vapp.Driver, title string) {
	t.Helper()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, title)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
}

func md2xFake(html string) *apptest.Fake {
	f := rightPanelFake()
	f.FileFn = func(_ context.Context, cwd, path string) (api.FileViewResponse, error) {
		switch path {
		case "/work/README.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 32, Text: "# 标题\n\n**粗体** 内容\n"}, nil
		case "/work/other.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 20, Text: "# 第二篇\n\n内容二\n"}, nil
		}
		return api.FileViewResponse{}, errors.New("not found")
	}
	f.Md2xPreviewFn = func(_ context.Context, cwd, path, theme string) (app.Md2xPreview, error) {
		return app.Md2xPreview{HTML: []byte(html), Version: "1.8.12"}, nil
	}
	return f
}

// waitPaint polls the headless driver until cond holds, painting each round so
// background results delivered through the Delivery run.
func waitPaint(t *testing.T, d *vapp.Driver, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("condition not met before deadline")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestMarkdownPreviewSuccessPathDeclaresOneWebView(t *testing.T) {
	const html = `<!doctype html><html><head><title>x</title></head><body><article><h1>md2x 标题</h1></article></body></html>`
	f := md2xFake(html)
	var gotCwd, gotPath, gotTheme string
	f.Md2xPreviewFn = func(_ context.Context, cwd, path, theme string) (app.Md2xPreview, error) {
		gotCwd, gotPath, gotTheme = cwd, path, theme
		return app.Md2xPreview{HTML: []byte(html), Version: "1.8.12", Warnings: 0}, nil
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool {
		_, opens := host.config()
		return opens == 1 && len(m.md.assets.byToken) == 0 && m.md.ready
	})
	if gotCwd != "/work" || gotPath != "/work/README.md" || gotTheme != "light" {
		t.Fatalf("Md2xPreview args = %q %q %q", gotCwd, gotPath, gotTheme)
	}
	cfg, _ := host.config()
	if !cfg.BridgeMainFrameOnly {
		t.Error("BridgeMainFrameOnly must be on: the document must not reach the viva bridge")
	}
	if !cfg.Ephemeral {
		t.Error("Ephemeral must be on")
	}
	if cfg.Download != nil || cfg.DownloadDestination != nil {
		t.Error("downloads must be refused")
	}
	if cfg.Navigate(vapp.WebNavigation{URL: "https://example.com/"}) {
		t.Error("main document navigation to the network must be refused")
	}
	if cfg.Navigate(vapp.WebNavigation{URL: "cdx-md://preview/doc/1"}) == false {
		t.Error("our own document must be allowed to navigate")
	}
	if cfg.NewWindow("javascript:alert(1)") || cfg.NewWindow("file:///etc/passwd") {
		t.Error("NewWindow must refuse non-http(s)/mailto URLs")
	}
	if !cfg.NewWindow("https://example.com/x") || !cfg.NewWindow("mailto:a@example.com") {
		t.Error("NewWindow must allow validated external links")
	}
	// The wrapper announces itself, then receives the rewritten document.
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return host.view.saw(`"action":"doc"`) })
	docMsg := ""
	for _, msg := range host.view.msgs {
		if strings.Contains(msg, `"action":"doc"`) {
			docMsg = msg
		}
	}
	if !strings.Contains(docMsg, `"url":"cdx-md://preview/doc/1"`) {
		t.Fatalf("doc message = %q", docMsg)
	}
	if m.md.declared != 0 {
		t.Fatal("NativeView declared before the document reported ready")
	}
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })
	if !m.md.docReady {
		t.Fatal("docReady not set")
	}
	snapshot := d.Snapshot()
	if hasTextContaining(snapshot, "粗体") {
		t.Fatalf("Viva Markdown fallback rendered on the success path: %v", labelValues(snapshot))
	}
	if hasTextContaining(snapshot, "基础预览") {
		t.Fatalf("fallback notice shown on the success path: %v", labelValues(snapshot))
	}
}

func TestMarkdownPreviewThemeSwitchMessagesWithoutReload(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })

	m.SetTheme("dark")
	waitPaint(t, d, func() bool { return host.view.saw(`"theme":"dark"`) })
	if _, opens := host.config(); opens != 1 {
		t.Fatalf("theme switch reopened the WebView: opens=%d", opens)
	}
	if m.md.countThemes() < 2 {
		t.Fatalf("theme messages = %d, want initial + switch", m.md.countThemes())
	}
}

func (p *mdPreview) countThemes() int {
	if p.view == nil {
		return 0
	}
	if v, ok := p.view.(*fakeMDView); ok {
		return v.count(`"action":"theme"`)
	}
	return 0
}

// The md2x document and the wrapper are both transparent by design; the Web UI
// shows the panel colour through them. The WebView cannot be transparent, so
// the host must paint the panel colour into the wrapper.
func TestMarkdownPreviewThemeMessageCarriesHostPanelBackground(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	if !host.view.saw(`"bg":"#ffffff"`) {
		t.Fatalf("hello must paint the light panel background: %v", host.view.msgs)
	}
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })
	m.SetTheme("dark")
	waitPaint(t, d, func() bool { return host.view.saw(`"bg":"#33333b"`) })
}

func TestMarkdownPreviewSourceModeHidesNativeView(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })

	m.S.SetFileViewMode("source")
	waitPaint(t, d, func() bool { return m.md.declared == 0 })
	if !hasTextContaining(d.Snapshot(), "func") && !hasTextContaining(d.Snapshot(), "粗体") {
		t.Fatalf("source view did not render: %v", labelValues(d.Snapshot()))
	}
	if host.view.saw(`"action":"clear"`) {
		t.Fatal("switching to source must not clear the document")
	}
	m.S.SetFileViewMode("preview")
	waitPaint(t, d, func() bool { return m.md.declared == 7 })
	if _, opens := host.config(); opens != 1 {
		t.Fatalf("returning to preview reopened the WebView: opens=%d", opens)
	}
}

func TestMarkdownPreviewFileSwitchInvalidatesOldGeneration(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>doc</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })
	oldGen := m.md.gen
	oldHTML := m.md.docHTML

	if err := m.S.OpenFileTab(context.Background(), "/work/other.md"); err != nil {
		t.Fatal(err)
	}
	m.mainTab = "view:/work/other.md"
	waitPaint(t, d, func() bool { return m.md.gen > oldGen })
	if !host.view.saw(`"action":"clear"`) {
		t.Fatal("switching files must clear the old document at once")
	}
	if m.md.declared != 7 {
		t.Fatal("switching files must keep the themed wrapper WebView attached instead of exposing the system default surface")
	}
	if !m.mdPreviewPrepare(&m.S.Panel.View).loading || !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("the retained WebView must be covered by themed loading while the next document loads")
	}
	// A late result from the old generation must be dropped.
	m.md.finish(m, oldGen, app.Md2xPreview{HTML: []byte("<p>old</p>")}, nil)
	if string(m.md.docHTML) == string(oldHTML) && oldHTML != nil {
		t.Fatal("late old-generation result replaced the current document")
	}
	waitPaint(t, d, func() bool { return m.md.ready && m.md.gen > oldGen })
	msg := ""
	for _, s := range host.view.msgs {
		if strings.Contains(s, `"action":"doc"`) {
			msg = s
		}
	}
	if !strings.Contains(msg, "doc/"+strconv.FormatUint(m.md.gen, 10)) {
		t.Fatalf("latest doc message = %q, want generation %d", msg, m.md.gen)
	}
}

func TestMarkdownPreviewFallsBackWhenWebViewUnavailable(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{err: errors.New("no web view engine")}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return hasTextContaining(d.Snapshot(), "系统 WebView 不可用") })
	snapshot := d.Snapshot()
	if !hasTextContaining(snapshot, "粗体") {
		t.Fatalf("fallback Markdown did not render: %v", labelValues(snapshot))
	}
	if m.md.declared != 0 {
		t.Fatal("fallback path must not declare the NativeView")
	}
}

func TestMarkdownPreviewFallsBackWhenMd2xFails(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	f.Md2xPreviewFn = func(context.Context, string, string, string) (app.Md2xPreview, error) {
		return app.Md2xPreview{}, &app.Md2xError{Code: "md2x_unavailable", Message: "未找到 md2x"}
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return hasTextContaining(d.Snapshot(), "md2x 预览不可用") })
	snapshot := d.Snapshot()
	if !hasTextContaining(snapshot, "粗体") {
		t.Fatalf("fallback Markdown did not render: %v", labelValues(snapshot))
	}
	if m.md.declared != 0 {
		t.Fatal("md2x failure must not declare the NativeView")
	}
}

func TestMarkdownPreviewSchemeServesWrapperDocAndImages(t *testing.T) {
	const html = `<img src="https://example.com/a.png"><img src="https://example.com/a.png">`
	f := md2xFake(`<!doctype html><html><body>` + html + `</body></html>`)
	var remoteCalls int
	var mu sync.Mutex
	f.RemoteImageFn = func(_ context.Context, rawURL string) (app.RemoteImage, error) {
		mu.Lock()
		remoteCalls++
		mu.Unlock()
		if rawURL != "https://example.com/a.png" {
			return app.RemoteImage{}, errors.New("unexpected URL")
		}
		return app.RemoteImage{Data: []byte("png"), Ext: ".png"}, nil
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })

	var wrapper vapp.WebResponse
	m.mdSchemeServe(vapp.WebRequest{Path: "/index.html"}, func(r vapp.WebResponse) { wrapper = r })
	if wrapper.Status != 200 || !strings.Contains(wrapper.MIME, "text/html") || wrapper.Headers["Content-Security-Policy"] != mdWrapperCSP {
		t.Fatalf("wrapper response = %+v", wrapper)
	}
	if !strings.Contains(string(wrapper.Data), "allow-same-origin") == false {
		t.Fatal("wrapper must not allow same-origin")
	}

	var doc vapp.WebResponse
	m.mdSchemeServe(vapp.WebRequest{Path: "/doc/1"}, func(r vapp.WebResponse) { doc = r })
	if doc.Status != 200 || doc.Headers["Content-Security-Policy"] != mdDocCSP {
		t.Fatalf("doc response = %+v", doc)
	}
	if strings.Contains(string(doc.Data), "https://example.com/a.png") {
		t.Fatalf("doc still references the remote image: %s", doc.Data)
	}
	token := ""
	for tok := range m.md.assets.byToken {
		token = tok
	}
	if token == "" {
		t.Fatal("no image token allocated")
	}

	serveImage := func(path string) vapp.WebResponse {
		ch := make(chan vapp.WebResponse, 1)
		m.mdSchemeServe(vapp.WebRequest{Path: path}, func(r vapp.WebResponse) { ch <- r })
		select {
		case r := <-ch:
			return r
		case <-time.After(2 * time.Second):
			t.Fatal("image response did not arrive")
			return vapp.WebResponse{}
		}
	}
	img := serveImage("/img/" + token)
	if img.Status != 200 || img.MIME != "image/png" || string(img.Data) != "png" {
		t.Fatalf("image response = %+v", img)
	}
	again := serveImage("/img/" + token)
	if again.Status != 200 {
		t.Fatalf("second image response = %+v", again)
	}
	mu.Lock()
	calls := remoteCalls
	mu.Unlock()
	if calls != 1 {
		t.Fatalf("remote image calls = %d, want 1 (cached)", calls)
	}

	unknown := serveImage("/img/deadbeef")
	if unknown.Status != 404 {
		t.Fatalf("unknown token = %+v, want 404", unknown)
	}
	var oldDoc vapp.WebResponse
	m.mdSchemeServe(vapp.WebRequest{Path: "/doc/99"}, func(r vapp.WebResponse) { oldDoc = r })
	if oldDoc.Status != 404 {
		t.Fatalf("old generation doc = %+v, want 404", oldDoc)
	}
}

// WebKit hands the scheme the path after the host without a leading slash
// ("index.html", "doc/1"). Both forms must reach the same resources.
func TestMarkdownPreviewSchemeAcceptsPathsWithoutLeadingSlash(t *testing.T) {
	const html = `<img src="https://example.com/a.png">`
	f := md2xFake(`<!doctype html><html><body>` + html + `</body></html>`)
	f.RemoteImageFn = func(_ context.Context, rawURL string) (app.RemoteImage, error) {
		return app.RemoteImage{Data: []byte("png"), Ext: ".png"}, nil
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })

	for _, path := range []string{"index.html", "/index.html", "/", ""} {
		var wrapper vapp.WebResponse
		m.mdSchemeServe(vapp.WebRequest{Path: path}, func(r vapp.WebResponse) { wrapper = r })
		if wrapper.Status != 200 || wrapper.MIME != "text/html; charset=utf-8" {
			t.Fatalf("wrapper for %q = %+v", path, wrapper)
		}
	}
	for _, path := range []string{"doc/1", "/doc/1"} {
		var doc vapp.WebResponse
		m.mdSchemeServe(vapp.WebRequest{Path: path}, func(r vapp.WebResponse) { doc = r })
		if doc.Status != 200 || doc.MIME != "text/html; charset=utf-8" {
			t.Fatalf("doc for %q = %+v", path, doc)
		}
	}
	token := ""
	for tok := range m.md.assets.byToken {
		token = tok
	}
	if token == "" {
		t.Fatal("no image token allocated")
	}
	for _, path := range []string{"img/" + token, "/img/" + token} {
		ch := make(chan vapp.WebResponse, 1)
		m.mdSchemeServe(vapp.WebRequest{Path: path}, func(r vapp.WebResponse) { ch <- r })
		select {
		case img := <-ch:
			if img.Status != 200 || img.MIME != "image/png" {
				t.Fatalf("image for %q = %+v", path, img)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("image response for %q did not arrive", path)
		}
	}
}

func TestMarkdownPreviewFallsBackWhenWrapperNeverReports(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	m.md.wrapperTimeout = 30 * time.Millisecond
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return hasTextContaining(d.Snapshot(), "系统 WebView 不可用") })
	if m.md.declared != 0 {
		t.Fatal("a wrapper that never reported must not declare the NativeView")
	}
	if !hasTextContaining(d.Snapshot(), "粗体") {
		t.Fatalf("fallback Markdown did not render: %v", labelValues(d.Snapshot()))
	}
}

func TestMarkdownPreviewLinkBridgeRevalidatesTargets(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	f.FileFn = func(_ context.Context, cwd, path string) (api.FileViewResponse, error) {
		switch path {
		case "/work/README.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 10, Text: "# 标题\n\n内容\n"}, nil
		case "/work/other.md":
			return api.FileViewResponse{OK: true, Path: path, Size: 10, Text: "# 第二篇\n\n内容\n"}, nil
		}
		return api.FileViewResponse{}, errors.New("not found")
	}
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)

	opened := ""
	m.openURL = func(raw string) error { opened = raw; return nil }
	m.mdPageMessage(`{"type":"link","nonce":"` + testMDNonce + `","href":"https://example.com/x"}`)
	if opened != "https://example.com/x" {
		t.Fatalf("external link = %q", opened)
	}
	opened = ""
	m.mdPageMessage(`{"type":"link","nonce":"` + testMDNonce + `","href":"javascript:alert(1)"}`)
	if opened != "" {
		t.Fatalf("javascript link was opened: %q", opened)
	}
	// A message with the wrong nonce is ignored even if its target is valid.
	m.mdPageMessage(`{"type":"link","nonce":"ffffffffffffffffffffffffffffffff","href":"https://example.com/y"}`)
	if opened != "" {
		t.Fatalf("wrong nonce opened a link: %q", opened)
	}
	// A workspace Markdown link switches the preview tab.
	m.mdPageMessage(`{"type":"link","nonce":"` + testMDNonce + `","href":"./other.md"}`)
	waitPaint(t, d, func() bool { return m.S.Panel.View.Path == "/work/other.md" && m.mainTab == "view:/work/other.md" })
}
