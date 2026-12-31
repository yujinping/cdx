package platform

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeFileInfo is the os.FileInfo a fake fs hands back from Lstat.
type fakeFileInfo struct {
	name string
	mode os.FileMode
}

func (fi fakeFileInfo) Name() string       { return fi.name }
func (fi fakeFileInfo) Size() int64        { return 0 }
func (fi fakeFileInfo) Mode() os.FileMode  { return fi.mode }
func (fi fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (fi fakeFileInfo) IsDir() bool        { return fi.mode.IsDir() }
func (fi fakeFileInfo) Sys() any           { return nil }

// memCLI is an in-memory filesystem for the CLI installer: symlinks, regular
// files, writable directories and an executable list, so tests can drive the
// real PATH and bundle paths without touching the machine.
type memCLI struct {
	home     string
	exe      string
	path     string
	env      map[string]string
	links    map[string]string
	files    map[string]bool
	execs    map[string]bool
	writable map[string]bool
	removed  []string
	symlinks []string
}

func newMemCLI() *memCLI {
	return &memCLI{
		home:     "/Users/me",
		exe:      "/Applications/cdx-desktop.app/Contents/MacOS/cdx-app",
		path:     "/Users/me/.local/bin:/usr/local/bin:/usr/bin:/bin",
		env:      map[string]string{},
		links:    map[string]string{},
		files:    map[string]bool{},
		execs:    map[string]bool{},
		writable: map[string]bool{},
	}
}

func (f *memCLI) deps() cliInstallDeps {
	return cliInstallDeps{
		Home:     func() (string, error) { return f.home, nil },
		Exe:      func() (string, error) { return f.exe, nil },
		Getenv:   func(k string) string { return f.env[k] },
		ShellEnv: func() []string { return []string{"PATH=" + f.path} },
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
		DirUsable: func(dir string) bool {
			return f.writable[dir]
		},
		IsExec: func(p string) bool { return f.execs[p] },
		Lstat: func(p string) (os.FileInfo, error) {
			if _, ok := f.links[p]; ok {
				return fakeFileInfo{name: filepath.Base(p), mode: os.ModeSymlink}, nil
			}
			if f.files[p] {
				return fakeFileInfo{name: filepath.Base(p), mode: 0o755}, nil
			}
			return nil, &os.PathError{Op: "lstat", Path: p, Err: os.ErrNotExist}
		},
		Readlink: func(p string) (string, error) {
			if dest, ok := f.links[p]; ok {
				return dest, nil
			}
			return "", &os.PathError{Op: "readlink", Path: p, Err: errors.New("not a symlink")}
		},
		Symlink: func(oldname, newname string) error {
			if _, ok := f.links[newname]; ok {
				return os.ErrExist
			}
			f.links[newname] = oldname
			f.symlinks = append(f.symlinks, newname)
			return nil
		},
		Remove: func(p string) error {
			if _, ok := f.links[p]; !ok {
				return os.ErrNotExist
			}
			delete(f.links, p)
			f.removed = append(f.removed, p)
			return nil
		},
		MkdirAll: func(dir string, _ os.FileMode) error {
			f.writable[dir] = true
			return nil
		},
	}
}

const bundleCDX = "/Applications/cdx-desktop.app/Contents/MacOS/cdx"

func TestResolveCLIDirPrefersLocalBinThenKnownPATH(t *testing.T) {
	home := "/Users/me"
	all := func(dirs ...string) func(string) bool {
		return func(dir string) bool {
			for _, d := range dirs {
				if d == dir {
					return true
				}
			}
			return false
		}
	}
	for _, tc := range []struct {
		name     string
		path     string
		usable   func(string) bool
		wantDir  string
		wantOnP  bool
	}{
		{
			name:    "local bin on PATH wins over /usr/local/bin",
			path:    "/Users/me/.local/bin:/usr/local/bin:/usr/bin",
			usable:  all("/Users/me/.local/bin", "/usr/local/bin"),
			wantDir: "/Users/me/.local/bin", wantOnP: true,
		},
		{
			name:    "local bin missing from PATH picks /usr/local/bin",
			path:    "/usr/local/bin:/usr/bin:/bin",
			usable:  all("/usr/local/bin", "/usr/bin"),
			wantDir: "/usr/local/bin", wantOnP: true,
		},
		{
			name:    "homebrew bin when it is the only writable PATH dir",
			path:    "/opt/homebrew/bin:/usr/bin",
			usable:  all("/opt/homebrew/bin"),
			wantDir: "/opt/homebrew/bin", wantOnP: true,
		},
		{
			name:    "other writable PATH directory",
			path:    "/Users/me/apps/bin:/usr/bin",
			usable:  all("/Users/me/apps/bin"),
			wantDir: "/Users/me/apps/bin", wantOnP: true,
		},
		{
			name:    "nothing writable falls back to local bin off PATH",
			path:    "/usr/bin:/bin:/usr/sbin:/sbin",
			usable:  all(),
			wantDir: "/Users/me/.local/bin", wantOnP: false,
		},
		{
			name:    "empty PATH falls back to local bin off PATH",
			path:    "",
			usable:  all(),
			wantDir: "/Users/me/.local/bin", wantOnP: false,
		},
	} {
		dir, inPATH := resolveCLIDir(home, tc.path, tc.usable)
		if dir != tc.wantDir || inPATH != tc.wantOnP {
			t.Errorf("%s: resolveCLIDir = (%q, %v), want (%q, %v)", tc.name, dir, inPATH, tc.wantDir, tc.wantOnP)
		}
	}
}

func TestInstallCLICreatesSymlinkIntoPATH(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	f.writable["/Users/me/.local/bin"] = true

	res, err := installCLI(f.deps())
	if err != nil {
		t.Fatalf("installCLI: %v", err)
	}
	if res.Link != "/Users/me/.local/bin/cdx" || res.Target != bundleCDX {
		t.Fatalf("result = %+v", res)
	}
	if !res.InPATH || res.AlreadyInstalled {
		t.Fatalf("result flags = %+v", res)
	}
	if got := f.links[res.Link]; got != bundleCDX {
		t.Fatalf("symlink %s -> %q, want %q", res.Link, got, bundleCDX)
	}
}

func TestInstallCLIIsIdempotent(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	f.writable["/Users/me/.local/bin"] = true
	f.links["/Users/me/.local/bin/cdx"] = bundleCDX

	res, err := installCLI(f.deps())
	if err != nil {
		t.Fatalf("installCLI: %v", err)
	}
	if !res.AlreadyInstalled {
		t.Fatalf("AlreadyInstalled = false, want true: %+v", res)
	}
	if len(f.symlinks) != 0 {
		t.Fatalf("install re-created the link: %v", f.symlinks)
	}
}

func TestInstallCLIDoesNotOverwriteAnotherCDX(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	f.writable["/Users/me/.local/bin"] = true
	f.links["/Users/me/.local/bin/cdx"] = "/opt/other/bin/cdx"

	res, err := installCLI(f.deps())
	if err == nil {
		t.Fatalf("installCLI over an existing other link succeeded: %+v", res)
	}
	if !strings.Contains(err.Error(), "未覆盖") {
		t.Fatalf("error %q should explain it did not overwrite", err)
	}
	if f.links["/Users/me/.local/bin/cdx"] != "/opt/other/bin/cdx" {
		t.Fatalf("existing link changed: %q", f.links["/Users/me/.local/bin/cdx"])
	}

	// A plain file named cdx is left alone too.
	f2 := newMemCLI()
	f2.execs[bundleCDX] = true
	f2.writable["/Users/me/.local/bin"] = true
	f2.files["/Users/me/.local/bin/cdx"] = true
	if _, err := installCLI(f2.deps()); err == nil || !strings.Contains(err.Error(), "未覆盖") {
		t.Fatalf("installCLI over a regular file = %v, want a no-overwrite error", err)
	}
	if !f2.files["/Users/me/.local/bin/cdx"] {
		t.Fatal("regular file was removed")
	}
}

func TestInstallCLIFallsBackOffPATH(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	f.path = "/usr/bin:/bin"

	res, err := installCLI(f.deps())
	if err != nil {
		t.Fatalf("installCLI: %v", err)
	}
	if res.Link != "/Users/me/.local/bin/cdx" || res.InPATH {
		t.Fatalf("result = %+v, want ~/.local/bin off PATH", res)
	}
	if f.links[res.Link] != bundleCDX {
		t.Fatalf("symlink not created: %v", f.links)
	}
	if !f.writable["/Users/me/.local/bin"] {
		t.Fatal("~/.local/bin was not created")
	}
}

func TestInstallCLIRejectsAppTranslocation(t *testing.T) {
	f := newMemCLI()
	f.exe = "/private/var/folders/x/AppTranslocation/ABC-123/d/cdx-desktop.app/Contents/MacOS/cdx-app"
	f.writable["/Users/me/.local/bin"] = true

	if _, err := installCLI(f.deps()); err == nil || !strings.Contains(err.Error(), "应用程序") {
		t.Fatalf("installCLI from AppTranslocation = %v, want a move-to-Applications error", err)
	}
	if len(f.symlinks) != 0 {
		t.Fatalf("created links from a transient path: %v", f.symlinks)
	}
}

func TestInstallCLIFallsBackToResolvedCDX(t *testing.T) {
	f := newMemCLI()
	f.writable["/Users/me/.local/bin"] = true
	f.env["CDX_BIN"] = "/opt/custom/cdx"

	res, err := installCLI(f.deps())
	if err != nil {
		t.Fatalf("installCLI: %v", err)
	}
	if res.Target != "/opt/custom/cdx" {
		t.Fatalf("target = %q, want the CDX_BIN fallback", res.Target)
	}
}

func TestUninstallCLIRemovesOnlyLinksToCurrentApp(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	f.writable["/Users/me/.local/bin"] = true
	f.links["/Users/me/.local/bin/cdx"] = bundleCDX
	f.links["/usr/local/bin/cdx"] = "/somewhere/else/cdx"
	f.files["/opt/homebrew/bin/cdx"] = true

	res, err := uninstallCLI(f.deps())
	if err != nil {
		t.Fatalf("uninstallCLI: %v", err)
	}
	if !res.Removed || res.Link != "/Users/me/.local/bin/cdx" {
		t.Fatalf("result = %+v", res)
	}
	if _, ok := f.links["/Users/me/.local/bin/cdx"]; ok {
		t.Fatal("current-app link was not removed")
	}
	if f.links["/usr/local/bin/cdx"] != "/somewhere/else/cdx" {
		t.Fatal("a link pointing elsewhere was touched")
	}
	if !f.files["/opt/homebrew/bin/cdx"] {
		t.Fatal("a regular file was removed")
	}
}

func TestUninstallCLIReportsNothingToRemove(t *testing.T) {
	f := newMemCLI()
	f.execs[bundleCDX] = true
	res, err := uninstallCLI(f.deps())
	if err != nil {
		t.Fatalf("uninstallCLI: %v", err)
	}
	if res.Removed {
		t.Fatalf("Removed = true with nothing installed: %+v", res)
	}
}

func TestDirWritable(t *testing.T) {
	tmp := t.TempDir()
	file := filepath.Join(tmp, "plain")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !dirWritable(tmp) {
		t.Errorf("dirWritable(%q) = false, want true", tmp)
	}
	if dirWritable(file) {
		t.Errorf("dirWritable(%q) = true for a regular file", file)
	}
	if !dirWritable(filepath.Join(tmp, "new", "bin")) {
		t.Errorf("dirWritable on a creatable path = false, want true")
	}
	if dirWritable("/nonexistent-cdx-root-xyz/bin") {
		t.Errorf("dirWritable on an unterminated path = true, want false")
	}
}

// TestInstallCLIWithRealFilesystem runs the production filesystem functions
// against a throwaway home and app bundle.
func TestInstallCLIWithRealFilesystem(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	localBin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(localBin, 0o755); err != nil {
		t.Fatal(err)
	}
	appDir := filepath.Join(root, "cdx-desktop.app", "Contents", "MacOS")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(appDir, "cdx-app")
	bundled := filepath.Join(appDir, "cdx")
	for _, p := range []string{exe, bundled} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	d := cliInstallDefaults()
	d.Home = func() (string, error) { return home, nil }
	d.Exe = func() (string, error) { return exe, nil }
	d.ShellEnv = func() []string { return []string{"PATH=" + localBin + ":/usr/bin:/bin"} }
	d.Getenv = func(string) string { return "" }

	res, err := installCLI(d)
	if err != nil {
		t.Fatalf("installCLI: %v", err)
	}
	got, err := os.Readlink(res.Link)
	if err != nil {
		t.Fatalf("Readlink(%s): %v", res.Link, err)
	}
	if got != bundled {
		t.Fatalf("link target = %q, want %q", got, bundled)
	}
	if _, err := installCLI(d); err != nil {
		t.Fatalf("second installCLI: %v", err)
	}
	u, err := uninstallCLI(d)
	if err != nil || !u.Removed {
		t.Fatalf("uninstallCLI = %+v, %v", u, err)
	}
	if _, err := os.Lstat(res.Link); !os.IsNotExist(err) {
		t.Fatalf("link still exists after uninstall: %v", err)
	}
}
