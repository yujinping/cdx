package cdxclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// Backend returns the app.Backend view of the client: the same HTTP + SSE
// calls with the state model's narrower signatures. A few endpoints return
// richer response objects on the wire than the model needs, so they are
// reshaped here instead of pulling cdxclient types into desktop/app.
func (c *Client) Backend() app.Backend { return &backend{c: c} }

type backend struct{ c *Client }

func (b *backend) Health(ctx context.Context) (api.Health, error) { return b.c.Health(ctx) }
func (b *backend) Bootstrap(ctx context.Context) (api.Bootstrap, error) {
	return b.c.Bootstrap(ctx)
}
func (b *backend) Pending(ctx context.Context) (api.PendingResponse, error) {
	return b.c.Pending(ctx)
}

func (b *backend) CodexVersion(ctx context.Context) (api.CodexVersionResponse, error) {
	return b.c.CodexVersion(ctx)
}

func (b *backend) Threads(ctx context.Context, q app.ThreadsQuery) (api.ThreadsResponse, error) {
	return b.c.Threads(ctx, ThreadsQuery{
		Search:   q.Search,
		Archived: q.Archived,
		Cursor:   q.Cursor,
		Limit:    q.Limit,
	})
}

func (b *backend) ThreadSearch(ctx context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error) {
	return b.c.ThreadSearch(ctx, threadID, query, limit)
}

func (b *backend) ThreadUsage(ctx context.Context, threadID string) (api.ThreadUsageResponse, error) {
	return b.c.ThreadUsage(ctx, threadID)
}

func (b *backend) ThreadChanges(ctx context.Context, threadID string) (api.ThreadChangesResponse, error) {
	return b.c.ThreadChanges(ctx, threadID)
}

func (b *backend) ThreadAction(ctx context.Context, threadID, action string, body map[string]any) (json.RawMessage, error) {
	if body == nil {
		body = map[string]any{}
	}
	if _, ok := body["threadId"]; !ok {
		// Copy so the caller's map is never mutated.
		merged := make(map[string]any, len(body)+1)
		for k, v := range body {
			merged[k] = v
		}
		merged["threadId"] = threadID
		body = merged
	}
	return b.c.ThreadAction(ctx, action, body)
}

func (b *backend) Settings(ctx context.Context) (api.SettingsResponse, error) {
	return b.c.Settings(ctx)
}

func (b *backend) SaveSettings(ctx context.Context, patch map[string]any) (api.SettingsResponse, error) {
	res, err := b.c.SaveSettings(ctx, patch)
	return api.SettingsResponse{OK: res.OK, Settings: res.Settings}, err
}

func (b *backend) Workspaces(ctx context.Context) (api.WorkspacesResponse, error) {
	return b.c.Workspaces(ctx)
}

func (b *backend) WorkspaceOp(ctx context.Context, op, path string) (api.WorkspacesResponse, error) {
	var res WorkspaceOpResponse
	var err error
	switch op {
	case "add":
		res, err = b.c.AddWorkspace(ctx, path)
	case "remove":
		res, err = b.c.RemoveWorkspace(ctx, path)
	case "pin":
		res, err = b.c.PinWorkspace(ctx, path, true)
	case "unpin":
		res, err = b.c.PinWorkspace(ctx, path, false)
	case "reorder":
		res, err = b.c.ReorderWorkspaces(ctx, []string{path})
	default:
		res, err = WorkspaceOpResponse{}, &Error{Status: 400, Code: "bad_op", Message: "未知工作区操作：" + op}
	}
	return api.WorkspacesResponse{OK: res.OK, Workspaces: res.Workspaces, Hidden: res.Hidden}, err
}

func (b *backend) GitStatus(ctx context.Context, cwd string) (api.GitStatusResponse, error) {
	return b.c.GitStatus(ctx, cwd)
}

func (b *backend) GitDiff(ctx context.Context, q app.GitDiffQuery) (api.GitDiffResponse, error) {
	return b.c.GitDiff(ctx, GitDiffQuery{
		Cwd:       q.CWD,
		Path:      q.Path,
		Old:       q.OldPath,
		Staged:    q.Staged,
		Untracked: q.Untracked,
	})
}

func (b *backend) GitBranches(ctx context.Context, cwd string) (api.GitBranchesResponse, error) {
	return b.c.GitBranches(ctx, cwd)
}

func (b *backend) GitCheckout(ctx context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
	if _, err := b.c.GitCheckout(ctx, cwd, branch); err != nil {
		return api.GitBranchesResponse{}, err
	}
	// The checkout reply is only {ok,branch,detached}; the UI needs the fresh
	// branch list, so re-read it after a successful switch.
	return b.c.GitBranches(ctx, cwd)
}

func (b *backend) FS(ctx context.Context, path string, files bool) (api.FSResponse, error) {
	return b.c.FS(ctx, path, files)
}

func (b *backend) ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return b.c.ModelgwLogin(ctx, instance)
}

func (b *backend) ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return b.c.ModelgwLoginStatus(ctx, instance)
}

func (b *backend) ModelgwLogout(ctx context.Context, instance string) error {
	return b.c.ModelgwLogout(ctx, instance)
}

func (b *backend) Files(ctx context.Context, cwd, query string) (api.FilesResponse, error) {
	return b.c.Files(ctx, cwd, query)
}

func (b *backend) FileSearch(ctx context.Context, cwd, query string) (api.FileSearchResponse, error) {
	return b.c.FileSearch(ctx, cwd, query)
}

func (b *backend) File(ctx context.Context, cwd, path string) (api.FileViewResponse, error) {
	return b.c.File(ctx, cwd, path)
}

func (b *backend) SaveFile(ctx context.Context, cwd, path, text, revision string) (api.FileViewResponse, error) {
	return b.c.SaveFile(ctx, cwd, path, text, revision)
}

func (b *backend) Skills(ctx context.Context, cwd string) (api.SkillsResponse, error) {
	return b.c.Skills(ctx, cwd)
}

func (b *backend) Cost(ctx context.Context) (api.CostResponse, error) { return b.c.Cost(ctx) }

func (b *backend) CostApply(ctx context.Context, keys []string) (api.CostResponse, error) {
	return b.c.CostApply(ctx, keys)
}

func (b *backend) Diag(ctx context.Context) (api.DiagResponse, error) { return b.c.Diag(ctx) }

func (b *backend) RPC(ctx context.Context, method string, params any, timeoutMs int) (json.RawMessage, error) {
	return b.c.RPC(ctx, method, params, timeoutMs)
}

func (b *backend) RPCWithModelSelection(ctx context.Context, method string, params any, timeoutMs int, selection *api.ModelSelection) (json.RawMessage, error) {
	return b.c.RPCWithModelSelection(ctx, method, params, timeoutMs, selection)
}

func (b *backend) Respond(ctx context.Context, id json.RawMessage, result any, rpcErr any) error {
	return b.c.Respond(ctx, id, result, rpcErr)
}

func (b *backend) UploadImage(ctx context.Context, name string, data []byte) (app.UploadResponse, error) {
	ct := http.DetectContentType(data)
	res, err := b.c.Upload(ctx, ct, data)
	return app.UploadResponse{OK: res.OK, Path: res.Path, URL: res.URL, Name: res.Name}, err
}

func (b *backend) Image(ctx context.Context, path string) ([]byte, error) {
	data, _, err := b.c.Image(ctx, path)
	return data, err
}

func (b *backend) RemoteImage(ctx context.Context, rawURL string) (app.RemoteImage, error) {
	return b.c.RemoteImage(ctx, rawURL)
}

func (b *backend) Md2xPreview(ctx context.Context, cwd, path, theme string) (app.Md2xPreview, error) {
	preview, err := b.c.Md2xPreview(ctx, cwd, path, theme)
	if err != nil {
		var ce *Error
		if errors.As(err, &ce) {
			return app.Md2xPreview{}, &app.Md2xError{Code: ce.Code, Message: ce.Message}
		}
		return app.Md2xPreview{}, err
	}
	return app.Md2xPreview{HTML: preview.HTML, Version: preview.Version, Warnings: preview.Warnings}, nil
}

func (b *backend) Open(ctx context.Context, req app.OpenRequest) error {
	_, err := b.c.Open(ctx, OpenRequest{Path: req.Path, Line: req.Line, App: req.App})
	return err
}

func (b *backend) SetOpenPreference(ctx context.Context, kind, id string) (api.OpenPreferences, error) {
	return b.c.OpenersDefault(ctx, kind, id)
}

func (b *backend) Reveal(ctx context.Context, path string) error {
	return b.c.Reveal(ctx, path, "")
}

func (b *backend) OpenTerminal(ctx context.Context, cwd string) error {
	_, err := b.c.OpenTerminal(ctx, "", cwd)
	return err
}

func (b *backend) Events(ctx context.Context, onEvent func(app.Event), onStatus func(app.ConnStatus)) error {
	return b.c.Events(ctx, func(ev Event) {
		if onEvent != nil {
			onEvent(adaptEvent(ev))
		}
	}, func(st Status) {
		if onStatus != nil {
			onStatus(adaptStatus(st))
		}
	})
}

func adaptStatus(st Status) app.ConnStatus {
	switch st {
	case Connected:
		return app.ConnConnected
	case Disconnected:
		return app.ConnDisconnected
	default:
		return app.ConnConnecting
	}
}

func adaptEvent(ev Event) app.Event {
	out := app.Event{
		Type:    ev.Type,
		Method:  ev.Method,
		Params:  ev.Params,
		ID:      ev.ID,
		TS:      ev.TS,
		At:      ev.At,
		Event:   ev.Event,
		Info:    ev.Info,
		Code:    ev.Code,
		Line:    ev.Line,
		Message: ev.Message,
		Version: ev.Version,
		Pending: ev.Pending,
	}
	if ev.ThreadID != "" {
		tid := ev.ThreadID
		out.ThreadID = &tid
	}
	return out
}
