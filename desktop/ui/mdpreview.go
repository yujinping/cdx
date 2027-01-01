package ui

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
)

// mdWebView is the part of app.WebView the preview uses. Tests swap in a fake
// so the lifecycle can be driven without a system web engine.
type mdWebView interface {
	ID() gfx.NativeViewID
	PostMessage(text string)
	Close()
}

// mdWebHost opens the window's one Markdown preview WebView.
type mdWebHost interface {
	Open(cfg vapp.WebViewConfig) (mdWebView, error)
}

type vivaWebHost struct{ host *vapp.WebHost }

func (v vivaWebHost) Open(cfg vapp.WebViewConfig) (mdWebView, error) {
	view, err := v.host.Open(cfg)
	if err != nil {
		return nil, err
	}
	return view, nil
}

// Fallback notices. They only appear on the degraded path.
const (
	mdFallbackWebUnavailable = "系统 WebView 不可用，正在显示基础预览"
	mdFallbackRender         = "md2x 预览不可用，正在显示基础预览"
	mdFallbackRewrite        = "md2x 输出无法安全处理，正在显示基础预览"

	// mdWrapperTimeout is how long the trusted wrapper may take to announce
	// itself before the preview falls back, so a refused request cannot leave
	// the panel blank.
	mdWrapperTimeout = 10 * time.Second
)

func mdFallbackForError(err error) string {
	var me *app.Md2xError
	if errors.As(err, &me) && me.Code == "md2x_unavailable" {
		return mdFallbackRender
	}
	return mdFallbackRender
}

// mdPreview owns the window's single Markdown preview WebView and the state
// that decides whether the current preview is a live WebView document or the
// Viva Markdown fallback.
type mdPreview struct {
	host    mdWebHost
	hostUp  bool // WebHost.OnReady has fired: Open may be called
	openErr string
	view    mdWebView
	viewID  gfx.NativeViewID

	// wrapperTimeout overrides mdWrapperTimeout in tests; zero uses the
	// package default.
	wrapperTimeout time.Duration

	store *mdAssetStore

	gen       uint64
	key       string
	path      string
	cwd       string
	theme     string
	loading   bool
	ready     bool // md2x HTML fetched, rewritten and handed to the wrapper
	docReady  bool // the document reported ready (or finished loading)
	painted   bool // the current document completed a compositor frame
	fallback  string
	docHTML   []byte
	assets    *mdDocAssets
	wrapperUp bool
	nonce     string

	// paintWatchGen identifies the generation whose paint timeout is armed.
	paintWatchGen uint64

	// declared is the NativeView the last paint declared, zero when the
	// preview area did not show the WebView this frame.
	declared gfx.NativeViewID

	// detached is set when a paint stops declaring a WebView that was showing
	// (panel closed, another tab): the next preview paint re-attaches it and
	// must cover the re-attach with the loading surface.
	detached bool
	// showing is whether the previous paint declared the WebView.
	showing bool
	// panelOpen is the right panel state of the last preview paint; toggling it
	// resizes the message column and the WebView with it.
	panelOpen     bool
	panelOpenInit bool
}

// mdPreviewStatus is what one paint of the Markdown preview area shows.
type mdPreviewStatus struct {
	web      bool
	viewID   gfx.NativeViewID
	loading  bool
	fallback string
}

// WebHost wires the window's app.WebHost into the model and returns it for
// app.Config.Web. Call it on the window thread before the window is created.
func (m *Model) WebHost() *vapp.WebHost {
	if m.md.host == nil {
		m.md.host = vivaWebHost{host: &m.webHost}
		m.webHost.OnReady = func() {
			mark := func() { m.md.hostUp = true }
			if m.D == nil || !m.D.Post(mark) {
				mark()
			}
		}
	}
	return &m.webHost
}

// withWebHost installs a custom host (tests). Passing nil goes back to the
// degraded path.
func (m *Model) withWebHost(host mdWebHost, ready bool) {
	m.md.host = host
	m.md.hostUp = ready
}

func mdDocKey(cwd, path, text string) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	return cwd + "\x00" + path + "\x00" + strconv.FormatUint(h.Sum64(), 16)
}

// mdPreviewPrepare advances the preview lifecycle for the file being painted
// and reports what the paint should show. It is safe to call every frame.
func (m *Model) mdPreviewPrepare(v *app.FileViewState) mdPreviewStatus {
	p := &m.md
	if p.host == nil {
		return mdPreviewStatus{fallback: mdFallbackWebUnavailable}
	}
	if !p.hostUp {
		return mdPreviewStatus{loading: true}
	}
	if p.openErr != "" {
		return mdPreviewStatus{fallback: mdFallbackWebUnavailable}
	}
	if p.view == nil {
		if err := p.open(m); err != nil {
			p.openErr = err.Error()
			return mdPreviewStatus{fallback: mdFallbackWebUnavailable}
		}
	}
	cwd := m.S.CurrentCwd()
	theme := m.themeName()
	key := mdDocKey(cwd, v.Path, v.Text)
	if p.key != key {
		p.begin(m, cwd, v.Path, key, theme)
	} else if p.theme != theme {
		p.theme = theme
		platform.TuneMarkdownWebView(mdColorHex(m.panelBg()), !p.painted)
		p.sendTheme(m, theme)
	}
	if p.fallback != "" {
		return mdPreviewStatus{fallback: p.fallback}
	}
	if p.showing || p.docReady {
		// Attaching or re-attaching the view to the window: the engine paints its
		// own background until the page composites a frame here, so keep the
		// placeholder up and ask the wrapper for a fresh painted signal.
		panelOpen := m.S != nil && m.S.Panel.Open
		toggled := p.panelOpenInit && panelOpen != p.panelOpen
		p.panelOpen, p.panelOpenInit = panelOpen, true
		if p.detached || toggled {
			// The view is being re-attached, or the right panel toggled and the
			// engine is resizing: its default background shows until it composites
			// a frame at the new size, so cover it and ask for a fresh painted.
			p.detached = false
			p.panelOpen = panelOpen
			p.painted = false
			platform.TuneMarkdownWebView(mdColorHex(m.panelBg()), true)
			p.sendRepaint(m)
		}
		// A document switch reuses the same themed wrapper. Keep its NativeView
		// attached and cover it with the opaque themed loading surface instead of
		// detaching and exposing WebKit's default canvas.
		return mdPreviewStatus{web: true, viewID: p.viewID, loading: !p.painted}
	}
	return mdPreviewStatus{loading: true}
}

// sendRepaint asks the wrapper to report a fresh painted frame from the current
// attachment state.
func (p *mdPreview) sendRepaint(m *Model) {
	if p.view == nil || !p.wrapperUp {
		return
	}
	p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "repaint"}))
}

func (p *mdPreview) open(m *Model) error {
	if p.store == nil {
		p.store = newMDAssetStore()
	}
	view, err := p.host.Open(vapp.WebViewConfig{
		URL:                 mdWrapperURL,
		Scheme:              &vapp.WebScheme{Name: mdSchemeName, ServeAsync: m.mdSchemeServe},
		OnMessage:           m.mdPageMessage,
		OnLoad:              m.mdPageLoad,
		OnProcessFailed:     m.mdProcessFailed,
		Navigate:            m.mdNavigate,
		NewWindow:           m.mdNewWindow,
		BridgeMainFrameOnly: true,
		Ephemeral:           true,
	})
	if err != nil {
		return err
	}
	p.view = view
	p.viewID = view.ID()
	p.watchWrapper(m, view)
	return nil
}

// watchWrapper drops a wrapper page that never announced itself. The preview
// then takes the Viva Markdown fallback instead of leaving the panel blank.
func (p *mdPreview) watchWrapper(m *Model, view mdWebView) {
	timeout := p.wrapperTimeout
	if timeout <= 0 {
		timeout = mdWrapperTimeout
	}
	ctx := m.Context()
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
		m.post(ctx, func() {
			if p.view != view || p.wrapperUp || p.fallback != "" {
				return
			}
			p.openErr = "wrapper page did not load"
			view.Close()
			p.view = nil
			p.viewID = 0
		})
	}()
}

// begin starts a new document generation. Any earlier generation's results
// are dropped when they arrive, and the old document is cleared at once so a
// stale file never shows under the new title.
func (p *mdPreview) begin(m *Model, cwd, path, key, theme string) {
	p.gen++
	p.key = key
	p.path = path
	p.cwd = cwd
	p.theme = theme
	p.loading = true
	p.ready = false
	p.docReady = false
	p.painted = false
	platform.TuneMarkdownWebView(mdColorHex(m.panelBg()), true)
	p.fallback = ""
	p.docHTML = nil
	p.assets = newMDDocAssets()
	if p.view != nil && p.wrapperUp {
		p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "clear"}))
	}
	gen := p.gen
	if m.B == nil {
		p.loading = false
		p.fallback = mdFallbackRender
		return
	}
	b := m.B
	ctx := m.Context()
	go func() {
		preview, err := b.Md2xPreview(ctx, cwd, path, theme)
		m.post(ctx, func() { p.finish(m, gen, preview, err) })
	}()
}

func (p *mdPreview) finish(m *Model, gen uint64, preview app.Md2xPreview, err error) {
	if gen != p.gen {
		return
	}
	p.loading = false
	if err != nil {
		p.fallback = mdFallbackForError(err)
		return
	}
	if len(preview.HTML) == 0 {
		p.fallback = mdFallbackRender
		return
	}
	out, rerr := rewriteMDDocument(preview.HTML, p.assets)
	if rerr != nil {
		p.fallback = mdFallbackRewrite
		return
	}
	p.docHTML = out
	p.ready = true
	p.sendDoc(m)
}

func (p *mdPreview) sendDoc(m *Model) {
	if p.view == nil || !p.wrapperUp || !p.ready || p.docHTML == nil {
		return
	}
	url := p.currentDocURL()
	p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "doc", URL: url}))
	p.watchPaint(m, p.gen)
}

func (p *mdPreview) currentDocURL() string {
	return mdSchemeOrigin + mdDocPrefix + strconv.FormatUint(p.gen, 10)
}

// watchPaint bounds how long the loading surface may remain after the current
// document was sent. A painted signal satisfies the timer; otherwise the
// existing Viva Markdown preview takes over instead of leaving the pane empty.
func (p *mdPreview) watchPaint(m *Model, gen uint64) {
	if p.paintWatchGen == gen {
		return
	}
	p.paintWatchGen = gen
	timeout := p.wrapperTimeout
	if timeout <= 0 {
		timeout = mdWrapperTimeout
	}
	ctx := m.Context()
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
		m.post(ctx, func() {
			if p.gen != gen || p.painted || p.fallback != "" {
				return
			}
			p.fallback = mdFallbackRender
		})
	}()
}

func (p *mdPreview) sendTheme(m *Model, theme string) {
	if p.view == nil || !p.wrapperUp {
		return
	}
	p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "theme", Theme: theme, BG: mdColorHex(m.panelBg())}))
}

// mdColorHex renders an opaque palette colour as the #rrggbb a stylesheet
// accepts: the wrapper paints it behind the transparent md2x document, the
// same panel colour the Web UI shows through its frame.
func mdColorHex(c gfx.Color) string {
	channel := func(v float32) uint32 {
		if v <= 0 {
			return 0
		}
		if v >= 1 {
			return 255
		}
		return uint32(v*255 + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(c.Red), channel(c.Green), channel(c.Blue))
}

// mdSchemeServe answers every request the window's Markdown WebView makes.
// It runs on the window thread; image fetches answer later from a goroutine.
func (m *Model) mdSchemeServe(req vapp.WebRequest, respond func(vapp.WebResponse)) {
	p := &m.md
	path := strings.TrimPrefix(req.Path, "/")
	switch {
	case path == "" || path == "index.html":
		respond(vapp.WebResponse{Status: 200, MIME: "text/html; charset=utf-8", Headers: mdWrapperHeaders(), Data: mdWrapperDocument(mdColorHex(m.panelBg()))})
	case strings.HasPrefix(path, mdDocPath):
		gen := strings.TrimPrefix(path, mdDocPath)
		if p.docHTML == nil || p.loading || gen != strconv.FormatUint(p.gen, 10) {
			respond(vapp.WebResponse{Status: 404, MIME: "text/plain; charset=utf-8", Data: []byte("not found")})
			return
		}
		respond(vapp.WebResponse{Status: 200, MIME: "text/html; charset=utf-8", Headers: mdDocHeaders(), Data: p.docHTML})
	case strings.HasPrefix(path, mdImagePath):
		p.serveImage(m, strings.TrimPrefix(path, mdImagePath), respond)
	default:
		respond(vapp.WebResponse{Status: 404, MIME: "text/plain; charset=utf-8", Data: []byte("not found")})
	}
}

func (p *mdPreview) serveImage(m *Model, token string, respond func(vapp.WebResponse)) {
	if p.assets == nil || p.store == nil {
		respond(vapp.WebResponse{Status: 404, MIME: "text/plain; charset=utf-8"})
		return
	}
	raw, ok := p.assets.urlFor(token)
	if !ok {
		respond(vapp.WebResponse{Status: 404, MIME: "text/plain; charset=utf-8"})
		return
	}
	p.store.load(m.Context(), raw, m.B, func(img mdImage, err error) {
		if err != nil {
			respond(vapp.WebResponse{Status: 404, MIME: "text/plain; charset=utf-8", Data: []byte("image unavailable")})
			return
		}
		respond(vapp.WebResponse{
			Status: 200,
			MIME:   img.MIME,
			Headers: map[string]string{
				"X-Content-Type-Options": "nosniff",
				"Cache-Control":          "no-store",
			},
			Data: img.Data,
		})
	})
}

// mdPageMessage handles one message from the wrapper page's viva bridge. It
// runs on the window thread.
func (m *Model) mdPageMessage(text string) {
	p := &m.md
	msg, ok := decodeMDPageMessage(text, p.nonce)
	if !ok {
		return
	}
	switch msg.Type {
	case "hello":
		p.nonce = msg.Nonce
		p.wrapperUp = true
		platform.TuneMarkdownWebView(mdColorHex(m.panelBg()), !p.painted)
		p.sendTheme(m, p.theme)
		p.sendDoc(m)
	case "ready":
		if !p.ready || !p.messageMatchesDoc(msg) {
			return
		}
		p.docReady = true
		p.sendTheme(m, p.theme)
	case "painted":
		if !p.messageMatchesDoc(msg) || !p.ready || p.fallback != "" {
			return
		}
		p.docReady = true
		p.painted = true
		platform.TuneMarkdownWebView(mdColorHex(m.panelBg()), false)
	case "height":
		// The document scrolls itself; the height is informational only.
	case "link":
		m.mdFollowLink(msg.Href)
	}
}

func (p *mdPreview) messageMatchesDoc(msg mdPageMessage) bool {
	if msg.Doc == "" {
		return msg.Type == "ready"
	}
	return msg.Doc == p.currentDocURL()
}

// mdPageLoad marks a document generation ready even if its bridge never
// reports, but the loading surface still waits for the separate painted
// signal before exposing the native view.
func (m *Model) mdPageLoad(load vapp.WebLoad) {
	if load.Phase != vapp.WebLoadFinished {
		return
	}
	p := &m.md
	if strings.HasPrefix(load.URL, mdSchemeOrigin+mdDocPrefix) {
		gen := strings.TrimPrefix(load.URL, mdSchemeOrigin+mdDocPrefix)
		if gen != strconv.FormatUint(p.gen, 10) {
			return // a late result of an older document
		}
		if load.Code == vapp.WebLoadNoError {
			p.docReady = true
		} else {
			p.fallback = mdFallbackRender
		}
		return
	}
	if load.URL == mdWrapperURL && load.Code != vapp.WebLoadNoError {
		p.openErr = load.Description
		if p.openErr == "" {
			p.openErr = "wrapper page failed to load"
		}
	}
}

// mdProcessFailed drops the dead WebView; the next paint opens a new one and
// reloads the current document. A page whose process is gone cannot draw.
func (m *Model) mdProcessFailed(vapp.WebProcessFailure) {
	p := &m.md
	if p.view != nil {
		p.view.Close()
		p.view = nil
	}
	p.viewID = 0
	p.wrapperUp = false
	p.nonce = ""
	p.docReady = false
	p.painted = false
	p.ready = false
	p.loading = false
	p.paintWatchGen = 0
	p.key = "" // force the next prepare to reload the document
}

// mdNavigate refuses every navigation except the wrapper's own documents:
// the md2x page has no way to reach the network or an arbitrary page.
func (m *Model) mdNavigate(nav vapp.WebNavigation) bool {
	return nav.URL == "about:blank" || strings.HasPrefix(nav.URL, mdSchemeOrigin+"/")
}

// mdNewWindow only lets validated external links reach the system browser.
func (m *Model) mdNewWindow(rawURL string) bool {
	return resolveMDLink(rawURL, "", nil).Kind == mdLinkExternal
}

func (m *Model) mdWorkspaceRoots() []string {
	roots := make([]string, 0, len(m.S.Workspaces)+1)
	if cwd := m.S.CurrentCwd(); cwd != "" {
		roots = append(roots, cwd)
	}
	for _, w := range m.S.Workspaces {
		if w.Path != "" {
			roots = append(roots, w.Path)
		}
	}
	return roots
}

func (m *Model) mdFollowLink(href string) {
	p := &m.md
	decision := resolveMDLink(href, p.path, m.mdWorkspaceRoots())
	switch decision.Kind {
	case mdLinkAnchor:
		if p.view != nil {
			p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "anchor", Anchor: decision.Anchor}))
		}
	case mdLinkDoc:
		if decision.Path == p.path {
			if decision.Anchor != "" && p.view != nil {
				p.view.PostMessage(encodeMDHostMessage(mdHostMessage{Action: "anchor", Anchor: decision.Anchor}))
			}
			return
		}
		m.openFile(decision.Path)
	case mdLinkExternal:
		if err := m.openExternalURL(decision.URL); err != nil {
			m.toast("打开链接失败：" + err.Error())
		}
	}
}

// openExternalURL hands a validated http/https/mailto link to the system
// browser. Tests replace Model.openURL.
func (m *Model) openExternalURL(raw string) error {
	if m.openURL != nil {
		return m.openURL(raw)
	}
	return vapp.OpenURL(raw)
}

// markdownPreviewView paints the Markdown preview area: the WebView on the
// success path, the Viva Markdown fallback with a notice when the system
// engine or md2x is unavailable.
func (m *Model) markdownPreviewView(v *app.FileViewState) {
	st := m.mdPreviewPrepare(v)
	if st.fallback != "" {
		vui.Column().FillWidth().Grow(1).Children(func() {
			vui.Row().FillWidth().PadSides(14, 16, 6, 16).Children(func() {
				vui.Text(st.fallback).Small().Color(m.muted2())
			})
			vui.Column().FillWidth().Grow(1).PadSides(14, 16, 20, 16).Children(func() {
				m.markdownFallbackView(v)
			})
		})
		return
	}
	if st.web || st.loading {
		vui.Stack().FillWidth().Grow(1).Children(func() {
			if st.web {
				m.md.declared = st.viewID
				vui.Slot().FillWidth().FillHeight().NativeView(st.viewID)
			}
			if st.loading {
				m.mdLoadingPlaceholder()
			}
		})
	}
}

// mdLoadingPlaceholder is the opaque, theme-adaptive surface painted above the
// system WebView until the trusted wrapper reports a real painted frame.
func (m *Model) mdLoadingPlaceholder() {
	colors := m.filePreviewColors()
	vui.Column().FillWidth().FillHeight().Background(colors.panel).Center().Children(func() {
		vui.Row().Items(vui.Center).Gap(8).Children(func() {
			vui.Spinner()
			vui.Text("正在加载预览…").Small().Color(m.muted2())
		})
	})
}

func mdWrapperHeaders() map[string]string {
	return map[string]string{
		"Content-Security-Policy":     mdWrapperCSP,
		"X-Content-Type-Options":      "nosniff",
		"Referrer-Policy":             "no-referrer",
		"Cache-Control":               "no-store",
		"Access-Control-Allow-Origin": "",
	}
}

func mdDocHeaders() map[string]string {
	return map[string]string{
		"Content-Security-Policy":     mdDocCSP,
		"X-Content-Type-Options":      "nosniff",
		"Referrer-Policy":             "no-referrer",
		"Cache-Control":               "no-store",
		"Access-Control-Allow-Origin": "",
	}
}
