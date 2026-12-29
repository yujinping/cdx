package web

import (
	"encoding/json"
	"github.com/yujinping/cdx/internal/kernel"
	"io"
	"net/http"
	"path/filepath"
	"strings"
)

const (
	maxFileLinkCandidates = 200
	maxFileLinkPathBytes  = 4096
)

type fileLinkCandidate struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type fileLinkResolveRequest struct {
	Cwd        string              `json:"cwd"`
	Candidates []fileLinkCandidate `json:"candidates"`
}

type fileLinkResult struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Rel  string `json:"rel"`
}

// handleFileLinksResolve checks explicit path candidates without searching the
// workspace. Only regular files whose canonical location stays inside cwd are
// returned; unresolved candidates are omitted rather than failing the request.
func (s *Server) handleFileLinksResolve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 512<<10))
	if err != nil {
		fail(w, http.StatusBadRequest, "无法读取请求")
		return
	}
	var req fileLinkResolveRequest
	if err := json.Unmarshal(body, &req); err != nil {
		fail(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	req.Cwd = strings.TrimSpace(req.Cwd)
	if req.Cwd == "" || len(req.Candidates) > maxFileLinkCandidates {
		fail(w, http.StatusBadRequest, "候选路径无效")
		return
	}
	cwd := kernel.NormalizePath(req.Cwd, s.store.Home)
	if !kernel.IsDir(cwd) {
		fail(w, http.StatusBadRequest, "目录不存在")
		return
	}

	results := make([]fileLinkResult, 0, len(req.Candidates))
	for _, candidate := range req.Candidates {
		if candidate.ID == "" || candidate.Path == "" || len(candidate.Path) > maxFileLinkPathBytes ||
			strings.ContainsRune(candidate.Path, 0) {
			continue
		}
		abs, rel, _, err := resolveWorkspaceFile(cwd, candidate.Path)
		if err != nil {
			continue
		}
		results = append(results, fileLinkResult{
			ID:   candidate.ID,
			Path: abs,
			Rel:  filepath.ToSlash(rel),
		})
	}
	sendJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}
