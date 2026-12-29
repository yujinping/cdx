package e2e

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// buildHeadlessDesktop builds the real desktop binary with the vivahead tag so
// its VIVA_HEADLESS=1 line protocol is compiled in (one build per test run).
var (
	headlessOnce sync.Once
	headlessPath string
	headlessErr  error
)

func headlessDesktop(t testing.TB) string {
	t.Helper()
	headlessOnce.Do(func() {
		dir, err := os.MkdirTemp("", "cdx-desktop-headless-")
		if err != nil {
			headlessErr = err
			return
		}
		headlessPath = filepath.Join(dir, "cdx-desktop-headless")
		cmd := exec.Command("go", "build", "-tags", "vivahead", "-o", headlessPath, ".")
		cmd.Dir = filepath.Join(repoRoot(), "desktop")
		if out, err := cmd.CombinedOutput(); err != nil {
			headlessErr = fmt.Errorf("build cdx-desktop (-tags vivahead): %w\n%s", err, out)
		}
	})
	if headlessErr != nil {
		t.Fatal(headlessErr)
	}
	return headlessPath
}

func cleanupHeadless() {
	if headlessPath != "" {
		_ = os.RemoveAll(filepath.Dir(headlessPath))
	}
}

// headlessProc is one subprocess running the Viva headless line protocol.
type headlessProc struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	Stderr *bytes.Buffer
}

// send writes one protocol request and reads lines until the final ok/error line.
func (p *headlessProc) send(t testing.TB, timeout time.Duration, request string) ([]string, string) {
	t.Helper()
	if _, err := io.WriteString(p.in, request+"\n"); err != nil {
		t.Fatalf("写入 %q 失败：%v\nstderr: %s", request, err, p.Stderr)
	}
	deadline := time.Now().Add(timeout)
	var lines []string
	for {
		line, err := p.readline(deadline)
		if err != nil {
			t.Fatalf("读取 %q 的回复失败：%v\nstderr: %s", request, err, p.Stderr)
		}
		if strings.HasPrefix(line, "ok") || strings.HasPrefix(line, "error") {
			if strings.HasPrefix(line, "error") {
				t.Fatalf("协议命令 %q 失败：%s\nstderr: %s", request, line, p.Stderr)
			}
			return lines, line
		}
		lines = append(lines, line)
	}
}

func (p *headlessProc) readline(deadline time.Time) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := p.out.ReadString('\n')
		ch <- result{strings.TrimRight(line, "\r\n"), err}
	}()
	select {
	case r := <-ch:
		return r.line, r.err
	case <-time.After(time.Until(deadline)):
		return "", fmt.Errorf("等待回复超时")
	}
}

// TestHeadlessProtocolSmoke is the subprocess smoke the spec requires (§9.3):
// the real cdx-desktop binary, built with -tags vivahead and started with
// VIVA_HEADLESS=1, drives a real cdx daemon + fake codex over the line
// protocol (sequential: one desktop process at a time because of single-instance).
func TestHeadlessProtocolSmoke(t *testing.T) {
	root := repoRoot()
	bin := cdxBinary(t)
	desktopBin := headlessDesktop(t)

	stateDir := t.TempDir()
	homeDir := t.TempDir()
	codexHome := filepath.Join(t.TempDir(), "codex-home")
	if err := os.MkdirAll(codexHome, 0o755); err != nil {
		t.Fatalf("codex home: %v", err)
	}
	codexBin := filepath.Join(root, "e2e", "fake-codex", "fake_codex.py")
	if v := os.Getenv("CDX_E2E_CODEX_BIN"); v != "" {
		codexBin = v
	}

	env := startEnv(map[string]string{
		"HOME":               homeDir,
		"CDX_STATE_DIR":      stateDir,
		"CDX_BIN":            bin,
		"CODEX_BIN":          codexBin,
		"CODEX_HOME":         codexHome,
		"FAKE_SCENARIO":      "plain",
		"FAKE_DELAY":         "0.05",
		"FAKE_ROLLOUT":       "1",
		"CDX_DESKTOP_CONFIG": filepath.Join(stateDir, "desktop-config.json"),
		"VIVA_HEADLESS":      "1",
	})

	cmd := exec.Command(desktopBin)
	cmd.Dir = root
	cmd.Env = env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	stderr := new(bytes.Buffer)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start cdx-desktop: %v", err)
	}
	proc := &headlessProc{cmd: cmd, in: stdin, out: bufio.NewReader(stdout), Stderr: stderr}
	t.Cleanup(func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
		}
		if t.Failed() {
			t.Logf("cdx-desktop stderr:\n%s", stderr.String())
		}
		// 停掉这次冒烟启动的 cdx 守护进程（cdx start 在后台留下的那一个）。
		stop := exec.Command(bin, "stop")
		stop.Env = env
		if out, err := stop.CombinedOutput(); err != nil {
			t.Logf("cdx stop: %v\n%s", err, out)
		}
	})

	// 0) 先等应用首帧就绪的那一行「ok ready WxH ...」。
	ready, err := proc.readline(time.Now().Add(40 * time.Second))
	if err != nil {
		t.Fatalf("等待 headless ready 失败：%v\nstderr: %s", err, stderr)
	}
	if !strings.HasPrefix(ready, "ok") || !strings.Contains(ready, "1200x800") {
		t.Fatalf("headless ready 行 = %q", ready)
	}

	// 1) 连上守护进程，顶栏出现产品名。
	proc.send(t, 40*time.Second, "expect text 已连接 within 20000")
	proc.send(t, 10*time.Second, "expect text CDX within 2000")

	// 2) 窗口尺寸与控件树：顶栏「新对话」可寻址。
	_, size := proc.send(t, 5*time.Second, "size")
	if !strings.Contains(size, "1200x800") {
		t.Fatalf("size = %q，想要 1200x800", size)
	}
	tree, _ := proc.send(t, 5*time.Second, "tree 新对话")
	if len(tree) == 0 || !strings.Contains(strings.Join(tree, "\n"), "新对话") {
		t.Fatalf("tree 新对话 没有「新对话」控件：%v", tree)
	}

	// 3) 真点击 + 真输入：新对话 → 发「你好」→ 假 codex 的回答出现在会话区。
	proc.send(t, 10*time.Second, `click "新对话"`)
	proc.send(t, 10*time.Second, `click "消息"`)
	proc.send(t, 10*time.Second, "type 你好")
	proc.send(t, 10*time.Second, `click "发送"`)
	proc.send(t, 20*time.Second, "expect text 已处理 within 10000")

	// 4) 布局体检（只记录，不与其它用例的已知重叠混为一谈）。
	if problems, _ := proc.send(t, 10*time.Second, "layout"); len(problems) > 0 {
		t.Logf("layout 报告：%s", strings.Join(problems, " | "))
	}

	// 5) 正常退出：协议 quit → 进程结束。
	_, bye := proc.send(t, 10*time.Second, "quit")
	if !strings.HasPrefix(bye, "ok") {
		t.Fatalf("quit 回复 = %q", bye)
	}
}
