package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func turnsDesc(ids ...string) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(ids))
	for _, id := range ids {
		raw := fmt.Sprintf(`{"id":%q,"status":"completed","items":[{"id":"u-%s","type":"userMessage","content":[{"type":"text","text":"问题 %s"}]},{"id":"a-%s","type":"agentMessage","text":"回答 %s"}]}`, id, id, id, id, id)
		out = append(out, json.RawMessage(raw))
	}
	return out
}

type rpcRouter func(method string, params map[string]any) (json.RawMessage, error)

func (b *fakeBackend) routeRPC(fn rpcRouter) {
	b.rpcFn = func(_ context.Context, method string, params any, _ int) (json.RawMessage, error) {
		m, _ := params.(map[string]any)
		return fn(method, m)
	}
}

func turnPageJSON(ids ...string) json.RawMessage {
	body := map[string]any{"ok": true, "data": turnsDesc(ids...)}
	if len(ids) > 0 {
		body["data"] = turnsDesc(ids...)
	}
	return mustJSON(body)
}

func TestPageTurnsAndMergeOlder(t *testing.T) {
	asc := PageTurnsAsc([]Turn{{ID: "3"}, {ID: "2"}, {ID: "1"}})
	if asc[0].ID != "1" || asc[2].ID != "3" {
		t.Fatalf("asc = %+v", asc)
	}
	current := []Turn{{ID: "2", Status: "new"}, {ID: "3"}}
	older := []Turn{{ID: "1"}, {ID: "2", Status: "old"}}
	merged := MergeOlderTurns(current, older)
	if len(merged) != 3 || merged[0].ID != "1" || merged[1].Status != "new" {
		t.Fatalf("merged = %+v", merged)
	}
}

func TestMergeLatestTurns(t *testing.T) {
	current := []Turn{{ID: "1", Status: "old"}, {ID: "2"}}
	latest := []Turn{{ID: "2", Status: "new"}, {ID: "3"}}
	merged, reset := MergeLatestTurns(current, latest)
	if reset {
		t.Fatal("overlap should not reset the window")
	}
	if len(merged) != 3 || merged[0].ID != "1" || merged[1].Status != "new" || merged[2].ID != "3" {
		t.Fatalf("merged = %+v", merged)
	}
	merged, reset = MergeLatestTurns(current, []Turn{{ID: "9"}})
	if !reset || len(merged) != 1 || merged[0].ID != "9" {
		t.Fatalf("no overlap should reset: reset=%v merged=%+v", reset, merged)
	}
	if got, reset := MergeLatestTurns(nil, []Turn{{ID: "1"}}); !reset || len(got) != 1 {
		t.Fatalf("empty current: reset=%v got=%+v", reset, got)
	}
	if got, reset := MergeLatestTurns(current, nil); reset || len(got) != 2 {
		t.Fatalf("empty latest: reset=%v got=%+v", reset, got)
	}
}

func TestTrimWindowTurns(t *testing.T) {
	turns := make([]Turn, 130)
	for i := range turns {
		turns[i] = Turn{ID: fmt.Sprintf("t%d", i)}
	}
	kept, trimmed := TrimWindowTurns(turns, 120, false, "")
	if len(kept) != 120 || len(trimmed) != 10 || kept[0].ID != "t0" {
		t.Fatalf("kept=%d trimmed=%d", len(kept), len(trimmed))
	}
	// Running turns are never trimmed.
	if kept, trimmed = TrimWindowTurns(turns, 120, true, ""); len(kept) != 130 || len(trimmed) != 0 {
		t.Fatalf("running should keep all: %d/%d", len(kept), len(trimmed))
	}
	// An active turn past the limit keeps the whole window.
	if kept, trimmed = TrimWindowTurns(turns, 120, false, "t125"); len(kept) != 130 || len(trimmed) != 0 {
		t.Fatalf("active turn should keep all: %d/%d", len(kept), len(trimmed))
	}
	if got := SlimTurns([]Turn{{ID: "1", Status: "x", Items: []Item{{ID: "i"}}}, {ID: ""}}); len(got) != 1 || got[0].Status != "x" || len(got[0].Items) != 0 {
		t.Fatalf("slim = %+v", got)
	}
}

func TestOpenThreadLoadsLatestPageAscending(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			if params["threadId"] != "t9" {
				t.Fatalf("resume params = %+v", params)
			}
			return json.RawMessage(`{"thread":{"id":"t9","name":"会话九","cwd":"/repo"},"sandbox":{"type":"read-only"},"approvalPolicy":"on-request"}`), nil
		case "thread/turns/list":
			if params["sortDirection"] != "desc" || params["limit"] != HistoryPageTurns {
				t.Fatalf("turns params = %+v", params)
			}
			return json.RawMessage(`{"data":[` + string(turnsDesc("turn3")[0]) + `,` + string(turnsDesc("turn2")[0]) + `],"nextCursor":"older-1"}`), nil
		}
		return nil, fmt.Errorf("unexpected rpc %s", method)
	})
	if err := s.OpenThread(context.Background(), "t9"); err != nil {
		t.Fatal(err)
	}
	if s.CurrentID != "t9" || s.Current == nil {
		t.Fatalf("current = %q", s.CurrentID)
	}
	if len(s.Current.Turns) != 2 || s.Current.Turns[0].ID != "turn2" || s.Current.Turns[1].ID != "turn3" {
		t.Fatalf("turns = %+v", s.Current.Turns)
	}
	if !s.Current.HasEarlier || s.Current.Cursor != "older-1" {
		t.Fatalf("cursor = %q hasEarlier=%v", s.Current.Cursor, s.Current.HasEarlier)
	}
	if s.Current.Title != "会话九" || s.Current.Cwd != "/repo" {
		t.Fatalf("conversation meta = %+v", s.Current)
	}
	if s.Permission != "read-only" {
		t.Fatalf("permission from resume = %q", s.Permission)
	}
	if row := s.ThreadByID("t9"); row == nil || row.Name != "会话九" {
		t.Fatalf("thread row not inserted: %+v", row)
	}
}

func TestOpenThreadFallsBackToThreadRead(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	var methods []string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		methods = append(methods, method)
		switch method {
		case "thread/resume":
			return nil, errTest
		case "thread/read":
			return json.RawMessage(`{"thread":{"id":"t5","name":"空会话"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, errTest
	})
	if err := s.OpenThread(context.Background(), "t5"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(methods, ",") != "thread/resume,thread/read,thread/turns/list" {
		t.Fatalf("methods = %v", methods)
	}
	if s.Current.Title != "空会话" || s.Current.HasEarlier {
		t.Fatalf("conv = %+v", s.Current)
	}
}

func TestOpenThreadRaceLastWins(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	blockA := make(chan struct{})
	enteredA := make(chan struct{})
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		tid, _ := params["threadId"].(string)
		if method == "thread/resume" && tid == "a" {
			close(enteredA)
			<-blockA
		}
		switch method {
		case "thread/resume", "thread/read":
			return json.RawMessage(`{"thread":{"id":"` + tid + `","name":"` + tid + `"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, errTest
	})

	done := make(chan error, 1)
	go func() { done <- s.OpenThread(context.Background(), "a") }()
	<-enteredA
	if err := s.OpenThread(context.Background(), "b"); err != nil {
		t.Fatal(err)
	}
	close(blockA)
	if err := <-done; err != nil {
		t.Fatalf("stale open returned error: %v", err)
	}
	if s.CurrentID != "b" || s.Current == nil || s.Current.ThreadID != "b" {
		t.Fatalf("late response overwrote current: %q / %+v", s.CurrentID, s.Current)
	}
}

// OpenThreadAsync does the daemon round trips on its own goroutine and hands
// the apply step to deliver, which is where the window thread runs it. Nothing
// touches State before deliver runs.
func TestOpenThreadAsyncDeliversTheApplyStep(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t9","name":"会话九"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, errTest
	})

	delivered := make(chan func(), 1)
	s.OpenThreadAsync(context.Background(), "t9", func(fn func()) { delivered <- fn })
	fn := <-delivered
	if s.CurrentID != "" {
		t.Fatalf("async open touched State before delivery: %q", s.CurrentID)
	}
	fn()
	if s.CurrentID != "t9" || s.Current == nil || s.Current.ThreadID != "t9" {
		t.Fatalf("current after apply = %q / %+v", s.CurrentID, s.Current)
	}
}

func TestOpenThreadErrorKeepsScreenAndBannerRetries(t *testing.T) {
	b := &fakeBackend{}
	s, _ := testState()
	s.Backend = b
	old := s.Current
	fail := true
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if fail {
			return nil, errTest
		}
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t2","name":"二"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, errTest
	})
	if err := s.OpenThread(context.Background(), "t2"); err == nil {
		t.Fatal("expected error")
	}
	if s.Current != old || s.CurrentID != "t1" {
		t.Fatalf("old screen replaced on error: %q %+v", s.CurrentID, s.Current)
	}
	if s.Banner == nil || s.Banner.Retry == nil {
		t.Fatalf("expected retry banner: %+v", s.Banner)
	}
	fail = false
	if err := s.RetryBanner(context.Background()); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if s.Banner != nil || s.CurrentID != "t2" {
		t.Fatalf("after retry banner=%+v current=%q", s.Banner, s.CurrentID)
	}
}

func TestLoadEarlierPrependsAndUpdatesCursor(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Cursor: "c1", HasEarlier: true, Turns: []Turn{{ID: "new"}}}
	var gotCursor string
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method != "thread/turns/list" {
			return nil, errTest
		}
		gotCursor, _ = params["cursor"].(string)
		return json.RawMessage(`{"data":[{"id":"old2","status":"completed","items":[]},{"id":"old1","status":"completed","items":[]}],"nextCursor":null}`), nil
	})
	if err := s.LoadEarlier(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gotCursor != "c1" {
		t.Fatalf("cursor param = %q", gotCursor)
	}
	ids := []string{}
	for _, t := range s.Current.Turns {
		ids = append(ids, t.ID)
	}
	if strings.Join(ids, ",") != "old1,old2,new" {
		t.Fatalf("turns = %v", ids)
	}
	if s.Current.HasEarlier || s.Current.Cursor != "" {
		t.Fatalf("cursor not cleared: %q %v", s.Current.Cursor, s.Current.HasEarlier)
	}
	// No-op when there is no cursor.
	if err := s.LoadEarlier(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestLoadEarlierCapsWindow(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	cur := make([]Turn, 100)
	for i := range cur {
		cur[i] = Turn{ID: fmt.Sprintf("cur%d", i)}
	}
	s.Current = &Conversation{ThreadID: "t1", Cursor: "c1", HasEarlier: true, Turns: cur}
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		ids := make([]string, 40)
		for i := range ids {
			ids[i] = fmt.Sprintf("old%d", i)
		}
		return mustJSON(map[string]any{"data": turnsDesc(ids...), "nextCursor": "c2"}), nil
	})
	if err := s.LoadEarlier(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Current.Turns) != HistoryWindowTurns || !s.Current.HistoryTailTrimmed {
		t.Fatalf("window=%d trimmed=%v", len(s.Current.Turns), s.Current.HistoryTailTrimmed)
	}
	if s.Current.Cursor != "c2" || !s.Current.HasEarlier {
		t.Fatalf("cursor=%q hasEarlier=%v", s.Current.Cursor, s.Current.HasEarlier)
	}
}

func TestSyncLatestMergesAndResets(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Turns: []Turn{{ID: "turn2", Status: "inProgress"}, {ID: "turn1"}}}
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1","name":"新名","status":{"type":"idle"}}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[{"id":"turn3","status":"completed","items":[]},{"id":"turn2","status":"completed","items":[]}],"nextCursor":"c0"}`), nil
		}
		return nil, errTest
	})
	if err := s.SyncLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Current.Turns) != 3 || s.Current.Turns[0].ID != "turn2" || s.Current.Turns[0].Status != "completed" || s.Current.Turns[2].ID != "turn3" {
		t.Fatalf("merged turns = %+v", s.Current.Turns)
	}
	if s.Current.Title != "新名" || s.Current.Running {
		t.Fatalf("meta = %+v", s.Current)
	}
	// A latest page with no overlap replaces the window.
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1","name":"新名"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[{"id":"far","status":"completed","items":[]}],"nextCursor":"cX"}`), nil
		}
		return nil, errTest
	})
	if err := s.SyncLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(s.Current.Turns) != 1 || s.Current.Turns[0].ID != "far" || !s.Current.HasEarlier || s.Current.Cursor != "cX" {
		t.Fatalf("reset window = %+v cursor=%q", s.Current.Turns, s.Current.Cursor)
	}
	if err := s.SyncLatest(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestStopInterruptsAndClearsQueue(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", TurnID: "turn-1", Running: true, Queue: []QueuedMessage{{Text: "a"}, {Text: "b"}}}
	var got map[string]any
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) {
		if method != "turn/interrupt" {
			return nil, errTest
		}
		got = params
		return json.RawMessage(`{}`), nil
	})
	if err := s.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got["threadId"] != "t1" || got["turnId"] != "turn-1" {
		t.Fatalf("interrupt params = %+v", got)
	}
	if len(s.Current.Queue) != 0 {
		t.Fatalf("queue = %+v", s.Current.Queue)
	}
	found := false
	for _, toast := range s.Toasts {
		if strings.Contains(toast.Message, "排队的消息") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected queue-cleared toast: %+v", s.Toasts)
	}

	// Error keeps the queue.
	s.Toasts = nil
	s.Current.Queue = []QueuedMessage{{Text: "c"}}
	b.routeRPC(func(method string, params map[string]any) (json.RawMessage, error) { return nil, errTest })
	if err := s.Stop(context.Background()); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Current.Queue) != 1 {
		t.Fatalf("queue lost on error: %+v", s.Current.Queue)
	}

	// No turn -> toast, no RPC.
	s.Current.TurnID = ""
	s.Toasts = nil
	if err := s.Stop(context.Background()); err != nil || len(s.Toasts) == 0 {
		t.Fatalf("no-op stop: err=%v toasts=%+v", err, s.Toasts)
	}
}

func TestDecodeAndMergeItems(t *testing.T) {
	user := decodeItem(json.RawMessage(`{"id":"u1","type":"user_message","content":[{"type":"text","text":"你好"},{"type":"localImage","path":"/tmp/a.png"}]}`))
	if user.Type != "userMessage" || user.UserText != "你好" || len(user.Images) != 1 || user.Text != "你好" {
		t.Fatalf("user item = %+v", user)
	}
	cmd := decodeItem(json.RawMessage(`{"id":"c1","type":"command_execution","command":["bash","-lc","ls"],"exit_code":0,"duration_ms":1200,"aggregated_output":"out"}`))
	if cmd.Type != "commandExecution" || strings.Join(cmd.Command, " ") != "bash -lc ls" || cmd.ExitCode == nil || *cmd.ExitCode != 0 || cmd.DurationMs == nil || *cmd.DurationMs != 1200 || cmd.AggregatedOutput != "out" {
		t.Fatalf("command item = %+v", cmd)
	}
	fc := decodeItem(json.RawMessage(`{"id":"f1","type":"fileChange","changes":[{"path":"a.go","kind":{"type":"update"},"diff":"@@ -1 +1 @@"}]}`))
	if len(fc.Changes) != 1 || fc.Changes[0].Path != "a.go" || fc.Changes[0].Kind != "update" {
		t.Fatalf("fileChange = %+v", fc)
	}
	reason := decodeItem(json.RawMessage(`{"id":"r1","type":"reasoning","summary":["先看"],"content":[{"text":"再想"}]}`))
	if reason.SummaryText != "先看" && len(reason.Summary) != 1 {
		t.Fatalf("reasoning = %+v", reason)
	}

	// mergeItem prefers the longer streaming text and clears streaming on final.
	prev := mergeItem(Item{}, Item{ID: "a", Type: "agentMessage", Text: "Hello"}, false)
	if !prev.Streaming {
		t.Fatal("agentMessage without final should stream")
	}
	next := mergeItem(prev, Item{ID: "a", Type: "agentMessage", Text: "Hello world"}, true)
	if next.Text != "Hello world" || next.Streaming {
		t.Fatalf("merged = %+v", next)
	}
	// A shorter completed payload never truncates streamed text.
	short := mergeItem(next, Item{ID: "a", Type: "agentMessage", Text: "Hi"}, true)
	if short.Text != "Hello world" {
		t.Fatalf("short payload truncated text: %+v", short)
	}
}

func TestSystemNotesAndCounters(t *testing.T) {
	s, _ := testState()
	s.AppendSystemNote("提示")
	s.AppendSystemError("错误")
	if s.TurnCount() != 1 {
		// No turns yet, so notes land in the synthetic live turn.
		t.Fatalf("turns = %d", s.TurnCount())
	}
	if s.lastAssistantText() != "" {
		t.Fatal("unexpected assistant text")
	}
	s.Current.Turns[0].Items = append(s.Current.Turns[0].Items, Item{ID: "a1", Type: "agentMessage", Text: "最后回答"})
	if s.lastAssistantText() != "最后回答" {
		t.Fatalf("last assistant = %q", s.lastAssistantText())
	}
	if len(s.Current.Turns[0].Items) != 3 {
		t.Fatalf("items = %+v", s.Current.Turns[0].Items)
	}
	s.Now = func() time.Time { return time.Unix(100, 0) }
}
