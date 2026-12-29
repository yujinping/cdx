package kernel

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// ProcessRSSBytes is a seam for tests: it avoids actually spawning ps.
var ProcessRSSBytes = ReadProcessRSSBytes

// RunPS runs ps for one pid (tests stub it).
var RunPS = func(pid int) (string, error) {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	return string(out), err
}

// ReadProcessRSSBytes 读取进程常驻内存（ps 输出单位 KB）。
func ReadProcessRSSBytes(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	out, err := RunPS(pid)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n * 1024, true
}

// Diag 只读诊断：cdx 与 app-server 子进程的 RSS、goroutine 数与线程计数。
// 不返回任何会话内容。
func (k *Kernel) Diag() map[string]any {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cdxRSS := int64(ms.Sys)
	if rss, ok := ProcessRSSBytes(os.Getpid()); ok {
		cdxRSS = rss
	}
	pid := 0
	threads := 0
	if k.cfg.Client != nil {
		pid = k.cfg.Client.PID()
		threads = k.cfg.Client.TrackedThreads()
	}
	appServer := map[string]any{"pid": pid, "rssBytes": nil}
	if pid > 0 {
		if rss, ok := ProcessRSSBytes(pid); ok {
			appServer["rssBytes"] = rss
		}
	}
	return map[string]any{
		"ok":          true,
		"cdxRssBytes": cdxRSS,
		"appServer":   appServer,
		"goroutines":  runtime.NumGoroutine(),
		"uptimeMs":    time.Since(k.start).Milliseconds(),
		"threads":     threads,
	}
}
