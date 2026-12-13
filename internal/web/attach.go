package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Images picked from the workspace are attached by local path, so the browser
// never has to open the OS file chooser. The picker only browses this subtree.
const maxWorkspaceImage = 20 << 20 // 20 MB

// imageContentTypes must stay in sync with IMAGE_EXTS in public/app.js: any
// extension the file tree treats as an image has to be servable here, or the
// right pane shows "图片无法预览" on a 415.
var imageContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".avif": "image/avif",
}

func imageContentType(name string) (string, bool) {
	ct, ok := imageContentTypes[strings.ToLower(filepath.Ext(name))]
	return ct, ok
}

func withinDir(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (s *Server) workspaceRoot() string {
	root := s.cfg.CWD
	if root == "" {
		root = s.store.DefaultCWD
	}
	return NormalizePath(root, s.store.Home)
}

func (s *Server) handleWorkspaceImages(w http.ResponseWriter, r *http.Request) {
	root := s.workspaceRoot()
	p := strings.TrimSpace(r.URL.Query().Get("path"))
	if p == "" {
		p = root
	}
	p = NormalizePath(p, s.store.Home)
	if !withinDir(root, p) {
		fail(w, 403, "只能浏览当前工作区内的图片")
		return
	}
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		fail(w, 404, "目录不存在")
		return
	}
	des, err := os.ReadDir(p)
	if err != nil {
		fail(w, 403, "无法读取目录")
		return
	}

	type entry struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	dirs := make([]entry, 0, 24)
	images := make([]map[string]any, 0, 24)
	hasMore := false
	for _, de := range des {
		if len(dirs)+len(images) >= 300 {
			hasMore = true
			break
		}
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(p, name)
		if de.IsDir() {
			dirs = append(dirs, entry{Name: name, Path: full})
			continue
		}
		if !de.Type().IsRegular() {
			continue
		}
		if _, ok := imageContentType(name); !ok {
			continue
		}
		info, err := de.Info()
		if err != nil || info.Size() > maxWorkspaceImage {
			continue
		}
		images = append(images, map[string]any{
			"name": name,
			"path": full,
			"size": info.Size(),
			"url":  "/api/workspace-image?path=" + url.QueryEscape(full),
		})
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	sort.Slice(images, func(i, j int) bool {
		return strings.ToLower(images[i]["name"].(string)) < strings.ToLower(images[j]["name"].(string))
	})

	parent := ""
	if p != root {
		parent = filepath.Dir(p)
	}
	sendJSON(w, 200, map[string]any{
		"ok":      true,
		"root":    root,
		"path":    p,
		"parent":  parent,
		"dirs":    dirs,
		"images":  images,
		"hasMore": hasMore,
	})
}

func (s *Server) handleWorkspaceImage(w http.ResponseWriter, r *http.Request) {
	root := s.workspaceRoot()
	p := NormalizePath(strings.TrimSpace(r.URL.Query().Get("path")), s.store.Home)
	if !withinDir(root, p) {
		fail(w, 403, "只能读取当前工作区内的图片")
		return
	}
	serveImageFile(w, r, p)
}

// handleLocalImage serves imageView paths emitted by app-server. Those paths
// are absolute file:// URIs and may sit outside the configured workspace.
func (s *Server) handleLocalImage(w http.ResponseWriter, r *http.Request) {
	p := imagePath(r.URL.Query().Get("path"))
	if p == "" {
		fail(w, 400, "缺少图片路径")
		return
	}
	serveImageFile(w, r, NormalizePath(p, s.store.Home))
}

func imagePath(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
			s = u.Path
			if u.Host != "" && u.Host != "localhost" {
				s = "//" + u.Host + s
			}
			// Windows file URLs look like file:///C:/... after parsing.
			if len(s) > 2 && s[0] == '/' && s[2] == ':' {
				s = s[1:]
			}
		}
	}
	return s
}

func serveImageFile(w http.ResponseWriter, r *http.Request, p string) {
	ct, ok := imageContentType(p)
	if !ok {
		fail(w, 415, "只支持图片文件")
		return
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() {
		fail(w, 404, "图片不存在")
		return
	}
	if st.Size() > maxWorkspaceImage {
		fail(w, 413, "图片超过 20MB")
		return
	}
	f, err := os.Open(p)
	if err != nil {
		fail(w, 404, "图片不存在")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// SVG is an executable document. In <img> the browser never runs its
	// scripts, but a direct visit to /api/image?path=x.svg would execute them
	// on the cdx origin; sandbox (no allow-scripts) closes that path without
	// affecting image rendering.
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, max-age=60")
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}
