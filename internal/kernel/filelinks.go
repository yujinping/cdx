package kernel

import (
	"path/filepath"
	"strings"
)

const (
	maxFileLinkCandidates = 200
	maxFileLinkPathBytes  = 4096
)

// FileLinkCandidate is one path the client wants resolved and verified.
type FileLinkCandidate struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// FileLinkResult is a verified candidate that lives inside the workspace.
type FileLinkResult struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Rel  string `json:"rel"`
}

// ResolveFileLinks checks explicit path candidates without searching the
// workspace. Only regular files whose canonical location stays inside cwd are
// returned; unresolved candidates are omitted rather than failing the request.
func ResolveFileLinks(store *Store, cwd string, candidates []FileLinkCandidate) ([]FileLinkResult, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" || len(candidates) > maxFileLinkCandidates {
		return nil, ErrMissingPath
	}
	cwd = NormalizePath(cwd, store.Home)
	if !IsDir(cwd) {
		return nil, ErrNotDir
	}
	results := make([]FileLinkResult, 0, len(candidates))
	for _, candidate := range candidates {
		if candidate.ID == "" || candidate.Path == "" || len(candidate.Path) > maxFileLinkPathBytes ||
			strings.ContainsRune(candidate.Path, 0) {
			continue
		}
		abs, rel, _, err := ResolveWorkspaceFile(cwd, candidate.Path)
		if err != nil {
			continue
		}
		results = append(results, FileLinkResult{
			ID:   candidate.ID,
			Path: abs,
			Rel:  filepath.ToSlash(rel),
		})
	}
	return results, nil
}
