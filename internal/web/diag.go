package web

import "net/http"

// handleDiag 只读诊断：cdx 与 app-server 子进程的 RSS、goroutine 数与线程计数。
// 不返回任何会话内容。
func (s *Server) handleDiag(w http.ResponseWriter, r *http.Request) {
	sendJSON(w, 200, s.k.Diag())
}
