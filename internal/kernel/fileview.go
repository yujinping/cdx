package kernel

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// MaxFileViewBytes caps the right-pane text preview; larger files belong in an
// external editor rather than in a 900px column.
const MaxFileViewBytes = 2 << 20

var (
	// ErrPathOutside means the resolved path escapes the workspace root.
	ErrPathOutside = errors.New("path outside workspace")
	// ErrPathMissing means the path does not exist.
	ErrPathMissing = errors.New("path missing")
	// ErrPathNotFile means the path is not a regular file.
	ErrPathNotFile = errors.New("not a regular file")
	// ErrTooLarge means the file exceeds the preview size ceiling.
	ErrTooLarge = errors.New("file too large")
	// ErrBinary means the file looks binary and cannot be shown as text.
	ErrBinary = errors.New("binary file")
	// ErrNotDir means the workspace directory does not exist.
	ErrNotDir = errors.New("directory missing")
	// ErrMissingPath means the request did not carry a file path.
	ErrMissingPath = errors.New("missing file path")
)

// ResolveWorkspaceFile resolves raw (absolute or cwd-relative) inside cwd and
// rejects symlink escapes. Shared by /api/file and /api/md2x/preview.
func ResolveWorkspaceFile(cwd, raw string) (string, string, os.FileInfo, error) {
	abs := raw
	if !filepath.IsAbs(abs) {
		abs = cwd + string(filepath.Separator) + raw
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", nil, ErrPathOutside
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", "", nil, ErrPathMissing
	}
	if !st.Mode().IsRegular() {
		return "", "", nil, ErrPathNotFile
	}
	return abs, rel, st, nil
}

// FileView is the right-pane text preview of one workspace file.
type FileView struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	Text string `json:"text"`
}

// ReadFileView resolves raw inside cwd and returns its text preview.
func ReadFileView(store *Store, cwd, raw string) (FileView, error) {
	if cwd == "" {
		cwd = store.DefaultCWD
	}
	cwd = NormalizePath(cwd, store.Home)
	if !IsDir(cwd) {
		return FileView{}, ErrNotDir
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsRune(raw, 0) {
		return FileView{}, ErrMissingPath
	}
	abs, rel, st, err := ResolveWorkspaceFile(cwd, raw)
	if err != nil {
		return FileView{}, err
	}
	if st.Size() > MaxFileViewBytes {
		return FileView{}, ErrTooLarge
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return FileView{}, err
	}
	if hasBinaryContent(data) {
		return FileView{}, ErrBinary
	}
	return FileView{Path: filepath.ToSlash(rel), Size: st.Size(), Text: string(data)}, nil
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
