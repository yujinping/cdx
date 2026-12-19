package web

import (
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// 可在测试里替换，避免真的去启动 ps。
var processRSSBytes = readProcessRSSBytes

var runPS = func(pid int) (string, error) {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	return string(out), err
}

// readProcessRSSBytes 读取进程常驻内存（ps 输出单位 KB）。
func readProcessRSSBytes(pid int) (int64, bool) {
	if pid <= 0 {
		return 0, false
	}
	out, err := runPS(pid)
	if err != nil {
		return 0, false
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n * 1024, true
}

// handleDiag 只读诊断：cdx 与 app-server 子进程的 RSS、goroutine 数与线程计数。
// 不返回任何会话内容。
func (s *Server) handleDiag(w http.ResponseWriter, r *http.Request) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cdxRSS := int64(ms.Sys)
	if rss, ok := processRSSBytes(os.Getpid()); ok {
		cdxRSS = rss
	}
	pid := s.cfg.Client.PID()
	appServer := map[string]any{"pid": pid, "rssBytes": nil}
	if pid > 0 {
		if rss, ok := processRSSBytes(pid); ok {
			appServer["rssBytes"] = rss
		}
	}
	sendJSON(w, 200, map[string]any{
		"ok":          true,
		"cdxRssBytes": cdxRSS,
		"appServer":   appServer,
		"goroutines":  runtime.NumGoroutine(),
		"uptimeMs":    time.Since(s.start).Milliseconds(),
		"threads":     s.cfg.Client.TrackedThreads(),
	})
}
