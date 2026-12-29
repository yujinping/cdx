package kernel

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// ThreadChange 是一条会话文件变更（只含路径/类型/状态这类小字段）。
type ThreadChange struct {
	Path   string          `json:"path"`
	Kind   json.RawMessage `json:"kind,omitempty"`
	Status string          `json:"status,omitempty"`
}

type ThreadChangesResult struct {
	OK       bool           `json:"ok"`
	Changes  []ThreadChange `json:"changes"`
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
	res ThreadChangesResult
}

// invalidateThreadChanges 丢弃某个会话的变更缓存（服务端收到回合通知时调用）。
func (k *Kernel) InvalidateThreadChanges(threadID string) {
	if threadID == "" {
		return
	}
	k.changesMu.Lock()
	delete(k.changesCache, threadID)
	k.changesMu.Unlock()
}

func (k *Kernel) cachedThreadChanges(threadID string) (ThreadChangesResult, bool) {
	k.changesMu.Lock()
	defer k.changesMu.Unlock()
	entry, ok := k.changesCache[threadID]
	if !ok || time.Since(entry.at) > threadChangesTTL {
		return ThreadChangesResult{}, false
	}
	return entry.res, true
}

func (k *Kernel) storeThreadChanges(threadID string, res ThreadChangesResult) {
	k.changesMu.Lock()
	k.changesCache[threadID] = threadChangesCache{at: time.Now(), res: res}
	k.changesMu.Unlock()
}

type turnsListPage struct {
	Data []struct {
		Items []json.RawMessage `json:"items"`
	} `json:"data"`
	NextCursor string `json:"nextCursor"`
}

func (k *Kernel) aggregateThreadChanges(ctx context.Context, threadID string) ThreadChangesResult {
	byPath := map[string]ThreadChange{}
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
		raw, err := k.rpcCall(ctx, "thread/turns/list", params, threadChangesCallTimeout)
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
					byPath[c.Path] = ThreadChange{Path: c.Path, Kind: c.Kind, Status: item.Status}
				}
			}
		}
		if resp.NextCursor == "" {
			complete = true
			break
		}
		cursor = resp.NextCursor
	}
	changes := make([]ThreadChange, 0, len(byPath))
	for _, c := range byPath {
		changes = append(changes, c)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return ThreadChangesResult{OK: true, Changes: changes, Complete: complete}
}

// EventThreadID 从 app-server 通知信封里尽量取 threadId（用于失效变更缓存）。
func EventThreadID(ev map[string]any) string {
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

// ThreadChanges aggregates file changes across a whole thread (paging
// thread/turns/list, keeping only fileChange items).
func (k *Kernel) ThreadChanges(ctx context.Context, threadID string) ThreadChangesResult {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return ThreadChangesResult{OK: false}
	}
	if res, ok := k.cachedThreadChanges(threadID); ok {
		return res
	}
	res := k.aggregateThreadChanges(ctx, threadID)
	if ctx.Err() != nil {
		return res
	}
	k.storeThreadChanges(threadID, res)
	return res
}
