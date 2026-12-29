package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/yujinping/cdx/api"
)

func TestNewThreadClearsTransientState(t *testing.T) {
	s, _ := testState()
	s.AutoSend = &QueuedMessage{Text: "queued"}
	s.SwitchingTo = "t2"
	s.Completion = Completion{Open: true, Query: "@a"}
	s.Search = SearchState{Query: "x", Hits: []api.ThreadSearchHit{{TurnID: "a"}}}
	s.Banner = &Banner{Kind: "error", Message: "boom"}
	s.Panel.Diff = DiffState{TabID: "diff:/a"}
	s.setUsageSnapshot(&api.UsageSnapshot{Total: api.TokenCounts{TotalTokens: 50}})
	s.Unread = 3
	s.Threads = append(s.Threads, ThreadRow{ID: "t2", Unread: true})

	s.NewThread()
	if s.Current != nil || s.CurrentID != "" || s.AutoSend != nil || s.SwitchingTo != "" {
		t.Fatalf("current state not cleared: current=%v id=%q auto=%v switch=%q", s.Current, s.CurrentID, s.AutoSend, s.SwitchingTo)
	}
	if s.Completion.Open || s.Completion.Query != "" || s.Search.Query != "" || len(s.Search.Hits) != 0 || s.Search.Target != nil {
		t.Fatalf("completion/search not cleared: %+v / %+v", s.Completion, s.Search)
	}
	if s.Banner != nil || s.Panel.Diff.TabID != "" {
		t.Fatalf("banner/diff not cleared: %+v / %+v", s.Banner, s.Panel.Diff)
	}
	if s.Usage.Snapshot != nil || len(s.Usage.Choices) != 3 || s.Usage.Pick != "" {
		t.Fatalf("usage not cleared: %+v", s.Usage)
	}
	if s.Unread != 1 { // t2 still unread and no longer the current thread
		t.Fatalf("unread = %d", s.Unread)
	}
}

func TestCurrentTitle(t *testing.T) {
	s, _ := testState()
	s.Current = &Conversation{ThreadID: "t1", Title: "标题A"}
	if got := s.CurrentTitle(); got != "标题A" {
		t.Fatalf("title = %q", got)
	}
	s.Current.Title = ""
	if got := s.CurrentTitle(); got != "测试会话" {
		t.Fatalf("row fallback title = %q", got)
	}
	s.CurrentID = ""
	s.Current = nil
	if got := s.CurrentTitle(); got != "新对话" {
		t.Fatalf("new title = %q", got)
	}
}

func TestRenameThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Title: "旧标题"}
	s.Threads = []ThreadRow{{ID: "t1", Name: "旧标题"}}

	if err := s.RenameThread(context.Background(), "t1", "  新标题  "); err != nil {
		t.Fatal(err)
	}
	if len(b.actionCalls) != 1 || b.actionCalls[0].Action != "rename" || b.actionCalls[0].Body["name"] != "新标题" {
		t.Fatalf("action = %+v", b.actionCalls)
	}
	if s.Current.Title != "新标题" || s.ThreadByID("t1").Name != "新标题" {
		t.Fatalf("title not updated: %q / %+v", s.Current.Title, s.ThreadByID("t1"))
	}
	// Manual rename blocks auto-title.
	s.maybeAutoTitle(Item{Type: "userMessage", Text: "一个新的很长的问题"})
	if s.Current.Title != "新标题" {
		t.Fatalf("auto-title overwrote manual name: %q", s.Current.Title)
	}
	// Empty inputs are no-ops.
	before := len(b.actionCalls)
	if err := s.RenameThread(context.Background(), "", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameThread(context.Background(), "t1", "   "); err != nil {
		t.Fatal(err)
	}
	if len(b.actionCalls) != before {
		t.Fatal("empty rename called backend")
	}
	// Error path toasts and keeps old name.
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	if err := s.RenameThread(context.Background(), "t1", "失败"); err == nil {
		t.Fatal("expected error")
	}
	if s.Current.Title != "新标题" {
		t.Fatalf("title changed on error: %q", s.Current.Title)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "重命名失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestArchiveThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	s.Threads = []ThreadRow{{ID: "t1"}, {ID: "t2"}}

	if err := s.ArchiveThread(context.Background(), "t2", true); err != nil {
		t.Fatal(err)
	}
	if s.ThreadByID("t2") != nil || len(s.Threads) != 1 {
		t.Fatalf("threads = %+v", s.Threads)
	}
	if b.actionCalls[0].Action != "archive" || b.actionCalls[0].Body["archived"] != true {
		t.Fatalf("action = %+v", b.actionCalls[0])
	}
	if s.CurrentID != "t1" {
		t.Fatalf("archiving other thread reset current: %q", s.CurrentID)
	}
	// Archiving the open thread resets the conversation.
	if err := s.ArchiveThread(context.Background(), "t1", true); err != nil {
		t.Fatal(err)
	}
	if s.Current != nil || s.CurrentID != "" {
		t.Fatalf("current not reset: %v %q", s.Current, s.CurrentID)
	}
	if len(s.Toasts) == 0 || s.Toasts[len(s.Toasts)-1].Message != "已归档会话" {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	// Unarchive keeps the current conversation.
	s.CurrentID = "t3"
	s.Current = &Conversation{ThreadID: "t3"}
	s.Threads = append(s.Threads, ThreadRow{ID: "t3"})
	if err := s.ArchiveThread(context.Background(), "t3", false); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t3" {
		t.Fatalf("unarchive reset current: %q", s.CurrentID)
	}
	if s.Toasts[len(s.Toasts)-1].Message != "已取消归档" {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	// Empty id and error.
	before := len(b.actionCalls)
	if err := s.ArchiveThread(context.Background(), "", true); err != nil {
		t.Fatal(err)
	}
	if len(b.actionCalls) != before {
		t.Fatal("empty archive called backend")
	}
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	if err := s.ArchiveThread(context.Background(), "t1", true); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "归档失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestDeleteThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1"}
	s.Threads = []ThreadRow{{ID: "t1"}, {ID: "t2"}}

	if err := s.DeleteThread(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if s.Current != nil || s.CurrentID != "" {
		t.Fatalf("current not reset: %v %q", s.Current, s.CurrentID)
	}
	if len(s.Threads) != 1 || s.Threads[0].ID != "t2" {
		t.Fatalf("threads = %+v", s.Threads)
	}
	if len(s.Toasts) == 0 || s.Toasts[len(s.Toasts)-1].Message != "已删除会话" {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	if err := s.DeleteThread(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	if err := s.DeleteThread(context.Background(), "t2"); err == nil {
		t.Fatal("expected error")
	}
	if s.ThreadByID("t2") == nil {
		t.Fatal("failed delete removed row")
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "删除失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestForkThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Cwd: "/work"}
	s.Now = func() time.Time { return time.UnixMilli(1000) }
	var gotBody map[string]any
	b.actionFn = func(_ context.Context, id, action string, body map[string]any) (json.RawMessage, error) {
		gotBody = body
		return json.RawMessage(`{"thread":{"id":"new1","name":"分支会话"}}`), nil
	}
	newID, err := s.ForkThread(context.Background(), "t1", "turn9")
	if err != nil || newID != "new1" {
		t.Fatalf("fork = %q %v", newID, err)
	}
	if gotBody["threadId"] != "t1" || gotBody["lastTurnId"] != "turn9" {
		t.Fatalf("fork body = %v", gotBody)
	}
	row := s.ThreadByID("new1")
	if row == nil || row.Name != "分支会话" || row.Cwd != "/work" || row.CreatedAt != 1000 || row.UpdatedAt != 1000 {
		t.Fatalf("inserted row = %+v", row)
	}
	if !s.manualNames["new1"] {
		t.Fatal("forked thread should keep its name against auto-title")
	}
	// Empty lastTurnId sends null.
	if _, err := s.ForkThread(context.Background(), "t1", ""); err != nil {
		t.Fatal(err)
	}
	if v, ok := gotBody["lastTurnId"]; !ok || v != nil {
		t.Fatalf("empty lastTurnId = %v ok=%v", v, ok)
	}
	if id, err := s.ForkThread(context.Background(), "", ""); err != nil || id != "" {
		t.Fatalf("empty fork = %q %v", id, err)
	}
	// Error path.
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	if _, err := s.ForkThread(context.Background(), "t1", "turn9"); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "分叉失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestCompactThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	if err := s.CompactThread(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "还没有会话可以压缩") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	if err := s.CompactThread(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if len(b.actionCalls) != 1 || b.actionCalls[0].Action != "compact" {
		t.Fatalf("actions = %+v", b.actionCalls)
	}
	if s.Toasts[len(s.Toasts)-1].Message != "正在压缩上下文…" {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	if err := s.CompactThread(context.Background(), "t1"); err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "压缩失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
}

func TestExportThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Now = func() time.Time { return time.Date(2026, 12, 29, 15, 4, 5, 0, time.Local) }

	page1 := map[string]any{
		"data": []any{map[string]any{
			"id": "turn1",
			"items": []any{
				map[string]any{"id": "i1", "type": "userMessage", "text": "你好"},
				map[string]any{"id": "i2", "type": "agentMessage", "text": "回答"},
				map[string]any{"id": "i3", "type": "reasoning", "summary": []string{"想一下"}, "content": []string{"详细"}},
				map[string]any{"id": "i4", "type": "commandExecution", "command": []string{"ls", "-la"}, "aggregatedOutput": "out"},
				map[string]any{"id": "i5", "type": "fileChange", "changes": []any{map[string]any{"path": "a.go", "kind": "update", "diff": "+x"}}},
				map[string]any{"id": "i6", "type": "contextCompaction"},
			},
		}},
		"nextCursor": "c2",
	}
	page2 := map[string]any{
		"data": []any{map[string]any{
			"id": "turn2",
			"items": []any{
				map[string]any{"id": "i7", "type": "agentMessage", "text": "第二条"},
			},
		}},
		"nextCursor": nil,
	}
	var turnParams []map[string]any
	b.rpcFn = func(_ context.Context, method string, p any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/read":
			return json.RawMessage(`{"thread":{"name":"会话A","cwd":"/work"}}`), nil
		case "thread/turns/list":
			m, _ := p.(map[string]any)
			turnParams = append(turnParams, m)
			if m["cursor"] == "c2" {
				return mustJSON(page2), nil
			}
			return mustJSON(page1), nil
		}
		return json.RawMessage(`{}`), nil
	}
	out, err := s.ExportThread(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if len(turnParams) != 2 {
		t.Fatalf("pages fetched = %d", len(turnParams))
	}
	if turnParams[0]["sortDirection"] != "asc" || turnParams[0]["limit"] != 100 || turnParams[0]["itemsView"] != "full" {
		t.Fatalf("page 1 params = %v", turnParams[0])
	}
	if _, ok := turnParams[0]["cursor"]; ok {
		t.Fatalf("page 1 should have no cursor: %v", turnParams[0])
	}
	if turnParams[1]["cursor"] != "c2" {
		t.Fatalf("page 2 params = %v", turnParams[1])
	}
	for _, want := range []string{
		"# 会话A", "- 目录：/work", "- 会话：t1", "- 导出：2026/12/29 15:04:05",
		"## 你\n\n你好", "## Codex\n\n回答",
		"<details><summary>思考过程</summary>", "想一下\n详细", "</details>",
		"### 命令", "```bash\nls -la\n```", "```text\nout\n```",
		"### 文件：a.go", "```diff\n+x\n```", "> 上下文已压缩", "## Codex\n\n第二条",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export missing %q\n---\n%s", want, out)
		}
	}
	if strings.Index(out, "## 你") > strings.Index(out, "## Codex") {
		t.Fatal("sections out of order")
	}

	// Empty id.
	if out, err := s.ExportThread(context.Background(), ""); err != nil || out != "" {
		t.Fatalf("empty export = %q %v", out, err)
	}
	// thread/read error propagates.
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		if method == "thread/read" {
			return nil, errTest
		}
		return json.RawMessage(`{}`), nil
	}
	if _, err := s.ExportThread(context.Background(), "t1"); err == nil {
		t.Fatal("expected read error")
	}
	// Turns fetch failure falls back to the loaded window for the open thread.
	s.CurrentID = "t1"
	s.Threads = []ThreadRow{{ID: "t1", Name: "测试会话"}}
	s.Current = &Conversation{ThreadID: "t1", Turns: []Turn{{ID: "turn1", Items: []Item{{ID: "i1", Type: "userMessage", Text: "本地"}}}}}
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/read":
			return json.RawMessage(`{"thread":{"cwd":"/work"}}`), nil
		case "thread/turns/list":
			return nil, errTest
		}
		return json.RawMessage(`{}`), nil
	}
	out, err = s.ExportThread(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "## 你\n\n本地") {
		t.Fatalf("fallback export = %s", out)
	}
	if !strings.HasPrefix(out, "# 测试会话") {
		t.Fatalf("fallback title = %s", out)
	}
}

func TestExportThreadJSON(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Now = func() time.Time { return time.Date(2026, 12, 29, 7, 4, 5, 0, time.UTC) }
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		if method == "thread/turns/list" {
			return mustJSON(map[string]any{
				"data": []any{map[string]any{
					"id": "turn1",
					"items": []any{
						map[string]any{"id": "i1", "type": "agentMessage", "text": "回答"},
					},
				}},
			}), nil
		}
		return json.RawMessage(`{}`), nil
	}
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Title: "会话A", Cwd: "/work"}

	out, err := s.ExportThreadJSON(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Cwd        string `json:"cwd"`
		ExportedAt string `json:"exportedAt"`
		Items      []Item `json:"items"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("exported JSON: %v\n%s", err, out)
	}
	if got.ID != "t1" || got.Name != "会话A" || got.Cwd != "/work" {
		t.Fatalf("exported thread = %+v", got)
	}
	if got.ExportedAt != "2026-12-29T07:04:05Z" {
		t.Fatalf("exportedAt = %q", got.ExportedAt)
	}
	if len(got.Items) != 1 || got.Items[0].Text != "回答" {
		t.Fatalf("exported items = %+v", got.Items)
	}

	// Another thread exports only its id and an empty item list.
	out, err = s.ExportThreadJSON(context.Background(), "t2")
	if err != nil {
		t.Fatal(err)
	}
	var other map[string]any
	if err := json.Unmarshal(out, &other); err != nil {
		t.Fatal(err)
	}
	if other["id"] != "t2" {
		t.Fatalf("other id = %v", other["id"])
	}
	if items, ok := other["items"].([]any); !ok || len(items) != 0 {
		t.Fatalf("other items = %v", other["items"])
	}
	if _, hasName := other["name"]; hasName {
		t.Fatalf("other thread should not carry a title: %s", out)
	}

	if out, err := s.ExportThreadJSON(context.Background(), ""); err != nil || out != nil {
		t.Fatalf("empty export = %v %v", out, err)
	}
}

func TestEditAndResend(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Cwd: "/work", Turns: []Turn{
		{ID: "turn1", Items: []Item{{ID: "i1", Type: "userMessage", Text: "第一句"}}},
		{ID: "turn2", Items: []Item{{ID: "i2", Type: "userMessage", Text: "第二句", Images: []string{"/img/a.png"}}}},
	}}

	// Running: refused.
	s.Current.Running = true
	if err := s.EditAndResend(context.Background(), "turn2"); err != nil {
		t.Fatal(err)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "等当前回合结束") {
		t.Fatalf("running toast = %+v", s.Toasts)
	}
	s.Current.Running = false

	// Missing turn.
	if err := s.EditAndResend(context.Background(), "missing"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "找不到") {
		t.Fatalf("missing toast = %+v", s.Toasts)
	}
	// Empty text.
	s.Current.Turns = append(s.Current.Turns, Turn{ID: "turn3", Items: []Item{{ID: "i3", Type: "userMessage", Text: " "}}})
	if err := s.EditAndResend(context.Background(), "turn3"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "没有可编辑的文本") {
		t.Fatalf("empty toast = %+v", s.Toasts)
	}
	s.Current.Turns = s.Current.Turns[:2]

	// Mid-thread: forks at the previous turn, opens the fork, resends.
	b.actionFn = func(_ context.Context, id, action string, body map[string]any) (json.RawMessage, error) {
		if action == "fork" && body["lastTurnId"] == "turn1" {
			return json.RawMessage(`{"thread":{"id":"t9","name":"分支"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t9","name":"分支","cwd":"/work"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[],"nextCursor":null}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"tn"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if err := s.EditAndResend(context.Background(), "turn2"); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t9" {
		t.Fatalf("current after fork = %q", s.CurrentID)
	}
	if _, ok := b.lastRPC("turn/start"); !ok {
		t.Fatal("resend did not start a turn")
	}
	if got := s.Toasts[len(s.Toasts)-1].Message; got != "已回到这条消息之前，正在重新发送" {
		t.Fatalf("toast = %q", got)
	}
	// Draft is consumed by the send.
	if s.Draft() != "" || len(s.DraftImages()) != 0 {
		t.Fatalf("draft = %q images=%v", s.Draft(), s.DraftImages())
	}

	// First message: starts a brand new thread instead of forking.
	s.NewThread()
	s.Current = &Conversation{ThreadID: "t1", Cwd: "/work", Turns: []Turn{
		{ID: "turn1", Items: []Item{{ID: "i1", Type: "userMessage", Text: "开场"}}},
	}}
	s.CurrentID = "t1"
	beforeFork := len(b.actionCalls)
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			return json.RawMessage(`{"thread":{"id":"fresh"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"tn2"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if err := s.EditAndResend(context.Background(), "turn1"); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "fresh" {
		t.Fatalf("new thread id = %q", s.CurrentID)
	}
	if _, ok := b.lastRPC("thread/start"); !ok {
		t.Fatal("thread/start not called for first message")
	}
	for _, c := range b.actionCalls[beforeFork:] {
		if c.Action == "fork" {
			t.Fatal("first message should not fork")
		}
	}

	// Fail to start: returns the error and restores the draft.
	s.NewThread()
	s.Current = &Conversation{ThreadID: "t1", Cwd: "/work", Turns: []Turn{
		{ID: "turn1", Items: []Item{{ID: "i1", Type: "userMessage", Text: "再试一次"}}},
	}}
	s.CurrentID = "t1"
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		if method == "turn/start" {
			return nil, errTest
		}
		if method == "thread/start" {
			return json.RawMessage(`{"thread":{"id":"fresh2"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if err := s.EditAndResend(context.Background(), "turn1"); err == nil {
		t.Fatal("expected send error")
	}
	if s.Banner == nil {
		t.Fatal("failed resend should raise a banner")
	}
	if s.Draft() != "再试一次" {
		t.Fatalf("draft not restored = %q", s.Draft())
	}
}

func TestMoveThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Threads = []ThreadRow{
		{ID: "t1", UpdatedAt: 300},
		{ID: "t2", UpdatedAt: 200},
		{ID: "t3", UpdatedAt: 100},
	}
	s.CurrentID = "t2"
	b.rpcFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1","name":"T1","cwd":"/work"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[],"nextCursor":null}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if err := s.MoveThread(context.Background(), -1); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t1" {
		t.Fatalf("move up = %q", s.CurrentID)
	}
	if err := s.MoveThread(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t2" {
		t.Fatalf("move down = %q", s.CurrentID)
	}
	// At the edge: no-op, no new thread opened.
	s.CurrentID = "t1"
	if err := s.MoveThread(context.Background(), -1); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t1" {
		t.Fatalf("edge moved = %q", s.CurrentID)
	}
}

func TestWorkspaceOps(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	res := api.WorkspacesResponse{OK: true, Workspaces: []api.WorkspaceView{{Path: "/w1"}}, Hidden: []string{"/h1"}}
	b.wsOpFn = func(_ context.Context, op, path string) (api.WorkspacesResponse, error) {
		return res, nil
	}
	if err := s.AddWorkspace(context.Background(), "/w1"); err != nil {
		t.Fatal(err)
	}
	if s.Workspaces[0].Path != "/w1" || s.Hidden[0] != "/h1" {
		t.Fatalf("workspaces = %+v hidden=%v", s.Workspaces, s.Hidden)
	}
	if err := s.RemoveWorkspace(context.Background(), "/w1"); err != nil {
		t.Fatal(err)
	}
	if err := s.PinWorkspace(context.Background(), "/w1", true); err != nil {
		t.Fatal(err)
	}
	if err := s.PinWorkspace(context.Background(), "/w1", false); err != nil {
		t.Fatal(err)
	}
	want := []string{"add|/w1", "remove|/w1", "pin|/w1", "unpin|/w1"}
	if len(b.wsOpCalls) != len(want) {
		t.Fatalf("calls = %v", b.wsOpCalls)
	}
	for i, w := range want {
		if b.wsOpCalls[i] != w {
			t.Fatalf("call %d = %q want %q", i, b.wsOpCalls[i], w)
		}
	}
	b.wsOpFn = func(context.Context, string, string) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{}, errTest
	}
	if err := s.AddWorkspace(context.Background(), "/x"); err == nil {
		t.Fatal("expected error")
	}
	if err := s.RemoveWorkspace(context.Background(), "/x"); err == nil {
		t.Fatal("expected error")
	}
	if err := s.PinWorkspace(context.Background(), "/x", true); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Toasts) < 3 {
		t.Fatalf("toasts = %+v", s.Toasts)
	}
}

func TestMaybeAutoTitleAndFlushRenames(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Title: "旧"}
	s.Threads = []ThreadRow{{ID: "t1", Name: "旧"}}

	// Normal question derives and queues an auto-title.
	s.maybeAutoTitle(Item{Type: "userMessage", Text: "帮我重构这个模块\n第二行"})
	if s.Current.Title != "帮我重构这个模块" || s.ThreadByID("t1").Name != "帮我重构这个模块" {
		t.Fatalf("title = %q row=%+v", s.Current.Title, s.ThreadByID("t1"))
	}
	if len(s.pendingRenames) != 1 || s.pendingRenames[0].Name != "帮我重构这个模块" {
		t.Fatalf("pending = %+v", s.pendingRenames)
	}
	// Same title repeated does not queue another rename.
	s.Current.Title = "其他"
	s.maybeAutoTitle(Item{Type: "userMessage", Text: "另一个问题"})
	if len(s.pendingRenames) != 1 || s.pendingRenames[0].Name != "另一个问题" {
		t.Fatalf("pending replace = %+v", s.pendingRenames)
	}
	if err := s.FlushRenames(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.actionCalls) != 1 || b.actionCalls[0].Action != "rename" || b.actionCalls[0].Body["name"] != "另一个问题" {
		t.Fatalf("rename calls = %+v", b.actionCalls)
	}
	if len(s.pendingRenames) != 0 {
		t.Fatalf("pending not cleared: %+v", s.pendingRenames)
	}

	// Short commands keep the title when the setting is on.
	s.Settings.KeepTitleOnShortCommand = true
	before := s.Current.Title
	s.maybeAutoTitle(Item{Type: "userMessage", Text: "好的"})
	if s.Current.Title != before {
		t.Fatalf("short command changed title to %q", s.Current.Title)
	}
	// Attachments always re-title.
	s.maybeAutoTitle(Item{Type: "userMessage", Text: "好的", Images: []string{"/a.png"}})
	if s.Current.Title != "好的" {
		t.Fatalf("attachment title = %q", s.Current.Title)
	}
	// Flush error is reported after attempting all.
	b.actionFn = func(context.Context, string, string, map[string]any) (json.RawMessage, error) {
		return nil, errTest
	}
	s.pendingRenames = []PendingRename{{ThreadID: "t1", Name: "x"}, {ThreadID: "t2", Name: "y"}}
	if err := s.FlushRenames(context.Background()); err == nil {
		t.Fatal("expected flush error")
	}
}

func TestLoadBootstrap(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	pending := []api.PendingRequest{
		{ID: json.RawMessage(`1`), Method: "a"},
		{ID: json.RawMessage(`"1"`), Method: "b"},
	}
	b.bootstrapFn = func(context.Context) (api.Bootstrap, error) {
		return api.Bootstrap{
			OK:           true,
			Version:      "v9.9.9",
			CWD:          "/boot",
			DefaultModel: "m1",
			RateLimits:   json.RawMessage(`{"x":1}`),
			Workspaces:   api.WorkspacesPayload{Workspaces: []api.WorkspaceView{{Path: "/w"}}, Hidden: []string{"/h"}},
			Pending:      pending,
		}, nil
	}
	b.settingsFn = func(context.Context) (api.SettingsResponse, error) {
		return api.SettingsResponse{OK: true, Settings: api.Settings{ChangesTab: true, DefaultPermission: "read-only"}}, nil
	}
	b.threadsFn = func(context.Context, ThreadsQuery) (api.ThreadsResponse, error) {
		return api.ThreadsResponse{OK: true, Data: []json.RawMessage{
			json.RawMessage(`{"id":"t1","name":"甲","cwd":"/boot","updatedAt":100}`),
			json.RawMessage(`{"id":"t2","name":"乙","cwd":"/boot","updatedAt":200}`),
		}}, nil
	}
	if err := s.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Version != "v9.9.9" || s.WorkDir != "/boot" || s.Model != "m1" || s.Boot == nil {
		t.Fatalf("bootstrap state = %+v", s)
	}
	if len(s.Workspaces) != 1 || len(s.Hidden) != 1 || string(s.RateLimits) != `{"x":1}` {
		t.Fatalf("workspaces = %+v hidden=%v limits=%s", s.Workspaces, s.Hidden, s.RateLimits)
	}
	if len(s.Pending) != 1 || s.Pending[0].Method != "b" {
		t.Fatalf("pending = %+v", s.Pending)
	}
	if !s.SettingsLoaded || s.Settings.ChangesTab != true || s.Permission != "read-only" {
		t.Fatalf("settings = %+v permission=%q", s.Settings, s.Permission)
	}
	if len(s.Panel.Tabs) < 2 || s.Panel.Tabs[0].ID != TabChanges {
		t.Fatalf("panel tabs = %+v", s.Panel.Tabs)
	}
	if len(s.Threads) != 2 {
		t.Fatalf("threads = %+v", s.Threads)
	}
	if len(b.threadsCalls) != 1 || b.threadsCalls[0].Limit != 50 || b.threadsCalls[0].Archived {
		t.Fatalf("threads query = %+v", b.threadsCalls)
	}

	// Bootstrap failure pushes a retryable banner and returns the error.
	b.bootstrapFn = func(context.Context) (api.Bootstrap, error) { return api.Bootstrap{}, errTest }
	s2 := newTestState(t, b)
	if err := s2.LoadBootstrap(context.Background()); err == nil {
		t.Fatal("expected bootstrap error")
	}
	if s2.Banner == nil || s2.Banner.Retry == nil || !strings.Contains(s2.Banner.Message, "启动数据加载失败") {
		t.Fatalf("banner = %+v", s2.Banner)
	}

	// Settings failure falls back to the default permission and does not fail bootstrap.
	b.bootstrapFn = nil
	b.settingsFn = func(context.Context) (api.SettingsResponse, error) { return api.SettingsResponse{}, errTest }
	b.threadsFn = nil
	s3 := newTestState(t, b)
	if err := s3.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s3.SettingsLoaded || s3.Permission != "workspace-write" {
		t.Fatalf("settings fallback = loaded %v perm %q", s3.SettingsLoaded, s3.Permission)
	}

	// Threads failure raises a banner when none is shown yet.
	b.threadsFn = func(context.Context, ThreadsQuery) (api.ThreadsResponse, error) {
		return api.ThreadsResponse{}, errTest
	}
	s4 := newTestState(t, b)
	if err := s4.LoadBootstrap(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s4.Banner == nil || !strings.Contains(s4.Banner.Message, "加载会话失败") {
		t.Fatalf("threads banner = %+v", s4.Banner)
	}
}

func TestLoadSettingsWorkspacesPendingDiag(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)

	b.settingsFn = func(context.Context) (api.SettingsResponse, error) {
		return api.SettingsResponse{OK: true, Settings: api.Settings{ChangesTab: true}}, nil
	}
	if err := s.LoadSettings(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !s.SettingsLoaded || !s.Settings.ChangesTab || len(s.Panel.Tabs) != 2 {
		t.Fatalf("settings = %+v tabs=%+v", s.Settings, s.Panel.Tabs)
	}
	b.settingsFn = func(context.Context) (api.SettingsResponse, error) { return api.SettingsResponse{}, errTest }
	if err := s.LoadSettings(context.Background()); err == nil {
		t.Fatal("expected error")
	}

	b.workspacesFn = func(context.Context) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{OK: true, Workspaces: []api.WorkspaceView{{Path: "/w"}}, Hidden: []string{"/h"}}, nil
	}
	if err := s.LoadWorkspaces(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Workspaces) != 1 || s.Hidden[0] != "/h" {
		t.Fatalf("workspaces = %+v", s)
	}
	b.workspacesFn = func(context.Context) (api.WorkspacesResponse, error) { return api.WorkspacesResponse{}, errTest }
	if err := s.LoadWorkspaces(context.Background()); err == nil {
		t.Fatal("expected error")
	}

	b.pendingFn = func(context.Context) (api.PendingResponse, error) {
		return api.PendingResponse{OK: true, Pending: []api.PendingRequest{
			{ID: json.RawMessage(`1`), Method: "a"},
			{ID: json.RawMessage(`"1"`), Method: "b"},
		}}, nil
	}
	if err := s.LoadPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Pending) != 1 || s.Pending[0].Method != "b" {
		t.Fatalf("pending = %+v", s.Pending)
	}
	if err := s.RefreshPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.pendingFn = func(context.Context) (api.PendingResponse, error) { return api.PendingResponse{}, errTest }
	if err := s.LoadPending(context.Background()); err == nil {
		t.Fatal("expected error")
	}

	b.diagFn = func(context.Context) (api.DiagResponse, error) {
		return api.DiagResponse{OK: true}, nil
	}
	if err := s.LoadDiag(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Diag == nil {
		t.Fatal("diag not stored")
	}
	b.diagFn = func(context.Context) (api.DiagResponse, error) { return api.DiagResponse{}, errTest }
	if err := s.LoadDiag(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func TestServerEventsAndMiscState(t *testing.T) {
	s, _ := testState()
	s.Current.Running = true
	s.Current.Awaiting = true
	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`1`), Method: "x"}}
	s.applyServerEvent(Event{Type: "server", Event: "exit"})
	if s.Current.Running || s.Current.Awaiting || len(s.Pending) != 0 {
		t.Fatalf("exit did not reset: %+v / %+v", s.Current, s.Pending)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "退出了") {
		t.Fatalf("toast = %+v", s.Toasts)
	}
	s.applyServerEvent(Event{Type: "server", Event: "error"})
	if !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "codex 启动失败") {
		t.Fatalf("default error toast = %+v", s.Toasts)
	}
	s.applyServerEvent(Event{Type: "server", Event: "error", Message: "炸了"})
	if s.Toasts[len(s.Toasts)-1].Message != "炸了" {
		t.Fatalf("error toast = %+v", s.Toasts)
	}
	s.applyServerEvent(Event{Type: "server", Event: "ready"})
	if !s.ThreadRefresh {
		t.Fatal("ready did not mark refresh")
	}
	s.applyServerEvent(Event{Type: "server", Event: "log", Message: "ignore"})

	if !s.ConsumeThreadRefresh() {
		t.Fatal("consume did not return true")
	}
	if s.ConsumeThreadRefresh() {
		t.Fatal("consume should clear")
	}
	s.TouchThreadRefresh()
	if !s.ThreadRefresh {
		t.Fatal("touch did not set")
	}

	// SetEffort changes the value and warns once usage exists.
	s.Effort = "low"
	toastsBefore := len(s.Toasts)
	s.SetEffort("high")
	if s.Effort != "high" {
		t.Fatalf("effort = %q", s.Effort)
	}
	if len(s.Toasts) != toastsBefore { // no usage yet, no cache-break warning
		t.Fatalf("unexpected toast = %+v", s.Toasts)
	}
	s.setUsageSnapshot(&api.UsageSnapshot{Total: api.TokenCounts{TotalTokens: 10}})
	s.SetEffort("low")
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "推理强度") {
		t.Fatalf("effort toast = %+v", s.Toasts)
	}
	// Re-selecting the same value does not toast again.
	n := len(s.Toasts)
	s.SetEffort("low")
	if len(s.Toasts) != n {
		t.Fatal("same effort toasted")
	}

	s.Pending = []api.PendingRequest{{ID: json.RawMessage(`1`)}, {ID: json.RawMessage(`2`)}}
	if s.pendingCount() != 2 {
		t.Fatalf("pendingCount = %d", s.pendingCount())
	}
	if itoa64(-12) != "-12" {
		t.Fatalf("itoa64 = %q", itoa64(-12))
	}

	b := &fakeBackend{}
	s2 := newTestState(t, b)
	b.threadsFn = func(context.Context, ThreadsQuery) (api.ThreadsResponse, error) {
		return api.ThreadsResponse{OK: true}, nil
	}
	if err := s2.RefreshThreads(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(b.threadsCalls) != 1 {
		t.Fatalf("threads calls = %d", len(b.threadsCalls))
	}
	if got := mustMarshal(map[string]int{"a": 1}); string(got) != `{"a":1}` {
		t.Fatalf("mustMarshal = %s", got)
	}
}
