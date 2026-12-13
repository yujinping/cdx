package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// md2x preview knobs. Variables (not consts) so tests can shorten the timeout
// and the output cap without shipping multi-megabyte fixtures.
var (
	md2xTimeout           = 8 * time.Second
	md2xMaxBytes    int64 = 16 << 20
	md2xStderrBytes int64 = 64 << 10
	md2xSem               = make(chan struct{}, 2)
)

// md2xFrameCSP is the policy of the embedded document itself, not the app.
// Inline scripts/styles are required by md2x's bridge and Mermaid runtime; the
// real boundary is the sandboxed opaque origin (no allow-same-origin) plus
// connect-src 'none' and an 8s server-side timeout.
const md2xFrameCSP = "default-src 'none'; img-src data: blob: https: http:; " +
	"style-src 'unsafe-inline'; script-src 'unsafe-inline' 'unsafe-eval' blob:; " +
	"font-src data:; connect-src 'none'; frame-src 'none'; object-src 'none'; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

// md2xMeta mirrors the stable --meta=stderr contract (docs/spec
// 2026-12-13-embed-api.md §5). Only the fields cdx consumes are decoded.
type md2xMeta struct {
	OK       bool     `json:"ok"`
	Version  string   `json:"version"`
	Bytes    int64    `json:"bytes"`
	SHA256   string   `json:"sha256"`
	Warnings []string `json:"warnings"`
	Embed    bool     `json:"embed"`
	LinkMode string   `json:"link_mode"`
}

type md2xCacheEntry struct {
	html []byte
	meta md2xMeta
	at   time.Time
}

var (
	errPathOutside = errors.New("path outside workspace")
	errPathMissing = errors.New("path missing")
	errPathNotFile = errors.New("not a regular file")
)

// resolveWorkspaceFile resolves raw (absolute or cwd-relative) inside cwd and
// rejects symlink escapes. Shared by /api/file and /api/md2x/preview.
func resolveWorkspaceFile(cwd, raw string) (string, string, os.FileInfo, error) {
	abs := raw
	if !strings.HasPrefix(abs, string(filepath.Separator)) {
		abs = cwd + string(filepath.Separator) + raw
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", nil, errPathOutside
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", "", nil, errPathMissing
	}
	if !st.Mode().IsRegular() {
		return "", "", nil, errPathNotFile
	}
	return abs, rel, st, nil
}

func failCode(w http.ResponseWriter, status int, code, message string) {
	sendJSON(w, status, map[string]any{
		"ok":    false,
		"error": map[string]any{"message": message, "code": code},
	})
}

// cappedBuffer keeps a hard ceiling on how many bytes we accept from a child
// process; overflowing fails the write so os/exec closes the pipe and the
// child gets EPIPE instead of filling our heap.
type cappedBuffer struct {
	buf      bytes.Buffer
	limit    int64
	overflow bool
}

var errBufferFull = errors.New("buffer limit exceeded")

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.limit > 0 && int64(c.buf.Len())+int64(len(p)) > c.limit {
		c.overflow = true
		return 0, errBufferFull
	}
	return c.buf.Write(p)
}

// handleMd2xPreview renders one workspace Markdown file through md2x --embed.
// Success is text/html with a frame-friendly CSP; every failure is JSON with a
// machine-readable code so the front end can silently fall back.
func (s *Server) handleMd2xPreview(w http.ResponseWriter, r *http.Request) {
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd == "" {
		failCode(w, 400, "bad_request", "缺少工作区目录")
		return
	}
	cwd = NormalizePath(cwd, s.store.Home)
	if !isDir(cwd) {
		failCode(w, 400, "bad_request", "目录不存在")
		return
	}
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" || strings.ContainsRune(raw, 0) {
		failCode(w, 400, "bad_request", "缺少文件路径")
		return
	}
	theme := strings.TrimSpace(r.URL.Query().Get("theme"))
	if theme == "" {
		theme = "dark"
	}
	if theme != "light" && theme != "dark" {
		failCode(w, 400, "bad_request", "theme 只能是 light 或 dark")
		return
	}

	abs, _, st, err := resolveWorkspaceFile(cwd, raw)
	switch err {
	case nil:
	case errPathOutside:
		failCode(w, 400, "bad_request", "只能预览工作区内的文件")
		return
	case errPathMissing:
		failCode(w, 404, "not_found", "文件不存在")
		return
	default:
		failCode(w, 400, "bad_request", "目标不是普通文件")
		return
	}
	if st.Size() > maxFileViewBytes {
		failCode(w, 413, "too_large", "文件超过 2MB，请用编辑器打开")
		return
	}

	key := fmt.Sprintf("%s|%d|%d|%s", abs, st.ModTime().UnixNano(), st.Size(), theme)
	if html, meta, ok := s.md2xCacheGet(key); ok {
		sendMd2xHTML(w, html, meta)
		return
	}

	bin, ok := s.md2xBinPath()
	if !ok {
		failCode(w, 503, "md2x_unavailable", "未找到 md2x，回退基础渲染")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), md2xTimeout)
	defer cancel()
	select {
	case md2xSem <- struct{}{}:
		defer func() { <-md2xSem }()
	case <-ctx.Done():
		failCode(w, 504, "timeout", "md2x 渲染超时")
		return
	}

	cmd := exec.CommandContext(ctx, bin, "render", abs, "-o", "-",
		"--embed", "--theme", theme, "--meta=stderr", "--no-config",
		"--root", cwd, "--max-output", "16MiB")
	var out cappedBuffer
	out.limit = md2xMaxBytes
	var errOut cappedBuffer
	errOut.limit = md2xStderrBytes
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()

	if ctx.Err() == context.DeadlineExceeded {
		failCode(w, 504, "timeout", "md2x 渲染超时")
		return
	}
	if out.overflow || errOut.overflow {
		failCode(w, 413, "too_large", "md2x 产物超过 16MiB")
		return
	}
	if runErr != nil || out.buf.Len() == 0 {
		failCode(w, 500, "render_failed", "md2x 渲染失败："+md2xFirstLine(errOut.buf.String()))
		return
	}
	meta, err := parseMd2xMeta(errOut.buf.String())
	if err != nil {
		failCode(w, 500, "render_failed", "md2x 元数据非法："+err.Error())
		return
	}

	html := append([]byte(nil), out.buf.Bytes()...)
	s.md2xCachePut(key, html, meta)
	sendMd2xHTML(w, html, meta)
}

func parseMd2xMeta(s string) (md2xMeta, error) {
	var meta md2xMeta
	line := ""
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			line = strings.TrimSpace(l)
		}
	}
	if line == "" {
		return meta, errors.New("stderr 为空")
	}
	if err := json.Unmarshal([]byte(line), &meta); err != nil {
		return meta, err
	}
	if !meta.OK || meta.SHA256 == "" || meta.Bytes <= 0 {
		return meta, errors.New("缺少 ok/sha256/bytes")
	}
	return meta, nil
}

func md2xFirstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			if len(t) > 300 {
				t = t[:300]
			}
			return t
		}
	}
	return "无输出"
}

func sendMd2xHTML(w http.ResponseWriter, html []byte, meta md2xMeta) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", md2xFrameCSP)
	h.Set("X-Frame-Options", "SAMEORIGIN")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Md2x-Version", meta.Version)
	h.Set("X-Md2x-Warnings", strconv.Itoa(len(meta.Warnings)))
	if meta.SHA256 != "" {
		h.Set("ETag", `"`+meta.SHA256+`"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(html)
}

// md2xBinPath probes MD2X_BIN first, then PATH. Results (including misses) are
// memoized for a minute so a missing binary does not cost a PATH scan per
// keystroke and a fresh install is picked up without a restart.
func (s *Server) md2xBinPath() (string, bool) {
	s.md2xBinMu.Lock()
	defer s.md2xBinMu.Unlock()
	if !s.md2xBinAt.IsZero() && time.Since(s.md2xBinAt) < time.Minute {
		return s.md2xBin, s.md2xBin != ""
	}
	s.md2xBin, s.md2xBinAt = "", time.Now()
	if p := strings.TrimSpace(os.Getenv("MD2X_BIN")); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			s.md2xBin = p
		}
		return s.md2xBin, s.md2xBin != ""
	}
	if p, err := exec.LookPath("md2x"); err == nil {
		s.md2xBin = p
	}
	return s.md2xBin, s.md2xBin != ""
}

func (s *Server) md2xCacheGet(key string) ([]byte, md2xMeta, bool) {
	s.md2xMu.Lock()
	defer s.md2xMu.Unlock()
	e, ok := s.md2xCache[key]
	if !ok {
		return nil, md2xMeta{}, false
	}
	return e.html, e.meta, true
}

// md2xCachePut stores one render, evicting the oldest entries until both the
// count and byte budgets fit. Cache misses are cheap (15-80ms), so a small
// budget is enough to keep tab switching instant.
func (s *Server) md2xCachePut(key string, html []byte, meta md2xMeta) {
	const maxEntries = 16
	const maxBytes = 64 << 20
	s.md2xMu.Lock()
	defer s.md2xMu.Unlock()
	if s.md2xCache == nil {
		s.md2xCache = map[string]md2xCacheEntry{}
	}
	if old, ok := s.md2xCache[key]; ok {
		s.md2xCacheBytes -= int64(len(old.html))
	}
	s.md2xCache[key] = md2xCacheEntry{html: html, meta: meta, at: time.Now()}
	s.md2xCacheBytes += int64(len(html))
	for len(s.md2xCache) > maxEntries || s.md2xCacheBytes > maxBytes {
		oldestKey, oldestAt := "", time.Time{}
		for k, e := range s.md2xCache {
			if oldestKey == "" || e.at.Before(oldestAt) {
				oldestKey, oldestAt = k, e.at
			}
		}
		if oldestKey == "" {
			break
		}
		s.md2xCacheBytes -= int64(len(s.md2xCache[oldestKey].html))
		delete(s.md2xCache, oldestKey)
	}
}
