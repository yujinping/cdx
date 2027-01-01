package ui

import (
	"strconv"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
)

func mdDocURL(gen uint64) string {
	return mdSchemeOrigin + mdDocPrefix + strconv.FormatUint(gen, 10)
}

func TestMarkdownPreviewKeepsLoadingUntilPainted(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })

	st := m.mdPreviewPrepare(&m.S.Panel.View)
	if !st.loading || st.web {
		t.Fatalf("before ready status = %+v, want loading without native view", st)
	}

	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	st = m.mdPreviewPrepare(&m.S.Panel.View)
	if !st.web || !st.loading {
		t.Fatalf("ready without paint status = %+v, want native view under loading", st)
	}

	doc := mdDocURL(m.md.gen)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + doc + `"}`)
	st = m.mdPreviewPrepare(&m.S.Panel.View)
	if !st.web || st.loading {
		t.Fatalf("painted status = %+v, want native view without loading", st)
	}
}

func TestMarkdownPreviewRejectsStaleAndWrongPainted(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.docReady })

	old := m.md.gen
	oldDoc := mdDocURL(old)
	m.mdPageMessage(`{"type":"painted","nonce":"ffffffffffffffffffffffffffffffff","doc":"` + oldDoc + `"}`)
	if m.md.painted {
		t.Fatal("wrong nonce painted the document")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(old+1) + `"}`)
	if m.md.painted {
		t.Fatal("painted for another generation was accepted")
	}

	m.md.begin(m, "/work", "/work/other.md", "other-generation", "light")
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + oldDoc + `"}`)
	if m.md.painted {
		t.Fatal("late painted from the old document became current")
	}
}

func TestMarkdownPreviewFallsBackWhenDocumentNeverPaints(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	m.md.wrapperTimeout = 30 * time.Millisecond
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	waitPaint(t, d, func() bool { return m.md.fallback == mdFallbackRender })
	if m.md.painted {
		t.Fatal("timed out document reported painted")
	}
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)
	if m.md.painted || m.md.fallback == "" {
		t.Fatal("late painted escaped the paint timeout fallback")
	}
}

func TestMarkdownPreviewDirectThemeSwitchDoesNotReloadLoading(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	host := &fakeMDHost{view: &fakeMDView{id: 7}}
	m.withWebHost(host, true)
	d := openDriverWithDelivery(t, m)
	showPreviewTab(t, d, "README.md")
	waitPaint(t, d, func() bool { return m.md.ready })
	m.mdPageMessage(`{"type":"hello","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"ready","nonce":"` + testMDNonce + `"}`)
	m.mdPageMessage(`{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(m.md.gen) + `"}`)

	m.SetTheme("dark")
	st := m.mdPreviewPrepare(&m.S.Panel.View)
	if !st.web || st.loading {
		t.Fatalf("theme switch status = %+v, want already-painted page", st)
	}
}

func TestMDWrapperFirstDocumentUsesHostPanelBackground(t *testing.T) {
	f := md2xFake(`<!doctype html><html><body><p>hi</p></body></html>`)
	m := openMDPreviewModel(t, f, "/work/README.md")
	m.SetTheme("dark")
	want := mdColorHex(m.panelBg())
	var wrapper vapp.WebResponse
	m.mdSchemeServe(vapp.WebRequest{Path: "/index.html"}, func(r vapp.WebResponse) { wrapper = r })
	page := string(wrapper.Data)
	if wrapper.Status != 200 || !strings.Contains(page, "--md-bg:"+want) || !strings.Contains(page, "background:var(--md-bg)") {
		t.Fatalf("wrapper first response does not use %s: status=%d page=%s", want, wrapper.Status, page)
	}
	if strings.Contains(page, "background:__MD_WRAPPER_BG__") {
		t.Fatal("wrapper background placeholder was not replaced")
	}
}

func TestMDPagePaintedRequiresNonceAndDocument(t *testing.T) {
	cases := []struct {
		name string
		text string
		ok   bool
	}{
		{"valid", `{"type":"painted","nonce":"` + testMDNonce + `","doc":"` + mdDocURL(1) + `"}`, true},
		{"missing doc", `{"type":"painted","nonce":"` + testMDNonce + `"}`, false},
		{"foreign doc", `{"type":"painted","nonce":"` + testMDNonce + `","doc":"https://example.com/x"}`, false},
		{"wrong nonce", `{"type":"painted","nonce":"ffffffffffffffffffffffffffffffff","doc":"` + mdDocURL(1) + `"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := decodeMDPageMessage(tc.text, testMDNonce); ok != tc.ok {
				t.Fatalf("decode ok = %v, want %v", ok, tc.ok)
			}
		})
	}
}
