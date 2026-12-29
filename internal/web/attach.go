package web

import (
	"github.com/yujinping/cdx/internal/kernel"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// Upper bound for images the browser may preview (/api/image).
const maxPreviewImage = 20 << 20 // 20 MB

// imageContentTypes must stay in sync with IMAGE_EXTS in public/app.js: any
// extension the file tree treats as an image has to be servable here, or the
// right pane shows "图片无法预览" on a 415.
var imageContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".avif": "image/avif",
}

func imageContentType(name string) (string, bool) {
	ct, ok := imageContentTypes[strings.ToLower(filepath.Ext(name))]
	return ct, ok
}

// handleLocalImage serves imageView paths emitted by app-server. Those paths
// are absolute file:// URIs and may sit outside the configured workspace.
func (s *Server) handleLocalImage(w http.ResponseWriter, r *http.Request) {
	p := imagePath(r.URL.Query().Get("path"))
	if p == "" {
		fail(w, 400, "缺少图片路径")
		return
	}
	serveImageFile(w, r, kernel.NormalizePath(p, s.store.Home))
}

func imagePath(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
			s = u.Path
			if u.Host != "" && u.Host != "localhost" {
				s = "//" + u.Host + s
			}
			// Windows file URLs look like file:///C:/... after parsing.
			if len(s) > 2 && s[0] == '/' && s[2] == ':' {
				s = s[1:]
			}
		}
	}
	return s
}

func serveImageFile(w http.ResponseWriter, r *http.Request, p string) {
	ct, ok := imageContentType(p)
	if !ok {
		fail(w, 415, "只支持图片文件")
		return
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		fail(w, 404, "图片不存在")
		return
	}
	if st.Size() > maxPreviewImage {
		fail(w, 413, "图片超过 20MB")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		fail(w, 404, "图片不存在")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// SVG is an executable document. In <img> the browser never runs its
	// scripts, but a direct visit to /api/image?path=x.svg would execute them
	// on the cdx origin; sandbox (no allow-scripts) closes that path without
	// affecting image rendering.
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, max-age=60")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}
