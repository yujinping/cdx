package web

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// threadUsage mirrors the app-server `thread/tokenUsage/updated` payload, which
// the front-end caches per conversation. The browser cache dies with the origin
// (port change), browser profile or site-data cleanup, so sessions resumed in a
// "fresh" client would show turn counts but no token/cache stats. Codex already
// writes every model call's usage into the thread rollout, so the server can
// rebuild the same snapshot on demand.
type rolloutTokenCounts struct {
	InputTokens           int64 `json:"input_tokens"`
	CachedInputTokens     int64 `json:"cached_input_tokens"`
	CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
	OutputTokens          int64 `json:"output_tokens"`
	ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
	TotalTokens           int64 `json:"total_tokens"`
}

type rolloutUsage struct {
	Total              rolloutTokenCounts
	Last               rolloutTokenCounts
	ModelContextWindow int64
}

// usageSnapshot is the camelCase shape the front-end already understands.
func (u rolloutUsage) snapshot() map[string]any {
	counts := func(c rolloutTokenCounts) map[string]any {
		return map[string]any{
			"inputTokens":           c.InputTokens,
			"cachedInputTokens":     c.CachedInputTokens,
			"cacheWriteInputTokens": c.CacheWriteInputTokens,
			"outputTokens":          c.OutputTokens,
			"reasoningOutputTokens": c.ReasoningOutputTokens,
			"totalTokens":           c.TotalTokens,
		}
	}
	m := map[string]any{"total": counts(u.Total), "last": counts(u.Last)}
	if u.ModelContextWindow > 0 {
		m["modelContextWindow"] = u.ModelContextWindow
	}
	return m
}

type usageCacheEntry struct {
	size  int64
	mtime time.Time
	usage *rolloutUsage
}

func codexHome() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// rolloutPathForThread finds the session file Codex wrote for a thread. Thread
// ids are unique, so a flat glob over the dated session folders is enough.
func rolloutPathForThread(threadID string) string {
	if threadID == "" || strings.ContainsAny(threadID, `/\`) {
		return ""
	}
	root := codexHome()
	if root == "" {
		return ""
	}
	pattern := "rollout-*-" + threadID + ".jsonl"
	for _, base := range []string{
		filepath.Join(root, "sessions"),
		filepath.Join(root, "archived_sessions"),
	} {
		matches, _ := filepath.Glob(filepath.Join(base, "*", "*", "*", pattern))
		if len(matches) == 0 {
			// Archived sessions are usually stored flat.
			matches, _ = filepath.Glob(filepath.Join(base, "*", pattern))
		}
		if len(matches) > 0 {
			return matches[0]
		}
	}
	return ""
}

// readTail reads up to n bytes from the end of the file.
func readTail(f *os.File, size, n int64) ([]byte, error) {
	if n > size {
		n = size
	}
	buf := make([]byte, n)
	_, err := f.ReadAt(buf, size-n)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return buf, nil
}

// lastTokenCount walks the rollout backwards and returns the newest
// token_count event. Usage only grows, so the last event is the session total.
func lastTokenCount(path string) (*rolloutUsage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	for _, chunk := range []int64{256 << 10, 2 << 20, 16 << 20} {
		data, err := readTail(f, st.Size(), chunk)
		if err != nil {
			return nil, err
		}
		lines := strings.Split(string(data), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			line := lines[i]
			if !strings.Contains(line, `"token_count"`) {
				continue
			}
			var ev struct {
				Type    string `json:"type"`
				Payload struct {
					Type string `json:"type"`
					Info struct {
						Total              rolloutTokenCounts `json:"total_token_usage"`
						Last               rolloutTokenCounts `json:"last_token_usage"`
						ModelContextWindow int64              `json:"model_context_window"`
					} `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal([]byte(line), &ev) != nil || ev.Payload.Type != "token_count" {
				continue
			}
			// A tail chunk may start mid-line; the first line of a partial
			// read can be truncated, but we scan from the end, so anything we
			// accept here is a complete line.
			return &rolloutUsage{
				Total:              ev.Payload.Info.Total,
				Last:               ev.Payload.Info.Last,
				ModelContextWindow: ev.Payload.Info.ModelContextWindow,
			}, nil
		}
		if int64(len(data)) >= st.Size() {
			break
		}
	}
	return nil, nil
}

func (s *Server) usageForThread(threadID string) map[string]any {
	path := rolloutPathForThread(threadID)
	if path == "" {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil
	}
	s.usageMu.Lock()
	entry, ok := s.usageCache[threadID]
	s.usageMu.Unlock()
	if ok && entry.size == st.Size() && entry.mtime.Equal(st.ModTime()) && entry.usage != nil {
		return entry.usage.snapshot()
	}
	usage, err := lastTokenCount(path)
	if err != nil || usage == nil {
		return nil
	}
	s.usageMu.Lock()
	if s.usageCache == nil {
		s.usageCache = map[string]usageCacheEntry{}
	}
	if len(s.usageCache) > 400 {
		s.usageCache = map[string]usageCacheEntry{}
	}
	s.usageCache[threadID] = usageCacheEntry{size: st.Size(), mtime: st.ModTime(), usage: usage}
	s.usageMu.Unlock()
	return usage.snapshot()
}

func (s *Server) handleThreadUsage(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, 400, "缺少 threadId")
		return
	}
	usage := s.usageForThread(threadID)
	sendJSON(w, 200, map[string]any{"ok": true, "usage": usage})
}
