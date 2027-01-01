package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/internal/cdxpath"
)

// Deps are the side-effecting dependencies of Run, so tests never touch a
// real cdx process, network or clock.
type Deps struct {
	Getenv   func(string) string
	Home     func() (string, error)
	ExeDir   string
	IsExec   func(string) bool
	LookPath func(string) (string, error)
	Environ  func() []string
	// ShellEnv collects the login shell's environment; nil keeps the app's own.
	ShellEnv func() []string
	RunCmd   func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error)
	Client   *http.Client
	Sleep    func(time.Duration)
	Timeout  time.Duration
	Poll     time.Duration
}

func DefaultDeps() Deps {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	return Deps{
		Getenv:   os.Getenv,
		Home:     os.UserHomeDir,
		ExeDir:   exeDir,
		IsExec:   isExecutable,
		LookPath: exec.LookPath,
		Environ:  os.Environ,
		ShellEnv: ShellEnv,
		RunCmd:   execRunWithFiles,
		Client:   &http.Client{Timeout: 800 * time.Millisecond},
		Sleep:    time.Sleep,
		Timeout:  5 * time.Second,
		Poll:     200 * time.Millisecond,
	}
}

func execRunWithFiles(dir, name string, args []string, env []string, files []*os.File) (string, string, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	cmd.ExtraFiles = files
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

const (
	lifetimeFDEnv   = "CDX_DESKTOP_LIFETIME_FD"
	lifetimeChildFD = 3
)

// ServiceLease keeps the write ends of channels held by CDX processes created
// for this desktop. Closing it tells those processes that their owner exited.
// A reused process never holds one of these channels, so closing unused write
// ends cannot affect it.
type ServiceLease struct {
	once  sync.Once
	files []*os.File
	err   error
}

func (l *ServiceLease) add(file *os.File) {
	if l != nil && file != nil {
		l.files = append(l.files, file)
	}
}

// Close releases every ownership channel held for the desktop.
func (l *ServiceLease) Close() error {
	if l == nil {
		return nil
	}
	l.once.Do(func() {
		var errs []error
		for _, file := range l.files {
			if err := file.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
				errs = append(errs, err)
			}
		}
		l.err = errors.Join(errs...)
	})
	return l.err
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// resolveStateDirs matches cmd/cdx: explicit state overrides win, otherwise
// state lives under <configDir>/states with the legacy ~/.codex-web directory
// available as a read fallback for an old running daemon.
func resolveStateDirs(getenv func(string) string, home func() (string, error)) (cdxpath.Dirs, error) {
	h, err := home()
	if err != nil {
		return cdxpath.Dirs{}, err
	}
	return cdxpath.Resolve(getenv, h), nil
}

func resolveStateDir(getenv func(string) string, home func() (string, error)) (string, error) {
	dirs, err := resolveStateDirs(getenv, home)
	if err != nil {
		return "", err
	}
	return dirs.StateDir, nil
}

// cdxFallbackPaths are common install locations tried after PATH, because a
// Finder-launched .app gets a minimal PATH that lacks /usr/local/bin.
var cdxFallbackPaths = []string{"/usr/local/bin/cdx", "/opt/homebrew/bin/cdx"}

// findCDX resolves the cdx executable: CDX_BIN, then next to cdx-app, then
// PATH, then the common install locations.
func findCDX(getenv func(string) string, exeDir string, isExec func(string) bool, lookPath func(string) (string, error)) (string, error) {
	if v := strings.TrimSpace(getenv("CDX_BIN")); v != "" {
		return v, nil
	}
	if exeDir != "" {
		cand := filepath.Join(exeDir, "cdx")
		if isExec(cand) {
			return cand, nil
		}
	}
	if p, err := lookPath("cdx"); err == nil && p != "" {
		return p, nil
	}
	for _, cand := range cdxFallbackPaths {
		if isExec(cand) {
			return cand, nil
		}
	}
	return "", errors.New("找不到 cdx 可执行文件；请先安装 cdx，或用 CDX_BIN 指定路径")
}

func healthOrigin(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// systemDefaultPATH is used when the launching environment has no PATH.
const systemDefaultPATH = "/usr/bin:/bin:/usr/sbin:/sbin"

// augmentPATH keeps the existing PATH entries (deduped) and appends common
// tool directories. A Finder-launched .app gets PATH=/usr/bin:/bin:/usr/sbin:/sbin,
// which would otherwise hide codex (~/.local/bin) and cdx (/usr/local/bin).
func augmentPATH(pathValue, home string) string {
	seen := make(map[string]bool, 6)
	out := make([]string, 0, 8)
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		out = append(out, p)
	}
	for _, p := range strings.Split(pathValue, ":") {
		add(p)
	}
	if len(out) == 0 {
		for _, p := range strings.Split(systemDefaultPATH, ":") {
			add(p)
		}
	}
	if home != "" {
		add(filepath.Join(home, ".local", "bin"))
	}
	add("/usr/local/bin")
	add("/opt/homebrew/bin")
	if home != "" {
		add(filepath.Join(home, "go", "bin"))
	}
	return strings.Join(out, ":")
}

// cdxEnv returns base with CDX_NO_OPEN=1 forced and PATH augmented so `cdx
// start` can find codex and friends when launched from Finder.
func cdxEnv(base []string, home string) []string {
	pathValue := ""
	out := make([]string, 0, len(base)+2)
	for _, kv := range base {
		if strings.HasPrefix(kv, lifetimeFDEnv+"=") {
			continue
		}
		if strings.HasPrefix(kv, "CDX_NO_OPEN=") {
			continue
		}
		if strings.HasPrefix(kv, "PATH=") {
			if pathValue == "" {
				pathValue = strings.TrimPrefix(kv, "PATH=")
			}
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PATH="+augmentPATH(pathValue, home), "CDX_NO_OPEN=1")
	return out
}

func readPortToken(stateDir string) (int, string, error) {
	portPath := filepath.Join(stateDir, "cdx.port")
	portRaw, err := os.ReadFile(portPath)
	if err != nil {
		return 0, "", fmt.Errorf("读取端口文件 %s 失败: %w", portPath, err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(portRaw)))
	if err != nil || port <= 0 || port > 65535 {
		return 0, "", fmt.Errorf("端口文件 %s 内容无效: %q", portPath, strings.TrimSpace(string(portRaw)))
	}
	tokenPath := filepath.Join(stateDir, "token")
	tokenRaw, err := os.ReadFile(tokenPath)
	if err != nil {
		return 0, "", fmt.Errorf("读取令牌文件 %s 失败: %w", tokenPath, err)
	}
	token := strings.TrimSpace(string(tokenRaw))
	if token == "" {
		return 0, "", fmt.Errorf("令牌文件 %s 为空", tokenPath)
	}
	return port, token, nil
}

// waitHealthy polls GET <origin>/api/health (X-Auth-Token) until 200 OK or the
// timeout expires, and returns the payload of the answering daemon.
func waitHealthy(ctx context.Context, client *http.Client, origin, token string, timeout, poll time.Duration, sleep func(time.Duration)) (api.Health, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if poll <= 0 {
		poll = 200 * time.Millisecond
	}
	if client == nil {
		client = http.DefaultClient
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if ctx != nil && ctx.Err() != nil {
			return api.Health{}, ctx.Err()
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, origin+"/api/health", nil)
		if err != nil {
			return api.Health{}, err
		}
		req.Header.Set("X-Auth-Token", token)
		res, err := client.Do(req)
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				var health api.Health
				_ = json.Unmarshal(body, &health)
				return health, nil
			}
			lastErr = fmt.Errorf("health 返回 HTTP %d", res.StatusCode)
		} else {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			if lastErr == nil {
				lastErr = errors.New("health 未响应")
			}
			return api.Health{}, fmt.Errorf("等待 CDX 服务就绪超时: %w", lastErr)
		}
		sleep(poll)
	}
}

func stateDirCandidates(dirs cdxpath.Dirs) []string {
	out := []string{dirs.StateDir}
	if !dirs.ExplicitState && dirs.LegacyStateDir != "" && dirs.LegacyStateDir != dirs.StateDir {
		out = append(out, dirs.LegacyStateDir)
	}
	return out
}

func readReadyEndpoint(ctx context.Context, client *http.Client, dirs cdxpath.Dirs, timeout, poll time.Duration, sleep func(time.Duration)) (Endpoint, api.Health, error) {
	var lastErr error
	for _, dir := range stateDirCandidates(dirs) {
		port, token, err := readPortToken(dir)
		if err != nil {
			lastErr = err
			continue
		}
		origin := healthOrigin(port)
		perCandidate := 800 * time.Millisecond
		if timeout > 0 && timeout < perCandidate {
			perCandidate = timeout
		}
		health, err := waitHealthy(ctx, client, origin, token, perCandidate, poll, sleep)
		if err != nil {
			lastErr = err
			continue
		}
		return Endpoint{Base: origin, Token: token, Port: port}, health, nil
	}
	if lastErr == nil {
		lastErr = errors.New("找不到 CDX 状态目录")
	}
	return Endpoint{}, api.Health{}, lastErr
}

// requiredCapabilities 是这个桌面构建依赖的守护进程接口能力。/api/health
// 没列出它们，说明端口上跑着升级前留下的旧进程：`cdx start` 会直接复用它。
var requiredCapabilities = []string{api.CapabilityFileSave}

// missingCapabilities returns the required capabilities the daemon lacks.
func missingCapabilities(have []string) []string {
	var missing []string
	for _, want := range requiredCapabilities {
		found := false
		for _, got := range have {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, want)
		}
	}
	return missing
}

// runStart executes `cdx start` in dir and folds stderr into the error so the
// error window can show why it failed.
func runStart(runCmd func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error), cdxPath string, env []string, dir string, files []*os.File) error {
	return runCDXCommand(runCmd, cdxPath, "start", "启动", env, dir, files)
}

// runRestart executes `cdx restart`, stopping the running daemon and starting
// it again from the cdx we resolved (the desktop app's bundled copy).
func runRestart(runCmd func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error), cdxPath string, env []string, dir string, files []*os.File) error {
	return runCDXCommand(runCmd, cdxPath, "restart", "重启", env, dir, files)
}

func runCDXCommand(runCmd func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error), cdxPath, action, verb string, env []string, dir string, files []*os.File) error {
	stdout, stderr, err := runCmd(dir, cdxPath, []string{action}, env, files)
	if err == nil {
		return nil
	}
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		return fmt.Errorf("%s CDX 失败: %w", verb, err)
	}
	return fmt.Errorf("%s CDX 失败: %w\n%s", verb, err, detail)
}

func startWithLifetime(runCmd func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error), cdxPath string, env []string, dir string) (*os.File, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("创建 CDX 服务归属通道失败: %w", err)
	}
	commandEnv := withoutLifetimeEnv(env)
	commandEnv = append(commandEnv, lifetimeFDEnv+"="+fmt.Sprint(lifetimeChildFD))
	err = runStart(runCmd, cdxPath, commandEnv, dir, []*os.File{reader})
	_ = reader.Close()
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	return writer, nil
}

func restartWithLifetime(runCmd func(dir, name string, args []string, env []string, files []*os.File) (stdout, stderr string, err error), cdxPath string, env []string, dir string) (*os.File, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("创建 CDX 服务归属通道失败: %w", err)
	}
	commandEnv := withoutLifetimeEnv(env)
	commandEnv = append(commandEnv, lifetimeFDEnv+"="+fmt.Sprint(lifetimeChildFD))
	err = runRestart(runCmd, cdxPath, commandEnv, dir, []*os.File{reader})
	_ = reader.Close()
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	return writer, nil
}

func withoutLifetimeEnv(env []string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, lifetimeFDEnv+"=") {
			out = append(out, entry)
		}
	}
	return out
}

// Run resolves the state dir and cdx, ensures the service is up, and returns
// the endpoint and ownership channels tied to the services this launch created.
func Run(deps Deps) (Endpoint, *ServiceLease, error) {
	stateDirs, err := resolveStateDirs(deps.Getenv, deps.Home)
	if err != nil {
		return Endpoint{}, nil, fmt.Errorf("解析状态目录失败: %w", err)
	}
	homeDir := ""
	if deps.Home != nil {
		if h, herr := deps.Home(); herr == nil {
			homeDir = h
		}
	}
	cdxPath, err := findCDX(deps.Getenv, deps.ExeDir, deps.IsExec, deps.LookPath)
	if err != nil {
		return Endpoint{}, nil, err
	}
	baseEnv := []string(nil)
	if deps.Environ != nil {
		baseEnv = deps.Environ()
	}
	if deps.ShellEnv != nil {
		baseEnv = mergeEnv(baseEnv, deps.ShellEnv())
	}
	env := cdxEnv(baseEnv, homeDir)
	lease := &ServiceLease{}
	ok := false
	defer func() {
		if !ok {
			_ = lease.Close()
		}
	}()
	writer, err := startWithLifetime(deps.RunCmd, cdxPath, env, homeDir)
	lease.add(writer)
	if err != nil {
		return Endpoint{}, nil, err
	}
	ep, health, err := readReadyEndpoint(context.Background(), deps.Client, stateDirs, deps.Timeout, deps.Poll, deps.Sleep)
	if err != nil {
		return Endpoint{}, nil, err
	}
	if missing := missingCapabilities(health.Capabilities); len(missing) > 0 {
		// 端口上还是升级前启动的旧守护进程。用刚解析到的 cdx 重启一次，
		// 让服务端接口与本构建匹配，否则新功能（如文件保存）会静默失效。
		writer, err = restartWithLifetime(deps.RunCmd, cdxPath, env, homeDir)
		lease.add(writer)
		if err != nil {
			return Endpoint{}, nil, err
		}
		ep, health, err = readReadyEndpoint(context.Background(), deps.Client, stateDirs, deps.Timeout, deps.Poll, deps.Sleep)
		if err != nil {
			return Endpoint{}, nil, err
		}
		if missing = missingCapabilities(health.Capabilities); len(missing) > 0 {
			return Endpoint{}, nil, fmt.Errorf("CDX 后台服务版本过旧，缺少能力 %s；请手动运行 cdx restart 后重试", strings.Join(missing, "、"))
		}
	}
	ok = true
	return ep, lease, nil
}
