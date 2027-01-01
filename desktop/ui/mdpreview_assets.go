package ui

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/yujinping/cdx/desktop/app"
)

// mdDocAssets maps the unguessable tokens placed in one document's <img src>
// attributes back to the remote URLs they stand for. Tokens are scoped to a
// document generation: a request for an old token is a 404.
type mdDocAssets struct {
	byToken map[string]string
	byURL   map[string]string
}

func newMDDocAssets() *mdDocAssets {
	return &mdDocAssets{byToken: map[string]string{}, byURL: map[string]string{}}
}

func (a *mdDocAssets) tokenFor(rawURL string) string {
	if token, ok := a.byURL[rawURL]; ok {
		return token
	}
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	token := hex.EncodeToString(buf[:])
	a.byToken[token] = rawURL
	a.byURL[rawURL] = token
	return token
}

func (a *mdDocAssets) urlFor(token string) (string, bool) {
	raw, ok := a.byToken[token]
	return raw, ok
}

// mdImage is one decoded remote image held by the resource bridge.
type mdImage struct {
	Data []byte
	MIME string
}

// mdAssetStore caches remote images for the lifetime of the window. The cache
// is keyed by the normalized source URL, so switching files, themes or widths
// never downloads the same image twice.
type mdAssetStore struct {
	mu       sync.Mutex
	cache    map[string]mdImage
	inflight map[string][]func(mdImage, error)
}

func newMDAssetStore() *mdAssetStore {
	return &mdAssetStore{cache: map[string]mdImage{}, inflight: map[string][]func(mdImage, error){}}
}

func (s *mdAssetStore) get(rawURL string) (mdImage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	img, ok := s.cache[rawURL]
	return img, ok
}

// load returns a cached image or asks the backend for it. Concurrent requests
// for the same URL share one fetch; done runs exactly once.
func (s *mdAssetStore) load(ctx context.Context, rawURL string, b app.Backend, done func(mdImage, error)) {
	if b == nil {
		done(mdImage{}, fmt.Errorf("md2x image: no backend"))
		return
	}
	s.mu.Lock()
	if img, ok := s.cache[rawURL]; ok {
		s.mu.Unlock()
		done(img, nil)
		return
	}
	if waiters, busy := s.inflight[rawURL]; busy {
		s.inflight[rawURL] = append(waiters, done)
		s.mu.Unlock()
		return
	}
	s.inflight[rawURL] = nil
	s.mu.Unlock()

	go func() {
		remote, err := b.RemoteImage(ctx, rawURL)
		var img mdImage
		if err == nil {
			mime, mimeErr := mdImageMIME(remote.Ext)
			if mimeErr != nil {
				err = mimeErr
			} else {
				img = mdImage{Data: remote.Data, MIME: mime}
			}
		}
		s.mu.Lock()
		if err == nil {
			s.cache[rawURL] = img
		}
		waiters := s.inflight[rawURL]
		delete(s.inflight, rawURL)
		s.mu.Unlock()
		done(img, err)
		for _, waiter := range waiters {
			waiter(img, err)
		}
	}()
}

func mdImageMIME(ext string) (string, error) {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png", nil
	case ".jpeg", ".jpg":
		return "image/jpeg", nil
	case ".gif":
		return "image/gif", nil
	case ".webp":
		return "image/webp", nil
	case ".bmp":
		return "image/bmp", nil
	case ".svg":
		return "image/svg+xml", nil
	default:
		return "", fmt.Errorf("md2x image: unsupported extension %q", ext)
	}
}

// rewriteMDDocument parses the md2x document and rewrites every external
// image into a bridge token on the app's own scheme. Tags, order and
// attributes the Markdown author wrote (width, height, align, tables, sub,
// br, svg) are preserved; only remote sources and active constructs change.
func rewriteMDDocument(doc []byte, assets *mdDocAssets) ([]byte, error) {
	root, err := html.Parse(bytes.NewReader(doc))
	if err != nil {
		return nil, err
	}
	rewriteMDNode(root, assets)
	var out bytes.Buffer
	if err := html.Render(&out, root); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func rewriteMDNode(n *html.Node, assets *mdDocAssets) {
	for child := n.FirstChild; child != nil; {
		next := child.NextSibling
		if child.Type == html.ElementNode && rewriteMDElement(child, assets) {
			n.RemoveChild(child)
			child = next
			continue
		}
		rewriteMDNode(child, assets)
		child = next
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Body {
		appendMDAnchorScript(n)
		appendMDScrollScript(n)
	}
	if n.Type == html.ElementNode && n.DataAtom == atom.Head {
		appendMDEmbedScrollGuard(n)
	}
}

// rewriteMDElement edits one element in place and reports whether the element
// itself must be dropped (meta refresh and base, which navigate the document).
func rewriteMDElement(n *html.Node, assets *mdDocAssets) bool {
	if n.DataAtom == atom.Base {
		return true
	}
	if n.DataAtom == atom.Meta {
		if strings.EqualFold(attrValue(n, "http-equiv"), "refresh") {
			return true
		}
	}
	removeMDAttr(n, func(name string) bool { return strings.HasPrefix(strings.ToLower(name), "on") })
	switch n.DataAtom {
	case atom.Img:
		rewriteMDImageSource(n, assets)
		removeMDAttr(n, func(name string) bool { return strings.EqualFold(name, "srcset") })
	case atom.A:
		// Raw HTML anchors have no md2x click bridge. Point them at the same
		// handler the Markdown links use so the host can validate the target.
		if href := strings.TrimSpace(attrValue(n, "href")); href != "" && attrValue(n, "data-md2x-href") == "" {
			n.Attr = append(n.Attr, html.Attribute{Key: "data-md2x-href", Val: href})
		}
	case atom.Script, atom.Link:
		for _, a := range n.Attr {
			if !strings.EqualFold(a.Key, "src") && !strings.EqualFold(a.Key, "href") {
				continue
			}
			if !mdLocalResourceURL(a.Val) {
				removeMDNamedAttr(n, a.Key)
			}
		}
	}
	return false
}

func rewriteMDImageSource(n *html.Node, assets *mdDocAssets) {
	for i := range n.Attr {
		if !strings.EqualFold(n.Attr[i].Key, "src") {
			continue
		}
		raw := strings.TrimSpace(n.Attr[i].Val)
		if raw == "" {
			removeMDNamedAttr(n, n.Attr[i].Key)
			return
		}
		if mdLocalResourceURL(raw) {
			return
		}
		lower := strings.ToLower(raw)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			parsed, err := url.Parse(raw)
			if err != nil || parsed.Host == "" {
				removeMDNamedAttr(n, n.Attr[i].Key)
				return
			}
			token := assets.tokenFor(parsed.String())
			n.Attr[i].Val = mdSchemeOrigin + mdImagePrefix + token
			return
		}
		// Relative workspace paths, file:, javascript: and unsupported data
		// types are refused: the bridge only serves remote images it fetched.
		removeMDNamedAttr(n, n.Attr[i].Key)
		return
	}
}

func mdLocalResourceURL(raw string) bool {
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "blob:") {
		return true
	}
	if strings.HasPrefix(lower, "data:") {
		rest := raw[len("data:"):]
		if i := strings.Index(rest, ","); i >= 0 {
			rest = rest[:i]
		}
		mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(rest, ";", 2)[0]))
		return strings.HasPrefix(mediaType, "image/")
	}
	return false
}

func attrValue(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func removeMDNamedAttr(n *html.Node, name string) {
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			continue
		}
		kept = append(kept, a)
	}
	n.Attr = kept
}

func removeMDAttr(n *html.Node, drop func(string) bool) {
	kept := n.Attr[:0]
	for _, a := range n.Attr {
		if drop(a.Key) {
			continue
		}
		kept = append(kept, a)
	}
	n.Attr = kept
}

func appendMDAnchorScript(body *html.Node) {
	script := &html.Node{Type: html.ElementNode, Data: "script", DataAtom: atom.Script}
	script.AppendChild(&html.Node{Type: html.TextNode, Data: strings.TrimSuffix(strings.TrimPrefix(mdAnchorScript, "<script>"), "</script>")})
	body.AppendChild(script)
}

func appendMDScrollScript(body *html.Node) {
	script := &html.Node{Type: html.ElementNode, Data: "script", DataAtom: atom.Script}
	script.AppendChild(&html.Node{Type: html.TextNode, Data: strings.TrimSuffix(strings.TrimPrefix(mdScrollScript, "<script>"), "</script>")})
	body.AppendChild(script)
}

const mdEmbedScrollGuard = "html,body{overflow:hidden!important;scrollbar-width:none!important}" +
	"html::-webkit-scrollbar,body::-webkit-scrollbar{display:none!important;width:0!important;height:0!important}"

func appendMDEmbedScrollGuard(head *html.Node) {
	style := &html.Node{
		Type: html.ElementNode,
		Data: "style",
		Attr: []html.Attribute{{Key: "data-cdx-embed-scroll"}},
	}
	style.AppendChild(&html.Node{Type: html.TextNode, Data: mdEmbedScrollGuard})
	head.AppendChild(style)
}
