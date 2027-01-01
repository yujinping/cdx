package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/internal/kernel"
)

const maxFileSaveRequestBytes = kernel.MaxFileViewBytes*2 + (64 << 10)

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
	sendFileView(w, view)
}

// handleFileSave replaces a workspace text file after checking the revision
// the editor loaded. It never creates a missing file.
func (s *Server) handleFileSave(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, maxFileSaveRequestBytes+1))
	if err != nil {
		failCode(w, 400, "invalid_request", "读取请求失败")
		return
	}
	if len(data) > maxFileSaveRequestBytes {
		failCode(w, 413, "file_too_large", "文件超过保存上限")
		return
	}
	var req api.FileSaveRequest
	if err := json.Unmarshal(data, &req); err != nil {
		failCode(w, 400, "invalid_request", "请求格式错误")
		return
	}
	view, err := kernel.WriteFileView(s.k.Store(), req.CWD, req.Path, req.Text, req.Revision)
	if err != nil {
		fileSaveError(w, err)
		return
	}
	sendFileView(w, view)
}

func sendFileView(w http.ResponseWriter, view kernel.FileView) {
	sendJSON(w, 200, api.FileViewResponse{
		OK: true, Path: view.Path, Size: view.Size, Text: view.Text,
		Revision: view.Revision, Editable: view.Editable,
	})
}

func fileSaveError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, kernel.ErrFileConflict):
		failCode(w, 409, "file_conflict", "文件已被外部修改，请重新载入")
	case errors.Is(err, kernel.ErrNotDir):
		failCode(w, 400, "workspace_not_found", "工作区不存在")
	case errors.Is(err, kernel.ErrMissingPath):
		failCode(w, 400, "file_missing_path", "缺少文件路径")
	case errors.Is(err, kernel.ErrMissingRevision):
		failCode(w, 400, "file_missing_revision", "缺少文件版本")
	case errors.Is(err, kernel.ErrPathOutside):
		failCode(w, 400, "path_outside_workspace", "只能保存工作区内的文件")
	case errors.Is(err, kernel.ErrPathMissing):
		failCode(w, 404, "file_not_found", "文件不存在")
	case errors.Is(err, kernel.ErrPathNotFile):
		failCode(w, 400, "file_not_regular", "只能保存普通文件")
	case errors.Is(err, kernel.ErrTooLarge):
		failCode(w, 413, "file_too_large", "文件超过 2MB，无法保存")
	case errors.Is(err, kernel.ErrNotEditable), errors.Is(err, kernel.ErrBinary):
		failCode(w, 400, "file_not_editable", "文件不能作为文本编辑")
	case errors.Is(err, os.ErrPermission):
		failCode(w, 403, "file_permission_denied", "没有写入该文件的权限")
	default:
		failCode(w, 500, "file_save_failed", "保存文件失败："+err.Error())
	}
}
