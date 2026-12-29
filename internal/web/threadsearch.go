package web

import (
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleThreadSearch(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, http.StatusBadRequest, "缺少 threadId")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	res, err := s.k.ThreadSearch(threadID, query, limit)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	sendJSON(w, http.StatusOK, res)
}
