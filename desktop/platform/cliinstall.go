package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// CLIInstallResult reports what InstallCLI or UninstallCLI did.
type CLIInstallResult struct {
	// Link is the symlink the app manages, e.g. ~/.local/bin/cdx.
	Link string
	// Target is the cdx binary the link points at.
	Target string
	// AlreadyInstalled is true when the link already pointed at Target.
	AlreadyInstalled bool
	// InPATH is true when Link's directory is on the login shell's PATH.
	InPATH bool
	// Removed is true when UninstallCLI deleted a link.
	Removed bool
}

// cliInstallDeps are the side-effecting dependencies of the CLI installer, so
// tests drive PATH selection and link management without touching the machine.
type cliInstallDeps struct {
	Home      func() (string, error)
	Exe       func() (string, error)
	Getenv    func(string) string
	ShellEnv  func() []string
	LookPath  func(string) (string, error)
	DirUsable func(string) bool
	IsExec    func(string) bool
	Lstat     func(string) (os.FileInfo, error)
	Readlink  func(string) (string, error)
	Symlink   func(oldname, newname string) error
	Remove    func(string) error
	MkdirAll  func(string, os.FileMode) error
}

// cliInstallDefaults wires the installer to the real filesystem and the
// running app.
func cliInstallDefaults() cliInstallDeps {
	return cliInstallDeps{
		Home:      os.UserHomeDir,
		Exe:       os.Executable,
		Getenv:    os.Getenv,
		ShellEnv:  ShellEnv,
		LookPath:  exec.LookPath,
		DirUsable: dirWritable,
		IsExec:    isExecutable,
		Lstat:     os.Lstat,
		Readlink:  os.Readlink,
		Symlink:   os.Symlink,
		Remove:    os.Remove,
		MkdirAll:  os.MkdirAll,
	}
}

// InstallCLI links the cdx binary bundled with this app into a directory on
// the user's login shell PATH and reports where the link landed.
func InstallCLI() (CLIInstallResult, error) {
	return installCLI(cliInstallDefaults())
}

// UninstallCLI removes the cdx symlink the app installed, leaving any other
// cdx (a regular file or a link to somewhere else) alone.
func UninstallCLI() (CLIInstallResult, error) {
	return uninstallCLI(cliInstallDefaults())
}

// cliPATH is the login shell's PATH: the one a terminal sees, which a
// Finder-launched app only gets from ShellEnv.
func cliPATH(d cliInstallDeps) string {
	if d.ShellEnv != nil {
		for _, kv := range d.ShellEnv() {
			if strings.HasPrefix(kv, "PATH=") {
				return strings.TrimPrefix(kv, "PATH=")
			}
		}
	}
	if d.Getenv != nil {
		return d.Getenv("PATH")
	}
	return ""
}

// splitPathList splits a PATH value into unique, cleaned directories in order.
func splitPathList(v string) []string {
	out := make([]string, 0, 8)
	seen := make(map[string]bool, 8)
	for _, p := range filepath.SplitList(v) {
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// cliCandidateDirs are the directories that may hold the cdx link, in the
// order they are preferred.
func cliCandidateDirs(home, pathValue string) []string {
	out := make([]string, 0, 8)
	seen := map[string]bool{}
	add := func(d string) {
		if d == "" {
			return
		}
		d = filepath.Clean(d)
		if seen[d] {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	if home != "" {
		add(filepath.Join(home, ".local", "bin"))
	}
	add("/usr/local/bin")
	add("/opt/homebrew/bin")
	for _, p := range splitPathList(pathValue) {
		add(p)
	}
	return out
}

// resolveCLIDir picks the directory the cdx symlink goes into. Only
// directories on the login shell's PATH are considered — ~/.local/bin first,
// then the package-manager dirs, then any other writable PATH dir. When
// nothing on PATH is writable it falls back to ~/.local/bin and reports
// inPATH=false so the caller can tell the user how to add it to PATH.
func resolveCLIDir(home, pathValue string, usable func(string) bool) (dir string, inPATH bool) {
	localBin := filepath.Join(home, ".local", "bin")
	entries := splitPathList(pathValue)
	onPath := make(map[string]bool, len(entries))
	for _, e := range entries {
		onPath[e] = true
	}
	if usable != nil {
		if onPath[localBin] && usable(localBin) {
			return localBin, true
		}
		for _, cand := range []string{"/usr/local/bin", "/opt/homebrew/bin"} {
			if onPath[cand] && usable(cand) {
				return cand, true
			}
		}
		for _, e := range entries {
			if usable(e) {
				return e, true
			}
		}
	}
	return localBin, false
}

// cliHome resolves the user's home directory for the installer.
func cliHome(d cliInstallDeps) (string, error) {
	home, err := d.Home()
	if err != nil {
		return "", fmt.Errorf("无法定位用户目录: %w", err)
	}
	if home == "" {
		return "", errors.New("无法定位用户目录")
	}
	return home, nil
}

// cliTarget is the cdx binary the link should point at: the one bundled next
// to the running desktop app, or — for a dev build without an embedded cdx —
// whatever findCDX resolves.
func cliTarget(d cliInstallDeps) (string, error) {
	exe, err := d.Exe()
	if err != nil || exe == "" {
		return "", fmt.Errorf("无法定位当前应用: %w", err)
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return "", fmt.Errorf("无法定位当前应用: %w", err)
	}
	// A DMG run without copying to /Applications lives at a random
	// AppTranslocation path that disappears with the volume; a link there
	// would be dead.
	if strings.Contains(exe, "AppTranslocation") {
		return "", errors.New("请先把 cdx-desktop 拖进「应用程序」文件夹，再安装命令行工具")
	}
	if d.IsExec != nil {
		if sibling := filepath.Join(filepath.Dir(exe), "cdx"); d.IsExec(sibling) {
			return sibling, nil
		}
	}
	p, err := findCDX(d.Getenv, filepath.Dir(exe), d.IsExec, d.LookPath)
	if err != nil {
		return "", errors.New("找不到内置的 cdx 可执行文件")
	}
	return p, nil
}

// sameLinkTarget reports whether an existing symlink's target is the cdx we
// are about to install. Relative targets resolve against the link's directory.
func sameLinkTarget(dir, dest, target string) bool {
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(dir, dest)
	}
	return filepath.Clean(dest) == filepath.Clean(target)
}

func installCLI(d cliInstallDeps) (CLIInstallResult, error) {
	target, err := cliTarget(d)
	if err != nil {
		return CLIInstallResult{}, err
	}
	home, err := cliHome(d)
	if err != nil {
		return CLIInstallResult{}, err
	}
	dir, inPATH := resolveCLIDir(home, cliPATH(d), d.DirUsable)
	link := filepath.Join(dir, "cdx")
	res := CLIInstallResult{Link: link, Target: target, InPATH: inPATH}

	st, lerr := d.Lstat(link)
	switch {
	case lerr == nil && st.Mode()&os.ModeSymlink != 0:
		dest, rerr := d.Readlink(link)
		if rerr != nil {
			return res, fmt.Errorf("读取已有链接 %s 失败: %w", link, rerr)
		}
		if sameLinkTarget(dir, dest, target) {
			res.AlreadyInstalled = true
			return res, nil
		}
		return res, fmt.Errorf("已存在其它 cdx 链接 %s → %s，未覆盖", link, dest)
	case lerr == nil:
		return res, fmt.Errorf("已存在同名文件 %s，未覆盖", link)
	case !os.IsNotExist(lerr):
		return res, fmt.Errorf("检查 %s 失败: %w", link, lerr)
	}
	if err := d.MkdirAll(dir, 0o755); err != nil {
		return res, fmt.Errorf("创建目录 %s 失败: %w", dir, err)
	}
	if err := d.Symlink(target, link); err != nil {
		return res, fmt.Errorf("创建符号链接 %s 失败: %w", link, err)
	}
	return res, nil
}

func uninstallCLI(d cliInstallDeps) (CLIInstallResult, error) {
	target, err := cliTarget(d)
	if err != nil {
		return CLIInstallResult{}, err
	}
	home, err := cliHome(d)
	if err != nil {
		return CLIInstallResult{}, err
	}
	var last CLIInstallResult
	for _, dir := range cliCandidateDirs(home, cliPATH(d)) {
		link := filepath.Join(dir, "cdx")
		st, lerr := d.Lstat(link)
		if lerr != nil || st.Mode()&os.ModeSymlink == 0 {
			continue
		}
		dest, rerr := d.Readlink(link)
		if rerr != nil || !sameLinkTarget(dir, dest, target) {
			continue
		}
		if err := d.Remove(link); err != nil {
			return CLIInstallResult{}, fmt.Errorf("删除 %s 失败: %w", link, err)
		}
		last = CLIInstallResult{Link: link, Target: target, Removed: true}
	}
	if !last.Removed {
		return CLIInstallResult{Target: target}, nil
	}
	return last, nil
}

// dirWritable reports whether dir is an existing directory the user can
// create files in. A missing directory counts when its nearest existing
// ancestor is writable — MkdirAll creates it later.
func dirWritable(dir string) bool {
	st, err := os.Stat(dir)
	if err == nil {
		if !st.IsDir() {
			return false
		}
		f, cerr := os.CreateTemp(dir, ".cdx-write-probe-*")
		if cerr != nil {
			return false
		}
		name := f.Name()
		_ = f.Close()
		_ = os.Remove(name)
		return true
	}
	if !os.IsNotExist(err) {
		return false
	}
	parent := filepath.Dir(dir)
	if parent == dir {
		return false
	}
	return dirWritable(parent)
}
