package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/yujinping/cdx/internal/kernel"
)

type fakeTurnPage struct {
	Data       []map[string]any `json:"data"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

func fakeTurnsCall(t *testing.T, pages []fakeTurnPage) func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	t.Helper()
	i := 0
	return func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
		if method != "thread/turns/list" {
			t.Fatalf("unexpected method %q", method)
		}
		if i >= len(pages) {
			return json.RawMessage(`{"data":[]}`), nil
		}
		p := pages[i]
		i++
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return b, nil
	}
}

func fileTurn(id string, items ...map[string]any) map[string]any {
	raw := make([]any, 0, len(items))
	for _, it := range items {
		raw = append(raw, it)
	}
	return map[string]any{"id": id, "items": raw}
}

func decodeChanges(t *testing.T, res *http.Response) (changes []kernel.ThreadChange, complete bool, ok bool) {
	t.Helper()
	defer res.Body.Close()
	var body struct {
		OK       bool                  `json:"ok"`
		Changes  []kernel.ThreadChange `json:"changes"`
		Complete bool                  `json:"complete"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body.Changes, body.Complete, body.OK
}

func TestThreadChangesAggregatesPagesAndDedupes(t *testing.T) {
	s, ts, _ := newServer(t)
	s.k.SetRPCCall(fakeTurnsCall(t, []fakeTurnPage{
		{
			Data: []map[string]any{
				fileTurn("t1",
					map[string]any{"type": "fileChange", "status": "completed", "changes": []map[string]any{
						{"path": "a.go", "kind": "update"},
						{"path": "b.go", "kind": "add"},
					}},
					map[string]any{"type": "commandExecution", "status": "completed"},
				),
			},
			NextCursor: "c1",
		},
		{
			Data: []map[string]any{
				fileTurn("t2",
					map[string]any{"type": "fileChange", "status": "completed", "changes": []map[string]any{
						{"path": "a.go", "kind": "delete"},
					}},
				),
			},
		},
	}))

	res := request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("status = %d", res.StatusCode)
	}
	changes, complete, ok := decodeChanges(t, res)
	if !ok || !complete {
		t.Fatalf("ok=%v complete=%v", ok, complete)
	}
	if len(changes) != 2 {
		t.Fatalf("changes = %+v", changes)
	}
	if changes[0].Path != "a.go" || string(changes[0].Kind) != `"delete"` {
		t.Fatalf("later change should override: %+v", changes[0])
	}
	if changes[1].Path != "b.go" || string(changes[1].Kind) != `"add"` || changes[1].Status != "completed" {
		t.Fatalf("b.go = %+v", changes[1])
	}
}

func TestThreadChangesNoMoreCursorIsComplete(t *testing.T) {
	s, ts, _ := newServer(t)
	s.k.SetRPCCall(fakeTurnsCall(t, []fakeTurnPage{{Data: []map[string]any{}}}))
	res := request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil)
	_, complete, ok := decodeChanges(t, res)
	if !ok || !complete {
		t.Fatalf("ok=%v complete=%v", ok, complete)
	}
}

func TestThreadChangesPageLimitMarksIncomplete(t *testing.T) {
	s, ts, _ := newServer(t)
	page := fakeTurnPage{NextCursor: "more", Data: []map[string]any{fileTurn("t", map[string]any{
		"type": "fileChange", "changes": []map[string]any{{"path": "x.go", "kind": "update"}},
	})}}
	pages := make([]fakeTurnPage, 40)
	for i := range pages {
		pages[i] = page
	}
	s.k.SetRPCCall(fakeTurnsCall(t, pages))
	res := request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil)
	changes, complete, ok := decodeChanges(t, res)
	if !ok || complete || len(changes) != 1 {
		t.Fatalf("ok=%v complete=%v changes=%+v", ok, complete, changes)
	}
}

func TestThreadChangesReadErrorStillReturnsPartial(t *testing.T) {
	s, ts, _ := newServer(t)
	s.k.SetRPCCall(func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
		return nil, errors.New("boom")
	})
	res := request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("status = %d", res.StatusCode)
	}
	changes, complete, ok := decodeChanges(t, res)
	if !ok || complete || len(changes) != 0 {
		t.Fatalf("ok=%v complete=%v changes=%+v", ok, complete, changes)
	}
}

func TestThreadChangesCachesAndInvalidatesOnTurnNotification(t *testing.T) {
	s, ts, _ := newServer(t)
	calls := 0
	s.k.SetRPCCall(func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
		calls++
		return json.RawMessage(`{"data":[]}`), nil
	})
	request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil).Body.Close()
	request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil).Body.Close()
	if calls != 1 {
		t.Fatalf("calls = %d, want 1 (cached)", calls)
	}
	s.k.InvalidateThreadChanges("t1")
	request(t, ts, "GET", "/api/thread-changes?threadId=t1", nil, nil).Body.Close()
	if calls != 2 {
		t.Fatalf("calls after invalidation = %d, want 2", calls)
	}
}

func TestThreadChangesValidatesThreadIDAndAuth(t *testing.T) {
	_, ts, _ := newServer(t)
	if res := request(t, ts, "GET", "/api/thread-changes", nil, nil); res.StatusCode != 400 {
		t.Fatalf("missing threadId = %d", res.StatusCode)
	}
	res, err := http.Get(ts.URL + "/api/thread-changes?threadId=t1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("no auth = %d", res.StatusCode)
	}
}

func TestEventThreadIDExtraction(t *testing.T) {
	cases := []struct {
		ev   map[string]any
		want string
	}{
		{map[string]any{"threadId": "t1"}, "t1"},
		{map[string]any{"params": map[string]any{"threadId": "t2"}}, "t2"},
		{map[string]any{"params": map[string]any{"thread": map[string]any{"id": "t3"}}}, "t3"},
		{map[string]any{"method": "x"}, ""},
	}
	for _, c := range cases {
		if got := kernel.EventThreadID(c.ev); got != c.want {
			t.Fatalf("kernel.EventThreadID(%v) = %q, want %q", c.ev, got, c.want)
		}
	}
}
