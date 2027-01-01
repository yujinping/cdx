// Package appserver owns the `codex app-server` child process and speaks its
// newline-delimited JSON-RPC protocol. It is the Go equivalent of the bridge in
// the original server.mjs: requests, notifications, server-initiated approval
// requests, timeouts and crash recovery.
package appserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Request is a JSON-RPC request initiated by app-server (approval, user input…).
type Request struct {
	ID       json.RawMessage `json:"id"`
	Method   string          `json:"method"`
	Params   json.RawMessage `json:"params"`
	ThreadID string          `json:"threadId"`
	TS       int64           `json:"ts"`
}

// RPCError is the JSON-RPC error object returned by app-server.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return "codex app-server 返回错误"
}

type pendingCall struct {
	ch     chan callResult
	timer  *time.Timer
	method string
}

type callResult struct {
	raw json.RawMessage
	err error
}

// Client is the bridge to one app-server process. It restarts the child with
// exponential backoff when it exits unexpectedly.
type Client struct {
	Bin     string
	Version string
	// ExtraEnv is appended to the child environment. It is used for process-local
	// credentials that must reach Codex without being written to configuration.
	ExtraEnv []string

	// Sink receives every event that should be forwarded over SSE.
	Sink func(any)
	// Logf receives diagnostic lines (stderr of the child, lifecycle messages).
	Logf func(format string, args ...any)

	mu           sync.Mutex
	cmd          *exec.Cmd
	stdin        io.WriteCloser
	ready        bool
	info         map[string]any
	starting     bool
	spawning     bool
	initWait     chan struct{}
	pending      map[int64]*pendingCall
	requests     map[string]*Request
	threads      map[string]*threadInfo
	nextID       int64
	writeMu      sync.Mutex
	restartDelay time.Duration
	restartTimer *time.Timer
	shutdown     atomic.Bool
}

// New returns a client for the given binary (default: $CODEX_BIN or "codex").
func New(bin, version string) *Client {
	if strings.TrimSpace(bin) == "" {
		bin = "codex"
	}
	return &Client{
		Bin:          bin,
		Version:      version,
		pending:      make(map[int64]*pendingCall),
		requests:     make(map[string]*Request),
		threads:      make(map[string]*threadInfo),
		restartDelay: time.Second,
		Logf:         func(string, ...any) {},
	}
}

func (c *Client) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

func (c *Client) emit(v any) {
	if c.Sink != nil {
		c.Sink(v)
	}
}

// PID returns the current app-server child PID (0 when not running).
func (c *Client) PID() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

// TrackedThreads reports how many threads the client is tracking.
func (c *Client) TrackedThreads() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.threads)
}

// Status reports the child state for /api/health.
func (c *Client) Status() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready {
		return "ready"
	}
	if c.cmd != nil {
		return "starting"
	}
	return "down"
}

// PendingRequests returns a snapshot of approval requests awaiting an answer.
func (c *Client) PendingRequests() []Request {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Request, 0, len(c.requests))
	for _, r := range c.requests {
		out = append(out, *r)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].TS < out[j-1].TS; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// EnsureReady starts the child if needed and performs the initialize handshake.
func (c *Client) EnsureReady(ctx context.Context) (map[string]any, error) {
	for {
		c.mu.Lock()
		if c.ready {
			info := c.info
			c.mu.Unlock()
			return info, nil
		}
		if c.starting {
			wait := c.initWait
			c.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		c.starting = true
		c.initWait = make(chan struct{})
		c.mu.Unlock()

		info, err := c.startAndInit(ctx)

		c.mu.Lock()
		c.starting = false
		if c.initWait != nil {
			close(c.initWait)
			c.initWait = nil
		}
		if err == nil {
			c.ready = true
			c.info = info
			c.restartDelay = time.Second
		}
		c.mu.Unlock()

		if err != nil {
			c.kill()
			return nil, err
		}
		c.emit(map[string]any{"type": "server", "event": "ready", "info": info})
		c.logf("app-server ready: %v", info["userAgent"])
		return info, nil
	}
}

func (c *Client) startAndInit(ctx context.Context) (map[string]any, error) {
	if err := c.spawn(); err != nil {
		return nil, err
	}
	params := map[string]any{
		"clientInfo": map[string]any{
			"name":    "codex-web",
			"title":   "CDX",
			"version": c.Version,
		},
		"capabilities": map[string]any{
			"experimentalApi":    true,
			"requestAttestation": false,
		},
	}
	raw, err := c.Call(ctx, "initialize", params, 30*time.Second)
	if err != nil {
		return nil, err
	}
	var info map[string]any
	if err := json.Unmarshal(raw, &info); err != nil {
		info = map[string]any{}
	}
	info["version"] = c.Version
	return info, nil
}

func (c *Client) spawn() error {
	c.mu.Lock()
	if c.cmd != nil || c.spawning {
		c.mu.Unlock()
		return nil
	}
	c.spawning = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.spawning = false
		c.mu.Unlock()
	}()

	cmd := exec.Command(c.Bin, "app-server")
	cmd.Env = append(Environment(), c.ExtraEnv...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 codex 失败: %w", err)
	}

	c.mu.Lock()
	c.cmd = cmd
	c.stdin = stdin
	c.ready = false
	c.info = nil
	c.mu.Unlock()

	go c.readStdout(cmd, stdout)
	go c.readStderr(stderr)
	go c.wait(cmd)
	return nil
}

func (c *Client) readStdout(cmd *exec.Cmd, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" {
			c.handleLine(line)
		}
	}
	if err := sc.Err(); err != nil {
		c.logf("app-server stdout 读取失败: %v", err)
		if c.current(cmd) {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
	}
}

func (c *Client) readStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		c.logf("[codex] %s", line)
		c.emit(map[string]any{"type": "server", "event": "log", "line": line})
	}
}

func (c *Client) current(cmd *exec.Cmd) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cmd == cmd
}

func (c *Client) wait(cmd *exec.Cmd) {
	err := cmd.Wait()
	code, signal := -1, ""
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
		if ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			signal = ws.Signal().String()
		}
	}
	c.mu.Lock()
	if c.cmd != cmd {
		c.mu.Unlock()
		return
	}
	c.cmd = nil
	c.stdin = nil
	c.ready = false
	c.info = nil
	c.mu.Unlock()

	c.failPending("codex app-server 已退出，请重试")
	c.emit(map[string]any{"type": "server", "event": "exit", "code": code, "signal": signal})
	if err != nil {
		c.logf("app-server exited: %v", err)
	}
	c.scheduleRestart()
}

func (c *Client) scheduleRestart() {
	if c.shutdown.Load() {
		return
	}
	c.mu.Lock()
	if c.restartTimer != nil {
		c.mu.Unlock()
		return
	}
	delay := c.restartDelay
	if c.restartDelay < 30*time.Second {
		c.restartDelay *= 2
		if c.restartDelay > 30*time.Second {
			c.restartDelay = 30 * time.Second
		}
	}
	c.restartTimer = time.AfterFunc(delay, func() {
		c.mu.Lock()
		c.restartTimer = nil
		c.mu.Unlock()
		if c.shutdown.Load() {
			return
		}
		c.logf("restarting app-server (delay %s)", delay)
		if _, err := c.EnsureReady(context.Background()); err != nil {
			c.logf("restart failed: %v", err)
		}
	})
	c.mu.Unlock()
}

func (c *Client) failPending(message string) {
	c.mu.Lock()
	pending := c.pending
	c.pending = make(map[int64]*pendingCall)
	c.requests = make(map[string]*Request)
	c.threads = make(map[string]*threadInfo)
	if c.initWait != nil {
		close(c.initWait)
		c.initWait = nil
	}
	c.starting = false
	c.mu.Unlock()
	for _, p := range pending {
		if p.timer != nil {
			p.timer.Stop()
		}
		select {
		case p.ch <- callResult{err: errors.New(message)}:
		default:
		}
	}
}

func (c *Client) kill() {
	c.mu.Lock()
	cmd := c.cmd
	c.mu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	time.AfterFunc(1500*time.Millisecond, func() {
		if c.current(cmd) {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	})
}

// Close terminates the child and prevents automatic restarts.
func (c *Client) Close() {
	c.shutdown.Store(true)
	c.mu.Lock()
	if c.restartTimer != nil {
		c.restartTimer.Stop()
		c.restartTimer = nil
	}
	cmd := c.cmd
	c.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		time.Sleep(150 * time.Millisecond)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	c.failPending("服务正在退出")
}

// Call sends a JSON-RPC request and waits for its response.
func (c *Client) Call(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if c.shutdown.Load() {
		return nil, errors.New("服务正在退出")
	}
	if c.Status() == "down" {
		if err := c.spawn(); err != nil {
			return nil, err
		}
	}
	raw, err := marshalParams(params)
	if err != nil {
		return nil, err
	}
	id := atomic.AddInt64(&c.nextID, 1)
	pc := &pendingCall{ch: make(chan callResult, 1), method: method}
	c.mu.Lock()
	c.pending[id] = pc
	c.mu.Unlock()
	if timeout > 0 {
		pc.timer = time.AfterFunc(timeout, func() {
			c.mu.Lock()
			_, ok := c.pending[id]
			if ok {
				delete(c.pending, id)
			}
			c.mu.Unlock()
			if ok {
				select {
				case pc.ch <- callResult{err: fmt.Errorf("请求超时: %s", method)}:
				default:
				}
			}
		})
	}
	req := struct {
		ID     int64           `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}{id, method, raw}
	if err := c.write(req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		if pc.timer != nil {
			pc.timer.Stop()
		}
		return nil, err
	}
	select {
	case res := <-pc.ch:
		if pc.timer != nil {
			pc.timer.Stop()
		}
		return res.raw, res.err
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		if pc.timer != nil {
			pc.timer.Stop()
		}
		return nil, ctx.Err()
	}
}

func marshalParams(params any) (json.RawMessage, error) {
	switch v := params.(type) {
	case nil:
		return json.RawMessage("{}"), nil
	case json.RawMessage:
		if len(v) == 0 {
			return json.RawMessage("{}"), nil
		}
		return v, nil
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
}

func (c *Client) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	c.mu.Lock()
	stdin := c.stdin
	c.mu.Unlock()
	if stdin == nil {
		return errors.New("codex app-server stdin 不可写")
	}
	_, err = stdin.Write(append(b, '\n'))
	return err
}

func (c *Client) handleLine(line string) {
	var env struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  *RPCError       `json:"error"`
	}
	if err := json.Unmarshal([]byte(line), &env); err != nil {
		c.logf("app-server 输出了非 JSON 数据: %.400s", line)
		return
	}
	hasID := len(env.ID) > 0 && string(env.ID) != "null"
	params := env.Params
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}

	if env.Method != "" {
		threadID := ThreadIDOf(params)
		if hasID {
			req := &Request{ID: env.ID, Method: env.Method, Params: params, ThreadID: threadID, TS: time.Now().UnixMilli()}
			key := idKey(env.ID)
			c.mu.Lock()
			c.requests[key] = req
			if threadID != "" {
				c.threadLocked(threadID)
				c.refreshThreadLocked(threadID)
			}
			c.mu.Unlock()
			c.emit(map[string]any{
				"type": "request", "id": req.ID, "method": req.Method,
				"params": req.Params, "threadId": nullable(threadID), "ts": req.TS,
			})
			return
		}
		c.noteNotification(env.Method, params, threadID)
		c.emit(map[string]any{
			"type": "notification", "method": env.Method, "params": params,
			"threadId": nullable(threadID), "at": time.Now().UnixMilli(),
		})
		return
	}
	if !hasID {
		return
	}
	var id int64
	if err := json.Unmarshal(env.ID, &id); err != nil {
		return
	}
	c.mu.Lock()
	pc := c.pending[id]
	if pc != nil {
		delete(c.pending, id)
	}
	c.mu.Unlock()
	if pc == nil {
		return
	}
	if pc.timer != nil {
		pc.timer.Stop()
	}
	if env.Error != nil {
		select {
		case pc.ch <- callResult{err: env.Error}:
		default:
		}
		return
	}
	select {
	case pc.ch <- callResult{raw: env.Result}:
	default:
	}
}

// Respond answers a server-initiated request. It returns the request that was
// resolved, or an error when the id is unknown/already answered.
func (c *Client) Respond(id json.RawMessage, result, rpcErr json.RawMessage) (*Request, error) {
	key := idKey(id)
	c.mu.Lock()
	req := c.requests[key]
	if req != nil {
		delete(c.requests, key)
		if req.ThreadID != "" {
			t := c.threads[req.ThreadID]
			if t != nil && t.base == StateNeedsYou && !c.pendingForLocked(req.ThreadID) {
				// The waiting flag in thread/status/changed is stale once the
				// pending request it refers to has been answered.
				t.base = StateWorking
			}
			c.refreshThreadLocked(req.ThreadID)
		}
	}
	c.mu.Unlock()
	if req == nil {
		return nil, errors.New("该请求已处理或已失效")
	}
	reply := struct {
		ID     json.RawMessage `json:"id"`
		Result json.RawMessage `json:"result,omitempty"`
		Error  json.RawMessage `json:"error,omitempty"`
	}{ID: req.ID}
	if len(rpcErr) > 0 && string(rpcErr) != "null" {
		reply.Error = rpcErr
	} else {
		reply.Result = result
		if len(reply.Result) == 0 || string(reply.Result) == "null" {
			reply.Result = json.RawMessage("{}")
		}
	}
	if err := c.write(reply); err != nil {
		return nil, err
	}
	c.emit(map[string]any{"type": "request/resolved", "id": req.ID, "threadId": nullable(req.ThreadID)})
	return req, nil
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func idKey(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' {
		var v string
		if json.Unmarshal(raw, &v) == nil {
			return v
		}
	}
	return s
}

// ThreadIDOf extracts a thread id from params, accepting the three spellings
// used by app-server.
func ThreadIDOf(params json.RawMessage) string {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(params, &m); err != nil {
		return ""
	}
	for _, key := range []string{"threadId", "conversationId", "thread_id"} {
		if raw, ok := m[key]; ok {
			var s string
			if json.Unmarshal(raw, &s) == nil && s != "" {
				return s
			}
		}
	}
	return ""
}

// Environment returns the child environment: PATH includes common install
// locations, CODEX_HOME is created, and CODEX_API_KEY falls back to ~/.zshrc.
func Environment() []string {
	env := os.Environ()
	overrides := map[string]string{}
	if home := os.Getenv("CODEX_HOME"); home != "" {
		_ = os.MkdirAll(home, 0o700)
	}
	path := os.Getenv("PATH")
	prefix := "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"
	if path != "" {
		path = prefix + ":" + path
	} else {
		path = prefix
	}
	overrides["PATH"] = path
	if os.Getenv("CODEX_API_KEY") == "" {
		if k := ReadZshrcKey(); k != "" {
			overrides["CODEX_API_KEY"] = k
		}
	}
	return withEnv(env, overrides)
}

// CodexHome returns the Codex home directory used for config discovery and
// app-server sessions: $CODEX_HOME when set, otherwise <home>/.codex.
func CodexHome() string {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

func withEnv(env []string, overrides map[string]string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if _, replaced := overrides[key]; replaced {
			continue
		}
		out = append(out, kv)
	}
	for key, val := range overrides {
		out = append(out, key+"="+val)
	}
	return out
}

var zshKeyRe = regexp.MustCompile(`^\s*export\s+CODEX_API_KEY=(.*)$`)

// ReadZshrcKey recovers CODEX_API_KEY from ~/.zshrc for GUI-launched processes
// that did not inherit the shell environment.
func ReadZshrcKey() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".zshrc"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		m := zshKeyRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		v := strings.TrimSpace(m[1])
		if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if v != "" && !strings.Contains(v, "$(") {
			return v
		}
	}
	return ""
}

// Thread attention states exposed by GET /api/state.
const (
	StateNeedsYou = "needs-you"
	StateWorking  = "working"
	StateIdle     = "idle"
	StateError    = "error"
)

// ThreadState is the externally visible attention state of one app-server
// thread. It is derived from notifications only; threads nothing is known
// about are omitted.
type ThreadState struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Cwd   string `json:"cwd"`
	State string `json:"state"`
	Since int64  `json:"since"`
}

// threadInfo is the server-side tracking record for one thread.
type threadInfo struct {
	title string
	cwd   string
	base  string // state reported by notifications
	state string // effective state after the pending-request override
	since int64
}

func statePriority(s string) int {
	switch s {
	case StateNeedsYou:
		return 0
	case StateError:
		return 1
	case StateWorking:
		return 2
	case StateIdle:
		return 3
	}
	return 4
}

func (c *Client) threadLocked(id string) *threadInfo {
	t := c.threads[id]
	if t == nil {
		t = &threadInfo{}
		c.threads[id] = t
	}
	return t
}

func (c *Client) pendingForLocked(threadID string) bool {
	for _, r := range c.requests {
		if r.ThreadID == threadID {
			return true
		}
	}
	return false
}

// refreshThreadLocked recomputes the effective state of one thread (pending
// requests win over the status notification) and bumps Since only when the
// effective state actually changes.
func (c *Client) refreshThreadLocked(id string) {
	t := c.threads[id]
	if t == nil {
		return
	}
	state := t.base
	if c.pendingForLocked(id) {
		state = StateNeedsYou
	}
	if state == t.state {
		return
	}
	t.state = state
	if state == "" {
		t.since = 0
	} else {
		t.since = time.Now().UnixMilli()
	}
}

// ThreadStates returns a snapshot of the threads observed since the
// app-server started, sorted by attention priority, then by recency.
func (c *Client) ThreadStates() []ThreadState {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ThreadState, 0, len(c.threads))
	for id, t := range c.threads {
		if t.state == "" {
			continue
		}
		out = append(out, ThreadState{ID: id, Title: t.title, Cwd: t.cwd, State: t.state, Since: t.since})
	}
	sort.Slice(out, func(i, j int) bool {
		pi, pj := statePriority(out[i].State), statePriority(out[j].State)
		if pi != pj {
			return pi < pj
		}
		if out[i].Since != out[j].Since {
			return out[i].Since > out[j].Since
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// noteNotification updates thread tracking from app-server notifications.
func (c *Client) noteNotification(method string, params json.RawMessage, threadID string) {
	switch method {
	case "thread/started":
		var p struct {
			Thread struct {
				ID   string `json:"id"`
				Cwd  string `json:"cwd"`
				Name string `json:"name"`
			} `json:"thread"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		id := p.Thread.ID
		if id == "" {
			id = threadID
		}
		if id == "" {
			return
		}
		c.mu.Lock()
		t := c.threadLocked(id)
		if p.Thread.Cwd != "" {
			t.cwd = p.Thread.Cwd
		}
		if p.Thread.Name != "" {
			t.title = p.Thread.Name
		}
		c.mu.Unlock()
	case "thread/name/updated":
		var p struct {
			ThreadID   string `json:"threadId"`
			ThreadName string `json:"threadName"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		if p.ThreadID == "" {
			p.ThreadID = threadID
		}
		if p.ThreadID == "" {
			return
		}
		c.mu.Lock()
		c.threadLocked(p.ThreadID).title = p.ThreadName
		c.mu.Unlock()
	case "thread/status/changed":
		var p struct {
			ThreadID string `json:"threadId"`
			Status   struct {
				Type        string   `json:"type"`
				ActiveFlags []string `json:"activeFlags"`
			} `json:"status"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		if p.ThreadID == "" {
			p.ThreadID = threadID
		}
		if p.ThreadID == "" {
			return
		}
		c.mu.Lock()
		switch p.Status.Type {
		case "active":
			t := c.threadLocked(p.ThreadID)
			t.base = StateWorking
			for _, f := range p.Status.ActiveFlags {
				if f == "waitingOnApproval" || f == "waitingOnUserInput" {
					t.base = StateNeedsYou
					break
				}
			}
			c.refreshThreadLocked(p.ThreadID)
		case "idle":
			c.threadLocked(p.ThreadID).base = StateIdle
			c.refreshThreadLocked(p.ThreadID)
		case "systemError":
			c.threadLocked(p.ThreadID).base = StateError
			c.refreshThreadLocked(p.ThreadID)
		case "notLoaded":
			delete(c.threads, p.ThreadID)
		}
		c.mu.Unlock()
	case "turn/started":
		if threadID == "" {
			return
		}
		c.mu.Lock()
		c.threadLocked(threadID).base = StateWorking
		c.refreshThreadLocked(threadID)
		c.mu.Unlock()
	case "turn/completed":
		if threadID == "" {
			return
		}
		c.mu.Lock()
		c.threadLocked(threadID).base = StateIdle
		c.refreshThreadLocked(threadID)
		c.mu.Unlock()
	}
}
