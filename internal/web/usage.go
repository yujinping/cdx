package web

import (
	"net/http"
	"strings"
)

func (s *Server) handleThreadUsage(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, 400, "缺少 threadId")
		return
	}
	usage := s.k.ThreadUsage(threadID)
	sendJSON(w, 200, map[string]any{"ok": true, "usage": usage})
}
