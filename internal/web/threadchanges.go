package web

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"
)

// threadChange 是一条会话文件变更（只含路径/类型/状态这类小字段）。
type threadChange struct {
	Path   string          `json:"path"`
	Kind   json.RawMessage `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
}

type threadChangesResult struct {
	OK       bool           `json:"ok"`
	Changes  []threadChange `json:"changes"`
	Complete bool           `json:"complete"`
}

const (
	threadChangesTTL         = 30 * time.Second
	threadChangesMaxPages    = 30
	threadChangesPageSize    = 100
	threadChangesCallTimeout = 10 * time.Second
)

type threadChangesCache struct {
	at  time.Time
	res threadChangesResult
}

// invalidateThreadChanges 丢弃某个会话的变更缓存（服务端收到回合通知时调用）。
func (s *Server) invalidateThreadChanges(threadID string) {
	if threadID == "" {
		return
	}
	s.changesMu.Lock()
	delete(s.changesCache, threadID)
	s.changesMu.Unlock()
}

func (s *Server) cachedThreadChanges(threadID string) (threadChangesResult, bool) {
	s.changesMu.Lock()
	defer s.changesMu.Unlock()
	entry, ok := s.changesCache[threadID]
	if !ok || time.Since(entry.at) > threadChangesTTL {
		return threadChangesResult{}, false
	}
	return entry.res, true
}

func (s *Server) storeThreadChanges(threadID string, res threadChangesResult) {
	s.changesMu.Lock()
	s.changesCache[threadID] = threadChangesCache{at: time.Now(), res: res}
	s.changesMu.Unlock()
}

// handleThreadChanges 聚合整个会话的文件变更（翻页读取 thread/turns/list，只留 fileChange 条目）。
func (s *Server) handleThreadChanges(w http.ResponseWriter, r *http.Request) {
	threadID := strings.TrimSpace(r.URL.Query().Get("threadId"))
	if threadID == "" {
		fail(w, 400, "缺少 threadId")
		return
	}
	if res, ok := s.cachedThreadChanges(threadID); ok {
		sendJSON(w, 200, res)
		return
	}
	res := s.aggregateThreadChanges(r.Context(), threadID)
	if r.Context().Err() != nil {
		return
	}
	s.storeThreadChanges(threadID, res)
	sendJSON(w, 200, res)
}

type turnsListPage struct {
	Data []struct {
		Items []json.RawMessage `json:"items"`
	} `json:"data"`
	NextCursor string `json:"nextCursor"`
}

func (s *Server) aggregateThreadChanges(ctx context.Context, threadID string) threadChangesResult {
	byPath := map[string]threadChange{}
	complete := false
	cursor := ""
	for page := 0; page < threadChangesMaxPages; page++ {
		params := map[string]any{
			"threadId":      threadID,
			"limit":         threadChangesPageSize,
			"sortDirection": "asc",
			"itemsView":     "full",
		}
		if cursor != "" {
			params["cursor"] = cursor
		}
		raw, err := s.rpcCall(ctx, "thread/turns/list", params, threadChangesCallTimeout)
		if err != nil {
			break
		}
		var resp turnsListPage
		if err := json.Unmarshal(raw, &resp); err != nil {
			break
		}
		for _, turn := range resp.Data {
			for _, itemRaw := range turn.Items {
				var item struct {
					Type    string `json:"type"`
					Status  string `json:"status"`
					Changes []struct {
						Path string          `json:"path"`
						Kind json.RawMessage `json:"kind"`
					} `json:"changes"`
				}
				if err := json.Unmarshal(itemRaw, &item); err != nil {
					continue
				}
				if item.Type != "fileChange" && item.Type != "file_change" {
					continue
				}
				for _, c := range item.Changes {
					if c.Path == "" {
						continue
					}
					byPath[c.Path] = threadChange{Path: c.Path, Kind: c.Kind, Status: item.Status}
				}
			}
		}
		if resp.NextCursor == "" {
			complete = true
			break
		}
		cursor = resp.NextCursor
	}
	changes := make([]threadChange, 0, len(byPath))
	for _, c := range byPath {
		changes = append(changes, c)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return threadChangesResult{OK: true, Changes: changes, Complete: complete}
}

// eventThreadID 从 app-server 通知信封里尽量取 threadId（用于失效变更缓存）。
func eventThreadID(ev map[string]any) string {
	if id, ok := ev["threadId"].(string); ok && id != "" {
		return id
	}
	params, _ := ev["params"].(map[string]any)
	if params == nil {
		return ""
	}
	if id, ok := params["threadId"].(string); ok && id != "" {
		return id
	}
	if thread, ok := params["thread"].(map[string]any); ok {
		if id, ok := thread["id"].(string); ok {
			return id
		}
	}
	return ""
}
