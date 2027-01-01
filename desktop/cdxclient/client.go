// Package cdxclient is the desktop app's client for a running cdx daemon. It
// speaks the daemon's HTTP + SSE protocol (/api/*, /api/events) using the DTOs
// from github.com/yujinping/cdx/api, so the Viva desktop app never reads the
// daemon's state files or spawns codex itself.
package cdxclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

// Client talks to one cdx daemon.
type Client struct {
	Base  string // e.g. http://127.0.0.1:5299 (no trailing slash)
	Token string // daemon access token, sent as X-Auth-Token
	HTTP  *http.Client

	// Backoff is the first reconnect delay for Events; it doubles up to
	// MaxBackoff. Zero means 200ms / 5s. Tests set small values.
	Backoff    time.Duration
	MaxBackoff time.Duration
}

// New builds a client from a resolved daemon endpoint.
func New(e platform.Endpoint) *Client {
	return NewWith(e.Base, e.Token)
}

// NewWith builds a client from a base URL and token (handy for tests and for
// CDX_BASE/CDX_TOKEN overrides).
func NewWith(base, token string) *Client {
	return &Client{
		Base:  strings.TrimSuffix(strings.TrimSpace(base), "/"),
		Token: strings.TrimSpace(token),
		HTTP:  &http.Client{},
	}
}

// Error is a failed daemon call: either an HTTP 4xx/5xx (`status`) or an
// `{"ok":false,"error":{"message":…,"code":…}}` soft failure with status 200
// (app-server still starting, codex version unknown, …).
//
// Body carries the raw response for a soft failure, so callers can still read
// fields the daemon sent alongside ok:false (e.g. /api/state's worst) — Do even
// decodes it into out for you when out is non-nil.
type Error struct {
	Status  int
	Code    string
	Message string
	Body    []byte
}

func (e *Error) Error() string {
	switch {
	case e.Message != "":
		return e.Message
	case e.Code != "":
		return e.Code
	case e.Status != 0:
		return fmt.Sprintf("HTTP %d", e.Status)
	default:
		return "cdx 请求失败"
	}
}

// ErrorCode exposes the daemon's stable machine-readable error code without
// coupling the pure app layer to this concrete error type.
func (e *Error) ErrorCode() string { return e.Code }

// 根模块 api 包（Stage 2 不修改）没有覆盖全部 /api/* 路径，缺的在这里本地声明，
// 与 internal/web/server.go 的路由一一对应。
const (
	pathMd2xPreview    = "/api/md2x/preview"
	pathFilesResolve   = "/api/files/resolve"
	pathCostApply      = "/api/cost/apply"
	pathThreadsPrefix  = "/api/threads/"
	pathOpen           = "/api/open"
	pathOpenTerminal   = "/api/open-terminal"
	pathOpenersDefault = "/api/openers/default"
	pathReveal         = "/api/reveal"
	pathUpload         = "/api/upload"
	pathUploadsPrefix  = "/api/uploads/"
	pathImage          = "/api/image"
	pathAppIconPrefix  = "/api/appicon/"
	pathShutdown       = "/api/shutdown"
)

// defaultTimeout is applied when the caller passes a context without a
// deadline, so a wedged daemon can never hang the UI forever.
const defaultTimeout = 60 * time.Second

// maxResponseBytes bounds one response body read from the daemon. Uploads are
// capped at 20MB by the daemon; previews and JSON payloads are smaller, so 40MB
// leaves headroom without letting a runaway response exhaust the UI's memory.
const maxResponseBytes = 40 << 20

// httpClient returns c.HTTP, lazily creating a default client so a zero-value
// Client works too.
func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		c.HTTP = &http.Client{}
	}
	return c.HTTP
}

// buildRequest builds one request against the daemon: the auth token, an Accept
// header and — for state-changing methods — the X-Codex-Web marker the daemon
// requires for every non-GET /api/* call.
func (c *Client) buildRequest(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType, accept string) (*http.Request, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	full := c.Base + path
	if enc := q.Encode(); enc != "" {
		full += "?" + enc
	}
	req, err := http.NewRequestWithContext(ctx, method, full, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Auth-Token", c.Token)
	if accept == "" {
		accept = "application/json"
	}
	req.Header.Set("Accept", accept)
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-Codex-Web", "1")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req, nil
}

// requestWithDeadline builds a request with a bounded context: when ctx has no
// deadline one of defaultTimeout is added. The returned cancel func must always
// be called by the caller.
func (c *Client) requestWithDeadline(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType, accept string) (*http.Request, context.CancelFunc, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	cancel := context.CancelFunc(func() {})
	if _, ok := ctx.Deadline(); !ok {
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
	}
	req, err := c.buildRequest(ctx, method, path, q, body, contentType, accept)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return req, cancel, nil
}

// Get performs GET <base><path>?<q> and decodes the JSON response into out.
func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error {
	res, err := c.doRaw(ctx, http.MethodGet, path, q, nil, "", "application/json")
	return finishJSON(http.MethodGet, path, res, err, out)
}

// Post performs POST <base><path> with a JSON body and decodes the response
// into out.
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.postQuery(ctx, path, nil, body, out)
}

// postQuery is Post with query parameters: a couple of POST endpoints take
// their context from the query string (e.g. /api/git/checkout?cwd=…).
func (c *Client) postQuery(ctx context.Context, path string, q url.Values, body, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("编码请求失败: %w", err)
	}
	res, err := c.doRaw(ctx, http.MethodPost, path, q, bytes.NewReader(payload), "application/json", "application/json")
	return finishJSON(http.MethodPost, path, res, err, out)
}

// Do performs one request against the daemon, checks for failures and decodes
// the JSON response into out (a nil out skips decoding). Non-GET requests carry
// the X-Codex-Web header the daemon requires for state-changing endpoints.
func (c *Client) Do(ctx context.Context, method, path string, body io.Reader, contentType string, out any) error {
	res, err := c.doRaw(ctx, method, path, nil, body, contentType, "application/json")
	return finishJSON(method, path, res, err, out)
}

// finishJSON decodes a successful response into out. A 200 + ok:false soft
// failure is still decoded when out is non-nil — the daemon usually sent usable
// fields alongside (e.g. /api/state's worst and sessions) — and the error is
// returned either way.
func finishJSON(method, path string, res rawResponse, err error, out any) error {
	if err != nil {
		var e *Error
		if out != nil && errors.As(err, &e) && e.Status == http.StatusOK && len(e.Body) > 0 {
			_ = json.Unmarshal(e.Body, out)
		}
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(res.body, out); err != nil {
		return fmt.Errorf("解析响应失败（%s %s）: %w", method, path, err)
	}
	return nil
}

// rawResponse is one daemon response kept as raw bytes (images, HTML previews
// and anything else that is not JSON).
type rawResponse struct {
	status int
	header http.Header
	body   []byte
}

// doRaw performs one request and returns the raw body. HTTP 4xx/5xx responses
// and `{"ok":false,"error":…}` payloads become *Error; every other response is
// returned as-is so binary and HTML endpoints work.
func (c *Client) doRaw(ctx context.Context, method, path string, q url.Values, body io.Reader, contentType, accept string) (rawResponse, error) {
	req, cancel, err := c.requestWithDeadline(ctx, method, path, q, body, contentType, accept)
	if err != nil {
		return rawResponse{}, err
	}
	defer cancel()
	res, err := c.httpClient().Do(req)
	if err != nil {
		return rawResponse{}, err
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return rawResponse{}, err
	}
	if len(data) > maxResponseBytes {
		return rawResponse{}, &Error{Status: res.StatusCode, Message: "响应体过大"}
	}
	if res.StatusCode >= 400 {
		return rawResponse{}, parseError(res.StatusCode, data)
	}
	// 200 也可能带 {"ok":false,"error":…} 的软失败（app-server 未就绪等）。
	if err := checkSoftFailure(data); err != nil {
		if e, ok := err.(*Error); ok {
			e.Body = data
		}
		return rawResponse{}, err
	}
	return rawResponse{status: res.StatusCode, header: res.Header, body: data}, nil
}

// getRaw performs GET <path>?<q> and returns the raw body plus headers.
func (c *Client) getRaw(ctx context.Context, path string, q url.Values, accept string) (rawResponse, error) {
	return c.doRaw(ctx, http.MethodGet, path, q, nil, "", accept)
}

// parseError turns an HTTP error body into *Error.
func parseError(status int, data []byte) *Error {
	e := &Error{Status: status}
	var env struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &env) == nil && len(env.Error) > 0 {
		var obj struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		if json.Unmarshal(env.Error, &obj) == nil {
			e.Message = obj.Message
			e.Code = obj.Code
		} else {
			var text string
			if json.Unmarshal(env.Error, &text) == nil {
				e.Message = text
			}
		}
	}
	if e.Message == "" {
		if txt := strings.TrimSpace(string(data)); txt != "" && len(txt) < 300 && txt[0] != '{' && txt[0] != '<' {
			e.Message = txt
		}
	}
	if e.Message == "" {
		if status == http.StatusOK {
			e.Message = "cdx 返回了 ok=false"
		} else {
			e.Message = http.StatusText(status)
		}
	}
	return e
}

// checkSoftFailure reports the `{"ok":false,"error":…}` responses the daemon
// sends with HTTP 200 (app-server not ready, codex version unknown, …).
func checkSoftFailure(data []byte) error {
	var probe struct {
		OK    *bool           `json:"ok"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(data, &probe) != nil || probe.OK == nil || *probe.OK {
		return nil
	}
	return parseError(http.StatusOK, data)
}

// ---------------------------------------------------------------- health/startup

// Health calls GET /api/health.
func (c *Client) Health(ctx context.Context) (api.Health, error) {
	var out api.Health
	err := c.Get(ctx, api.PathHealth, nil, &out)
	return out, err
}

// Bootstrap calls GET /api/bootstrap (the first-screen payload).
func (c *Client) Bootstrap(ctx context.Context) (api.Bootstrap, error) {
	var out api.Bootstrap
	err := c.Get(ctx, api.PathBootstrap, nil, &out)
	return out, err
}

// CodexVersion calls GET /api/codex-version. When `codex --version` fails the
// daemon answers `{"ok":false,"version":"","raw":""}` (no error object), which
// surfaces as an *Error with Status 200; the decoded response is returned
// alongside it, so the UI shows "版本未知" instead of a hard failure.
func (c *Client) CodexVersion(ctx context.Context) (api.CodexVersionResponse, error) {
	var out api.CodexVersionResponse
	err := c.Get(ctx, api.PathCodexVersion, nil, &out)
	return out, err
}

// Diag calls GET /api/diag.
func (c *Client) Diag(ctx context.Context) (api.DiagResponse, error) {
	var out api.DiagResponse
	err := c.Get(ctx, api.PathDiag, nil, &out)
	return out, err
}

// Pending calls GET /api/pending.
func (c *Client) Pending(ctx context.Context) (api.PendingResponse, error) {
	var out api.PendingResponse
	err := c.Get(ctx, api.PathPending, nil, &out)
	return out, err
}

// State calls GET /api/state (attention state of observed threads).
func (c *Client) State(ctx context.Context) (api.StateResponse, error) {
	var out api.StateResponse
	err := c.Get(ctx, api.PathState, nil, &out)
	return out, err
}

// ---------------------------------------------------------------- threads

// ThreadsQuery are the query parameters of GET /api/threads
// (internal/web/server.go handleThreads: limit/archived/cursor/search).
type ThreadsQuery struct {
	Search   string
	Archived bool
	Cursor   string
	Limit    int // 0 lets the daemon default to 50
}

// Threads calls GET /api/threads.
func (c *Client) Threads(ctx context.Context, q ThreadsQuery) (api.ThreadsResponse, error) {
	vals := url.Values{}
	if q.Limit > 0 {
		vals.Set("limit", fmt.Sprintf("%d", q.Limit))
	}
	if q.Archived {
		vals.Set("archived", "1")
	}
	if q.Cursor != "" {
		vals.Set("cursor", q.Cursor)
	}
	if q.Search != "" {
		vals.Set("search", q.Search)
	}
	var out api.ThreadsResponse
	err := c.Get(ctx, api.PathThreads, vals, &out)
	return out, err
}

// ThreadSearch calls GET /api/thread-search (threadId, q, limit).
func (c *Client) ThreadSearch(ctx context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error) {
	vals := url.Values{}
	vals.Set("threadId", threadID)
	if query != "" {
		vals.Set("q", query)
	}
	if limit > 0 {
		vals.Set("limit", fmt.Sprintf("%d", limit))
	}
	var out api.ThreadSearchResponse
	err := c.Get(ctx, api.PathThreadSearch, vals, &out)
	return out, err
}

// ThreadUsage calls GET /api/thread-usage?threadId=….
func (c *Client) ThreadUsage(ctx context.Context, threadID string) (api.ThreadUsageResponse, error) {
	vals := url.Values{"threadId": {threadID}}
	var out api.ThreadUsageResponse
	err := c.Get(ctx, api.PathThreadUsage, vals, &out)
	return out, err
}

// ThreadChanges calls GET /api/thread-changes?threadId=….
func (c *Client) ThreadChanges(ctx context.Context, threadID string) (api.ThreadChangesResponse, error) {
	vals := url.Values{"threadId": {threadID}}
	var out api.ThreadChangesResponse
	err := c.Get(ctx, api.PathThreadChanges, vals, &out)
	return out, err
}

// ThreadActionResponse is the reply of POST /api/threads/<action>
// (internal/web/server.go handleThreadAction): {ok, result}.
type ThreadActionResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
}

// ThreadAction calls POST /api/threads/<action> with body. The daemon's
// handleThreadAction requires "threadId" in the body; actions are rename,
// archive, delete, fork and compact.
func (c *Client) ThreadAction(ctx context.Context, action string, body map[string]any) (json.RawMessage, error) {
	var out ThreadActionResponse
	if err := c.Post(ctx, pathThreadsPrefix+action, body, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// RenameThread calls POST /api/threads/rename {threadId, name}.
func (c *Client) RenameThread(ctx context.Context, threadID, name string) error {
	_, err := c.ThreadAction(ctx, "rename", map[string]any{"threadId": threadID, "name": name})
	return err
}

// ArchiveThread calls POST /api/threads/archive {threadId, archived}.
func (c *Client) ArchiveThread(ctx context.Context, threadID string, archived bool) error {
	_, err := c.ThreadAction(ctx, "archive", map[string]any{"threadId": threadID, "archived": archived})
	return err
}

// DeleteThread calls POST /api/threads/delete {threadId}.
func (c *Client) DeleteThread(ctx context.Context, threadID string) error {
	_, err := c.ThreadAction(ctx, "delete", map[string]any{"threadId": threadID})
	return err
}

// ForkThread calls POST /api/threads/fork {threadId, lastTurnId?} and returns
// the new thread id (empty when the daemon did not report one).
func (c *Client) ForkThread(ctx context.Context, threadID, lastTurnID string) (string, error) {
	body := map[string]any{"threadId": threadID}
	if lastTurnID != "" {
		body["lastTurnId"] = lastTurnID
	}
	raw, err := c.ThreadAction(ctx, "fork", body)
	if err != nil {
		return "", err
	}
	var forked struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(raw, &forked) == nil {
		return forked.Thread.ID, nil
	}
	return "", nil
}

// CompactThread calls POST /api/threads/compact {threadId}.
func (c *Client) CompactThread(ctx context.Context, threadID string) error {
	_, err := c.ThreadAction(ctx, "compact", map[string]any{"threadId": threadID})
	return err
}

// ---------------------------------------------------------------- JSON-RPC bridge

// RPCResponse is the reply of POST /api/rpc: {ok, result}.
type RPCResponse struct {
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
}

// RPC calls POST /api/rpc {method, params, timeoutMs} and returns the
// app-server result. It is RPCWithModelSelection with no retry metadata.
func (c *Client) RPC(ctx context.Context, method string, params any, timeoutMs int) (json.RawMessage, error) {
	return c.RPCWithModelSelection(ctx, method, params, timeoutMs, nil)
}

// RPCWithModelSelection calls POST /api/rpc and returns the app-server result.
// A non-nil selection is sent as the top-level "modelSelection" envelope field
// the daemon uses only to restore a restarted app-server; params are forwarded
// untouched. The allowed methods are listed in internal/web/server.go
// (rpcAllow). timeoutMs <= 0 lets the daemon decide (120s default).
func (c *Client) RPCWithModelSelection(ctx context.Context, method string, params any, timeoutMs int, selection *api.ModelSelection) (json.RawMessage, error) {
	body := map[string]any{"method": method}
	if params == nil {
		params = map[string]any{}
	}
	body["params"] = params
	if selection != nil {
		body["modelSelection"] = selection
	}
	// 客户端等待时间必须比内核给的 RPC 超时更长，否则一次慢调用会被客户端
	// 自己的 60s 默认超时先掐断（内核默认 120s、上限 600s）。
	wait := 130 * time.Second
	if timeoutMs > 0 {
		body["timeoutMs"] = timeoutMs
		wait = time.Duration(timeoutMs)*time.Millisecond + 10*time.Second
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, wait)
		defer cancel()
	}
	var out RPCResponse
	if err := c.Post(ctx, api.PathRPC, body, &out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// Respond answers a pending app-server request (POST /api/respond). Only the
// non-nil of result / rpcErr is sent: the daemon treats the presence of "error"
// as a rejection.
func (c *Client) Respond(ctx context.Context, id json.RawMessage, result any, rpcErr any) error {
	body := map[string]any{"id": id}
	if result != nil {
		body["result"] = result
	}
	if rpcErr != nil {
		body["error"] = rpcErr
	}
	var out struct {
		OK bool `json:"ok"`
	}
	return c.Post(ctx, api.PathRespond, body, &out)
}

// ---------------------------------------------------------------- settings/workspaces

// Settings calls GET /api/settings.
func (c *Client) Settings(ctx context.Context) (api.SettingsResponse, error) {
	var out api.SettingsResponse
	err := c.Get(ctx, api.PathSettings, nil, &out)
	return out, err
}

// SettingsSaveResponse is the reply of POST /api/settings. Only the fields
// present in the request patch are changed by the daemon; when a pinnedMax
// change evicted pins, Unpinned > 0 and Workspaces/Hidden carry the new state.
type SettingsSaveResponse struct {
	OK         bool                `json:"ok"`
	Settings   api.Settings        `json:"settings"`
	Unpinned   int                 `json:"unpinned"`
	Workspaces []api.WorkspaceView `json:"workspaces"`
	Hidden     []string            `json:"hidden"`
}

// SaveSettings calls POST /api/settings with a patch of the daemon-owned
// switches (gitIgnoreFilter, changesTab, keepTitleOnShortCommand,
// defaultPermission, pinnedMax, attentionReadLimit). Send only what changed.
func (c *Client) SaveSettings(ctx context.Context, patch map[string]any) (SettingsSaveResponse, error) {
	var out SettingsSaveResponse
	err := c.Post(ctx, api.PathSettings, patch, &out)
	return out, err
}

// Workspaces calls GET /api/workspaces.
func (c *Client) Workspaces(ctx context.Context) (api.WorkspacesResponse, error) {
	var out api.WorkspacesResponse
	err := c.Get(ctx, api.PathWorkspaces, nil, &out)
	return out, err
}

// WorkspaceOpResponse is the reply of POST /api/workspaces
// (internal/web/server.go handleWorkspaces): op add/remove/pin/unpin/reorder.
type WorkspaceOpResponse struct {
	OK         bool                `json:"ok"`
	Workspaces []api.WorkspaceView `json:"workspaces"`
	Hidden     []string            `json:"hidden"`
	Path       string              `json:"path,omitempty"`
	Evicted    int                 `json:"evicted,omitempty"`
}

// AddWorkspace calls POST /api/workspaces {op:"add", path}.
func (c *Client) AddWorkspace(ctx context.Context, path string) (WorkspaceOpResponse, error) {
	var out WorkspaceOpResponse
	err := c.Post(ctx, api.PathWorkspaces, map[string]any{"op": "add", "path": path}, &out)
	return out, err
}

// RemoveWorkspace calls POST /api/workspaces {op:"remove", path}.
func (c *Client) RemoveWorkspace(ctx context.Context, path string) (WorkspaceOpResponse, error) {
	var out WorkspaceOpResponse
	err := c.Post(ctx, api.PathWorkspaces, map[string]any{"op": "remove", "path": path}, &out)
	return out, err
}

// PinWorkspace calls POST /api/workspaces {op:"pin"|"unpin", path}.
func (c *Client) PinWorkspace(ctx context.Context, path string, pinned bool) (WorkspaceOpResponse, error) {
	op := "unpin"
	if pinned {
		op = "pin"
	}
	var out WorkspaceOpResponse
	err := c.Post(ctx, api.PathWorkspaces, map[string]any{"op": op, "path": path}, &out)
	return out, err
}

// ReorderWorkspaces calls POST /api/workspaces {op:"reorder", paths}.
func (c *Client) ReorderWorkspaces(ctx context.Context, paths []string) (WorkspaceOpResponse, error) {
	var out WorkspaceOpResponse
	err := c.Post(ctx, api.PathWorkspaces, map[string]any{"op": "reorder", "paths": paths}, &out)
	return out, err
}

// ---------------------------------------------------------------- files

// FS calls GET /api/fs?path=…[&files=1] (the directory picker / file tree root).
func (c *Client) FS(ctx context.Context, path string, files bool) (api.FSResponse, error) {
	vals := url.Values{}
	if path != "" {
		vals.Set("path", path)
	}
	if files {
		vals.Set("files", "1")
	}
	var out api.FSResponse
	err := c.Get(ctx, api.PathFS, vals, &out)
	return out, err
}

// ModelgwLogin starts (or reports) a cdx-managed model instance login.
func (c *Client) ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	var out api.ModelgwLoginResponse
	path := api.PathModelgwInstances + "/" + url.PathEscape(instance) + "/login"
	err := c.Post(ctx, path, map[string]any{}, &out)
	return out, err
}

// ModelgwLoginStatus reads the pending login's state.
func (c *Client) ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	var out api.ModelgwLoginResponse
	path := api.PathModelgwInstances + "/" + url.PathEscape(instance) + "/login"
	err := c.Get(ctx, path, nil, &out)
	return out, err
}

// ModelgwLogout deletes a cdx-managed model instance's credentials.
func (c *Client) ModelgwLogout(ctx context.Context, instance string) error {
	return c.Post(ctx, api.PathModelgwInstances+"/"+url.PathEscape(instance)+"/logout", map[string]any{}, nil)
}

// Files calls GET /api/files?cwd=…&q=… (@ file completion).
func (c *Client) Files(ctx context.Context, cwd, q string) (api.FilesResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	if q != "" {
		vals.Set("q", q)
	}
	var out api.FilesResponse
	err := c.Get(ctx, api.PathFiles, vals, &out)
	return out, err
}

// FileSearch calls GET /api/files/search?cwd=…&q=… (desktop file search dialog).
func (c *Client) FileSearch(ctx context.Context, cwd, q string) (api.FileSearchResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	if q != "" {
		vals.Set("q", q)
	}
	var out api.FileSearchResponse
	err := c.Get(ctx, api.PathFileSearch, vals, &out)
	return out, err
}

// File calls GET /api/file?cwd=…&path=… (right-pane text preview).
func (c *Client) File(ctx context.Context, cwd, path string) (api.FileViewResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	vals.Set("path", path)
	var out api.FileViewResponse
	err := c.Get(ctx, api.PathFile, vals, &out)
	return out, err
}

// SaveFile calls PUT /api/file with the revision the editor loaded.
func (c *Client) SaveFile(ctx context.Context, cwd, path, text, revision string) (api.FileViewResponse, error) {
	payload, err := json.Marshal(api.FileSaveRequest{CWD: cwd, Path: path, Text: text, Revision: revision})
	if err != nil {
		return api.FileViewResponse{}, fmt.Errorf("编码请求失败: %w", err)
	}
	var out api.FileViewResponse
	err = c.Do(ctx, http.MethodPut, api.PathFile, bytes.NewReader(payload), "application/json", &out)
	return out, err
}

// FileLinkCandidate is one path the UI wants verified as a workspace file.
type FileLinkCandidate struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

// FileLinkResult is a verified candidate (absolute path + workspace-relative).
type FileLinkResult struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Rel  string `json:"rel"`
}

// ResolveFiles calls POST /api/files/resolve {cwd, candidates}.
func (c *Client) ResolveFiles(ctx context.Context, cwd string, candidates []FileLinkCandidate) ([]FileLinkResult, error) {
	body := map[string]any{"cwd": cwd, "candidates": candidates}
	var out struct {
		OK      bool             `json:"ok"`
		Results []FileLinkResult `json:"results"`
	}
	if err := c.Post(ctx, pathFilesResolve, body, &out); err != nil {
		return nil, err
	}
	return out.Results, nil
}

// Md2xPreview is the rendered HTML of a workspace Markdown file.
type Md2xPreview struct {
	HTML     []byte
	Version  string
	Warnings int
}

// Md2xPreview calls GET /api/md2x/preview?cwd=…&path=…&theme=…. Success is
// text/html; every failure is JSON with a code (md2x_unavailable, not_found,
// too_large, timeout, render_failed, bad_request).
func (c *Client) Md2xPreview(ctx context.Context, cwd, path, theme string) (Md2xPreview, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	vals.Set("path", path)
	if theme != "" {
		vals.Set("theme", theme)
	}
	res, err := c.getRaw(ctx, pathMd2xPreview, vals, "text/html")
	if err != nil {
		return Md2xPreview{}, err
	}
	if ct := res.header.Get("Content-Type"); !isHTMLContentType(ct) {
		return Md2xPreview{}, &Error{Status: res.status, Code: "bad_response", Message: "md2x 预览返回了非 HTML 响应"}
	}
	preview := Md2xPreview{HTML: res.body, Version: res.header.Get("X-Md2x-Version")}
	fmt.Sscanf(res.header.Get("X-Md2x-Warnings"), "%d", &preview.Warnings)
	return preview, nil
}

func isHTMLContentType(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && strings.EqualFold(mediaType, "text/html")
}

// ---------------------------------------------------------------- git

// GitStatus calls GET /api/git/status?cwd=….
func (c *Client) GitStatus(ctx context.Context, cwd string) (api.GitStatusResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	var out api.GitStatusResponse
	err := c.Get(ctx, api.PathGitStatus, vals, &out)
	return out, err
}

// GitDiffQuery are the query parameters of GET /api/git/diff
// (internal/web/server.go handleGitDiff: cwd/path/old/staged/untracked).
type GitDiffQuery struct {
	Cwd       string
	Path      string
	Old       string
	Staged    bool
	Untracked bool
}

// GitDiff calls GET /api/git/diff.
func (c *Client) GitDiff(ctx context.Context, q GitDiffQuery) (api.GitDiffResponse, error) {
	vals := url.Values{}
	if q.Cwd != "" {
		vals.Set("cwd", q.Cwd)
	}
	vals.Set("path", q.Path)
	if q.Old != "" {
		vals.Set("old", q.Old)
	}
	if q.Staged {
		vals.Set("staged", "1")
	}
	if q.Untracked {
		vals.Set("untracked", "1")
	}
	var out api.GitDiffResponse
	err := c.Get(ctx, api.PathGitDiff, vals, &out)
	return out, err
}

// GitBranches calls GET /api/git/branches?cwd=….
func (c *Client) GitBranches(ctx context.Context, cwd string) (api.GitBranchesResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	var out api.GitBranchesResponse
	err := c.Get(ctx, api.PathGitBranches, vals, &out)
	return out, err
}

// GitCheckoutResult is the reply of POST /api/git/checkout.
type GitCheckoutResult struct {
	OK       bool   `json:"ok"`
	Branch   string `json:"branch"`
	Detached bool   `json:"detached"`
}

// GitCheckout calls POST /api/git/checkout?cwd=… with {branch} and returns the
// branch the repository ended up on. Note: the daemon reads cwd from the query
// string here (internal/web handleGitCheckout), not from the JSON body.
func (c *Client) GitCheckout(ctx context.Context, cwd, branch string) (GitCheckoutResult, error) {
	q := url.Values{}
	if cwd != "" {
		q.Set("cwd", cwd)
	}
	var out GitCheckoutResult
	err := c.postQuery(ctx, api.PathGitCheckout, q, map[string]any{"branch": branch}, &out)
	return out, err
}

// ---------------------------------------------------------------- skills/cost

// Skills calls GET /api/skills?cwd=….
func (c *Client) Skills(ctx context.Context, cwd string) (api.SkillsResponse, error) {
	vals := url.Values{}
	if cwd != "" {
		vals.Set("cwd", cwd)
	}
	var out api.SkillsResponse
	err := c.Get(ctx, api.PathSkills, vals, &out)
	return out, err
}

// Cost calls GET /api/cost (config checkup + pricing).
func (c *Client) Cost(ctx context.Context) (api.CostResponse, error) {
	var out api.CostResponse
	err := c.Get(ctx, api.PathCost, nil, &out)
	return out, err
}

// CostApply calls POST /api/cost/apply {keys} and returns the refreshed
// checkup.
func (c *Client) CostApply(ctx context.Context, keys []string) (api.CostResponse, error) {
	var out api.CostResponse
	err := c.Post(ctx, pathCostApply, map[string]any{"keys": keys}, &out)
	return out, err
}

// ---------------------------------------------------------------- audit/openers

// AuditEntry is one raw line from the daemon's audit log.
type AuditEntry = json.RawMessage

// Audit calls GET /api/audit?limit=….
func (c *Client) Audit(ctx context.Context, limit int) ([]AuditEntry, error) {
	vals := url.Values{}
	if limit > 0 {
		vals.Set("limit", fmt.Sprintf("%d", limit))
	}
	var out struct {
		OK      bool         `json:"ok"`
		Entries []AuditEntry `json:"entries"`
	}
	if err := c.Get(ctx, api.PathAudit, vals, &out); err != nil {
		return nil, err
	}
	return out.Entries, nil
}

// OpenRequest is the body of POST /api/open (internal/web/server.go handleOpen).
type OpenRequest struct {
	Path string `json:"path"`
	Cwd  string `json:"cwd,omitempty"`
	Line int    `json:"line,omitempty"`
	App  string `json:"app,omitempty"`
}

// OpenResponse is the reply of POST /api/open.
type OpenResponse struct {
	OK     bool   `json:"ok"`
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Editor string `json:"editor"`
}

// Open calls POST /api/open: open a file in the editor / chosen app / browser
// (app is an opener id such as "code", "zed" or "browser-<id>").
func (c *Client) Open(ctx context.Context, req OpenRequest) (OpenResponse, error) {
	var out OpenResponse
	err := c.Post(ctx, pathOpen, req, &out)
	return out, err
}

// OpenersDefault calls POST /api/openers/default {kind,id} to save (or clear,
// with an empty id) the default opener for kind "html" or "files".
func (c *Client) OpenersDefault(ctx context.Context, kind, id string) (api.OpenPreferences, error) {
	var out struct {
		OK          bool                `json:"ok"`
		Preferences api.OpenPreferences `json:"preferences"`
	}
	if err := c.Post(ctx, pathOpenersDefault, map[string]any{"kind": kind, "id": id}, &out); err != nil {
		return api.OpenPreferences{}, err
	}
	return out.Preferences, nil
}

// Reveal calls POST /api/reveal {path, cwd}: show the path in the OS file
// manager.
func (c *Client) Reveal(ctx context.Context, path, cwd string) error {
	body := map[string]any{"path": path}
	if cwd != "" {
		body["cwd"] = cwd
	}
	var out struct {
		OK bool `json:"ok"`
	}
	return c.Post(ctx, pathReveal, body, &out)
}

// OpenTerminal calls POST /api/open-terminal {path, cwd} and returns the
// directory the terminal was opened in.
func (c *Client) OpenTerminal(ctx context.Context, path, cwd string) (string, error) {
	body := map[string]any{}
	if path != "" {
		body["path"] = path
	}
	if cwd != "" {
		body["cwd"] = cwd
	}
	var out struct {
		OK   bool   `json:"ok"`
		Path string `json:"path"`
	}
	if err := c.Post(ctx, pathOpenTerminal, body, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

// Shutdown calls POST /api/shutdown (stops the daemon).
func (c *Client) Shutdown(ctx context.Context) error {
	var out struct {
		OK bool `json:"ok"`
	}
	return c.Post(ctx, pathShutdown, map[string]any{}, &out)
}
