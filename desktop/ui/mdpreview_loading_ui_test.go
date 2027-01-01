package ui

import (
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
