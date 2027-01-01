package kernel

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// dropIgnored removes the entries git would ignore in dir. Git answers for the
// whole batch at once, so listing a directory stays one git call even when it
// holds hundreds of entries.
func dropIgnored(dir string, entries []DirEntry) []DirEntry {
	if len(entries) == 0 {
		return entries
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	ignored := gitIgnoredPaths(dir, paths)
	if len(ignored) == 0 {
		return entries
	}
	kept := entries[:0]
	for _, e := range entries {
		if !ignored[e.Path] {
			kept = append(kept, e)
		}
	}
	return kept
}

// gitIgnoredPaths asks git which of the absolute paths are ignored, honouring
// .gitignore, .git/info/exclude and core.excludesFile. Tracked files are not
// reported, matching the tree's promise of "git does not ignore this file".
// Everything degrades to "nothing ignored" when git is missing, the directory
// is outside a work tree or git fails, so the tree never goes blank because of
// a git problem.
func gitIgnoredPaths(dir string, paths []string) map[string]bool {
	if len(paths) == 0 {
		return nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	// -z keeps git from quoting unusual path bytes (non-ASCII, spaces), so the
	// paths it prints are the entry paths themselves.
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "check-ignore", "--stdin", "-z")
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	out, err := cmd.Output()
	if err != nil {
		// Exit 1 means nothing matched; 128 means "not a git repository" or a
		// broken git. Both leave the listing untouched.
		return nil
	}
	set := make(map[string]bool, 8)
	for _, path := range strings.Split(string(out), "\x00") {
		if path != "" {
			set[path] = true
		}
	}
	return set
}
