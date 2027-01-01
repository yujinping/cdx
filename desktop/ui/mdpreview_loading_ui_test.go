package ui

import (
	"context"
	"testing"

	vapp "github.com/vivaui/viva/app"
)

func TestMarkdownPreviewKeepsThemedPlaceholderVisibleUntilPainted(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })

	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("loading placeholder is missing before the wrapper reports ready")
	}
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.declared == 7 })
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("the WebView became visible before its first paint")
	}

	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("loading placeholder stayed above the painted document")
	}
}

func TestMarkdownPreviewFileSwitchShowsLoadingUntilTheNewFrameIsPainted(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>doc</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })

	oldGen := m.md.gen
	if err := m.S.OpenFileTab(context.Background(), "/work/other.md"); err != nil {
		t.Fatal(err)
	}
	m.mainTab = "view:/work/other.md"
	waitPaint(t, d, func() bool { return m.md.gen > oldGen })
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("switching Markdown must show loading immediately instead of an empty surface")
	}
	if !m.mdPreviewPrepare(&m.S.Panel.View).loading {
		t.Fatal("new document became ready before loading was visible")
	}

	waitPaint(t, d, func() bool { return m.md.ready && m.md.gen > oldGen })
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return m.md.docReady })
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("load/ready alone removed loading before the new frame was painted")
	}

	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("loading stayed after the new Markdown frame was painted")
	}
}

func TestMarkdownPreviewRapidFileSwitchKeepsLoadingAndDropsOldPaint(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>doc</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })

	if err := m.S.OpenFileTab(context.Background(), "/work/other.md"); err != nil {
		t.Fatal(err)
	}
	m.mainTab = "view:/work/other.md"
	waitPaint(t, d, func() bool { return m.md.key != "" && m.md.path == "/work/other.md" })
	oldGen := m.md.gen

	if err := m.S.OpenFileTab(context.Background(), "/work/README.md"); err != nil {
		t.Fatal(err)
	}
	m.mainTab = "view:/work/README.md"
	waitPaint(t, d, func() bool { return m.md.gen > oldGen })
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("rapid switch dropped loading between document generations")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(oldGen) + `"}`)
	if !m.mdPreviewPrepare(&m.S.Panel.View).loading {
		t.Fatal("an old generation's painted frame exposed content during the newer load")
	}

	waitPaint(t, d, func() bool { return m.md.ready && m.md.gen > oldGen })
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	if !m.md.painted || !m.md.docReady {
		t.Fatalf("final painted message was rejected: gen=%d docReady=%v painted=%v ready=%v fallback=%q", m.md.gen, m.md.docReady, m.md.painted, m.md.ready, m.md.fallback)
	}
	if status := m.mdPreviewPrepare(&m.S.Panel.View); status.loading {
		// Returning to an already-open preview re-attaches the native view, so the
		// host asks for one fresh painted frame before lifting its loading surface.
		m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	}
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("rapid switch kept loading after the final document painted")
	}
}

// 等待期间显示转圈而不是几根静态骨架条：占位文字左边应当有一个 16px 的
// 加载指示器（Viva Spinner 的辐条是三角形图元）。
func TestMarkdownPreviewLoadingPlaceholderShowsSpinner(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })

	snap := d.Snapshot()
	label, ok := paintedTextContaining(snap, "正在加载预览…")
	if !ok {
		t.Fatalf("loading placeholder label is missing: %v", textValues(snap))
	}
	spokes := 0
	for _, p := range snap.Primitives {
		if p.Kind != vapp.TrianglePrimitive {
			continue
		}
		minX, maxX := p.Points[0].X, p.Points[0].X
		minY, maxY := p.Points[0].Y, p.Points[0].Y
		for _, pt := range p.Points[1:] {
			minX, maxX = min(minX, pt.X), max(maxX, pt.X)
			minY, maxY = min(minY, pt.Y), max(maxY, pt.Y)
		}
		if maxX-minX > 18 || maxY-minY > 18 {
			continue
		}
		if maxX > label.Bounds.X || minX < label.Bounds.X-40 {
			continue
		}
		if minY < label.Bounds.Y-24 || maxY > label.Bounds.Y+label.Bounds.Height+24 {
			continue
		}
		spokes++
	}
	if spokes == 0 {
		t.Fatal("loading placeholder paints no spinner beside its label")
	}
}

// 右栏收起再打开（或切走再切回预览）时 webview 会重新挂到窗口上：引擎在合成
// 第一帧前会露出自己的默认底色，所以占位必须重新盖住并等一次新的 painted。
func TestMarkdownPreviewCoversTheViewWhenItIsReattached(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	view := &fakeMDView{id: 7}
	m.withWebHost(&fakeMDHost{view: view}, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })

	// 切回会话标签（预览标签在会话区 tab 里）：两帧之后 page() 才能确认这一帧
	// 没有再次声明 webview。
	previewTab := m.mainTab
	m.mainTab = ""
	for i := 0; i < 2; i++ {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	m.mainTab = previewTab
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("re-attached WebView must be covered by the loading surface again")
	}
	if !view.saw("repaint") {
		t.Fatal("re-attach must ask the wrapper for a fresh painted signal")
	}
	if !m.mdPreviewPrepare(&m.S.Panel.View).loading {
		t.Fatal("loading must stay until the fresh painted signal arrives")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("placeholder must lift after the fresh painted signal")
	}
}

func TestMarkdownPreviewCoversTheWebViewWhileTheRightPanelResizesIt(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	view := &fakeMDView{id: 7}
	m.withWebHost(&fakeMDHost{view: view}, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })

	m.S.Panel.Open = false
	waitPaint(t, d, func() bool { return m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if m.md.declared != 7 {
		t.Fatal("right-panel resize detached the themed wrapper instead of covering it")
	}
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("right-panel resize did not show the themed loading surface")
	}
	if !view.saw("repaint") {
		t.Fatal("right-panel resize did not request a fresh painted frame")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })

	repaints := view.count("repaint")
	m.S.Panel.Open = true
	waitPaint(t, d, func() bool { return m.mdPreviewPrepare(&m.S.Panel.View).loading })
	if !hasText(d.Snapshot(), "正在加载预览…") {
		t.Fatal("opening the right panel did not re-cover the resized WebView")
	}
	if view.count("repaint") <= repaints {
		t.Fatal("opening the right panel did not request a fresh painted frame")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	waitPaint(t, d, func() bool { return !m.mdPreviewPrepare(&m.S.Panel.View).loading })
}
