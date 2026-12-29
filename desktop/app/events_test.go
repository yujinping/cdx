package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
	"time"
)

func notification(method string, tid string, p map[string]any) Event {
	var tidPtr *string
	if tid != "" {
		t := tid
		tidPtr = &t
	}
	return Event{Type: "notification", Method: method, ThreadID: tidPtr, Params: mustJSON(p)}
}

func TestAgentMessageDeltaStreamThenComplete(t *testing.T) {
	s, _ := testState()

	s.ApplyEvent(notification("turn/started", "t1", map[string]any{"threadId": "t1", "turn": map[string]any{"id": "turn1"}}))
	if s.Current == nil || !s.Current.Running || s.Current.TurnID != "turn1" {
		t.Fatalf("turn/started did not mark running: %+v", s.Current)
	}

	s.ApplyEvent(notification("item/started", "t1", map[string]any{
		"threadId": "t1", "turnId": "turn1",
		"item": map[string]any{"id": "i1", "type": "agentMessage", "text": ""},
	}))
	s.ApplyEvent(notification("item/agentMessage/delta", "t1", map[string]any{"threadId": "t1", "itemId": "i1", "delta": "Hel"}))
	s.ApplyEvent(notification("item/agentMessage/delta", "t1", map[string]any{"threadId": "t1", "itemId": "i1", "delta": "lo"}))

	ti, ii := s.findItemIndex("i1")
	if ti < 0 {
		t.Fatal("streamed item not created")
	}
	it := s.Current.Turns[ti].Items[ii]
	if it.Text != "Hello" || !it.Streaming {
		t.Fatalf("delta append = %q streaming=%v", it.Text, it.Streaming)
	}

	// item/completed replaces the streamed item instead of duplicating it.
	s.ApplyEvent(notification("item/completed", "t1", map[string]any{
		"threadId": "t1", "turnId": "turn1",
		"item": map[string]any{"id": "i1", "type": "agentMessage", "text": "Hello world"},
	}))
	ti, ii = s.findItemIndex("i1")
	if ti < 0 {
		t.Fatal("completed item missing")
	}
	if got := s.Current.Turns[ti].Items[ii].Text; got != "Hello world" {
		t.Fatalf("completed text = %q", got)
	}
	if s.Current.Turns[ti].Items[ii].Streaming {
		t.Fatal("completed item still streaming")
	}
	count := 0
	for _, turn := range s.Current.Turns {
		for _, item := range turn.Items {
			if item.ID == "i1" {
				count++
			}
		}
	}
	if count != 1 {
		t.Fatalf("item duplicated: %d", count)
	}

	s.ApplyEvent(notification("turn/completed", "t1", map[string]any{
		"threadId": "t1",
		"turn": map[string]any{
			"id": "turn1", "status": "completed",
			"items": []any{map[string]any{"id": "i1", "type": "agentMessage", "text": "Hello world"}},
		},
	}))
	if s.Current.Running || s.Current.TurnID != "" {
		t.Fatalf("turn/completed did not settle: running=%v turnId=%q", s.Current.Running, s.Current.TurnID)
	}
	if ti := s.findTurnIndex("turn1"); ti < 0 || s.Current.Turns[ti].Status != "completed" {
		t.Fatalf("turn status not completed")
	}
	if !s.ThreadRefresh {
		t.Fatal("turn/completed should request a thread list refresh")
	}
}

func TestTurnCompletedPopsQueue(t *testing.T) {
	s, _ := testState()
	s.Current.Running = true
	s.Current.TurnID = "turn1"
	s.Current.Queue = []QueuedMessage{{Text: "next"}, {Text: "later"}}

	s.ApplyEvent(notification("turn/completed", "t1", map[string]any{
		"threadId": "t1", "turn": map[string]any{"id": "turn1", "status": "completed"},
	}))
	if s.AutoSend == nil || s.AutoSend.Text != "next" {
		t.Fatalf("AutoSend = %+v", s.AutoSend)
	}
	if len(s.Current.Queue) != 1 || s.Current.Queue[0].Text != "later" {
		t.Fatalf("queue = %+v", s.Current.Queue)
	}
}

func TestTurnCompletedNonCurrentMarksUnread(t *testing.T) {
	s, _ := testState()
	s.Threads = append(s.Threads, ThreadRow{ID: "t2", Name: "other"})
	s.ApplyEvent(notification("turn/completed", "t2", map[string]any{
		"threadId": "t2", "turn": map[string]any{"id": "turn2", "status": "completed"},
	}))
	row := s.ThreadByID("t2")
	if row == nil || !row.Unread {
		t.Fatalf("non-current completed thread should be unread: %+v", row)
	}
	if s.Unread != 1 || s.AttentionBadge() != "●" || s.WindowTitle() != "● CDX" {
		t.Fatalf("badge = %d %q %q", s.Unread, s.AttentionBadge(), s.WindowTitle())
	}
}

func TestTurnFailedAddsSystemError(t *testing.T) {
	s, _ := testState()
	s.Current.Running = true
	s.ApplyEvent(notification("turn/completed", "t1", map[string]any{
		"threadId": "t1",
		"turn": map[string]any{
			"id": "turn1", "status": "failed",
			"error": map[string]any{"message": "boom"},
		},
	}))
	found := false
	for _, turn := range s.Current.Turns {
		for _, it := range turn.Items {
			if it.Type == "systemError" && it.Message == "boom" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("failed turn did not add systemError")
	}
}

func TestHelloResetsPendingIdempotently(t *testing.T) {
	s, _ := testState()
	s.AddPending(apiPending(1, "item/commandExecution/requestApproval", "t1"))

	ev := Event{Type: "hello", Version: "v9", Pending: []api.PendingRequest{}}
	ev.Pending = append(ev.Pending, apiPending(900, "item/commandExecution/requestApproval", "t1"))
	s.ApplyEvent(ev)
	s.ApplyEvent(ev)
	if s.Version != "v9" {
		t.Fatalf("version = %q", s.Version)
	}
	if len(s.Pending) != 1 || pendingKey(s.Pending[0].ID) != "900" {
		t.Fatalf("pending after hello = %+v", s.Pending)
	}
	if s.Conn != ConnConnected {
		t.Fatalf("hello should mark connected")
	}
}

func TestApprovalRequestThenRespondClearsPending(t *testing.T) {
	s, b := testState()
	s.ApplyEvent(Event{
		Type:     "request",
		ID:       json.RawMessage(`900`),
		Method:   "item/commandExecution/requestApproval",
		Params:   params(map[string]any{"threadId": "t1", "command": []string{"rm", "-rf", "/tmp/x"}, "reason": "清理"}),
		ThreadID: strPtr("t1"),
		TS:       100,
	})
	cards := s.ApprovalCards()
	if len(cards) != 1 {
		t.Fatalf("cards = %d", len(cards))
	}
	card := cards[0]
	if card.Kind != ApprovalCommand || !card.IsCurrent || card.Command != "rm -rf /tmp/x" {
		t.Fatalf("card = %+v", card)
	}
	if len(card.RiskTags) == 0 || card.RiskTags[0] != "递归删除" {
		t.Fatalf("risk tags = %v", card.RiskTags)
	}
	if err := s.Approve(context.Background(), json.RawMessage(`900`), "accept"); err != nil {
		t.Fatal(err)
	}
	if len(s.Pending) != 0 {
		t.Fatalf("pending not cleared: %+v", s.Pending)
	}
	if b.respondCount() != 1 {
		t.Fatalf("respond calls = %d", b.respondCount())
	}
	var got map[string]any
	if err := json.Unmarshal(mustJSON(b.respondCalls[0].Result), &got); err != nil || got["decision"] != "accept" {
		t.Fatalf("respond payload = %+v", got)
	}
}

func TestRequestResolvedNotificationsRemovePending(t *testing.T) {
	s, _ := testState()
	s.AddPending(apiPending(901, "item/fileChange/requestApproval", "t1"))
	s.AddPending(apiPending(902, "item/commandExecution/requestApproval", "t1"))

	s.ApplyEvent(Event{Type: "request/resolved", ID: json.RawMessage(`901`)})
	if len(s.Pending) != 1 || pendingKey(s.Pending[0].ID) != "902" {
		t.Fatalf("request/resolved did not remove 901: %+v", s.Pending)
	}
	s.ApplyEvent(notification("serverRequest/resolved", "t1", map[string]any{"requestId": 902}))
	if len(s.Pending) != 0 {
		t.Fatalf("serverRequest/resolved did not remove 902: %+v", s.Pending)
	}
}

func TestSkillsChangedInvalidatesCache(t *testing.T) {
	s, b := testState()
	b.skillsFn = func(_ context.Context, cwd string) (api.SkillsResponse, error) {
		return api.SkillsResponse{OK: true, CWD: cwd, Skills: []api.Skill{{Name: "foo", Path: "/s/foo"}}}, nil
	}
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 1 {
		t.Fatalf("skills calls = %d", b.skillCalls)
	}
	// Cached within 60s.
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 1 {
		t.Fatalf("expected cache hit, calls = %d", b.skillCalls)
	}
	s.ApplyEvent(Event{Type: "notification", Method: "skills/changed"})
	if len(s.Skills) != 0 {
		t.Fatalf("skills not cleared: %+v", s.Skills)
	}
	if _, err := s.EnsureSkills(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b.skillCalls != 2 {
		t.Fatalf("expected refetch after skills/changed, calls = %d", b.skillCalls)
	}
}

func TestItemCompletedIsIdempotent(t *testing.T) {
	s, _ := testState()
	ev := notification("item/completed", "t1", map[string]any{
		"threadId": "t1", "turnId": "turn1",
		"item": map[string]any{"id": "i1", "type": "agentMessage", "text": "hi"},
	})
	s.ApplyEvent(ev)
	s.ApplyEvent(ev)
	n := 0
	for _, turn := range s.Current.Turns {
		for _, it := range turn.Items {
			if it.ID == "i1" {
				n++
			}
		}
	}
	if n != 1 {
		t.Fatalf("item count = %d", n)
	}
}

func TestCommandOutputDeltaTrimsAtCap(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(notification("turn/started", "t1", map[string]any{"threadId": "t1", "turn": map[string]any{"id": "turn1"}}))
	s.ApplyEvent(notification("item/started", "t1", map[string]any{
		"threadId": "t1", "turnId": "turn1",
		"item": map[string]any{"id": "c1", "type": "commandExecution", "command": "yes"},
	}))
	chunk := strings.Repeat("x", 128<<10)
	for i := 0; i < 16; i++ { // 2 MiB
		s.ApplyEvent(notification("item/commandExecution/outputDelta", "t1", map[string]any{
			"threadId": "t1", "itemId": "c1", "delta": chunk,
		}))
	}
	ti, ii := s.findItemIndex("c1")
	it := s.Current.Turns[ti].Items[ii]
	if len(it.AggregatedOutput) > commandOutputTrimAt {
		t.Fatalf("output length %d exceeds trim threshold", len(it.AggregatedOutput))
	}
	if it.OutputOmitted == 0 || !strings.Contains(it.AggregatedOutput, "已省略") {
		t.Fatalf("expected omission marker, omitted=%d", it.OutputOmitted)
	}
}

func TestThreadArchivedResetsCurrent(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(notification("thread/archived", "", map[string]any{"threadId": "t1"}))
	if s.Current != nil || s.CurrentID != "" {
		t.Fatalf("archived current thread should start a new conversation")
	}
	if len(s.Threads) != 0 {
		t.Fatalf("archived thread should leave the list")
	}
}

func TestTokenUsageAndRateLimitsUpdated(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(notification("thread/tokenUsage/updated", "t1", map[string]any{
		"threadId": "t1",
		"tokenUsage": map[string]any{
			"total":              map[string]any{"inputTokens": 100, "cachedInputTokens": 50, "outputTokens": 10, "totalTokens": 110},
			"last":               map[string]any{"inputTokens": 100, "cachedInputTokens": 50, "outputTokens": 10, "totalTokens": 110},
			"modelContextWindow": 200,
		},
	}))
	if s.Usage.Snapshot == nil || s.Usage.Snapshot.Total.TotalTokens != 110 {
		t.Fatalf("usage snapshot = %+v", s.Usage.Snapshot)
	}
	if s.Usage.Pick != "ctx" {
		t.Fatalf("default pick = %q", s.Usage.Pick)
	}
	s.ApplyEvent(notification("account/rateLimits/updated", "", map[string]any{
		"rateLimits": map[string]any{"planType": "pro"},
	}))
	if !strings.Contains(string(s.RateLimits), "pro") {
		t.Fatalf("rate limits = %s", s.RateLimits)
	}
}

func TestCompactedAddsSystemNote(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(notification("thread/compacted", "t1", map[string]any{"threadId": "t1"}))
	found := false
	for _, turn := range s.Current.Turns {
		for _, it := range turn.Items {
			if it.Type == "systemNote" && it.Message == "上下文已压缩" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("compacted note missing")
	}
}

func TestErrorAndWarningNotifications(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(notification("warning", "", map[string]any{"message": "配置有误"}))
	if len(s.Toasts) != 1 || s.Toasts[0].Message != "配置有误" {
		t.Fatalf("toasts = %+v", s.Toasts)
	}
	s.ApplyEvent(notification("error", "t1", map[string]any{
		"threadId": "t1", "error": map[string]any{"message": "炸了"}, "willRetry": false,
	}))
	found := false
	for _, turn := range s.Current.Turns {
		for _, it := range turn.Items {
			if it.Type == "systemError" && it.Message == "炸了" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("error notification did not add systemError")
	}
	// willRetry turns into a toast instead of an error item.
	before := len(s.Toasts)
	s.ApplyEvent(notification("error", "t1", map[string]any{
		"threadId": "t1", "error": map[string]any{"message": "retry me"}, "willRetry": true,
	}))
	if len(s.Toasts) != before+1 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "正在重试") {
		t.Fatalf("willRetry toast missing: %+v", s.Toasts)
	}
}

func TestUnknownMethodAndMalformedParamsIgnored(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(Event{Type: "notification", Method: "does/not/exist", Params: json.RawMessage(`{`)})
	s.ApplyEvent(Event{Type: "notification", Method: "turn/started", Params: json.RawMessage(`not-json`)})
	if s.Current.Running {
		t.Fatal("malformed event changed state")
	}
}

func TestLegacyFlatNotificationShape(t *testing.T) {
	s, _ := testState()
	s.ApplyEvent(Event{Method: "thread/name/updated", Params: params(map[string]any{
		"threadId": "t1", "threadName": "新名字",
	})})
	if s.Current.Title != "新名字" {
		t.Fatalf("title = %q", s.Current.Title)
	}
}

func TestToastsExpireUsingInjectedClock(t *testing.T) {
	s, _ := testState()
	now := time.Unix(1000, 0)
	s.Now = func() time.Time { return now }
	s.Toast("hi")
	if len(s.Toasts) != 1 {
		t.Fatalf("toasts = %d", len(s.Toasts))
	}
	now = now.Add(5 * time.Second)
	s.PurgeToasts()
	if len(s.Toasts) != 0 {
		t.Fatalf("toast should expire")
	}
}
