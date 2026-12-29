package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/yujinping/cdx/internal/kernel"
)

// handleFileLinksResolve checks explicit path candidates without searching the
// workspace. Only regular files whose canonical location stays inside cwd are
// returned; unresolved candidates are omitted rather than failing the request.
func (s *Server) handleFileLinksResolve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	if err != nil {
		fail(w, http.StatusBadRequest, "无法读取请求")
		return
	}
	var req struct {
		Cwd        string                     `json:"cwd"`
		Candidates []kernel.FileLinkCandidate `json:"candidates"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	results, err := kernel.ResolveFileLinks(s.k.Store(), req.Cwd, req.Candidates)
	switch {
	case err == nil:
	case errors.Is(err, kernel.ErrNotDir):
		fail(w, http.StatusBadRequest, "目录不存在")
		return
	default:
		fail(w, http.StatusBadRequest, "候选路径无效")
		return
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}
