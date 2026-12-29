package cdxclient

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// Status is the connection state of the /api/events stream.
type Status int

const (
	// Connecting means a dial is in flight (or a reconnect is being attempted).
	Connecting Status = iota
	// Connected means the daemon accepted the stream and frames are arriving.
	Connected
	// Disconnected means the stream dropped; a reconnect follows after backoff.
	Disconnected
)

func (s Status) String() string {
	switch s {
	case Connecting:
		return "connecting"
	case Connected:
		return "connected"
	case Disconnected:
		return "disconnected"
	default:
		return "unknown"
	}
}

// 默认重连退避：首试 200ms，翻倍到 5s 封顶（与内核 /api/events 的 retry: 2000 无关，
// 那只是浏览器 EventSource 的提示值）。
const (
	defaultBackoff    = 200 * time.Millisecond
	defaultMaxBackoff = 5 * time.Second
	// maxEventLine bounds one SSE line; agent messages and turn payloads can be
	// large, so the scanner gets 4MB instead of bufio's 64KB default.
	maxEventLine = 4 << 20
)

// Event is one frame of GET /api/events. It models the union of everything the
// daemon broadcasts: `hello` (version + pending requests), `request` (approval
// / user-input prompts), `notification` (app-server notifications), `request/
// resolved`, and `server` (app-server lifecycle: ready/log/exit/error).
//
// Raw always carries the complete JSON object, so a field this struct does not
// model yet can still be read with json.Unmarshal(ev.Raw, …).
type Event struct {
	Type     string               `json:"type"`
	ID       json.RawMessage      `json:"id,omitempty"`
	Method   string               `json:"method,omitempty"`
	Params   json.RawMessage      `json:"params,omitempty"`
	ThreadID string               `json:"threadId,omitempty"`
	TS       int64                `json:"ts,omitempty"`
	At       int64                `json:"at,omitempty"`
	Version  string               `json:"version,omitempty"`
	Pending  []api.PendingRequest `json:"pending,omitempty"`
	// server 事件（type=server）的字段。
	Event   string          `json:"event,omitempty"`
	Message string          `json:"message,omitempty"`
	Line    string          `json:"line,omitempty"`
	Code    *int            `json:"code,omitempty"`
	Signal  string          `json:"signal,omitempty"`
	Info    json.RawMessage `json:"info,omitempty"`
	Raw     json.RawMessage `json:"-"`
}

// permanentError marks a stream rejection that retrying cannot fix (a bad or
// expired token), so Events stops instead of looping forever.
type permanentError struct{ err *Error }

func (p *permanentError) Error() string { return p.err.Error() }
func (p *permanentError) Unwrap() error { return p.err }

// Events subscribes to GET /api/events until ctx is cancelled, calling onEvent
// for every frame in arrival order. When the stream drops it reconnects with
// exponential backoff (Backoff doubling up to MaxBackoff, 200ms → 5s by
// default) and reports each transition through onStatus:
//
//	Connecting → Connected → Disconnected → Connecting → Connected → …
//
// It returns nil once ctx is done. A rejected subscription (HTTP 401/403, i.e.
// a wrong token) is reported as the underlying *Error instead of retrying.
func (c *Client) Events(ctx context.Context, onEvent func(Event), onStatus func(Status)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	base, max := c.backoff()
	delay := base
	for {
		if ctx.Err() != nil {
			return nil
		}
		notifyStatus(onStatus, Connecting)
		err := c.streamOnce(ctx, onEvent, onStatus)
		if ctx.Err() != nil {
			return nil
		}
		notifyStatus(onStatus, Disconnected)
		var perm *permanentError
		if errors.As(err, &perm) {
			return perm.err
		}
		// 退避后再来一次；ctx 取消时立即退出。
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
		delay *= 2
		if delay > max {
			delay = max
		}
	}
}

func notifyStatus(onStatus func(Status), s Status) {
	if onStatus != nil {
		onStatus(s)
	}
}

func (c *Client) backoff() (time.Duration, time.Duration) {
	base := c.Backoff
	if base <= 0 {
		base = defaultBackoff
	}
	max := c.MaxBackoff
	if max <= 0 {
		max = defaultMaxBackoff
	}
	if max < base {
		max = base
	}
	return base, max
}

// streamOnce opens one /api/events connection and reads frames until the stream
// ends (EOF, transport error, or ctx cancellation).
func (c *Client) streamOnce(ctx context.Context, onEvent func(Event), onStatus func(Status)) error {
	req, err := c.buildRequest(ctx, http.MethodGet, api.PathEvents, nil, nil, "", "text/event-stream")
	if err != nil {
		return err
	}
	req.Header.Set("Cache-Control", "no-cache")
	res, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<10))
		e := parseError(res.StatusCode, data)
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			return &permanentError{err: e}
		}
		return e
	}
	notifyStatus(onStatus, Connected)
	return readSSE(ctx, res.Body, onEvent)
}

// readSSE parses a text/event-stream body: `data:` lines accumulate until a
// blank line dispatches the frame; `:` comments, `retry:` and `event:` lines are
// ignored (the daemon puts the event kind inside the JSON `type` field).
func readSSE(ctx context.Context, body io.Reader, onEvent func(Event)) error {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), maxEventLine)
	var data []string
	for {
		line, err := nextLine(sc)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		switch {
		case line == "":
			// 空行 = 一帧结束。
			if len(data) == 0 {
				continue
			}
			payload := strings.Join(data, "\n")
			data = data[:0]
			if onEvent != nil {
				if ev, ok := decodeEvent(payload); ok {
					onEvent(ev)
				}
			}
		case strings.HasPrefix(line, ":"):
			// 注释（内核每 15s 发一次 `: ping` 保活）。
		case strings.HasPrefix(line, "data:"):
			v := strings.TrimPrefix(line, "data:")
			v = strings.TrimPrefix(v, " ")
			data = append(data, v)
		default:
			// retry:/event:/id: 等字段忽略。
		}
	}
}

// decodeEvent turns one SSE data payload into an Event. Non-JSON payloads are
// skipped instead of killing the stream.
func decodeEvent(payload string) (Event, bool) {
	var ev Event
	if err := json.Unmarshal([]byte(payload), &ev); err != nil {
		return Event{}, false
	}
	ev.Raw = json.RawMessage(append([]byte(nil), payload...))
	return ev, true
}

// nextLine reads one line from the scanner, returning io.EOF when the stream
// ends. Scanner errors (e.g. a line over maxEventLine) are returned as-is.
func nextLine(sc *bufio.Scanner) (string, error) {
	if sc.Scan() {
		return sc.Text(), nil
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", io.EOF
}
