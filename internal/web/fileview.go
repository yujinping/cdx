package web

import (
	"errors"
	"net/http"

	"github.com/yujinping/cdx/internal/kernel"
)

// handleFileView serves the text of a workspace file for the right-pane viewer.
// Paths may be absolute (as the file tree sends them) or relative to cwd, and
// must resolve inside cwd.
func (s *Server) handleFileView(w http.ResponseWriter, r *http.Request) {
	view, err := kernel.ReadFileView(s.k.Store(), r.URL.Query().Get("cwd"), r.URL.Query().Get("path"))
	switch {
	case err == nil:
	case errors.Is(err, kernel.ErrNotDir):
		fail(w, 400, "目录不存在")
		return
	case errors.Is(err, kernel.ErrMissingPath):
		fail(w, 400, "缺少文件路径")
		return
	case errors.Is(err, kernel.ErrPathOutside):
		fail(w, 400, "只能查看工作区内的文件")
		return
	case errors.Is(err, kernel.ErrPathMissing):
		fail(w, 404, "文件不存在")
		return
	case errors.Is(err, kernel.ErrTooLarge):
		fail(w, 413, "文件超过 2MB，请用编辑器打开")
		return
	case errors.Is(err, kernel.ErrBinary):
		fail(w, 415, "二进制文件无法预览")
		return
	default:
		fail(w, 500, "读取文件失败："+err.Error())
		return
	}
	sendJSON(w, 200, map[string]any{
		"ok":   true,
		"path": view.Path,
		"size": view.Size,
		"text": view.Text,
	})
}
