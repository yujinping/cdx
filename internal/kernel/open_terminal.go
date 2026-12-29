package kernel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// TerminalLauncher launches a system terminal rooted at cwd.
type TerminalLauncher func(string) error

type terminalCommand struct {
	Path       string
	Args       []string
	NewConsole bool
	Wait       bool
}

type terminalDeps struct {
	getenv           func(string) string
	lookPath         func(string) (string, error)
	macDefaultBundle func() (string, error)
}

func systemTerminalDeps() terminalDeps {
	return terminalDeps{
		getenv:           os.Getenv,
		lookPath:         exec.LookPath,
		macDefaultBundle: macOSDefaultTerminalBundleID,
	}
}

func terminalCommandFor(goos, cwd string, deps terminalDeps) (terminalCommand, error) {
	find := func(names ...string) (string, bool) {
		for _, name := range names {
			if path, err := deps.lookPath(name); err == nil {
				return path, true
			}
		}
		return "", false
	}

	if goos == "darwin" || goos == "linux" {
		if configured := strings.TrimSpace(deps.getenv("TERMINAL")); configured != "" {
			path, err := deps.lookPath(configured)
			if err != nil {
				return terminalCommand{}, fmt.Errorf("无法找到 TERMINAL 指定的终端：%s", configured)
			}
			return terminalCommandWithDir(path, cwd), nil
		}
	}

	switch goos {
	case "darwin":
		openPath, ok := find("open")
		if !ok {
			return terminalCommand{}, errors.New("没有可用的系统终端启动器")
		}
		bundleID, err := deps.macDefaultBundle()
		if err != nil {
			return terminalCommand{}, fmt.Errorf("读取默认终端失败：%w", err)
		}
		if bundleID != "" {
			return terminalCommand{Path: openPath, Args: []string{"-b", bundleID, "--", cwd}, Wait: true}, nil
		}
		return terminalCommand{Path: openPath, Args: []string{"-a", "Terminal", "--", cwd}, Wait: true}, nil
	case "windows":
		path, ok := find("powershell.exe", "pwsh.exe")
		if !ok {
			return terminalCommand{}, errors.New("没有可用的系统终端")
		}
		return terminalCommand{Path: path, Args: []string{"-NoLogo", "-NoExit"}, NewConsole: true}, nil
	case "linux":
		if path, ok := find("xdg-terminal-exec"); ok {
			return terminalCommand{Path: path, Args: []string{"--dir=" + cwd}}, nil
		}
		if path, ok := find("gnome-terminal", "konsole", "xfce4-terminal", "kitty", "alacritty", "x-terminal-emulator"); ok {
			return terminalCommandWithDir(path, cwd), nil
		}
		return terminalCommand{}, errors.New("没有可用的终端，请安装或设置 TERMINAL")
	default:
		return terminalCommand{}, fmt.Errorf("不支持的操作系统：%s", goos)
	}
}

func terminalCommandWithDir(path, cwd string) terminalCommand {
	switch filepath.Base(path) {
	case "gnome-terminal", "xfce4-terminal":
		return terminalCommand{Path: path, Args: []string{"--working-directory=" + cwd}}
	case "konsole":
		return terminalCommand{Path: path, Args: []string{"--workdir", cwd}}
	case "alacritty":
		return terminalCommand{Path: path, Args: []string{"--working-directory", cwd}}
	case "kitty":
		return terminalCommand{Path: path, Args: []string{"--directory", cwd}}
	default:
		return terminalCommand{Path: path}
	}
}

func parseDefaultTerminalBundleID(data []byte) (string, error) {
	var doc struct {
		Handlers []map[string]any `json:"LSHandlers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("解析 LaunchServices 配置失败：%w", err)
	}
	for i := len(doc.Handlers) - 1; i >= 0; i-- {
		handler := doc.Handlers[i]
		if contentType, _ := handler["LSHandlerContentType"].(string); contentType != "public.unix-executable" {
			continue
		}
		for _, key := range []string{"LSHandlerRoleShell", "LSHandlerRoleAll"} {
			if bundleID, _ := handler[key].(string); bundleID != "" && bundleID != "-" {
				return bundleID, nil
			}
		}
	}
	return "", nil
}

func readDefaultTerminalBundleID(plistPath string) (string, error) {
	if _, err := os.Stat(plistPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("读取 LaunchServices 配置失败：%w", err)
	}
	output, err := exec.Command("/usr/bin/plutil", "-convert", "json", "-o", "-", plistPath).CombinedOutput()
	if err != nil {
		if message := strings.TrimSpace(string(output)); message != "" {
			return "", fmt.Errorf("解析 LaunchServices 配置失败：%w（%s）", err, message)
		}
		return "", fmt.Errorf("解析 LaunchServices 配置失败：%w", err)
	}
	return parseDefaultTerminalBundleID(output)
}

func macOSDefaultTerminalBundleID() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("无法定位用户目录：%w", err)
	}
	return readDefaultTerminalBundleID(filepath.Join(home, "Library", "Preferences", "com.apple.LaunchServices", "com.apple.launchservices.secure.plist"))
}

// SetTerminalLauncher replaces the terminal launcher (used by tests).
func (k *Kernel) SetTerminalLauncher(fn TerminalLauncher) { k.terminalLauncher = fn }

// OpenTerminal resolves rawPath (absolute, ~ or cwd-relative) to a directory
// (or the parent directory of a file) and opens the system terminal there.
// It returns the directory that was opened.
func (k *Kernel) OpenTerminal(store *Store, rawPath, rawCWD string) (string, error) {
	raw := strings.TrimSpace(rawPath)
	if raw == "" {
		return "", codedErr("bad_request", "缺少目标路径")
	}
	cwd := ""
	if c := strings.TrimSpace(rawCWD); c != "" {
		cwd = NormalizePath(c, store.Home)
	} else {
		cwd, _ = os.Getwd()
	}
	target := ExpandHome(raw, store.Home)
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	target = filepath.Clean(target)
	st, err := os.Stat(target)
	if err != nil {
		return "", codedErr("not_found", "目标不存在："+raw)
	}
	var dir string
	switch {
	case st.IsDir():
		dir = target
	case st.Mode().IsRegular():
		dir = filepath.Dir(target)
	default:
		return "", codedErr("bad_request", "目标既不是文件也不是目录")
	}
	launch := k.terminalLauncher
	if launch == nil {
		launch = launchSystemTerminal
	}
	if err := launch(dir); err != nil {
		return "", codedErr("failed", "打开终端失败："+err.Error())
	}
	store.Audit("file.open_terminal", map[string]any{"path": target, "cwd": dir})
	return dir, nil
}

func launchSystemTerminal(cwd string) error {
	command, err := terminalCommandFor(runtime.GOOS, cwd, systemTerminalDeps())
	if err != nil {
		return err
	}
	return launchTerminalCommand(command, cwd)
}

func launchTerminalCommand(command terminalCommand, cwd string) error {
	cmd := exec.Command(command.Path, command.Args...)
	cmd.Dir = cwd
	configureTerminalProcess(cmd, command.NewConsole)
	if command.Wait {
		output, err := cmd.CombinedOutput()
		if err != nil {
			if message := strings.TrimSpace(string(output)); message != "" {
				return fmt.Errorf("启动终端失败：%w（%s）", err, message)
			}
			return fmt.Errorf("启动终端失败：%w", err)
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动终端失败：%w", err)
	}
	if err := cmd.Process.Release(); err != nil {
		return fmt.Errorf("释放终端进程失败：%w", err)
	}
	return nil
}
