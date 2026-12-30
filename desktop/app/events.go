package app

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// Event is the normalized SSE envelope from /api/events. A single struct
// covers every frame type (hello, notification, request, request/resolved,
// server) and the legacy flat notification shape (no "type", method in the
// top-level object).
type Event struct {
	Type     string               `json:"type"`
	Method   string               `json:"method"`
	Params   json.RawMessage      `json:"params"`
	ThreadID *string              `json:"threadId"`
	At       int64                `json:"at"`
	ID       json.RawMessage      `json:"id"`
	TS       int64                `json:"ts"`
	Event    string               `json:"event"`
	Info     json.RawMessage      `json:"info"`
	Code     *int                 `json:"code"`
	Line     string               `json:"line"`
	Message  string               `json:"message"`
	Version  string               `json:"version"`
	Pending  []api.PendingRequest `json:"pending"`
}

// ApplyEvent folds one SSE frame into the state. It is idempotent for the
// item/turn/pending operations (everything is keyed by id) and silently
// ignores unknown notification methods so newer daemons stay compatible.
func (s *State) ApplyEvent(ev Event) {
	s.PurgeToasts()
	switch ev.Type {
	case "hello":
		s.Conn = ConnConnected
		if ev.Version != "" {
			s.Version = ev.Version
		}
		s.Pending = normalizePending(ev.Pending)
		s.refreshCounts()
		return
	case "request":
		tid := deref(ev.ThreadID)
		if tid == "" {
			tid = stringField(ev.Params, "threadId", "conversationId")
		}
		s.AddPending(api.PendingRequest{
			ID:       ev.ID,
			Method:   ev.Method,
			Params:   ev.Params,
			ThreadID: tid,
			TS:       ev.TS,
		})
		return
	case "request/resolved":
		if len(ev.ID) > 0 {
			s.RemovePending(ev.ID)
		}
		return
	case "server":
		s.applyServerEvent(ev)
		return
	case "notification":
		if ev.Method == "skills/changed" {
			s.invalidateSkills()
		}
		s.applyNotification(ev.Method, ev.Params, deref(ev.ThreadID))
		return
	}
	// Legacy flat notification shape (no "type" field).
	if ev.Method != "" {
		if ev.Method == "skills/changed" {
			s.invalidateSkills()
		}
		s.applyNotification(ev.Method, ev.Params, deref(ev.ThreadID))
	}
}

func (s *State) applyServerEvent(ev Event) {
	switch ev.Event {
	case "exit":
		if s.Current != nil {
			s.Current.Running = false
			s.Current.Awaiting = false
		}
		s.Pending = nil
		s.ToastFor("codex app-server 退出了，正在自动重启…", 7*time.Second)
	case "error":
		msg := ev.Message
		if msg == "" {
			msg = "codex 启动失败"
		}
		s.ToastFor(msg, 8*time.Second)
	case "ready":
		s.ToastFor("codex app-server 已就绪", 2500*time.Millisecond)
		s.ThreadRefresh = true
	case "log":
		// Only diagnostics; surfaced through the debug console in the UI.
	}
}

func (s *State) invalidateSkills() {
	s.Skills = nil
	s.skillsCWD = ""
	s.skillsAt = time.Time{}
	if s.Completion.Kind == "skill" {
		s.CloseCompletion()
	}
}

func (s *State) applyNotification(method string, params json.RawMessage, tid string) {
	switch method {
	case "skills/changed":
		s.invalidateSkills()
	case "thread/started":
		var p struct {
			Thread ThreadRow `json:"thread"`
		}
		if json.Unmarshal(params, &p) != nil || p.Thread.ID == "" {
			return
		}
		t := p.Thread
		if t.ID == s.CurrentID && t.Cwd == "" && s.WorkDir != "" {
			t.Cwd = s.WorkDir
		}
		s.UpsertThread(t)
		if t.ID == s.CurrentID && s.Current != nil && t.Name != "" {
			s.Current.Title = t.Name
		}
	case "thread/name/updated":
		var p struct {
			ThreadID   string `json:"threadId"`
			ThreadName string `json:"threadName"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		id := firstNonEmpty(p.ThreadID, tid)
		if row := s.ThreadByID(id); row != nil {
			row.Name = p.ThreadName
		}
		if id != "" && id == s.CurrentID && s.Current != nil && p.ThreadName != "" {
			s.Current.Title = p.ThreadName
		}
	case "thread/status/changed":
		var p struct {
			ThreadID string          `json:"threadId"`
			Status   json.RawMessage `json:"status"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		id := firstNonEmpty(p.ThreadID, tid)
		running, awaiting := statusFlags(p.Status)
		if row := s.ThreadByID(id); row != nil {
			row.Running = running
			row.Awaiting = awaiting
		}
		if id != "" && id == s.CurrentID && s.Current != nil {
			wasRunning := s.Current.Running
			s.Current.Running = running
			s.Current.Awaiting = awaiting
			if running && !wasRunning {
				s.Current.TurnStartedAt = s.now()
			}
		}
	case "turn/started":
		var p struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		id := firstNonEmpty(p.ThreadID, tid)
		if row := s.ThreadByID(id); row != nil {
			row.Running = true
			row.Unread = false
		}
		s.AttentionReadQueue = RemoveAttentionRead(s.AttentionReadQueue, id)
		if id != "" && id == s.CurrentID && s.Current != nil {
			s.Current.Running = true
			s.Current.Awaiting = false
			if p.Turn.ID != "" {
				s.Current.TurnID = p.Turn.ID
			}
			s.Current.TurnStartedAt = s.now()
			ti := s.ensureTurnIndex(p.Turn.ID)
			s.Current.Turns[ti].Status = "inProgress"
		}
		s.refreshCounts()
	case "turn/completed":
		s.applyTurnCompleted(params, tid)
	case "item/started":
		if !s.isCurrentThread(params, tid) || s.Current == nil {
			return
		}
		var p struct {
			TurnID      string          `json:"turnId"`
			Item        json.RawMessage `json:"item"`
			StartedAtMs int64           `json:"startedAtMs"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		item := decodeItem(p.Item)
		if item.ID == "" {
			return
		}
		if item.StartedAtMs == 0 {
			item.StartedAtMs = p.StartedAtMs
		}
		s.upsertItem(item, p.TurnID, false)
	case "item/completed":
		if !s.isCurrentThread(params, tid) || s.Current == nil {
			return
		}
		var p struct {
			TurnID string          `json:"turnId"`
			Item   json.RawMessage `json:"item"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		item := decodeItem(p.Item)
		if item.ID == "" {
			return
		}
		s.upsertItem(item, p.TurnID, true)
	case "item/agentMessage/delta":
		if s.isCurrentThread(params, tid) {
			s.applyDeltaField(params, "text", "agentMessage")
		}
	case "item/reasoning/summaryTextDelta":
		if s.isCurrentThread(params, tid) {
			s.applyDeltaField(params, "summaryText", "reasoning")
		}
	case "item/reasoning/textDelta":
		if s.isCurrentThread(params, tid) {
			s.applyDeltaField(params, "contentText", "reasoning")
		}
	case "item/reasoning/summaryPartAdded":
		if s.isCurrentThread(params, tid) {
			var p struct {
				ItemID string `json:"itemId"`
			}
			if json.Unmarshal(params, &p) == nil {
				s.applyDelta(p.ItemID, "summaryText", "\n\n", "reasoning")
			}
		}
	case "item/commandExecution/outputDelta":
		if s.isCurrentThread(params, tid) {
			s.applyDeltaField(params, "aggregatedOutput", "commandExecution")
		}
	case "item/plan/delta":
		if s.isCurrentThread(params, tid) {
			s.applyDeltaField(params, "text", "plan")
		}
	case "item/fileChange/patchUpdated":
		if !s.isCurrentThread(params, tid) || s.Current == nil {
			return
		}
		var p struct {
			ItemID  string            `json:"itemId"`
			Changes []json.RawMessage `json:"changes"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		ti, ii := s.findItemIndex(p.ItemID)
		if ti < 0 {
			return
		}
		raw := json.RawMessage(`{"changes":` + string(mustMarshal(p.Changes)) + `}`)
		changes := parseChanges(map[string]json.RawMessage{"changes": raw})
		if len(changes) > 0 {
			s.Current.Turns[ti].Items[ii].Changes = changes
		}
	case "serverRequest/resolved":
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(params, &p) == nil && len(p.RequestID) > 0 {
			s.RemovePending(p.RequestID)
		}
	case "thread/tokenUsage/updated":
		var p struct {
			ThreadID   string             `json:"threadId"`
			TokenUsage *api.UsageSnapshot `json:"tokenUsage"`
		}
		if json.Unmarshal(params, &p) != nil || p.TokenUsage == nil {
			return
		}
		id := firstNonEmpty(p.ThreadID, tid)
		if id != "" {
			s.usageByThread[id] = *p.TokenUsage
		}
		if id == "" || id == s.CurrentID {
			s.setUsageSnapshot(p.TokenUsage)
		}
	case "account/rateLimits/updated":
		var p struct {
			RateLimits json.RawMessage `json:"rateLimits"`
		}
		if json.Unmarshal(params, &p) == nil && len(p.RateLimits) > 0 {
			s.RateLimits = p.RateLimits
		}
	case "thread/compacted", "context/compacted":
		if s.isCurrentThread(params, tid) {
			s.AppendSystemNote("上下文已压缩")
		}
	case "thread/archived", "thread/unarchived", "thread/deleted":
		var p struct {
			ThreadID string `json:"threadId"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		id := firstNonEmpty(p.ThreadID, tid)
		if id == "" {
			return
		}
		out := s.Threads[:0]
		for _, t := range s.Threads {
			if t.ID != id {
				out = append(out, t)
			}
		}
		s.Threads = out
		if id == s.CurrentID && method != "thread/unarchived" {
			s.NewThread()
		}
		s.refreshCounts()
	case "error":
		var p struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
			WillRetry bool `json:"willRetry"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		msg := p.Error.Message
		if msg == "" {
			msg = "发生错误"
		}
		if p.WillRetry {
			s.ToastFor("模型连接中断，正在重试… "+msg, 6*time.Second)
		} else if !strings.Contains(msg, "Reconnecting") && !strings.Contains(msg, "stream disconnected") {
			if s.isCurrentThread(params, tid) || tid == "" {
				s.AppendSystemError(msg)
			}
		}
	case "warning", "configWarning":
		var p struct {
			Message string `json:"message"`
			Warning string `json:"warning"`
		}
		if json.Unmarshal(params, &p) == nil {
			s.ToastFor(firstNonEmpty(p.Message, p.Warning, "配置警告"), 7*time.Second)
		}
	}
}

func (s *State) applyTurnCompleted(params json.RawMessage, tid string) {
	var p struct {
		ThreadID string `json:"threadId"`
		Turn     struct {
			ID     string            `json:"id"`
			Status string            `json:"status"`
			Items  []json.RawMessage `json:"items"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	id := firstNonEmpty(p.ThreadID, tid)
	current := id != "" && id == s.CurrentID
	if row := s.ThreadByID(id); row != nil {
		row.Running = false
		row.Awaiting = false
	}
	if current && s.Current != nil {
		for _, raw := range p.Turn.Items {
			item := decodeItem(raw)
			if item.ID != "" {
				s.upsertItem(item, p.Turn.ID, true)
			}
		}
		s.Current.Running = false
		s.Current.TurnID = ""
		s.Current.Awaiting = false
		if p.Turn.ID != "" {
			if ti := s.findTurnIndex(p.Turn.ID); ti >= 0 {
				s.Current.Turns[ti].Status = firstNonEmpty(p.Turn.Status, "completed")
				for i := range s.Current.Turns[ti].Items {
					s.Current.Turns[ti].Items[i].Streaming = false
				}
			}
		}
		if p.Turn.Status == "failed" {
			msg := "本回合失败"
			if p.Turn.Error != nil && p.Turn.Error.Message != "" {
				msg = p.Turn.Error.Message
			}
			s.AppendSystemError(msg)
		}
		if row := s.ThreadByID(id); row != nil {
			row.Unread = false
		}
		s.AttentionReadQueue = EnqueueAttentionRead(s.AttentionReadQueue, id, s.attentionReadLimit())
		if len(s.Current.Queue) > 0 {
			next := s.Current.Queue[0]
			s.Current.Queue = s.Current.Queue[1:]
			s.AutoSend = &next
		}
	} else if id != "" {
		if row := s.ThreadByID(id); row != nil {
			row.Unread = true
		}
	}
	s.ThreadRefresh = true
	s.refreshCounts()
	if s.OnTurnCompleted != nil {
		s.OnTurnCompleted(s.completionNotice(id, p.Turn.Items))
	}
}

func (s *State) isCurrentThread(params json.RawMessage, tid string) bool {
	id := tid
	if id == "" {
		id = stringField(params, "threadId")
	}
	return id != "" && id == s.CurrentID
}

func (s *State) applyDeltaField(params json.RawMessage, field, typ string) {
	var p struct {
		ItemID string `json:"itemId"`
		Delta  string `json:"delta"`
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	s.applyDelta(p.ItemID, field, p.Delta, typ)
}

func (s *State) findTurnIndex(turnID string) int {
	if s.Current == nil || turnID == "" {
		return -1
	}
	for i := range s.Current.Turns {
		if s.Current.Turns[i].ID == turnID {
			return i
		}
	}
	return -1
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func stringField(raw json.RawMessage, keys ...string) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	return firstString(m, keys...)
}

func mustMarshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("[]")
	}
	return b
}
