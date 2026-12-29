package web

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/yujinping/cdx/internal/kernel"
)

// handleLocalImage serves imageView paths emitted by app-server. Those paths
// are absolute file:// URIs and may sit outside the configured workspace.
func (s *Server) handleLocalImage(w http.ResponseWriter, r *http.Request) {
	p := kernel.ImagePath(r.URL.Query().Get("path"))
	if p == "" {
		fail(w, 400, "缺少图片路径")
		return
	}
	serveImageFile(w, r, kernel.NormalizePath(p, s.k.Store().Home))
}

func serveImageFile(w http.ResponseWriter, r *http.Request, p string) {
	ct, ok := kernel.ImageContentType(p)
	if !ok {
		fail(w, 415, "只支持图片文件")
		return
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		fail(w, 404, "图片不存在")
		return
	}
	if st.Size() > kernel.MaxPreviewImage {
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
