package kernel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Git working-tree support for the right-hand "变更" panel. Everything here is
// read-only: status, branch/upstream info and per-file diffs. The panel must
// keep working when the workspace is not a repository, so callers get
// repo=false instead of an error in that case.

const (
	gitMaxDiffBytes    = 1 << 20 // 1 MiB per diff response
	gitMaxStatusOut    = 8 << 20
	gitMaxUntracked    = 2 << 20  // read at most 2 MiB of an untracked file
	gitMaxUntrackTotal = 64 << 20 // stop counting lines after this much IO
	gitMaxUntrackedL   = 4000     // lines shown for a new file
	gitMaxFiles        = 2000
	gitBinaryProbe     = 8000
)

var ErrNotGitRepo = errors.New("当前工作区不是 Git 仓库")

type gitFile struct {
	Path       string `json:"path"`
	OldPath    string `json:"oldPath,omitempty"`
	Index      string `json:"index"`    // porcelain v2 X column
	Worktree   string `json:"worktree"` // porcelain v2 Y column
	Untracked  bool   `json:"untracked"`
	Conflicted bool   `json:"conflicted"`
	Additions  int    `json:"additions"`
	Deletions  int    `json:"deletions"`
	// Per-side line counts let the panel show what "已暂存" and "工作区" each
	// contribute; a file can be modified in both places at once.
	StagedAdditions   int  `json:"stagedAdditions"`
	StagedDeletions   int  `json:"stagedDeletions"`
	WorktreeAdditions int  `json:"worktreeAdditions"`
	WorktreeDeletions int  `json:"worktreeDeletions"`
	Binary            bool `json:"binary"`
}

type gitRepoInfo struct {
	Root     string // repository top level
	Prefix   string // workspace path relative to Root, "" when equal
	Branch   string
	Detached bool
	Upstream string
	Ahead    int
	Behind   int
}

type gitBranchInfo struct {
	Name     string `json:"name"`
	Current  bool   `json:"current"`
	Upstream string `json:"upstream,omitempty"`
}

// runGit executes git in dir and reports the exit code. A non-zero code is not
// an error: `git diff` uses 1 for "differences found" and status probes rely on
// exit codes (e.g. symbolic-ref fails on a detached HEAD).
func runGit(ctx context.Context, dir string, args ...string) (stdout []byte, stderr string, code int, err error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-pager", "-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	code = 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
			err = runErr
		}
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	raw := out.Bytes()
	if len(raw) > gitMaxStatusOut {
		raw = raw[:gitMaxStatusOut]
	}
	return raw, strings.TrimSpace(errBuf.String()), code, err
}

func GitError(stderr string, err error) error {
	if stderr != "" {
		return errors.New(stderr)
	}
	if err != nil {
		return err
	}
	return errors.New("git 命令执行失败")
}

// detectGitRepo resolves the repository containing root. It returns
// ErrNotGitRepo when root is not tracked by any repository.
func detectGitRepo(ctx context.Context, root string) (*gitRepoInfo, error) {
	out, stderr, code, err := runGit(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if code != 0 {
		// 128 also covers real problems (dubious ownership, unreadable .git);
		// only the explicit message means "this is simply not a repository".
		if strings.Contains(stderr, "not a git repository") {
			return nil, ErrNotGitRepo
		}
		return nil, GitError(stderr, nil)
	}
	top := strings.TrimSpace(string(out))
	if top == "" {
		return nil, ErrNotGitRepo
	}
	// macOS temp dirs (and many workspaces) live behind /var -> /private/var
	// symlinks; resolve both sides before computing the workspace prefix.
	if resolved, evalErr := filepath.EvalSymlinks(root); evalErr == nil {
		root = resolved
	}
	top, err = filepath.EvalSymlinks(top)
	if err != nil {
		return nil, err
	}
	info := &gitRepoInfo{Root: top}
	if rel, relErr := filepath.Rel(top, root); relErr == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		info.Prefix = filepath.ToSlash(rel)
	}

	bOut, _, bCode, _ := runGit(ctx, root, "symbolic-ref", "--short", "-q", "HEAD")
	if bCode == 0 {
		info.Branch = strings.TrimSpace(string(bOut))
	} else {
		sOut, _, sCode, _ := runGit(ctx, root, "rev-parse", "--short", "HEAD")
		info.Branch = strings.TrimSpace(string(sOut))
		info.Detached = true
		if sCode != 0 || info.Branch == "" {
			info.Branch = "未提交"
		}
	}

	if upOut, _, upCode, _ := runGit(ctx, root, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{upstream}"); upCode == 0 {
		info.Upstream = strings.TrimSpace(string(upOut))
	}
	if info.Upstream != "" {
		if cOut, _, cCode, _ := runGit(ctx, root, "rev-list", "--left-right", "--count", "@{upstream}...HEAD"); cCode == 0 {
			fields := strings.Fields(string(cOut))
			if len(fields) == 2 {
				info.Behind, _ = strconv.Atoi(fields[0])
				info.Ahead, _ = strconv.Atoi(fields[1])
			}
		}
	}
	return info, nil
}

// splitNUL keeps empty trailing records out while preserving blank paths.
func splitNUL(out []byte) []string {
	parts := strings.Split(string(out), "\x00")
	if n := len(parts); n > 0 && parts[n-1] == "" {
		parts = parts[:n-1]
	}
	return parts
}

func workspaceRel(info *gitRepoInfo, repoPath string) (string, bool) {
	p := filepath.ToSlash(repoPath)
	if info.Prefix == "" {
		return p, true
	}
	prefix := info.Prefix + "/"
	if !strings.HasPrefix(p, prefix) {
		return "", false
	}
	return p[len(prefix):], true
}

// parsePorcelainV2 parses `git status --porcelain=v2 -z` records. Paths are
// relative to the repository root; records outside the workspace are dropped.
func parsePorcelainV2(info *gitRepoInfo, out []byte) []gitFile {
	tokens := splitNUL(out)
	files := make([]gitFile, 0, len(tokens))
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "" {
			continue
		}
		switch tok[0] {
		case '1':
			fields := strings.SplitN(tok, " ", 9)
			if len(fields) < 9 {
				continue
			}
			f, ok := makeGitFile(info, fields[1], fields[8], "")
			if ok {
				files = append(files, f)
			}
		case '2':
			fields := strings.SplitN(tok, " ", 10)
			if len(fields) < 10 {
				continue
			}
			old := ""
			if i+1 < len(tokens) {
				old = tokens[i+1]
				i++
			}
			f, ok := makeGitFile(info, fields[1], fields[9], old)
			if ok {
				files = append(files, f)
			}
		case 'u':
			fields := strings.SplitN(tok, " ", 11)
			if len(fields) < 11 {
				continue
			}
			f, ok := makeGitFile(info, fields[1], fields[10], "")
			if ok {
				f.Conflicted = true
				files = append(files, f)
			}
		case '?':
			path := strings.TrimPrefix(tok, "? ")
			if rel, ok := workspaceRel(info, path); ok {
				files = append(files, gitFile{Path: rel, Index: "?", Worktree: "?", Untracked: true})
			}
		case '!':
			// Ignored files are not listed.
		}
	}
	sort.Slice(files, func(a, b int) bool { return files[a].Path < files[b].Path })
	return files
}

func makeGitFile(info *gitRepoInfo, xy, repoPath, oldRepoPath string) (gitFile, bool) {
	rel, ok := workspaceRel(info, repoPath)
	if !ok || rel == "" {
		return gitFile{}, false
	}
	idx, wt := " ", " "
	if len(xy) >= 2 {
		idx, wt = xy[:1], xy[1:2]
	}
	// porcelain v2 uses "." for "unchanged"; normalise it so the UI only has
	// to look for a blank column.
	if idx == "." {
		idx = " "
	}
	if wt == "." {
		wt = " "
	}
	f := gitFile{Path: rel, Index: idx, Worktree: wt}
	if oldRepoPath != "" {
		if oldRel, ok := workspaceRel(info, oldRepoPath); ok {
			f.OldPath = oldRel
		}
	}
	return f, true
}

// parseNumstat parses `git diff --numstat -z` output into additions/deletions
// keyed by repository-relative path. Binary files use "-" and are flagged.
func parseNumstat(out []byte) map[string][2]int {
	stats := make(map[string][2]int)
	tokens := splitNUL(out)
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok == "" {
			continue
		}
		parts := strings.SplitN(tok, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		add, del := parseNumstatCount(parts[0]), parseNumstatCount(parts[1])
		path := parts[2]
		if path == "" {
			// Rename form: empty path followed by old and new path records.
			if i+2 < len(tokens) {
				path = tokens[i+2]
				i += 2
			} else {
				continue
			}
		}
		stats[path] = [2]int{add, del}
	}
	return stats
}

func parseNumstatCount(s string) int {
	if s == "-" {
		return -1
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func countUntracked(path string) (add int, binary bool, read int) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return 0, false, 0
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false, 0
	}
	if len(data) > gitMaxUntracked {
		data = data[:gitMaxUntracked]
	}
	read = len(data)
	probe := data
	if len(probe) > gitBinaryProbe {
		probe = probe[:gitBinaryProbe]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return 0, true, read
	}
	if len(data) == 0 {
		return 0, false, read
	}
	add = bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		add++
	}
	return add, false, read
}

// GitStatus is the payload for GET /api/git/status.
func GitStatus(ctx context.Context, root string) (map[string]any, error) {
	info, err := detectGitRepo(ctx, root)
	if errors.Is(err, ErrNotGitRepo) {
		return map[string]any{"ok": true, "repo": false, "cwd": root, "files": []gitFile{}}, nil
	}
	if err != nil {
		return nil, err
	}
	out, stderr, code, runErr := runGit(ctx, root, "status", "--porcelain=v2", "-z", "--untracked-files=all", "--", ".")
	if runErr != nil {
		return nil, runErr
	}
	if code != 0 {
		return nil, GitError(stderr, nil)
	}
	files := parsePorcelainV2(info, out)

	counts := map[string]int{"total": len(files), "staged": 0, "unstaged": 0, "untracked": 0, "conflicted": 0}
	for i := range files {
		f := &files[i]
		switch {
		case f.Untracked:
			counts["untracked"]++
		case f.Conflicted:
			counts["conflicted"]++
		}
		if !f.Untracked && !f.Conflicted && f.Index != " " && f.Index != "?" {
			counts["staged"]++
		}
		if !f.Untracked && !f.Conflicted && f.Worktree != " " && f.Worktree != "?" {
			counts["unstaged"]++
		}
	}

	stagedStats := map[string][2]int{}
	if o, _, c, e := runGit(ctx, root, "diff", "--cached", "--numstat", "-z", "--", "."); c == 0 && e == nil {
		stagedStats = parseNumstat(o)
	}
	workStats := map[string][2]int{}
	if o, _, c, e := runGit(ctx, root, "diff", "--numstat", "-z", "--", "."); c == 0 && e == nil {
		workStats = parseNumstat(o)
	}

	truncated := false
	if len(files) > gitMaxFiles {
		files = files[:gitMaxFiles]
		truncated = true
	}
	untrackBudget := gitMaxUntrackTotal
	for i := range files {
		f := &files[i]
		add, del := 0, 0
		repoPath := f.Path
		if info.Prefix != "" {
			repoPath = info.Prefix + "/" + f.Path
		}
		if n, ok := stagedStats[repoPath]; ok {
			if n[0] < 0 || n[1] < 0 {
				f.Binary = true
			} else {
				f.StagedAdditions, f.StagedDeletions = n[0], n[1]
				add += n[0]
				del += n[1]
			}
		}
		if n, ok := workStats[repoPath]; ok {
			if n[0] < 0 || n[1] < 0 {
				f.Binary = true
			} else {
				f.WorktreeAdditions, f.WorktreeDeletions = n[0], n[1]
				add += n[0]
				del += n[1]
			}
		}
		if f.Untracked && untrackBudget > 0 {
			a, bin, read := countUntracked(filepath.Join(root, filepath.FromSlash(f.Path)))
			untrackBudget -= read
			add, del = a, 0
			f.WorktreeAdditions, f.WorktreeDeletions = a, 0
			if bin {
				f.Binary = true
				f.WorktreeAdditions, f.WorktreeDeletions = -1, -1
			}
		}
		f.Additions, f.Deletions = add, del
	}

	return map[string]any{
		"ok": true, "repo": true, "cwd": root, "root": info.Root, "prefix": info.Prefix,
		"branch": info.Branch, "detached": info.Detached, "upstream": info.Upstream,
		"ahead": info.Ahead, "behind": info.Behind,
		"files": files, "counts": counts, "truncated": truncated,
	}, nil
}

// GitBranches lists local branches for the composer branch picker. A workspace
// outside a repository returns repo=false instead of an error.
func GitBranches(ctx context.Context, root string) (map[string]any, error) {
	info, err := detectGitRepo(ctx, root)
	if errors.Is(err, ErrNotGitRepo) {
		return map[string]any{"ok": true, "repo": false, "cwd": root, "branches": []gitBranchInfo{}}, nil
	}
	if err != nil {
		return nil, err
	}
	out, stderr, code, runErr := runGit(ctx, info.Root, "for-each-ref",
		"--format=%(refname:short)%09%(HEAD)%09%(upstream:short)", "refs/heads")
	if runErr != nil {
		return nil, runErr
	}
	if code != 0 {
		return nil, GitError(stderr, nil)
	}
	branches := []gitBranchInfo{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		b := gitBranchInfo{Name: fields[0]}
		if len(fields) > 1 && strings.TrimSpace(fields[1]) == "*" {
			b.Current = true
		}
		if len(fields) > 2 {
			b.Upstream = fields[2]
		}
		branches = append(branches, b)
	}
	sort.SliceStable(branches, func(i, j int) bool {
		if branches[i].Current != branches[j].Current {
			return branches[i].Current
		}
		return branches[i].Name < branches[j].Name
	})
	return map[string]any{
		"ok": true, "repo": true, "cwd": root, "root": info.Root,
		"branch": info.Branch, "detached": info.Detached, "branches": branches,
	}, nil
}

// GitCheckout switches the repository to an existing local branch. The branch
// name is validated with check-ref-format so it cannot be parsed as a flag.
func GitCheckout(ctx context.Context, root, branch string) (map[string]any, error) {
	info, err := detectGitRepo(ctx, root)
	if errors.Is(err, ErrNotGitRepo) {
		return nil, ErrNotGitRepo
	}
	if err != nil {
		return nil, err
	}
	branch = strings.TrimSpace(branch)
	if branch == "" {
		return nil, errors.New("缺少分支名")
	}
	if strings.HasPrefix(branch, "-") {
		return nil, errors.New("分支名不合法")
	}
	if _, stderr, code, runErr := runGit(ctx, info.Root, "check-ref-format", "--branch", branch); runErr != nil {
		return nil, runErr
	} else if code != 0 {
		return nil, errors.New("分支名不合法：" + strings.TrimSpace(stderr))
	}
	_, stderr, code, runErr := runGit(ctx, info.Root, "checkout", branch)
	if runErr != nil {
		return nil, runErr
	}
	if code != 0 {
		return nil, GitError(stderr, nil)
	}
	next, err := detectGitRepo(ctx, info.Root)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "branch": next.Branch, "detached": next.Detached}, nil
}

func SafeWorkspaceRel(root, rel string) (string, error) {
	if rel == "" || strings.ContainsRune(rel, 0) {
		return "", errors.New("缺少文件路径")
	}
	if filepath.IsAbs(rel) {
		return "", errors.New("路径必须是工作区内的相对路径")
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("路径超出工作区范围")
	}
	abs := filepath.Join(root, clean)
	back, err := filepath.Rel(root, abs)
	if err != nil || back == ".." || strings.HasPrefix(back, ".."+string(filepath.Separator)) {
		return "", errors.New("路径超出工作区范围")
	}
	return filepath.ToSlash(clean), nil
}

// untrackedDiff renders a synthetic unified diff for a file git does not track.
func untrackedDiff(abs, rel string) (string, bool, bool, error) {
	st, err := os.Stat(abs)
	if err != nil {
		return "", false, false, errors.New("文件不存在")
	}
	if !st.Mode().IsRegular() {
		return "", false, false, errors.New("不是普通文件")
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return "", false, false, err
	}
	truncated := false
	if len(data) > gitMaxUntracked {
		data = data[:gitMaxUntracked]
		truncated = true
	}
	probe := data
	if len(probe) > gitBinaryProbe {
		probe = probe[:gitBinaryProbe]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return "", true, false, nil
	}
	var lines []string
	if len(data) > 0 {
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	}
	if len(lines) > gitMaxUntrackedL {
		lines = lines[:gitMaxUntrackedL]
		truncated = true
	}
	var b strings.Builder
	rel = filepath.ToSlash(rel)
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", rel, rel, rel)
	fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
	for _, line := range lines {
		b.WriteString("+")
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String(), false, truncated, nil
}

// GitFileDiff is the payload for GET /api/git/diff.
func GitFileDiff(ctx context.Context, root, rel, oldRel string, staged, untracked bool) (map[string]any, error) {
	clean, err := SafeWorkspaceRel(root, rel)
	if err != nil {
		return nil, err
	}
	if _, err := detectGitRepo(ctx, root); err != nil {
		if errors.Is(err, ErrNotGitRepo) {
			return nil, ErrNotGitRepo
		}
		return nil, err
	}
	abs := filepath.Join(root, filepath.FromSlash(clean))
	res := map[string]any{"ok": true, "path": clean, "staged": staged, "untracked": untracked}
	if untracked {
		diff, binary, truncated, err := untrackedDiff(abs, clean)
		if err != nil {
			return nil, err
		}
		res["diff"], res["binary"], res["truncated"] = diff, binary, truncated
		return res, nil
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "-M", "--unified=3"}
	if staged {
		args = append(args, "--cached")
	}
	paths := []string{clean}
	if oldRel != "" && oldRel != rel {
		if oldClean, err := SafeWorkspaceRel(root, oldRel); err == nil && oldClean != clean {
			// Rename detection needs both sides of the move in the pathspec.
			paths = append(paths, oldClean)
		}
	}
	args = append(args, "--")
	args = append(args, paths...)
	out, stderr, code, runErr := runGit(ctx, root, args...)
	if runErr != nil {
		return nil, runErr
	}
	// 1 means "diff exists", which is the normal case here.
	if code != 0 && code != 1 {
		return nil, GitError(stderr, nil)
	}
	diff := string(out)
	truncated := false
	if len(diff) > gitMaxDiffBytes {
		cut := strings.LastIndex(diff[:gitMaxDiffBytes], "\n")
		if cut <= 0 {
			cut = gitMaxDiffBytes
		}
		diff = diff[:cut]
		truncated = true
	}
	binary := strings.Contains(diff, "Binary files") || strings.Contains(diff, "GIT binary patch")
	res["diff"], res["binary"], res["truncated"] = diff, binary, truncated
	return res, nil
}

func GitCwd(raw string, store *Store) (string, bool) {
	cwd := strings.TrimSpace(raw)
	if cwd == "" {
		cwd = store.DefaultCWD
	}
	cwd = NormalizePath(cwd, store.Home)
	return cwd, IsDir(cwd)
}
