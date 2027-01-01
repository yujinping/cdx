// Package app holds the pure-Go state model for the Viva desktop app.
//
// It deliberately does not import Viva or any UI package: every screen is a
// projection of State, and every event is folded in through ApplyEvent. The
// only I/O it performs goes through the Backend interface below, which is
// implemented by desktop/cdxclient (or a fake in tests).
package app

import (
	"context"
	"encoding/json"

	"github.com/yujinping/cdx/api"
)

// ThreadsQuery mirrors the query parameters of GET /api/threads.
type ThreadsQuery struct {
	Limit    int
	Archived bool
	Cursor   string
	Search   string
}

// GitDiffQuery mirrors the query parameters of GET /api/git/diff.
type GitDiffQuery struct {
	CWD       string
	Path      string
	OldPath   string
	Staged    bool
	Untracked bool
}

// OpenRequest is the payload of POST /api/open.
type OpenRequest struct {
	Path string
	App  string
	Line int
}

// RemoteImage is one image downloaded for a Markdown preview. Ext is the
// decoder extension derived from the response MIME type, not from the URL.
type RemoteImage struct {
	Data []byte
	Ext  string
}

// Md2xPreview is the rendered HTML of one workspace Markdown file: the same
// document the Web UI loads into its sandbox iframe.
type Md2xPreview struct {
	HTML     []byte
	Version  string
	Warnings int
}

// Md2xError carries the daemon's stable machine-readable md2x error code
// (md2x_unavailable, timeout, render_failed, too_large, not_found, ...).
type Md2xError struct {
	Code    string
	Message string
}

func (e *Md2xError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "md2x preview failed"
}

// UploadResponse is the response of POST /api/upload.
type UploadResponse struct {
	OK   bool   `json:"ok"`
	Path string `json:"path"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

// Backend is the narrow seam between the state model and the daemon. All
// methods map 1:1 onto an HTTP endpoint or an app-server RPC; the model never
// touches the network, the state directory or child processes itself.
//
// Implementations: desktop/cdxclient.Client wraps this with an adapter because
// the client exposes a few richer per-endpoint response structs; tests use a
// fakeBackend.
type Backend interface {
	Health(ctx context.Context) (api.Health, error)
	Bootstrap(ctx context.Context) (api.Bootstrap, error)
	Pending(ctx context.Context) (api.PendingResponse, error)
	CodexVersion(ctx context.Context) (api.CodexVersionResponse, error)

	Threads(ctx context.Context, q ThreadsQuery) (api.ThreadsResponse, error)
	ThreadSearch(ctx context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error)
	ThreadUsage(ctx context.Context, threadID string) (api.ThreadUsageResponse, error)
	ThreadChanges(ctx context.Context, threadID string) (api.ThreadChangesResponse, error)
	ThreadAction(ctx context.Context, threadID, action string, body map[string]any) (json.RawMessage, error)

	Settings(ctx context.Context) (api.SettingsResponse, error)
	SaveSettings(ctx context.Context, patch map[string]any) (api.SettingsResponse, error)
	Workspaces(ctx context.Context) (api.WorkspacesResponse, error)
	WorkspaceOp(ctx context.Context, op, path string) (api.WorkspacesResponse, error)

	GitStatus(ctx context.Context, cwd string) (api.GitStatusResponse, error)
	GitDiff(ctx context.Context, q GitDiffQuery) (api.GitDiffResponse, error)
	GitBranches(ctx context.Context, cwd string) (api.GitBranchesResponse, error)
	GitCheckout(ctx context.Context, cwd, branch string) (api.GitBranchesResponse, error)

	ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error)
	ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error)
	ModelgwLogout(ctx context.Context, instance string) error

	FS(ctx context.Context, path string, files bool) (api.FSResponse, error)
	Files(ctx context.Context, cwd, query string) (api.FilesResponse, error)
	FileSearch(ctx context.Context, cwd, query string) (api.FileSearchResponse, error)
	File(ctx context.Context, cwd, path string) (api.FileViewResponse, error)
	SaveFile(ctx context.Context, cwd, path, text, revision string) (api.FileViewResponse, error)

	Skills(ctx context.Context, cwd string) (api.SkillsResponse, error)
	Cost(ctx context.Context) (api.CostResponse, error)
	CostApply(ctx context.Context, keys []string) (api.CostResponse, error)
	Diag(ctx context.Context) (api.DiagResponse, error)

	RPC(ctx context.Context, method string, params any, timeoutMs int) (json.RawMessage, error)
	RPCWithModelSelection(ctx context.Context, method string, params any, timeoutMs int, selection *api.ModelSelection) (json.RawMessage, error)
	Respond(ctx context.Context, id json.RawMessage, result any, rpcErr any) error

	UploadImage(ctx context.Context, name string, data []byte) (UploadResponse, error)
	Image(ctx context.Context, path string) ([]byte, error)
	RemoteImage(ctx context.Context, rawURL string) (RemoteImage, error)
	Md2xPreview(ctx context.Context, cwd, path, theme string) (Md2xPreview, error)

	Open(ctx context.Context, req OpenRequest) error
	SetOpenPreference(ctx context.Context, kind, id string) (api.OpenPreferences, error)
	Reveal(ctx context.Context, path string) error
	OpenTerminal(ctx context.Context, cwd string) error

	Events(ctx context.Context, onEvent func(Event), onStatus func(ConnStatus)) error
}
