package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// runDeps are the side-effecting dependencies of run, so tests never touch a
// real cdx process, network or clock.
type runDeps struct {
	getenv   func(string) string
	home     func() (string, error)
	exeDir   string
	isExec   func(string) bool
	lookPath func(string) (string, error)
	environ  func() []string
	runCmd   func(dir, name string, args []string, env []string) (stdout, stderr string, err error)
	client   *http.Client
	sleep    func(time.Duration)
	timeout  time.Duration
	poll     time.Duration
}

func defaultDeps() runDeps {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	return runDeps{
		getenv:   os.Getenv,
		home:     os.UserHomeDir,
		exeDir:   exeDir,
		isExec:   isExecutable,
		lookPath: exec.LookPath,
		environ:  os.Environ,
		runCmd:   execRun,
		client:   &http.Client{Timeout: 800 * time.Millisecond},
		sleep:    time.Sleep,
		timeout:  5 * time.Second,
		poll:     200 * time.Millisecond,
	}
}

func execRun(dir, name string, args []string, env []string) (string, string, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// resolveStateDir matches cmd/cdx: CDX_STATE_DIR, then CODEX_WEB_STATE_DIR,
// then ~/.codex-web.
func resolveStateDir(getenv func(string) string, home func() (string, error)) (string, error) {
	dir := strings.TrimSpace(getenv("CDX_STATE_DIR"))
	if dir == "" {
		dir = strings.TrimSpace(getenv("CODEX_WEB_STATE_DIR"))
	}
	if dir != "" {
		return dir, nil
	}
	h, err := home()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".codex-web"), nil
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

func buildURL(port int, token string) string {
	return fmt.Sprintf("http://127.0.0.1:%d/?token=%s", port, strings.TrimSpace(token))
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
// timeout expires.
func waitHealthy(ctx context.Context, client *http.Client, origin, token string, timeout, poll time.Duration, sleep func(time.Duration)) error {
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
			return ctx.Err()
		}
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, origin+"/api/health", nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-Auth-Token", token)
		res, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
			lastErr = fmt.Errorf("health 返回 HTTP %d", res.StatusCode)
		} else {
			lastErr = err
		}
		if !time.Now().Before(deadline) {
			if lastErr == nil {
				lastErr = errors.New("health 未响应")
			}
			return fmt.Errorf("等待 CDX 服务就绪超时: %w", lastErr)
		}
		sleep(poll)
	}
}

// runStart executes `cdx start` in dir and folds stderr into the error so the
// error window can show why it failed.
func runStart(runCmd func(dir, name string, args []string, env []string) (stdout, stderr string, err error), cdxPath string, env []string, dir string) error {
	stdout, stderr, err := runCmd(dir, cdxPath, []string{"start"}, env)
	if err == nil {
		return nil
	}
	detail := strings.TrimSpace(stderr)
	if detail == "" {
		detail = strings.TrimSpace(stdout)
	}
	if detail == "" {
		return fmt.Errorf("启动 CDX 失败: %w", err)
	}
	return fmt.Errorf("启动 CDX 失败: %w\n%s", err, detail)
}

// run resolves the state dir and cdx, ensures the service is up, and returns
// the page URL to load.
func run(deps runDeps) (string, error) {
	stateDir, err := resolveStateDir(deps.getenv, deps.home)
	if err != nil {
		return "", fmt.Errorf("解析状态目录失败: %w", err)
	}
	homeDir := ""
	if deps.home != nil {
		if h, herr := deps.home(); herr == nil {
			homeDir = h
		}
	}
	cdxPath, err := findCDX(deps.getenv, deps.exeDir, deps.isExec, deps.lookPath)
	if err != nil {
		return "", err
	}
	baseEnv := []string(nil)
	if deps.environ != nil {
		baseEnv = deps.environ()
	}
	if err := runStart(deps.runCmd, cdxPath, cdxEnv(baseEnv, homeDir), homeDir); err != nil {
		return "", err
	}
	port, token, err := readPortToken(stateDir)
	if err != nil {
		return "", err
	}
	if err := waitHealthy(context.Background(), deps.client, healthOrigin(port), token, deps.timeout, deps.poll, deps.sleep); err != nil {
		return "", err
	}
	return buildURL(port, token), nil
}

// errPageHTML is the inline error page shown when cdx-app cannot start.
func errPageHTML(err error) string {
	msg := html.EscapeString(err.Error())
	return `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>CDX 启动失败</title>
<style>
  :root { color-scheme: dark; }
  html, body { height: 100%; margin: 0; }
  body { display: grid; place-items: center; background: #1e1e1e; color: #e5e5e5; font: 14px/1.6 -apple-system, "PingFang SC", sans-serif; }
  main { max-width: 560px; padding: 24px; }
  h1 { font-size: 16px; margin: 0 0 12px; }
  pre { white-space: pre-wrap; word-break: break-word; background: #2a2a2a; border: 1px solid #3a3a3a; border-radius: 8px; padding: 12px; margin: 0 0 12px; }
  p { color: #a3a3a3; margin: 0; }
</style>
</head>
<body>
<main>
  <h1>CDX 启动失败</h1>
  <pre>` + msg + `</pre>
  <p>修复后重新打开 cdx-desktop 应用。</p>
</main>
</body>
</html>`
}
