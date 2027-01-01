package ui

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
)

// The Markdown preview is an untrusted document hosted inside the window's
// one system WebView. The WebView's main document is a trusted wrapper served
// from the app's own scheme; the md2x output lives in a sandboxed iframe
// without allow-same-origin, exactly like the Web UI's preview frame.

const (
	mdSchemeName   = "cdx-md"
	mdSchemeOrigin = "cdx-md://preview"
	mdWrapperURL   = mdSchemeOrigin + "/index.html"
	mdDocPrefix    = "/doc/"
	mdImagePrefix  = "/img/"

	// Requests arrive as paths after the host, and WebKit omits the leading
	// slash ("index.html", "doc/1"), so routing matches these forms.
	mdDocPath   = "doc/"
	mdImagePath = "img/"
)

// mdWrapperCSP is the policy of the trusted wrapper page: it may only frame
// the app's own document scheme, and it cannot reach the network itself.
const mdWrapperCSP = "default-src 'none'; frame-src cdx-md:; style-src 'unsafe-inline'; " +
	"script-src 'unsafe-inline'; img-src data:; connect-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

// mdDocCSP is the policy of the embedded md2x document. It mirrors the Web's
// Md2xFrameCSP except that images may only come from data:, blob: and the
// app's own resource scheme: external http/https images are rewritten to
// bridge tokens before the document is loaded, so the WebView never makes a
// remote request on the document's behalf.
const mdDocCSP = "default-src 'none'; img-src data: blob: cdx-md:; " +
	"style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval' blob:; " +
	"font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'"

// mdWrapperHTML is the fixed trusted wrapper. The nonce lives only in this
// script's closure and is announced through the viva bridge; the sandboxed
// document can neither read it nor the wrapper's DOM.
const mdWrapperBGPlaceholder = "__MD_WRAPPER_BG__"

const mdWrapperHTML = `<!doctype html>
<html data-loading="1" style="--md-bg:__MD_WRAPPER_BG__"><head><meta charset="utf-8"><title>Markdown 预览</title>
<style>
html{background:var(--md-bg);overflow:hidden;color-scheme:light}
html[data-theme="dark"]{color-scheme:dark}
body{margin:0;height:100%;overflow:hidden;background:var(--md-bg)}
#scroll{position:absolute;inset:0;overflow:hidden}
iframe{display:block;width:100%;height:100%;border:0;background:transparent}
#loading{position:fixed;inset:0;z-index:2;display:flex;align-items:center;justify-content:center;gap:8px;background:var(--md-bg);color:#71717a;font:13px -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
html[data-theme="dark"] #loading{color:#c9c9cf}
html[data-loading="0"] #loading{display:none}
.spinner{box-sizing:border-box;width:16px;height:16px;border:2px solid currentColor;border-top-color:transparent;border-radius:50%;opacity:.8;animation:md-spin .8s linear infinite}
@keyframes md-spin{to{transform:rotate(360deg)}}
@media (prefers-reduced-motion:reduce){.spinner{animation-duration:1.6s}}
</style>
</head><body>
<div id="scroll"></div>
<div id="loading" role="status" aria-live="polite"><span class="spinner" aria-hidden="true"></span><span>正在加载预览…</span></div>
<script>
(function () {
  var loading = document.getElementById('loading');
  var scroller = document.getElementById('scroll');
  var frame = null;
  var currentDoc = '', loadedDoc = '', readyDoc = '', announcedDoc = '', paintedDoc = '';
  var scrollY = 0, contentHeight = 0;
  function paint(color) {
    if (typeof color !== 'string' || !/^#[0-9a-fA-F]{6}$/.test(color)) return;
    document.documentElement.style.setProperty('--md-bg', color);
    document.documentElement.style.background = color;
    document.body.style.background = color;
  }
  function showLoading() {
    document.documentElement.dataset.loading = '1';
    if (frame) {
      frame.setAttribute('aria-hidden', 'true');
      frame.style.pointerEvents = 'none';
      frame.style.height = '100%';
    }
  }
  function hideLoading() {
    document.documentElement.dataset.loading = '0';
    if (frame) {
      frame.removeAttribute('aria-hidden');
      frame.style.pointerEvents = '';
    }
  }
  function removeFrame() {
    if (!frame) return;
    frame.remove();
    frame = null;
    contentHeight = 0;
    setScrollOffset(0);
  }
  function setScrollOffset(pixels) {
    var max = Math.max(0, contentHeight - scroller.clientHeight);
    scrollY = Math.max(0, Math.min(max, Number(pixels) || 0));
    if (frame) frame.style.transform = 'translate3d(0,-' + scrollY + 'px,0)';
  }
  function loadDoc(doc) {
    showLoading();
    currentDoc = '';
    removeFrame();
    currentDoc = doc;
    loadedDoc = readyDoc = announcedDoc = paintedDoc = '';
    var next = document.createElement('iframe');
    next.id = 'doc';
    next.setAttribute('sandbox', 'allow-scripts allow-popups allow-popups-to-escape-sandbox');
    next.setAttribute('referrerpolicy', 'no-referrer');
    next.setAttribute('scrolling', 'no');
    next.title = 'Markdown 预览';
    next.setAttribute('aria-hidden', 'true');
    next.style.pointerEvents = 'none';
    next.style.transform = 'translate3d(0,0,0)';
    next.addEventListener('load', function () {
      if (currentDoc !== doc) return;
      loadedDoc = doc;
      announceReady();
    });
    scroller.appendChild(next);
    frame = next;
    next.src = doc;
  }
  var nonce = '';
  try {
    var bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    for (var i = 0; i < bytes.length; i++) nonce += ('0' + bytes[i].toString(16)).slice(-2);
  } catch (e) { return; }
  function post(msg) {
    msg.nonce = nonce;
    try { window.viva.postMessage(JSON.stringify(msg)); } catch (e) {}
  }
  function schedulePainted(doc) {
    if (!doc) return;
    function afterPaint() {
      if (currentDoc !== doc || paintedDoc === doc) return;
      hideLoading();
      paintedDoc = doc;
      post({ type: 'painted', doc: doc });
    }
    if (typeof window.requestAnimationFrame === 'function') {
      window.requestAnimationFrame(function () {
        window.requestAnimationFrame(afterPaint);
      });
    } else {
      window.setTimeout(afterPaint, 32);
    }
  }
  function announceReady() {
    if (!currentDoc || loadedDoc !== currentDoc || readyDoc !== currentDoc || announcedDoc === currentDoc) return;
    announcedDoc = currentDoc;
    post({ type: 'ready', doc: currentDoc });
    schedulePainted(currentDoc);
  }
  post({ type: 'hello' });
  window.addEventListener('message', function (e) {
    if (!frame || e.source !== frame.contentWindow) return;
    var d = e.data;
    if (!d || typeof d !== 'object') return;
    if (d.type === 'md2x:ready') { readyDoc = currentDoc; announceReady(); return; }
    if (d.type === 'md2x:scroll') {
      var delta = Number(d.deltaY);
      if (isFinite(delta)) setScrollOffset(scrollY + delta);
      return;
    }
    if (d.type === 'md2x:scrollTo') {
      var top = Number(d.top);
      if (isFinite(top)) setScrollOffset(top);
      return;
    }
    if (d.type === 'md2x:height') {
      var h = Number(d.height);
      if (!isFinite(h) || h < 0 || h > 200000) return;
      // 与 Web 版一致：iframe 撑到文档高度，滚动交给外层（wrapper）文档。
      contentHeight = h;
      if (currentDoc) frame.style.height = h + 'px';
      setScrollOffset(scrollY);
      post({ type: 'height', height: h });
      return;
    }
    if (d.type === 'md2x:link') {
      if (typeof d.href !== 'string' || d.href.length === 0 || d.href.length > 2048) return;
      post({ type: 'link', href: d.href });
    }
  });
  window.addEventListener('wheel', function (e) {
    if (e.ctrlKey || !e.deltaY) return;
    var scale = e.deltaMode === 1 ? 16 : (e.deltaMode === 2 ? window.innerHeight : 1);
    setScrollOffset(scrollY + e.deltaY * scale);
    e.preventDefault();
  }, { passive: false });
  window.viva.onmessage = function (e) {
    var m;
    try { m = JSON.parse(e.data); } catch (err) { return; }
    if (!m || typeof m !== 'object' || m.type !== 'md2x:host') return;
    if (m.action === 'doc' && typeof m.url === 'string' && m.url.indexOf('cdx-md://preview/doc/') === 0) {
      loadDoc(m.url);
      return;
    }
    if (m.action === 'clear') {
      showLoading();
      currentDoc = loadedDoc = readyDoc = announcedDoc = paintedDoc = '';
      removeFrame();
      return;
    }
    if (m.action === 'theme' && (m.theme === 'light' || m.theme === 'dark')) {
      document.documentElement.dataset.theme = m.theme;
      paint(m.bg);
      try { frame.contentWindow.postMessage({ type: 'md2x:theme', theme: m.theme }, '*'); } catch (err) {}
      return;
    }
    if (m.action === 'repaint') {
      // The host attached the view to the window again: report a fresh painted
      // frame from that state so the loading surface only lifts on real pixels.
      paintedDoc = '';
      schedulePainted(currentDoc);
      return;
    }
    if (m.action === 'anchor' && typeof m.anchor === 'string' && m.anchor) {
      try { frame.contentWindow.postMessage({ type: 'md2x:anchor', anchor: m.anchor }, '*'); } catch (err) {}
    }
  };
})();
</script>
</body></html>
`

// mdWrapperDocument serves the trusted wrapper with the host panel colour
// already painted by its first style rule. This closes the transparent/white
// gap before the first host theme message can arrive.
func mdWrapperDocument(background string) []byte {
	if !isMDHexColor(background) {
		background = "#ffffff"
	}
	return []byte(strings.Replace(mdWrapperHTML, mdWrapperBGPlaceholder, background, 1))
}

func isMDHexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for i := 1; i < len(value); i++ {
		c := value[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// mdAnchorScript lets the document scroll its own anchors. md2x's link bridge
// consumes anchor clicks to report them upward, so the document needs a small
// listener that scrolls once the host validated the anchor.
const mdAnchorScript = `<script>(function(){window.addEventListener('message',function(e){var d=e.data;if(!d||d.type!=='md2x:anchor'||typeof d.anchor!=='string')return;var el=null;try{el=document.getElementById(d.anchor);if(!el){var a=document.getElementsByName(d.anchor);if(a.length)el=a[0];}}catch(err){}if(el){var top=0;try{top=el.getBoundingClientRect().top}catch(err){}parent.postMessage({type:'md2x:scrollTo',top:top},'*');}});})();</script>`

const mdScrollScript = `<script>(function(){
function editable(t){return !!t&&(t.isContentEditable||t.tagName==='INPUT'||t.tagName==='TEXTAREA'||t.tagName==='SELECT');}
window.addEventListener('wheel',function(e){
if(e.ctrlKey||!e.deltaY||(e.deltaX&&Math.abs(e.deltaX)>=Math.abs(e.deltaY)))return;
for(var n=e.target;n&&n.nodeType===1&&n!==document.documentElement;n=n.parentElement){var s=getComputedStyle(n);if((s.overflowY==='auto'||s.overflowY==='scroll')&&n.scrollHeight>n.clientHeight+1)return;}
var scale=e.deltaMode===1?16:(e.deltaMode===2?window.innerHeight:1);
parent.postMessage({type:'md2x:scroll',deltaY:e.deltaY*scale},'*');e.preventDefault();
},{passive:false});
window.addEventListener('keydown',function(e){
if(editable(e.target)||e.altKey||e.ctrlKey||e.metaKey)return;var y=null;
if(e.key==='PageDown'||(e.key===' '&&!e.shiftKey))y=window.innerHeight*0.9;
else if(e.key==='PageUp'||(e.key===' '&&e.shiftKey))y=-window.innerHeight*0.9;
else if(e.key==='Home')y=-1e9;else if(e.key==='End')y=1e9;
if(y!==null){parent.postMessage({type:'md2x:scroll',deltaY:y},'*');e.preventDefault();}
},false);})();</script>`

// mdHostMessage is what the native side posts into the wrapper through the
// viva bridge (window.viva.onmessage).
type mdHostMessage struct {
	Type   string `json:"type"`
	Action string `json:"action"`
	URL    string `json:"url,omitempty"`
	Theme  string `json:"theme,omitempty"`
	BG     string `json:"bg,omitempty"`
	Anchor string `json:"anchor,omitempty"`
}

func encodeMDHostMessage(msg mdHostMessage) string {
	msg.Type = "md2x:host"
	b, _ := json.Marshal(msg)
	return string(b)
}

func (m mdHostMessage) String() string { return encodeMDHostMessage(m) }

// mdPageMessage is one message the trusted wrapper page posts to the native
// side. Every field is validated again before it is used.
type mdPageMessage struct {
	Nonce  string  `json:"nonce"`
	Type   string  `json:"type"`
	Doc    string  `json:"doc"`
	Href   string  `json:"href"`
	Height float64 `json:"height"`
}

const maxMDPageMessageBytes = 8 << 10

// decodeMDPageMessage validates one bridge message. Hello is the only message
// allowed before a nonce exists; every other message must carry the exact
// nonce the wrapper announced and have a known, bounded shape.
func decodeMDPageMessage(text, nonce string) (mdPageMessage, bool) {
	if len(text) == 0 || len(text) > maxMDPageMessageBytes {
		return mdPageMessage{}, false
	}
	var msg mdPageMessage
	if err := json.Unmarshal([]byte(text), &msg); err != nil {
		return mdPageMessage{}, false
	}
	switch msg.Type {
	case "hello":
		// A wrapper page announces itself once; a second hello must not
		// replace the nonce of an already-bound session.
		if nonce != "" || !isMDNonce(msg.Nonce) {
			return mdPageMessage{}, false
		}
		return msg, true
	case "ready", "painted", "height", "link":
		if msg.Nonce == "" || nonce == "" || msg.Nonce != nonce {
			return mdPageMessage{}, false
		}
	default:
		return mdPageMessage{}, false
	}
	switch msg.Type {
	case "painted":
		if !isMDDocumentURL(msg.Doc) {
			return mdPageMessage{}, false
		}
	case "ready":
		if msg.Doc != "" && !isMDDocumentURL(msg.Doc) {
			return mdPageMessage{}, false
		}
	case "link":
		if msg.Href == "" || len(msg.Href) > 2048 || containsMDControl(msg.Href) {
			return mdPageMessage{}, false
		}
	case "height":
		if math.IsNaN(msg.Height) || math.IsInf(msg.Height, 0) || msg.Height < 0 || msg.Height > 200000 {
			return mdPageMessage{}, false
		}
	}
	return msg, true
}

func isMDDocumentURL(value string) bool {
	prefix := mdSchemeOrigin + mdDocPrefix
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	gen := strings.TrimPrefix(value, prefix)
	if gen == "" {
		return false
	}
	for i := 0; i < len(gen); i++ {
		if gen[i] < '0' || gen[i] > '9' {
			return false
		}
	}
	return true
}

func isMDNonce(value string) bool {
	if len(value) < 16 || len(value) > 64 {
		return false
	}
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

func containsMDControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// mdLinkKind classifies a link from the preview document.
const (
	mdLinkNone     = ""
	mdLinkAnchor   = "anchor"
	mdLinkDoc      = "doc"
	mdLinkExternal = "external"
)

// mdLinkDecision is the outcome of resolving one href from the document: a
// workspace Markdown file, an in-document anchor, an external URL opened in
// the system browser, or a refusal.
type mdLinkDecision struct {
	Kind   string
	Path   string // workspace file for mdLinkDoc
	URL    string // external URL for mdLinkExternal
	Anchor string
}

var mdDocExtensions = map[string]bool{"md": true, "markdown": true, "mdx": true, "dbml": true}

// resolveMDLink mirrors the Web UI's md2xLinkTarget, then adds the only
// external targets Desktop allows. Paths are always recomputed from the
// current document's path and the workspace roots: an href that claims to be
// an already-authorized absolute path is checked like any other.
func resolveMDLink(href, fromPath string, roots []string) mdLinkDecision {
	raw := strings.TrimSpace(href)
	if raw == "" {
		return mdLinkDecision{}
	}
	if strings.HasPrefix(raw, "#") {
		anchor := raw[1:]
		if anchor == "" {
			return mdLinkDecision{}
		}
		return mdLinkDecision{Kind: mdLinkAnchor, Anchor: anchor}
	}
	if strings.HasPrefix(raw, "//") {
		return mdLinkDecision{}
	}
	if scheme, rest, ok := splitMDScheme(raw); ok {
		lower := strings.ToLower(scheme)
		if lower == "http" || lower == "https" || lower == "mailto" {
			if isValidMDExternalURL(lower, rest) {
				return mdLinkDecision{Kind: mdLinkExternal, URL: raw}
			}
		}
		return mdLinkDecision{}
	}
	if decoded, err := url.PathUnescape(raw); err == nil {
		raw = decoded
	}
	pathPart, anchor := raw, ""
	if i := strings.Index(raw, "#"); i >= 0 {
		pathPart, anchor = raw[:i], raw[i+1:]
	}
	if pathPart == "" {
		return mdLinkDecision{}
	}
	ext := ""
	if dot := strings.LastIndex(pathPart, "."); dot >= 0 {
		ext = strings.ToLower(pathPart[dot+1:])
	}
	if !mdDocExtensions[ext] {
		return mdLinkDecision{}
	}
	baseDir := ""
	if i := strings.LastIndex(fromPath, "/"); i > 0 {
		baseDir = fromPath[:i]
	} else if i == 0 {
		baseDir = ""
	}
	var abs string
	if strings.HasPrefix(pathPart, "/") {
		abs = normalizeMDPath(pathPart)
	} else {
		abs = normalizeMDPath(baseDir + "/" + pathPart)
	}
	if !mdInsideRoots(abs, roots) {
		return mdLinkDecision{}
	}
	return mdLinkDecision{Kind: mdLinkDoc, Path: abs, Anchor: anchor}
}

// splitMDScheme reports the scheme and the text after "://" (or after ":" for
// opaque schemes like mailto:) when raw starts with a URL scheme.
func splitMDScheme(raw string) (scheme, rest string, ok bool) {
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			continue
		case i > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.'):
			continue
		case c == ':':
			if i == 0 {
				return "", "", false
			}
			return raw[:i], raw[i+1:], true
		default:
			return "", "", false
		}
	}
	return "", "", false
}

func isValidMDExternalURL(scheme, rest string) bool {
	if containsMDControl(rest) {
		return false
	}
	switch scheme {
	case "mailto":
		return rest != ""
	case "http", "https":
		u, err := url.Parse(scheme + ":" + rest)
		return err == nil && u.Hostname() != ""
	}
	return false
}

func normalizeMDPath(p string) string {
	parts := make([]string, 0, 8)
	for _, seg := range strings.Split(p, "/") {
		switch seg {
		case "", ".":
		case "..":
			if len(parts) > 0 {
				parts = parts[:len(parts)-1]
			}
		default:
			parts = append(parts, seg)
		}
	}
	return "/" + strings.Join(parts, "/")
}

func mdInsideRoots(abs string, roots []string) bool {
	for _, root := range roots {
		r := normalizeMDPath(root)
		if r == "/" || abs == r || strings.HasPrefix(abs, r+"/") {
			return true
		}
	}
	return false
}
