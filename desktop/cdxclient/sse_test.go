package cdxclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

// sseStub serves /api/events, asserting the headers the daemon requires and
// telling the handler which connection this is (1-based) so tests can script
// "disconnect on the first, stay up on the second".
type sseStub struct {
	*httptest.Server
	mu    sync.Mutex
	conns int
}

func newSSEStub(t *testing.T, handle func(w http.ResponseWriter, r *http.Request, conn int)) *sseStub {
	t.Helper()
	stub := &sseStub{}
	stub.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/events" {
			t.Errorf("path = %s, want /api/events", r.URL.Path)
		}
		if got := r.Header.Get("X-Auth-Token"); got != testToken {
			t.Errorf("X-Auth-Token = %q, want %q", got, testToken)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", got)
		}
		stub.mu.Lock()
		stub.conns++
		n := stub.conns
		stub.mu.Unlock()
		handle(w, r, n)
	}))
	t.Cleanup(stub.Server.Close)
	return stub
}

func (s *sseStub) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns
}

// writeFrame writes one SSE data frame the way internal/web handleEvents does.
func writeFrame(w http.ResponseWriter, fl http.Flusher, payload string) {
	_, _ = io.WriteString(w, "data: "+payload+"\n\n")
	fl.Flush()
}

func startSSE(w http.ResponseWriter) http.Flusher {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.WriteHeader(200)
	fl, _ := w.(http.Flusher)
	return fl
}

// TestEventsReconnectsAndReportsStatus 是 SSE 的主用例：第一连接收到 hello +
// notification + request 后断开，客户端自动重连，第二连接再收到 1 条。
func TestEventsReconnectsAndReportsStatus(t *testing.T) {
	var once sync.Once
	stub := newSSEStub(t, func(w http.ResponseWriter, r *http.Request, conn int) {
		fl := startSSE(w)
		if conn == 1 {
			// 与内核 handleEvents 一致：先 retry 提示，再 hello（带初始待审批），
			// 期间穿插 `: ping` 保活注释。
			_, _ = io.WriteString(w, "retry: 2000\n\n")
			writeFrame(w, fl, `{"type":"hello","version":"0.6.0","pending":[{"id":9,"method":"item/commandExecution/requestApproval","params":{},"threadId":"t1","ts":5}]}`)
			_, _ = io.WriteString(w, ": ping\n\n")
			writeFrame(w, fl, `{"type":"notification","method":"thread/started","params":{"thread":{"id":"t1"}},"threadId":"t1","at":11}`)
			writeFrame(w, fl, `{"type":"request","id":7,"method":"item/commandExecution/requestApproval","params":{"command":"ls"},"threadId":"t1","ts":22}`)
			fl.Flush()
			return // 断开，客户端应自动重连
		}
		writeFrame(w, fl, `{"type":"notification","method":"turn/completed","params":{},"threadId":"t1","at":33}`)
		<-r.Context().Done()
	})

	c := NewWith(stub.URL, testToken)
	c.Backoff = 5 * time.Millisecond
	c.MaxBackoff = 20 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	var events []Event
	var statuses []Status
	gotAll := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		errCh <- c.Events(ctx, func(ev Event) {
			mu.Lock()
			events = append(events, ev)
			n := len(events)
			mu.Unlock()
			if n == 4 {
				once.Do(func() { close(gotAll) })
			}
		}, func(st Status) {
			mu.Lock()
			statuses = append(statuses, st)
			mu.Unlock()
		})
	}()

	select {
	case <-gotAll:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("等待 4 条事件超时（重连没发生？）")
	}
	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Events 返回 %v，want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消 ctx 后 Events 没有退出")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) != 4 {
		t.Fatalf("收到 %d 条事件, want 4", len(events))
	}
	// 1) hello：版本 + 初始 pending。
	if events[0].Type != "hello" || events[0].Version != "0.6.0" {
		t.Errorf("events[0] = %+v", events[0])
	}
	if len(events[0].Pending) != 1 || string(events[0].Pending[0].ID) != "9" || events[0].Pending[0].ThreadID != "t1" {
		t.Errorf("hello.pending = %+v", events[0].Pending)
	}
	// 2) notification：threadId/at 平铺字段、params 与 Raw 都要能读。
	if events[1].Type != "notification" || events[1].Method != "thread/started" ||
		events[1].ThreadID != "t1" || events[1].At != 11 {
		t.Errorf("events[1] = %+v", events[1])
	}
	var params struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(events[1].Params, &params); err != nil || params.Thread.ID != "t1" {
		t.Errorf("events[1].Params = %s (%v)", events[1].Params, err)
	}
	if len(events[1].Raw) == 0 {
		t.Error("events[1].Raw 不应为空")
	}
	// 3) request：id（原始 JSON）与 ts。
	if events[2].Type != "request" || events[2].Method != "item/commandExecution/requestApproval" ||
		string(events[2].ID) != "7" || events[2].TS != 22 {
		t.Errorf("events[2] = %+v", events[2])
	}
	// 4) 重连之后的那一帧。
	if events[3].Type != "notification" || events[3].Method != "turn/completed" || events[3].At != 33 {
		t.Errorf("events[3] = %+v", events[3])
	}

	wantStatuses := []Status{Connecting, Connected, Disconnected, Connecting, Connected}
	if !reflect.DeepEqual(statuses, wantStatuses) {
		t.Errorf("状态序列 = %v, want %v", statuses, wantStatuses)
	}
	if got := stub.count(); got != 2 {
		t.Errorf("连接次数 = %d, want 2", got)
	}
}

// SSE 解析细节：多行 data、注释、无空格的 data:、以及非 JSON 帧（跳过但不中断流）。
func TestEventsParsesSSEFraming(t *testing.T) {
	stub := newSSEStub(t, func(w http.ResponseWriter, r *http.Request, conn int) {
		fl := startSSE(w)
		_, _ = io.WriteString(w, "retry: 2000\n\n")
		_, _ = io.WriteString(w, ": ping\n\n")
		// 多行 data 按 SSE 规范用 \n 拼成一帧。
		_, _ = io.WriteString(w, "event: message\ndata: {\"type\":\"hello\",\ndata: \"version\":\"1.0.0\"}\n\n")
		// 不是 JSON：跳过，但流不能断。
		_, _ = io.WriteString(w, "data: not json at all\n\n")
		// data: 后面没有空格。
		_, _ = io.WriteString(w, "data:{\"type\":\"request/resolved\",\"id\":7}\n\n")
		fl.Flush()
		<-r.Context().Done()
	})

	c := NewWith(stub.URL, testToken)
	c.Backoff = 5 * time.Millisecond
	c.MaxBackoff = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	events := make(chan Event, 4)
	done := make(chan error, 1)
	go func() {
		done <- c.Events(ctx, func(ev Event) { events <- ev }, nil)
	}()

	var got []Event
	deadline := time.After(5 * time.Second)
	for len(got) < 2 {
		select {
		case ev := <-events:
			got = append(got, ev)
		case <-deadline:
			cancel()
			t.Fatalf("只收到 %d 条事件: %+v", len(got), got)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Events 返回 %v，want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消 ctx 后 Events 没有退出")
	}

	if got[0].Type != "hello" || got[0].Version != "1.0.0" {
		t.Errorf("多行 data 帧 = %+v", got[0])
	}
	if got[1].Type != "request/resolved" || string(got[1].ID) != "7" {
		t.Errorf("无空格 data 帧 = %+v", got[1])
	}
}

// 500 是暂时性故障：应退避后重连，而不是就此放弃。
func TestEventsRetriesAfterServerError(t *testing.T) {
	stub := newSSEStub(t, func(w http.ResponseWriter, r *http.Request, conn int) {
		if conn == 1 {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(500)
			_, _ = io.WriteString(w, `{"ok":false,"error":{"message":"内部错误"}}`)
			return
		}
		fl := startSSE(w)
		writeFrame(w, fl, `{"type":"hello","version":"9.9.9"}`)
		<-r.Context().Done()
	})

	c := NewWith(stub.URL, testToken)
	c.Backoff = 5 * time.Millisecond
	c.MaxBackoff = 10 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan Event, 1)
	done := make(chan error, 1)
	go func() {
		done <- c.Events(ctx, func(ev Event) {
			select {
			case got <- ev:
			default:
			}
		}, nil)
	}()

	select {
	case ev := <-got:
		if ev.Type != "hello" || ev.Version != "9.9.9" {
			t.Errorf("ev = %+v", ev)
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("500 之后没有重连成功")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Events 返回 %v，want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("取消 ctx 后 Events 没有退出")
	}
	if got := stub.count(); got != 2 {
		t.Errorf("连接次数 = %d, want 2", got)
	}
}

// 401/403 重试也没用（token 不对）：Events 直接返回 *Error，不进入重试循环。
func TestEventsStopsOnRejectedToken(t *testing.T) {
	stub := newSSEStub(t, func(w http.ResponseWriter, r *http.Request, conn int) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{"ok":false,"error":{"message":"access token 无效或会话已过期"}}`)
	})
	c := NewWith(stub.URL, testToken)
	c.Backoff = 5 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- c.Events(context.Background(), nil, nil) }()

	select {
	case err := <-done:
		var e *Error
		if !errors.As(err, &e) {
			t.Fatalf("err = %T (%v), want *Error", err, err)
		}
		if e.Status != 401 || e.Message != "access token 无效或会话已过期" {
			t.Errorf("err = %+v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("401 之后 Events 没有停止")
	}
	if got := stub.count(); got != 1 {
		t.Errorf("连接次数 = %d, want 1（token 错不应重试）", got)
	}
}

// 已经在取消的 ctx 上调用 Events 应立即返回 nil，不发起连接。
func TestEventsWithCancelledContext(t *testing.T) {
	stub := newSSEStub(t, func(w http.ResponseWriter, r *http.Request, conn int) {
		t.Error("ctx 已取消，不应发起连接")
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := NewWith(stub.URL, testToken).Events(ctx, nil, nil); err != nil {
		t.Fatalf("Events = %v, want nil", err)
	}
	if got := stub.count(); got != 0 {
		t.Errorf("连接次数 = %d, want 0", got)
	}
}

func TestStatusString(t *testing.T) {
	cases := map[Status]string{
		Connecting:   "connecting",
		Connected:    "connected",
		Disconnected: "disconnected",
		Status(99):   "unknown",
	}
	for st, want := range cases {
		if got := st.String(); got != want {
			t.Errorf("Status(%d).String() = %q, want %q", int(st), got, want)
		}
	}
}

// 退避默认值：200ms → 5s 封顶，且 MaxBackoff 不会小于 Backoff。
func TestBackoffDefaults(t *testing.T) {
	c := &Client{}
	base, max := c.backoff()
	if base != 200*time.Millisecond || max != 5*time.Second {
		t.Errorf("默认退避 = %v/%v, want 200ms/5s", base, max)
	}
	c2 := &Client{Backoff: 10 * time.Millisecond, MaxBackoff: time.Millisecond}
	base2, max2 := c2.backoff()
	if base2 != 10*time.Millisecond || max2 != 10*time.Millisecond {
		t.Errorf("退避 = %v/%v, want 10ms/10ms", base2, max2)
	}
}
