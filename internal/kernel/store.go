package kernel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store owns everything the server persists under its state directory
// (<configDir>/states by default, or CDX_STATE_DIR / CODEX_WEB_STATE_DIR),
// plus the read-only filesystem helpers.
type Store struct {
	StateDir  string
	ConfigDir string
	// LegacyConfig maps a config file name to the state-directory path it is
	// still read from after a failed migration.
	LegacyConfig map[string]string
	DefaultCWD   string
	Home         string
	Editor       string
	mu           sync.Mutex

	filesMu    sync.Mutex
	filesCache map[string]fileIndexEntry
	filesTTL   time.Duration
}

type fileIndexEntry struct {
	at    time.Time
	files []string
}

func NewStore(stateDir, defaultCWD, editor string) *Store {
	home, _ := os.UserHomeDir()
	return &Store{
		StateDir: stateDir, DefaultCWD: defaultCWD, Home: home, Editor: editor,
		filesCache: map[string]fileIndexEntry{},
		filesTTL:   10 * time.Second,
	}
}

func (s *Store) ensureDir() {
	_ = os.MkdirAll(s.StateDir, 0o700)
	_ = os.Chmod(s.StateDir, 0o700)
}

// configDir is where user-editable config lives; StateDir is the fallback for
// embedders and tests that do not resolve a config directory.
func (s *Store) configDir() string {
	if strings.TrimSpace(s.ConfigDir) != "" {
		return s.ConfigDir
	}
	return s.StateDir
}

func (s *Store) configFile(name string) string {
	if path := s.LegacyConfig[name]; path != "" {
		return path
	}
	return filepath.Join(s.configDir(), name)
}

func (s *Store) ensureConfigDir() {
	dir := s.configDir()
	_ = os.MkdirAll(dir, 0o700)
	_ = os.Chmod(dir, 0o700)
}

// ---------------------------------------------------------------- paths

func ExpandHome(p, home string) string {
	s := strings.TrimSpace(p)
	if s == "" {
		return home
	}
	if s == "~" {
		return home
	}
	if strings.HasPrefix(s, "~/") {
		return filepath.Join(home, s[2:])
	}
	return s
}

// NormalizePath prefers the real path so symlinked / trailing-slash spellings
// do not create duplicate workspaces.
func NormalizePath(p, home string) string {
	abs, err := filepath.Abs(ExpandHome(p, home))
	if err != nil {
		abs = ExpandHome(p, home)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// CleanAbs expands ~, makes p absolute and cleans it without resolving
// symlinks, so a path typed into the UI can be compared with the canonical
// form that stores use.
func CleanAbs(p, home string) string {
	abs, err := filepath.Abs(ExpandHome(p, home))
	if err != nil {
		abs = ExpandHome(p, home)
	}
	return filepath.Clean(abs)
}

// canonicalDir resolves symlinks (e.g. /tmp -> /private/tmp on macOS) and
// falls back to CleanAbs when the target does not exist yet.
func canonicalDir(p, home string) string {
	return NormalizePath(p, home)
}

// SameWorkspace reports whether a and b denote the same directory, treating
// the symlinked and canonical spellings as equal.
func SameWorkspace(a, b, home string) bool {
	if a == b {
		return true
	}
	ca, cb := canonicalDir(a, home), canonicalDir(b, home)
	if ca == cb {
		return true
	}
	return filepath.Clean(ca) == filepath.Clean(cb)
}

func IsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// ---------------------------------------------------------------- workspaces

type Workspace struct {
	Path     string `json:"path"`
	AddedAt  int64  `json:"addedAt"`
	Pinned   bool   `json:"pinned,omitempty"`
	PinnedAt int64  `json:"pinnedAt,omitempty"`
}

type WorkspaceState struct {
	Version    int         `json:"version"`
	Workspaces []Workspace `json:"workspaces"`
	Hidden     []string    `json:"hidden"`
}

type WorkspaceView struct {
	Path     string `json:"path"`
	AddedAt  int64  `json:"addedAt"`
	Exists   bool   `json:"exists"`
	Pinned   bool   `json:"pinned,omitempty"`
	PinnedAt int64  `json:"pinnedAt,omitempty"`
}

func (s *Store) workspaceFile() string { return s.configFile("workspaces.json") }

func (s *Store) LoadWorkspaces() WorkspaceState {
	st := WorkspaceState{Version: 2, Workspaces: []Workspace{}, Hidden: []string{}}
	raw, err := os.ReadFile(s.workspaceFile())
	if err != nil {
		return st
	}
	var parsed struct {
		Workspaces []Workspace `json:"workspaces"`
		Hidden     []string    `json:"hidden"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return st
	}
	for _, w := range parsed.Workspaces {
		if strings.TrimSpace(w.Path) != "" {
			st.Workspaces = append(st.Workspaces, w)
		}
	}
	for _, h := range parsed.Hidden {
		if h != "" {
			st.Hidden = append(st.Hidden, h)
		}
	}
	st.Workspaces = PartitionPinned(st.Workspaces)
	return st
}

// TrimPinnedToMax keeps the newest max pinned entries (by PinnedAt) and
// unpins the rest. It reports how many pins were removed.
func TrimPinnedToMax(ws []Workspace, max int) ([]Workspace, int) {
	pinned := make([]int, 0, len(ws))
	for i, w := range ws {
		if w.Pinned {
			pinned = append(pinned, i)
		}
	}
	if len(pinned) <= max {
		return ws, 0
	}
	sort.SliceStable(pinned, func(a, b int) bool {
		return ws[pinned[a]].PinnedAt > ws[pinned[b]].PinnedAt
	})
	keep := make(map[int]bool, max)
	for i := 0; i < max; i++ {
		keep[pinned[i]] = true
	}
	out := make([]Workspace, 0, len(ws))
	for i, w := range ws {
		if w.Pinned && keep[i] {
			out = append(out, w)
		}
	}
	for i, w := range ws {
		if w.Pinned && keep[i] {
			continue
		}
		if w.Pinned {
			w.Pinned = false
			w.PinnedAt = 0
		}
		out = append(out, w)
	}
	return out, len(pinned) - max
}

// PartitionPinned re-applies the ordering invariant: pinned entries form the
// leading block (keeping their relative order), unpinned entries follow in
// their original order.
func PartitionPinned(ws []Workspace) []Workspace {
	out := make([]Workspace, 0, len(ws))
	for _, w := range ws {
		if w.Pinned {
			out = append(out, w)
		}
	}
	for _, w := range ws {
		if !w.Pinned {
			out = append(out, w)
		}
	}
	return out
}

func (s *Store) SaveWorkspaces(st WorkspaceState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureConfigDir()
	if st.Workspaces == nil {
		st.Workspaces = []Workspace{}
	}
	if st.Hidden == nil {
		st.Hidden = []string{}
	}
	payload, err := json.MarshalIndent(map[string]any{
		"version":    2,
		"workspaces": st.Workspaces,
		"hidden":     st.Hidden,
	}, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	tmp := fmt.Sprintf("%s.%d.%d.tmp", s.workspaceFile(), os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.workspaceFile()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Store) WorkspaceViews(st WorkspaceState) ([]WorkspaceView, []string) {
	out := make([]WorkspaceView, 0, len(st.Workspaces))
	seen := map[string]bool{}
	for _, w := range st.Workspaces {
		key := canonicalDir(w.Path, s.Home)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, WorkspaceView{
			Path:     w.Path,
			AddedAt:  w.AddedAt,
			Exists:   IsDir(w.Path),
			Pinned:   w.Pinned,
			PinnedAt: w.PinnedAt,
		})
	}
	hidden := make([]string, 0, len(st.Hidden))
	hiddenSeen := map[string]bool{}
	for _, h := range st.Hidden {
		if h == "" || hiddenSeen[h] {
			continue
		}
		hiddenSeen[h] = true
		hidden = append(hidden, h)
	}
	return out, hidden
}

// ---------------------------------------------------------------- settings

// AppSettings holds the switches cdx owns itself. They live in the state dir
// instead of localStorage so every tab, browser and the server-side listing
// helpers agree on one value for the whole workspace.
type AppSettings struct {
	GitIgnoreFilter         bool `json:"gitIgnoreFilter"`
	ChangesTab              bool `json:"changesTab"`
	KeepTitleOnShortCommand bool `json:"keepTitleOnShortCommand"`
	PinnedMax               int  `json:"pinnedMax"`
	AttentionReadLimit      int  `json:"attentionReadLimit"`
	// DefaultPermission is the initial composer permission for new sessions:
	// read-only, workspace-write or full-access.
	DefaultPermission string `json:"defaultPermission"`
}

const DefaultPermissionFallback = "workspace-write"

// ValidDefaultPermission reports whether v is one of the three composer
// presets. Anything else is treated as "not configured".
func ValidDefaultPermission(v string) bool {
	switch v {
	case "read-only", "workspace-write", "full-access":
		return true
	}
	return false
}

// ClampPinnedMax keeps the configurable pin limit in 1..9. Lowering the limit
// never unpins anything; it only blocks new pins.
func ClampPinnedMax(n int) int {
	if n < 1 {
		return 1
	}
	if n > 9 {
		return 9
	}
	return n
}

// ClampAttentionReadLimit keeps the attention view read queue in 0..9;
// 0 disables and hides the read group.
func ClampAttentionReadLimit(n int) int {
	if n < 0 {
		return 0
	}
	if n > 9 {
		return 9
	}
	return n
}

func (s *Store) settingsFile() string { return s.configFile("settings.json") }

// LoadSettings reads settings.json. A missing file, an unparsable one or a
// missing key all mean "defaults": gitignore filtering on, changes tab off.
func (s *Store) LoadSettings() AppSettings {
	st := AppSettings{GitIgnoreFilter: true, KeepTitleOnShortCommand: true, PinnedMax: 3, AttentionReadLimit: 3, DefaultPermission: DefaultPermissionFallback}
	raw, err := os.ReadFile(s.settingsFile())
	if err != nil {
		return st
	}
	var parsed struct {
		GitIgnoreFilter         *bool   `json:"gitIgnoreFilter"`
		ChangesTab              *bool   `json:"changesTab"`
		KeepTitleOnShortCommand *bool   `json:"keepTitleOnShortCommand"`
		PinnedMax               *int    `json:"pinnedMax"`
		AttentionReadLimit      *int    `json:"attentionReadLimit"`
		DefaultPermission       *string `json:"defaultPermission"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return st
	}
	if parsed.GitIgnoreFilter != nil {
		st.GitIgnoreFilter = *parsed.GitIgnoreFilter
	}
	if parsed.ChangesTab != nil {
		st.ChangesTab = *parsed.ChangesTab
	}
	if parsed.KeepTitleOnShortCommand != nil {
		st.KeepTitleOnShortCommand = *parsed.KeepTitleOnShortCommand
	}
	if parsed.PinnedMax != nil {
		st.PinnedMax = ClampPinnedMax(*parsed.PinnedMax)
	}
	if parsed.AttentionReadLimit != nil {
		st.AttentionReadLimit = ClampAttentionReadLimit(*parsed.AttentionReadLimit)
	}
	if parsed.DefaultPermission != nil && ValidDefaultPermission(*parsed.DefaultPermission) {
		st.DefaultPermission = *parsed.DefaultPermission
	}
	return st
}

func (s *Store) SaveSettings(st AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureConfigDir()
	fields := map[string]any{
		"version":                 1,
		"gitIgnoreFilter":         st.GitIgnoreFilter,
		"changesTab":              st.ChangesTab,
		"keepTitleOnShortCommand": st.KeepTitleOnShortCommand,
		"pinnedMax":               ClampPinnedMax(st.PinnedMax),
		"attentionReadLimit":      ClampAttentionReadLimit(st.AttentionReadLimit),
	}
	// Invalid values are not persisted; LoadSettings falls back to the default.
	if ValidDefaultPermission(st.DefaultPermission) {
		fields["defaultPermission"] = st.DefaultPermission
	}
	payload, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	tmp := fmt.Sprintf("%s.%d.%d.tmp", s.settingsFile(), os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.settingsFile()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// ---------------------------------------------------------------- audit

func (s *Store) Audit(kind string, fields map[string]any) {
	entry := map[string]any{
		"ts":   time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"kind": kind,
	}
	for k, v := range fields {
		entry[k] = v
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDir()
	f, err := os.OpenFile(filepath.Join(s.StateDir, "audit.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

func (s *Store) AuditTail(limit int) []map[string]any {
	raw, err := os.ReadFile(filepath.Join(s.StateDir, "audit.jsonl"))
	if err != nil {
		return []map[string]any{}
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row map[string]any
		if json.Unmarshal(line, &row) == nil {
			out = append(out, row)
		} else {
			out = append(out, map[string]any{"raw": string(line)})
		}
	}
	return out
}

// ---------------------------------------------------------------- uploads

var UploadExt = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/gif":  "gif",
	"image/webp": "webp",
}

func (s *Store) SaveUpload(data []byte, contentType string) (name, path string, err error) {
	ct := strings.TrimSpace(strings.Split(contentType, ";")[0])
	ext, ok := UploadExt[strings.ToLower(ct)]
	if !ok {
		return "", "", errors.New("只支持 PNG/JPEG/GIF/WebP 图片")
	}
	if len(data) == 0 {
		return "", "", errors.New("空文件")
	}
	sum := sha256.Sum256(data)
	name = hex.EncodeToString(sum[:]) + "." + ext
	dir := filepath.Join(s.StateDir, "uploads")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, name)
	if _, err := os.Stat(path); err != nil {
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return "", "", err
		}
	}
	return name, path, nil
}

func (s *Store) UploadPath(name string) string {
	return filepath.Join(s.StateDir, "uploads", name)
}

// ---------------------------------------------------------------- filesystem listing

type DirEntry struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Hidden bool   `json:"hidden"`
	Type   string `json:"type"`
}

// ListDirs returns the directory/file entries of one directory for the picker
// and the right-hand file tree. hideIgnored drops entries git would ignore; it
// only applies to the tree (which lists files) so the picker can still walk
// into any folder.
func (s *Store) ListDirs(raw string, withFiles, hideIgnored bool) (map[string]any, error) {
	p := NormalizePath(raw, s.Home)
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("不是一个目录")
	}
	des, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	all := make([]DirEntry, 0, len(des))
	for _, de := range des {
		name := de.Name()
		isDirectory := de.IsDir()
		isFile := de.Type().IsRegular()
		if de.Type()&os.ModeSymlink != 0 {
			target, err := os.Stat(filepath.Join(p, name))
			if err != nil {
				continue
			}
			isDirectory = target.IsDir()
			isFile = target.Mode().IsRegular()
		}
		if !isDirectory && !isFile {
			continue
		}
		if !isDirectory && !withFiles {
			continue
		}
		typ := "file"
		if isDirectory {
			typ = "dir"
		}
		all = append(all, DirEntry{
			Name: name, Path: filepath.Join(p, name),
			Hidden: strings.HasPrefix(name, "."), Type: typ,
		})
	}
	if hideIgnored {
		all = dropIgnored(p, all)
	}
	sort.SliceStable(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Type != b.Type {
			return a.Type == "dir"
		}
		if a.Hidden != b.Hidden {
			return !a.Hidden
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	if len(all) > 800 {
		all = all[:800]
	}
	dirs := make([]DirEntry, 0)
	for _, e := range all {
		if e.Type == "dir" {
			dirs = append(dirs, e)
		}
	}
	root := filepath.VolumeName(p) + string(filepath.Separator)
	if root == "" {
		root = string(filepath.Separator)
	}
	return map[string]any{
		"path": p, "parent": filepath.Dir(p), "entries": all, "dirs": dirs,
		"home": s.Home, "root": root,
	}, nil
}

var skipDirs = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "target": true,
	"vendor": true, "coverage": true, ".git": true, ".cache": true,
	".next": true, ".venv": true, "__pycache__": true,
}

// ListFiles powers @-file completion: prefer the git index, then a bounded walk.
// 索引按规范化 cwd 缓存（TTL 内复用，最多 32 个 cwd），过滤/排序/前 50 在内存上完成。
func (s *Store) ListFiles(ctx context.Context, rawCwd, query string) (map[string]any, error) {
	root := NormalizePath(rawCwd, s.Home)
	if rawCwd == "" {
		root = NormalizePath(s.DefaultCWD, s.Home)
	}
	if !IsDir(root) {
		return nil, errors.New("目录不存在")
	}
	all, err := s.fileIndex(ctx, root)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(query)
	hits := make([]string, 0, 50)
	for _, rel := range all {
		if len(hits) >= 50 {
			break
		}
		if strings.ContainsAny(rel, " \t") {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(rel), q) {
			hits = append(hits, rel)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		di := strings.Count(hits[i], "/")
		dj := strings.Count(hits[j], "/")
		if di != dj {
			return di < dj
		}
		if len(hits[i]) != len(hits[j]) {
			return len(hits[i]) < len(hits[j])
		}
		return hits[i] < hits[j]
	})
	if len(hits) > 50 {
		hits = hits[:50]
	}
	return map[string]any{"cwd": root, "files": hits, "total": len(all)}, nil
}

const (
	fileIndexTTL     = 10 * time.Second
	fileIndexMaxCWDs = 32
)

func (s *Store) fileIndex(ctx context.Context, root string) ([]string, error) {
	ttl := s.filesTTL
	if ttl <= 0 {
		ttl = fileIndexTTL
	}
	s.filesMu.Lock()
	if entry, ok := s.filesCache[root]; ok && time.Since(entry.at) < ttl {
		files := entry.files
		s.filesMu.Unlock()
		return files, nil
	}
	s.filesMu.Unlock()

	files, err := buildFileIndex(ctx, root)
	if err != nil {
		return nil, err
	}
	s.filesMu.Lock()
	if s.filesCache == nil {
		s.filesCache = map[string]fileIndexEntry{}
	}
	s.filesCache[root] = fileIndexEntry{at: time.Now(), files: files}
	for len(s.filesCache) > fileIndexMaxCWDs {
		oldestKey := ""
		var oldest time.Time
		for k, e := range s.filesCache {
			if oldestKey == "" || e.at.Before(oldest) {
				oldestKey, oldest = k, e.at
			}
		}
		if oldestKey == "" {
			break
		}
		delete(s.filesCache, oldestKey)
	}
	s.filesMu.Unlock()
	return files, nil
}

func buildFileIndex(ctx context.Context, root string) ([]string, error) {
	all := make([]string, 0, 600)
	gctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	out, err := exec.CommandContext(gctx, "git", "-C", root, "ls-files", "--cached", "--others", "--exclude-standard").Output()
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err == nil {
		if len(out) > 4*1024*1024 {
			out = out[:4*1024*1024]
		}
		for _, line := range strings.Split(string(out), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				all = append(all, line)
			}
			if len(all) >= 4000 {
				break
			}
		}
	}
	if len(all) == 0 {
		started := time.Now()
		walkFiles(ctx, root, root, 0, &all, started)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return all, nil
}

func walkFiles(ctx context.Context, root, dir string, depth int, out *[]string, started time.Time) {
	if ctx.Err() != nil || len(*out) >= 600 || depth > 4 || time.Since(started) > 400*time.Millisecond {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if len(*out) >= 600 || ctx.Err() != nil {
			return
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || skipDirs[name] {
			continue
		}
		p := filepath.Join(dir, name)
		if e.IsDir() {
			walkFiles(ctx, root, p, depth+1, out, started)
			continue
		}
		if e.Type().IsRegular() || e.Type()&os.ModeSymlink != 0 {
			rel, err := filepath.Rel(root, p)
			if err == nil {
				*out = append(*out, filepath.ToSlash(rel))
			}
		}
	}
}

var LookPath = exec.LookPath

type localCapabilitySnapshot struct {
	editor string
	zed    bool
	code   bool
	cursor bool
}

var (
	localCapabilitiesMu     sync.Mutex
	localCapabilitiesLoaded bool
	localCapabilities       localCapabilitySnapshot
)

func probeLocalCapabilities() localCapabilitySnapshot {
	cap := localCapabilitySnapshot{editor: strings.TrimSpace(os.Getenv("CODEX_WEB_EDITOR"))}
	cap.zed = lookPathOK("zed")
	cap.code = lookPathOK("code")
	cap.cursor = lookPathOK("cursor")
	if cap.editor == "" {
		switch {
		case cap.zed:
			cap.editor = "zed"
		case cap.code:
			cap.editor = "code"
		case cap.cursor:
			cap.editor = "cursor"
		}
	}
	return cap
}

func lookPathOK(name string) bool {
	_, err := LookPath(name)
	return err == nil
}

func localCapabilitiesSnapshot() localCapabilitySnapshot {
	localCapabilitiesMu.Lock()
	defer localCapabilitiesMu.Unlock()
	if !localCapabilitiesLoaded {
		localCapabilities = probeLocalCapabilities()
		localCapabilitiesLoaded = true
	}
	return localCapabilities
}

func WarmLocalCapabilities() {
	localCapabilitiesSnapshot()
}

func ResetLocalCapabilitiesForTest() {
	localCapabilitiesMu.Lock()
	localCapabilitiesLoaded = false
	localCapabilities = localCapabilitySnapshot{}
	localCapabilitiesMu.Unlock()
}

func (c localCapabilitySnapshot) editorAvailable(id string) bool {
	switch id {
	case "zed":
		return c.zed
	case "code":
		return c.code
	case "cursor":
		return c.cursor
	default:
		return true
	}
}

// DetectEditor looks for a local editor used by file:line links.
func DetectEditor() string {
	return localCapabilitiesSnapshot().editor
}

// OpenerInfo describes an external application the UI can offer.
type OpenerInfo struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	Available      bool   `json:"available"`
	Kind           string `json:"kind,omitempty"`
	DefaultBrowser bool   `json:"defaultBrowser,omitempty"`
}

var openerLabels = map[string]string{
	"zed":     "Zed",
	"code":    "VS Code",
	"cursor":  "Cursor",
	"finder":  "Finder",
	"default": "系统默认应用",
}

// OpenerOrder keeps the menu order stable.
var OpenerOrder = []string{"zed", "code", "cursor", "finder", "default"}

// AvailableOpeners reports which editors are actually installed on this machine.
// Finder / the system default app are always offered.
func AvailableOpeners() []OpenerInfo {
	cap := localCapabilitiesSnapshot()
	out := make([]OpenerInfo, 0, len(OpenerOrder))
	for _, id := range OpenerOrder {
		available := cap.editorAvailable(id)
		out = append(out, OpenerInfo{ID: id, Label: openerLabels[id], Available: available, Kind: "general"})
	}
	out = append(out, browserCatalogEntries()...)
	return out
}

// DefaultOpener returns the editor used for file:line links, normalized to an
// opener id the UI knows about.
func DefaultOpener() string {
	editor := DetectEditor()
	if _, ok := Openers[editor]; ok && editor != "" {
		return editor
	}
	return "default"
}

// Openers is the whitelist accepted by /api/open.
var Openers = map[string][]string{
	"zed":     {"zed", "{target}"},
	"code":    {"code", "-g", "{target}"},
	"cursor":  {"cursor", "-g", "{target}"},
	"finder":  {"open", "-R", "{file}"},
	"default": {"open", "{file}"},
}
