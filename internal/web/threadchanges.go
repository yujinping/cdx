package web

import (
	"net/http"
	"strings"
)

// handleThreadChanges 聚合整个会话的文件变更（翻页读取 thread/turns/list，只留 fileChange 条目）。
func (s *Server) handleThreadChanges(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, 400, "缺少 threadId")
		return
	}
	sendJSON(w, 200, s.k.ThreadChanges(r.Context(), threadID))
}
