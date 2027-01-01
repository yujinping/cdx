// Command cdx runs CDX. One binary replaces the old cdx.sh: it daemonizes
// itself, keeps the pid/token/session/log files, and exposes start/stop/status.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	cdxweb "github.com/yujinping/cdx"
	"github.com/yujinping/cdx/internal/appserver"
	"github.com/yujinping/cdx/internal/cdxpath"
	"github.com/yujinping/cdx/internal/kernel"
	"github.com/yujinping/cdx/internal/modelgw/configured"
	modelgwHost "github.com/yujinping/cdx/internal/modelgw/host"
	"github.com/yujinping/cdx/internal/version"
	"github.com/yujinping/cdx/internal/web"
)

const (
	defaultPort     = 5299
	maxPortTries    = 12
	logMaxBytes     = 5 << 20
	lifetimeFDEnv   = "CDX_DESKTOP_LIFETIME_FD"
	lifetimeChildFD = 3
)

type paths struct {
	dir     string
	pid     string
	port    string
	exe     string
	lock    string
	log     string
	token   string
	session string
}

func main() {
	if len(os.Args) < 2 {
		usage(os.Stdout)
		os.Exit(2)
	}
	cmd := os.Args[1]
	switch cmd {
	case "start":
		if err := startCommand(); err != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+err.Error())
			os.Exit(1)
		}
	case "stop":
		if err := stop(); err != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+err.Error())
			os.Exit(1)
		}
	case "restart":
		if err := restartCommand(); err != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+err.Error())
			os.Exit(1)
		}
	case "status":
		if err := status(); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
			os.Exit(1)
		}
	case "run":
		if err := runCommand(); err != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+err.Error())
			os.Exit(1)
		}
	case "modelgw":
		if err := modelgwCommand(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+err.Error())
			os.Exit(1)
		}
	case "version", "-v", "--version":
		fmt.Printf("cdx %s (CDX)\n", version.Version)
	case "help", "-h", "--help":
		usage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "cdx: 未知命令 %q\n\n", cmd)
		usage(os.Stderr)
		os.Exit(2)
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `cdx — Codex CLI 的本地网页 GUI

用法:
  cdx start      后台启动（打开浏览器；已运行则打印地址）
  cdx stop       停止后台服务
  cdx restart    重启后台服务（不打开浏览器）
  cdx status     查看运行状态
  cdx run        前台运行（调试用，Ctrl+C 退出）
  cdx modelgw    模型网关账号（login/logout/status）
  cdx version    版本号

环境变量:
  CDX_PORT        起始端口（默认 5299，被占用时自动 +1）
  CDX_BIND        绑定地址（默认 127.0.0.1）
  CDX_STATE_DIR   状态目录（默认 <配置目录>/states，通常 ~/.config/cdx/states）
  CDX_CONFIG_DIR  配置目录（默认 $XDG_CONFIG_HOME/cdx 或 ~/.config/cdx）
  CDX_NO_OPEN=1   启动后不打开浏览器
  CODEX_BIN       codex 可执行文件（默认 PATH 里的 codex）

状态文件: ~/.config/cdx/states/{cdx.pid,cdx.port,token,session-id,cdx.log}
配置文件: ~/.config/cdx/{settings.json,openers.json,workspaces.json,pricing.json,model-gateway-config.toml}
`)
}

func statePaths() paths {
	dirs := resolvedDirs()
	if dirs.ExplicitState {
		return pathsFor(dirs.StateDir)
	}
	legacy := pathsFor(dirs.LegacyStateDir)
	if legacyDaemonActive(legacy) {
		return legacy
	}
	result := cdxpath.MigrateState(dirs.LegacyStateDir, dirs.StateDir)
	printWarnings(result.Warnings)
	if result.Failed {
		return legacy
	}
	return pathsFor(dirs.StateDir)
}

func pathsFor(dir string) paths {
	return paths{
		dir:     dir,
		pid:     filepath.Join(dir, "cdx.pid"),
		port:    filepath.Join(dir, "cdx.port"),
		exe:     filepath.Join(dir, "cdx.exe"),
		lock:    filepath.Join(dir, "cdx.lock"),
		log:     filepath.Join(dir, "cdx.log"),
		token:   filepath.Join(dir, "token"),
		session: filepath.Join(dir, "session-id"),
	}
}

func resolvedDirs() cdxpath.Dirs {
	home, _ := os.UserHomeDir()
	return cdxpath.Resolve(os.Getenv, home)
}

func migrateConfigFiles() (string, map[string]string, []error) {
	cfgDir := configDir()
	dirs := resolvedDirs()
	source := dirs.LegacyStateDir
	if dirs.ExplicitState {
		source = dirs.StateDir
	}
	legacy, warnings := kernel.MigrateConfigFiles(source, cfgDir)
	// A daemon spawned by `cdx start` receives the resolved new state directory
	// through CDX_STATE_DIR. If the parent could not finish migrating an old
	// config file from ~/.codex-web, keep that source visible to the child too.
	defaultState := filepath.Join(dirs.ConfigDir, cdxpath.StateDirName)
	if dirs.ExplicitState && dirs.LegacyStateDir != "" && filepath.Clean(dirs.StateDir) == filepath.Clean(defaultState) && filepath.Clean(dirs.LegacyStateDir) != filepath.Clean(source) {
		more, moreWarnings := kernel.MigrateConfigFiles(dirs.LegacyStateDir, cfgDir)
		warnings = append(warnings, moreWarnings...)
		for name, path := range more {
			if legacy[name] == "" {
				legacy[name] = path
			}
		}
	}
	return cfgDir, legacy, warnings
}

func printWarnings(warnings []error) {
	for _, warning := range warnings {
		if warning != nil {
			fmt.Fprintln(os.Stderr, "cdx: "+warning.Error())
		}
	}
}

// legacyDaemonActive keeps an old daemon usable while cdx upgrades in place:
// moving its pid, token and credentials would split the running process from
// the state the new CLI reads. A stale pid file alone is not enough; the
// daemon must also answer its health check.
func legacyDaemonActive(p paths) bool {
	if _, ok := running(p); ok {
		return true
	}
	portRaw, err := os.ReadFile(p.port)
	if err != nil {
		return false
	}
	port, _ := strconv.Atoi(strings.TrimSpace(string(portRaw)))
	tokenRaw, err := os.ReadFile(p.token)
	if err != nil || port <= 0 {
		return false
	}
	token := strings.TrimSpace(string(tokenRaw))
	if token == "" {
		return false
	}
	client := &http.Client{Timeout: 600 * time.Millisecond}
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/health", port), nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Auth-Token", token)
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK
}

// configDir resolves the user-editable config directory (CDX_CONFIG_DIR,
// $XDG_CONFIG_HOME/cdx, ~/.config/cdx).
func configDir() string {
	home, _ := os.UserHomeDir()
	return kernel.ResolveConfigDir(os.Getenv, home)
}

func startCommand() error {
	lifetime, err := takeInheritedLifetime()
	if err != nil {
		return err
	}
	if lifetime != nil {
		defer lifetime.Close()
	}
	return startWithLifetime(lifetime)
}

func restartCommand() error {
	lifetime, err := takeInheritedLifetime()
	if err != nil {
		return err
	}
	if lifetime != nil {
		defer lifetime.Close()
	}
	restart()
	// Restart keeps the existing tab and URL valid; only `start` opens a
	// browser window.
	_ = os.Setenv("CDX_NO_OPEN", "1")
	return startWithLifetime(lifetime)
}

func startWithLifetime(lifetime *os.File) error {
	_, _, configWarnings := migrateConfigFiles()
	printWarnings(configWarnings)
	p := statePaths()
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return fmt.Errorf("无法创建状态目录 %s: %w", p.dir, err)
	}
	if info, ok := running(p); ok {
		fmt.Printf("CDX 已在运行（pid %d）\n  %s\n", info.pid, info.url)
		return nil
	}
	cleanup(p)
	token, err := ensureSecret(p.token, web.RandomToken)
	if err != nil {
		return err
	}
	session, err := ensureSecret(p.session, web.RandomSessionID)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath(codexBin()); err != nil {
		return fmt.Errorf("找不到 codex 可执行文件（%s）；请先安装 Codex CLI 或设置 CODEX_BIN", codexBin())
	}
	if err := rotateLog(p.log); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	logFile, err := os.OpenFile(p.log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("无法写日志 %s: %w", p.log, err)
	}
	defer logFile.Close()

	cmd := exec.Command(self, "run")
	cmd.Dir, _ = os.Getwd()
	cmd.Env = withoutLifetimeEnv(os.Environ())
	cmd.Env = append(cmd.Env,
		"CDX_DAEMON=1",
		"CDX_NO_OPEN=1",
		"CDX_STATE_DIR="+p.dir,
		"CDX_PORT="+strconv.Itoa(portStart()),
		"CODEX_WEB_TOKEN="+token,
		"CODEX_WEB_SESSION="+session,
	)
	if lifetime != nil {
		cmd.ExtraFiles = []*os.File{lifetime}
		cmd.Env = append(cmd.Env, lifetimeFDEnv+"="+strconv.Itoa(lifetimeChildFD))
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动失败: %w", err)
	}
	child := cmd.Process.Pid
	_ = cmd.Process.Release()

	port, err := waitReady(p, self, token, 20*time.Second)
	if err != nil {
		// Do not leave a half-started child behind; the next start would race it
		// for the port and the shared pid/port files.
		_ = syscall.Kill(-child, syscall.SIGKILL)
		cleanupIf(p, child)
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, token)
	fmt.Printf("CDX v%s 已启动（pid %d）\n  %s\n", version.Version, pidOf(p), url)
	if os.Getenv("CDX_NO_OPEN") != "1" {
		openBrowser(url)
	}
	return nil
}

// restart keeps the port the running instance used, so the URL handed out by
// status stays valid across a restart.
func restart() {
	p := statePaths()
	if info, ok := running(p); ok {
		_ = os.Setenv("CDX_PORT", strconv.Itoa(info.port))
	}
	_ = stop()
}

func stop() error {
	p := statePaths()
	info, ok := running(p)
	if !ok {
		cleanup(p)
		fmt.Println("CDX 未运行")
		return nil
	}
	proc, err := os.FindProcess(info.pid)
	if err != nil {
		cleanup(p)
		return nil
	}
	_ = proc.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if !alive(info.pid) {
			cleanup(p)
			fmt.Printf("已停止 CDX（pid %d）\n", info.pid)
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = proc.Signal(syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
	cleanup(p)
	fmt.Printf("已强制停止 CDX（pid %d）\n", info.pid)
	return nil
}

func status() error {
	p := statePaths()
	info, ok := running(p)
	if !ok {
		return errors.New("CDX 未运行")
	}
	fmt.Printf("CDX 运行中\n  pid:  %d\n  端口: %d\n  地址: %s\n  日志: %s\n",
		info.pid, info.port, info.url, p.log)
	return nil
}

func runCommand() error {
	lifetime, err := takeInheritedLifetime()
	if err != nil {
		return err
	}
	if lifetime != nil {
		defer lifetime.Close()
	}
	return runWithLifetime(lifetime)
}

func runWithLifetime(lifetime *os.File) error {
	cfgDir, legacyConfig, configWarnings := migrateConfigFiles()
	printWarnings(configWarnings)
	p := statePaths()
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(p.lock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("无法打开运行锁: %w", err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("已有另一个 CDX 实例在运行")
	}
	defer func() { _ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN) }()
	token, err := ensureSecret(p.token, web.RandomToken)
	if err != nil {
		return err
	}
	if v := os.Getenv("CODEX_WEB_TOKEN"); v != "" {
		token = v
	}
	session, err := ensureSecret(p.session, web.RandomSessionID)
	if err != nil {
		return err
	}
	if v := os.Getenv("CODEX_WEB_SESSION"); v != "" {
		session = v
	}
	bin := codexBin()
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	if err := writeFile(p.pid, strconv.Itoa(os.Getpid()), 0o644); err != nil {
		return err
	}
	defer func() {
		cleanupIf(p, os.Getpid())
	}()

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if lifetime != nil {
		go watchLifetime(lifetime, cancel)
	}
	gatewayConfig := filepath.Join(cfgDir, kernel.GatewayConfigFileName)
	if legacy := legacyConfig[kernel.GatewayConfigFileName]; legacy != "" {
		gatewayConfig = legacy
	}
	modelHost := modelgwHost.NewHost()
	for _, warning := range configured.Install(modelHost, gatewayConfig, p.dir, os.LookupEnv, nil) {
		fmt.Fprintln(os.Stderr, "cdx: "+warning.Error())
	}
	if err := modelHost.Start(); err != nil {
		return err
	}
	defer modelHost.Close()
	if ctx.Err() != nil {
		return nil
	}
	cfg := web.Config{
		Version:          version.Version,
		Token:            token,
		SessionID:        session,
		Bind:             firstEnvDefault("127.0.0.1", "CDX_BIND", "CODEX_WEB_HOST"),
		Port:             portStart(),
		CWD:              cwd,
		StateDir:         p.dir,
		ConfigDir:        cfgDir,
		LegacyConfig:     legacyConfig,
		Public:           embeddedPublic(),
		Client:           appserver.New(bin, version.Version),
		CodexHome:        appserver.CodexHome(),
		ManagedProviders: modelHost,
		RequireAuth:      envTrue("CDX_REQUIRE_AUTH"),
		OnListen: func(port int) {
			_ = writeFile(p.port, strconv.Itoa(port), 0o644)
			_ = writeFile(p.exe, selfPath(), 0o644)
			if logPath := os.Getenv("CDX_DSH_TOKEN_LOG"); logPath != "" {
				line := fmt.Sprintf("dsh web: http://127.0.0.1:%d/?token=%s\n", port, token)
				_ = writeFile(logPath, line, 0o600)
			}
		},
	}
	return web.Run(ctx, cfg)
}

func watchLifetime(lifetime *os.File, cancel context.CancelFunc) {
	var buf [1]byte
	for {
		n, err := lifetime.Read(buf[:])
		if n > 0 {
			continue
		}
		if err != nil {
			cancel()
			return
		}
	}
}

func takeInheritedLifetime() (*os.File, error) {
	raw := strings.TrimSpace(os.Getenv(lifetimeFDEnv))
	if raw == "" {
		return nil, nil
	}
	if err := os.Unsetenv(lifetimeFDEnv); err != nil {
		return nil, fmt.Errorf("清除服务归属环境变量失败: %w", err)
	}
	fd, err := strconv.Atoi(raw)
	if err != nil || fd <= 2 || fd > 1<<20 {
		return nil, fmt.Errorf("服务归属描述符无效: %q", raw)
	}
	file := os.NewFile(uintptr(fd), "cdx-desktop-lifetime")
	if file == nil {
		return nil, fmt.Errorf("无法接管服务归属描述符 %d", fd)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("无法检查服务归属描述符 %d: %w", fd, err)
	}
	if info.Mode()&os.ModeNamedPipe == 0 {
		_ = file.Close()
		return nil, fmt.Errorf("服务归属描述符 %d 不是管道", fd)
	}
	syscall.CloseOnExec(fd)
	return file, nil
}

func withoutLifetimeEnv(env []string) []string {
	out := make([]string, 0, len(env))
	prefix := lifetimeFDEnv + "="
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			out = append(out, entry)
		}
	}
	return out
}

type runInfo struct {
	pid  int
	port int
	url  string
}

func running(p paths) (runInfo, bool) {
	pid := pidOf(p)
	if pid <= 0 || !alive(pid) {
		return runInfo{}, false
	}
	port := 0
	if b, err := os.ReadFile(p.port); err == nil {
		port, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if port == 0 {
		return runInfo{}, false
	}
	token, _ := os.ReadFile(p.token)
	url := fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, strings.TrimSpace(string(token)))
	return runInfo{pid: pid, port: port, url: url}, true
}

func waitReady(p paths, self, token string, timeout time.Duration) (int, error) {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 800 * time.Millisecond}
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(p.port); err == nil {
			port, _ := strconv.Atoi(strings.TrimSpace(string(b)))
			if port > 0 {
				req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/health", port), nil)
				req.Header.Set("X-Auth-Token", token)
				if res, err := client.Do(req); err == nil {
					res.Body.Close()
					if res.StatusCode == http.StatusOK {
						return port, nil
					}
				}
			}
		}
		pid := pidOf(p)
		if pid > 0 && !alive(pid) {
			return 0, fmt.Errorf("启动失败，日志见 %s\n%s", p.log, logTail(p.log, 12))
		}
		time.Sleep(200 * time.Millisecond)
	}
	return 0, fmt.Errorf("启动超时，日志见 %s\n%s", p.log, logTail(p.log, 12))
}

func ensureSecret(path string, gen func() string) (string, error) {
	if b, err := os.ReadFile(path); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v, nil
		}
	}
	v := gen()
	if err := writeFile(path, v, 0o600); err != nil {
		return "", fmt.Errorf("无法写 %s: %w", path, err)
	}
	return v, nil
}

func rotateLog(path string) error {
	st, err := os.Stat(path)
	if err != nil || st.Size() < logMaxBytes {
		return nil
	}
	_ = os.Remove(path + ".1")
	return os.Rename(path, path+".1")
}

func cleanup(p paths) {
	cleanupIf(p, 0)
}

// cleanupIf only removes the shared state files when they still belong to pid.
// Two racing children used to delete each other's pid/port files, leaving a
// running server that `cdx status` could no longer see.
func cleanupIf(p paths, pid int) {
	if pid == 0 || pidOf(p) == pid {
		for _, f := range []string{p.pid, p.port, p.exe} {
			_ = os.Remove(f)
		}
	}
}

func pidOf(p paths) int {
	b, err := os.ReadFile(p.pid)
	if err != nil {
		return 0
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return pid
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func writeFile(path, content string, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func selfPath() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		return resolved
	}
	return self
}

func codexBin() string {
	if v := firstEnv("CODEX_BIN"); v != "" {
		return v
	}
	return "codex"
}

func portStart() int {
	for _, key := range []string{"CDX_PORT", "PORT"} {
		if v := os.Getenv(key); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 && n < 65536 {
				return n
			}
		}
	}
	return defaultPort
}

func envTrue(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

func firstEnvDefault(value string, keys ...string) string {
	if v := firstEnv(keys...); v != "" {
		return v
	}
	return value
}

func logTail(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("cmd", "/c", "start", "", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		_ = cmd.Process.Release()
	}
}

func embeddedPublic() fs.FS {
	sub, err := fs.Sub(cdxweb.Public, "public")
	if err != nil {
		return cdxweb.Public
	}
	return sub
}
