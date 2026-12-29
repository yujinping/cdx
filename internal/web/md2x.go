package web

import (
	"net/http"
	"strconv"

	"github.com/yujinping/cdx/internal/kernel"
)

// md2xStatus maps kernel error codes to HTTP statuses.
var md2xStatus = map[string]int{
	"bad_request":      http.StatusBadRequest,
	"not_found":        http.StatusNotFound,
	"too_large":        http.StatusRequestEntityTooLarge,
	"md2x_unavailable": http.StatusServiceUnavailable,
	"timeout":          http.StatusGatewayTimeout,
	"render_failed":    http.StatusInternalServerError,
}

// handleMd2xPreview renders one workspace Markdown file through md2x --embed.
// Success is text/html with a frame-friendly CSP; every failure is JSON with a
// machine-readable code so the front end can silently fall back.
func (s *Server) handleMd2xPreview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	res, err := s.k.Md2xPreview(r.Context(), s.k.Store(), q.Get("cwd"), q.Get("path"), q.Get("theme"))
	if err != nil {
		code := kernel.ErrorCode(err)
		status := md2xStatus[code]
		if status == 0 {
			status = http.StatusInternalServerError
		}
		failCode(w, status, code, err.Error())
		return
	}
	sendMd2xHTML(w, res.HTML, res.Meta)
}

func failCode(w http.ResponseWriter, status int, code, message string) {
	sendJSON(w, status, map[string]any{
		"ok":    false,
		"error": map[string]any{"message": message, "code": code},
	})
}

func sendMd2xHTML(w http.ResponseWriter, html []byte, meta kernel.Md2xMeta) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", kernel.Md2xFrameCSP)
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Md2x-Version", meta.Version)
	h.Set("X-Md2x-Warnings", strconv.Itoa(len(meta.Warnings)))
	if meta.SHA256 != "" {
		h.Set("ETag", `"`+meta.SHA256+`"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(html)
}
