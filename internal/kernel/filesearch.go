package kernel

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"
)

// FileSearchEntry 是文件搜索命中的一个文件或文件夹（工作区相对路径）。
type FileSearchEntry struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
}

// FileSearchResult 是 Store.SearchFiles 的结果。
type FileSearchResult struct {
	OK      bool              `json:"ok"`
	CWD     string            `json:"cwd"`
	Entries []FileSearchEntry `json:"entries"`
	Total   int               `json:"total"`   // 命中总数（截断前）
	Scanned int               `json:"scanned"` // 索引条目数（文件 + 派生文件夹）
}

// fileSearchLimit 是搜索返回条目上限。
const fileSearchLimit = 100

// SearchFiles 按文件名 / 文件夹名在工作区文件索引里模糊搜索（桌面文件搜索浮层）。
//
// 索引与 @ 补全的 ListFiles 同源（fileIndex：git ls-files，非 git 有界遍历），但
// 搜索不跳过含空格的文件名，并且把文件路径的父目录派生成可命中的文件夹。
// query 按空白拆词，每个词都必须命中 basename 或相对路径；匹配是大小写不敏感的
// 全等 / 前缀 / 包含 / 子序列。空 query 列出根层条目（文件夹在前）。
func (s *Store) SearchFiles(ctx context.Context, rawCwd, query string) (FileSearchResult, error) {
	root := NormalizePath(rawCwd, s.Home)
	if rawCwd == "" {
		root = NormalizePath(s.DefaultCWD, s.Home)
	}
	if !IsDir(root) {
		return FileSearchResult{}, errors.New("目录不存在")
	}
	files, err := s.fileIndex(ctx, root)
	if err != nil {
		return FileSearchResult{}, err
	}
	cands := fileSearchCandidates(files)
	res := FileSearchResult{OK: true, CWD: root, Entries: []FileSearchEntry{}, Scanned: len(cands)}

	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		rootEntries := make([]FileSearchEntry, 0, len(cands))
		for _, c := range cands {
			if !strings.Contains(c.Path, "/") {
				rootEntries = append(rootEntries, c)
			}
		}
		sort.SliceStable(rootEntries, func(i, j int) bool {
			a, b := rootEntries[i], rootEntries[j]
			if a.Dir != b.Dir {
				return a.Dir
			}
			return strings.ToLower(a.Path) < strings.ToLower(b.Path)
		})
		res.Total = len(rootEntries)
		if len(rootEntries) > fileSearchLimit {
			rootEntries = rootEntries[:fileSearchLimit]
		}
		res.Entries = rootEntries
		return res, nil
	}

	type scored struct {
		entry FileSearchEntry
		score int
	}
	matched := make([]scored, 0, 32)
	for _, c := range cands {
		score, ok := fileSearchScore(c.Path, terms)
		if !ok {
			continue
		}
		matched = append(matched, scored{entry: c, score: score})
	}
	res.Total = len(matched)
	sort.SliceStable(matched, func(i, j int) bool {
		if matched[i].score != matched[j].score {
			return matched[i].score < matched[j].score
		}
		return matched[i].entry.Path < matched[j].entry.Path
	})
	if len(matched) > fileSearchLimit {
		matched = matched[:fileSearchLimit]
	}
	for _, m := range matched {
		res.Entries = append(res.Entries, m.entry)
	}
	return res, nil
}

// fileSearchCandidates 把索引里的文件路径展开成文件 + 派生文件夹（去重）。
func fileSearchCandidates(files []string) []FileSearchEntry {
	seen := make(map[string]bool, len(files)*2)
	out := make([]FileSearchEntry, 0, len(files)*2)
	add := func(p string, dir bool) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, FileSearchEntry{Path: p, Dir: dir})
	}
	for _, f := range files {
		f = strings.Trim(filepath.ToSlash(f), "/")
		f = strings.TrimPrefix(f, "./")
		if f == "" {
			continue
		}
		add(f, false)
		for dir := parentSlashPath(f); dir != ""; dir = parentSlashPath(dir) {
			add(dir, true)
		}
	}
	return out
}

// parentSlashPath 是斜杠路径的父目录（根层返回空串）。
func parentSlashPath(p string) string {
	if i := strings.LastIndex(p, "/"); i > 0 {
		return p[:i]
	}
	return ""
}

// fileSearchScore 按词打分：每个词取 basename / 路径里的最佳 rank，
// 任何词不命中就返回 ok=false。分数越小越好。
func fileSearchScore(relPath string, terms []string) (int, bool) {
	lower := strings.ToLower(relPath)
	name := lower
	if i := strings.LastIndex(lower, "/"); i >= 0 {
		name = lower[i+1:]
	}
	score := 0
	for _, term := range terms {
		rank := fileSearchTermRank(term, name, lower)
		if rank < 0 {
			return 0, false
		}
		score += rank * 1000
	}
	return score + strings.Count(lower, "/")*30 + len(relPath), true
}

// fileSearchTermRank: 0 全等 / 1 前缀 / 2 包含 / 3 子序列（basename）/
// 4 路径包含 / 5 路径子序列；-1 不命中。
func fileSearchTermRank(term, name, path string) int {
	switch {
	case name == term:
		return 0
	case strings.HasPrefix(name, term):
		return 1
	case strings.Contains(name, term):
		return 2
	case isSubsequence(name, term):
		return 3
	case strings.Contains(path, term):
		return 4
	case isSubsequence(path, term):
		return 5
	}
	return -1
}

// isSubsequence reports whether every byte of needle appears in haystack in
// order (case-insensitive: callers pass lowercase strings).
func isSubsequence(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	i := 0
	for j := 0; j < len(haystack) && i < len(needle); j++ {
		if haystack[j] == needle[i] {
			i++
		}
	}
	return i == len(needle)
}
