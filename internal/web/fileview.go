package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// maxFileViewBytes caps the right-pane text preview; larger files belong in an
// external editor rather than in a 900px column.
const maxFileViewBytes = 2 << 20

// handleFileView serves the text of a workspace file for the right-pane viewer.
// Paths may be absolute (as the file tree sends them) or relative to cwd, and
// must resolve inside cwd.
func (s *Server) handleFileView(w http.ResponseWriter, r *http.Request) {
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd == "" {
		cwd = s.store.DefaultCWD
	}
	cwd = NormalizePath(cwd, s.store.Home)
	if !isDir(cwd) {
		fail(w, 400, "目录不存在")
		return
	}

	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" || strings.ContainsRune(raw, 0) {
		fail(w, 400, "缺少文件路径")
		return
	}
	abs := raw
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(cwd, filepath.FromSlash(raw))
	}
	abs = filepath.Clean(abs)
	// cwd 已被 NormalizePath 解析过符号链接（macOS 的 /var → /private/var），
	// 目标路径也要解析，否则同一棵树里的文件会被误判为「工作区外」。
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		fail(w, 400, "只能查看工作区内的文件")
		return
	}

	st, err := os.Stat(abs)
	if err != nil || !st.Mode().IsRegular() {
		fail(w, 404, "文件不存在")
		return
	}
	if st.Size() > maxFileViewBytes {
		fail(w, 413, "文件超过 2MB，请用编辑器打开")
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		fail(w, 500, "读取文件失败："+err.Error())
		return
	}
	if hasBinaryContent(data) {
		fail(w, 415, "二进制文件无法预览")
		return
	}

	sendJSON(w, 200, map[string]any{
		"ok":   true,
		"path": filepath.ToSlash(rel),
		"size": st.Size(),
		"text": string(data),
	})
}

func hasBinaryContent(data []byte) bool {
	limit := len(data)
	if limit > 8000 {
		limit = 8000
	}
	for i := 0; i < limit; i++ {
		if data[i] == 0 {
			return true
		}
	}
	return false
}
