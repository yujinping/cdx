package kernel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

// MaxFileViewBytes caps the right-pane text preview; larger files belong in an
// external editor rather than in a 900px column.
const MaxFileViewBytes = 2 << 20

// fileWriteMu serializes in-process saves so two editors holding the same
// revision cannot both pass the compare-and-rename window. The revision check
// still protects against external processes.
var fileWriteMu sync.Mutex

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
	// ErrMissingRevision means a save omitted the revision it was based on.
	ErrMissingRevision = errors.New("missing file revision")
	// ErrFileConflict means the file changed after it was read.
	ErrFileConflict = errors.New("file changed since it was read")
	// ErrNotEditable means the bytes cannot be safely represented as UTF-8 text.
	ErrNotEditable = errors.New("file is not editable text")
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
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	Text     string `json:"text"`
	Revision string `json:"revision"`
	Editable bool   `json:"editable"`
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
	return fileViewFor(rel, st.Size(), data), nil
}

// WriteFileView replaces an existing workspace text file when the caller is
// still looking at the revision returned by ReadFileView.
func WriteFileView(store *Store, cwd, raw, text, revision string) (FileView, error) {
	fileWriteMu.Lock()
	defer fileWriteMu.Unlock()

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
	revision = strings.TrimSpace(revision)
	if revision == "" {
		return FileView{}, ErrMissingRevision
	}
	if !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 || strings.HasPrefix(text, "\ufeff") {
		return FileView{}, ErrNotEditable
	}
	data := []byte(text)
	if len(data) > MaxFileViewBytes {
		return FileView{}, ErrTooLarge
	}

	abs, rel, st, err := ResolveWorkspaceFile(cwd, raw)
	if err != nil {
		return FileView{}, err
	}
	if st.Size() > MaxFileViewBytes {
		return FileView{}, ErrTooLarge
	}
	current, err := os.ReadFile(abs)
	if err != nil {
		return FileView{}, err
	}
	if len(current) > MaxFileViewBytes {
		return FileView{}, ErrTooLarge
	}
	if !fileEditable(current) {
		return FileView{}, ErrNotEditable
	}
	if revision != revisionOf(current) {
		return FileView{}, ErrFileConflict
	}
	// Atomic replacement can bypass the target file's own write bit through a
	// writable directory. Probe the target too so a read-only file stays read-only.
	if st.Mode().Perm()&0o222 == 0 {
		return FileView{}, &os.PathError{Op: "open", Path: abs, Err: os.ErrPermission}
	}
	probe, err := os.OpenFile(abs, os.O_WRONLY, 0)
	if err != nil {
		return FileView{}, err
	}
	if err := probe.Close(); err != nil {
		return FileView{}, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(abs), "."+filepath.Base(abs)+".cdx-*")
	if err != nil {
		return FileView{}, err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return FileView{}, err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return FileView{}, err
	}
	if err := tmp.Chmod(st.Mode().Perm()); err != nil {
		cleanup()
		return FileView{}, err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, err
	}

	// Re-check immediately before the rename. This narrows the window in which
	// an external editor could change the file while the temporary copy is written.
	latest, err := os.ReadFile(abs)
	if err != nil || revisionOf(latest) != revision {
		_ = os.Remove(tmpName)
		return FileView{}, ErrFileConflict
	}
	if err := os.Rename(tmpName, abs); err != nil {
		_ = os.Remove(tmpName)
		return FileView{}, err
	}
	return fileViewFor(rel, int64(len(data)), data), nil
}

func fileViewFor(rel string, size int64, data []byte) FileView {
	return FileView{
		Path:     filepath.ToSlash(rel),
		Size:     size,
		Text:     string(data),
		Revision: revisionOf(data),
		Editable: fileEditable(data),
	}
}

func revisionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fileEditable(data []byte) bool {
	return !bytes.ContainsRune(data, 0) && !bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) && utf8.Valid(data)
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
