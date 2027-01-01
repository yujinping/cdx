// Package apptest provides a fake app.Backend for the UI component tests and
// the desktop E2E harness. Every method can be replaced by a hook; calls are
// recorded so tests can assert what the page asked the daemon for.
package apptest

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// RPCCall is one recorded RPC.
type RPCCall struct {
	Method         string
	Params         any
	Timeout        int
	ModelSelection *api.ModelSelection
}

// RespondCall is one recorded approval response.
type RespondCall struct {
	ID     json.RawMessage
	Result any
	Err    any
}

// ActionCall is one recorded thread action.
type ActionCall struct {
	ThreadID string
	Action   string
	Body     map[string]any
}

// FSCall is one recorded filesystem browse.
type FSCall struct {
	Path  string
	Files bool
}

// Fake implements app.Backend with injectable hooks.
type Fake struct {
	Mu sync.Mutex

	HealthFn             func(context.Context) (api.Health, error)
	BootstrapFn          func(context.Context) (api.Bootstrap, error)
	PendingFn            func(context.Context) (api.PendingResponse, error)
	CodexVersionFn       func(context.Context) (api.CodexVersionResponse, error)
	ThreadsFn            func(context.Context, app.ThreadsQuery) (api.ThreadsResponse, error)
	SearchFn             func(context.Context, string, string, int) (api.ThreadSearchResponse, error)
	UsageFn              func(context.Context, string) (api.ThreadUsageResponse, error)
	ChangesFn            func(context.Context, string) (api.ThreadChangesResponse, error)
	ActionFn             func(context.Context, string, string, map[string]any) (json.RawMessage, error)
	SettingsFn           func(context.Context) (api.SettingsResponse, error)
	SaveSetFn            func(context.Context, map[string]any) (api.SettingsResponse, error)
	WorkspacesFn         func(context.Context) (api.WorkspacesResponse, error)
	WsOpFn               func(context.Context, string, string) (api.WorkspacesResponse, error)
	GitStatusFn          func(context.Context, string) (api.GitStatusResponse, error)
	GitDiffFn            func(context.Context, app.GitDiffQuery) (api.GitDiffResponse, error)
	GitBranchFn          func(context.Context, string) (api.GitBranchesResponse, error)
	GitCheckFn           func(context.Context, string, string) (api.GitBranchesResponse, error)
	FSFn                 func(context.Context, string, bool) (api.FSResponse, error)
	ModelgwLoginFn       func(context.Context, string) (api.ModelgwLoginResponse, error)
	ModelgwLoginStatusFn func(context.Context, string) (api.ModelgwLoginResponse, error)
	ModelgwLogoutFn      func(context.Context, string) error
	FilesFn              func(context.Context, string, string) (api.FilesResponse, error)
	FileSearchFn         func(context.Context, string, string) (api.FileSearchResponse, error)
	FileFn               func(context.Context, string, string) (api.FileViewResponse, error)
	SaveFileFn           func(context.Context, string, string, string, string) (api.FileViewResponse, error)
	SkillsFn             func(context.Context, string) (api.SkillsResponse, error)
	CostFn               func(context.Context) (api.CostResponse, error)
	CostApplyFn          func(context.Context, []string) (api.CostResponse, error)
	DiagFn               func(context.Context) (api.DiagResponse, error)
	RPCFn                func(context.Context, string, any, int) (json.RawMessage, error)
	RPCWithSelectionFn   func(context.Context, string, any, int, *api.ModelSelection) (json.RawMessage, error)
	RespondFn            func(context.Context, json.RawMessage, any, any) error
	UploadFn             func(context.Context, string, []byte) (app.UploadResponse, error)
	ImageFn              func(context.Context, string) ([]byte, error)
	RemoteImageFn        func(context.Context, string) (app.RemoteImage, error)
	Md2xPreviewFn        func(context.Context, string, string, string) (app.Md2xPreview, error)
	OpenFn               func(context.Context, app.OpenRequest) error
	OpenPreferenceFn     func(context.Context, string, string) (api.OpenPreferences, error)
	RevealFn             func(context.Context, string) error
	TerminalFn           func(context.Context, string) error
	EventsFn             func(context.Context, func(app.Event), func(app.ConnStatus)) error

	RPCCalls       []RPCCall
	RespondCalls   []RespondCall
	ActionCalls    []ActionCall
	SaveSetCalls   []map[string]any
	FSCalls        []FSCall
	GitStatusCalls []string
	GitDiffCalls   []app.GitDiffQuery
	GitCheckCalls  []string
	WsOpCalls      []string
	ThreadsCalls   []app.ThreadsQuery
	SearchCalls    int
	SkillCalls     int
	CostApplyCalls [][]string
}

// Health implements app.Backend.
func (f *Fake) Health(ctx context.Context) (api.Health, error) {
	if f.HealthFn != nil {
		return f.HealthFn(ctx)
	}
	return api.Health{OK: true}, nil
}

// Bootstrap implements app.Backend.
func (f *Fake) Bootstrap(ctx context.Context) (api.Bootstrap, error) {
	if f.BootstrapFn != nil {
		return f.BootstrapFn(ctx)
	}
	return api.Bootstrap{OK: true, Version: "v1", CWD: "/work", DefaultModel: "m1"}, nil
}

// Pending implements app.Backend.
func (f *Fake) Pending(ctx context.Context) (api.PendingResponse, error) {
	if f.PendingFn != nil {
		return f.PendingFn(ctx)
	}
	return api.PendingResponse{OK: true}, nil
}

// CodexVersion implements app.Backend.
func (f *Fake) CodexVersion(ctx context.Context) (api.CodexVersionResponse, error) {
	if f.CodexVersionFn != nil {
		return f.CodexVersionFn(ctx)
	}
	return api.CodexVersionResponse{OK: true, Version: "0.1.0"}, nil
}

// Threads implements app.Backend.
func (f *Fake) Threads(ctx context.Context, q app.ThreadsQuery) (api.ThreadsResponse, error) {
	f.Mu.Lock()
	f.ThreadsCalls = append(f.ThreadsCalls, q)
	f.Mu.Unlock()
	if f.ThreadsFn != nil {
		return f.ThreadsFn(ctx, q)
	}
	return api.ThreadsResponse{OK: true}, nil
}

// ThreadSearch implements app.Backend.
func (f *Fake) ThreadSearch(ctx context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error) {
	f.Mu.Lock()
	f.SearchCalls++
	f.Mu.Unlock()
	if f.SearchFn != nil {
		return f.SearchFn(ctx, threadID, query, limit)
	}
	return api.ThreadSearchResponse{OK: true}, nil
}

// ThreadUsage implements app.Backend.
func (f *Fake) ThreadUsage(ctx context.Context, threadID string) (api.ThreadUsageResponse, error) {
	if f.UsageFn != nil {
		return f.UsageFn(ctx, threadID)
	}
	return api.ThreadUsageResponse{OK: true}, nil
}

// ThreadChanges implements app.Backend.
func (f *Fake) ThreadChanges(ctx context.Context, threadID string) (api.ThreadChangesResponse, error) {
	if f.ChangesFn != nil {
		return f.ChangesFn(ctx, threadID)
	}
	return api.ThreadChangesResponse{OK: true}, nil
}

// ThreadAction implements app.Backend.
func (f *Fake) ThreadAction(ctx context.Context, threadID, action string, body map[string]any) (json.RawMessage, error) {
	f.Mu.Lock()
	f.ActionCalls = append(f.ActionCalls, ActionCall{ThreadID: threadID, Action: action, Body: body})
	f.Mu.Unlock()
	if f.ActionFn != nil {
		return f.ActionFn(ctx, threadID, action, body)
	}
	return json.RawMessage(`{}`), nil
}

// Settings implements app.Backend.
func (f *Fake) Settings(ctx context.Context) (api.SettingsResponse, error) {
	if f.SettingsFn != nil {
		return f.SettingsFn(ctx)
	}
	return api.SettingsResponse{OK: true}, nil
}

// SaveSettings implements app.Backend.
func (f *Fake) SaveSettings(ctx context.Context, patch map[string]any) (api.SettingsResponse, error) {
	f.Mu.Lock()
	cp := map[string]any{}
	for k, v := range patch {
		cp[k] = v
	}
	f.SaveSetCalls = append(f.SaveSetCalls, cp)
	f.Mu.Unlock()
	if f.SaveSetFn != nil {
		return f.SaveSetFn(ctx, patch)
	}
	return api.SettingsResponse{OK: true}, nil
}

// Workspaces implements app.Backend.
func (f *Fake) Workspaces(ctx context.Context) (api.WorkspacesResponse, error) {
	if f.WorkspacesFn != nil {
		return f.WorkspacesFn(ctx)
	}
	return api.WorkspacesResponse{OK: true}, nil
}

// WorkspaceOp implements app.Backend.
func (f *Fake) WorkspaceOp(ctx context.Context, op, path string) (api.WorkspacesResponse, error) {
	f.Mu.Lock()
	f.WsOpCalls = append(f.WsOpCalls, op+"|"+path)
	f.Mu.Unlock()
	if f.WsOpFn != nil {
		return f.WsOpFn(ctx, op, path)
	}
	return api.WorkspacesResponse{OK: true}, nil
}

// GitStatus implements app.Backend.
func (f *Fake) GitStatus(ctx context.Context, cwd string) (api.GitStatusResponse, error) {
	f.Mu.Lock()
	f.GitStatusCalls = append(f.GitStatusCalls, cwd)
	f.Mu.Unlock()
	if f.GitStatusFn != nil {
		return f.GitStatusFn(ctx, cwd)
	}
	return api.GitStatusResponse{OK: true, Repo: true, CWD: cwd}, nil
}

// GitDiff implements app.Backend.
func (f *Fake) GitDiff(ctx context.Context, q app.GitDiffQuery) (api.GitDiffResponse, error) {
	f.Mu.Lock()
	f.GitDiffCalls = append(f.GitDiffCalls, q)
	f.Mu.Unlock()
	if f.GitDiffFn != nil {
		return f.GitDiffFn(ctx, q)
	}
	return api.GitDiffResponse{OK: true, Path: q.Path, Staged: q.Staged}, nil
}

// GitBranches implements app.Backend.
func (f *Fake) GitBranches(ctx context.Context, cwd string) (api.GitBranchesResponse, error) {
	if f.GitBranchFn != nil {
		return f.GitBranchFn(ctx, cwd)
	}
	return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd}, nil
}

// GitCheckout implements app.Backend.
func (f *Fake) GitCheckout(ctx context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
	f.Mu.Lock()
	f.GitCheckCalls = append(f.GitCheckCalls, branch)
	f.Mu.Unlock()
	if f.GitCheckFn != nil {
		return f.GitCheckFn(ctx, cwd, branch)
	}
	return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd, Branch: branch}, nil
}

// FS implements app.Backend.
func (f *Fake) FS(ctx context.Context, path string, files bool) (api.FSResponse, error) {
	f.Mu.Lock()
	f.FSCalls = append(f.FSCalls, FSCall{Path: path, Files: files})
	f.Mu.Unlock()
	if f.FSFn != nil {
		return f.FSFn(ctx, path, files)
	}
	return api.FSResponse{OK: true, Path: path}, nil
}

// ModelgwLogin implements app.Backend.
func (f *Fake) ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	if f.ModelgwLoginFn != nil {
		return f.ModelgwLoginFn(ctx, instance)
	}
	return api.ModelgwLoginResponse{OK: true, Status: "pending"}, nil
}

// ModelgwLoginStatus implements app.Backend.
func (f *Fake) ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	if f.ModelgwLoginStatusFn != nil {
		return f.ModelgwLoginStatusFn(ctx, instance)
	}
	return api.ModelgwLoginResponse{OK: true, Status: "authorized"}, nil
}

// ModelgwLogout implements app.Backend.
func (f *Fake) ModelgwLogout(ctx context.Context, instance string) error {
	if f.ModelgwLogoutFn != nil {
		return f.ModelgwLogoutFn(ctx, instance)
	}
	return nil
}

// Files implements app.Backend.
func (f *Fake) Files(ctx context.Context, cwd, query string) (api.FilesResponse, error) {
	if f.FilesFn != nil {
		return f.FilesFn(ctx, cwd, query)
	}
	return api.FilesResponse{OK: true, CWD: cwd}, nil
}

// FileSearch implements app.Backend.
func (f *Fake) FileSearch(ctx context.Context, cwd, query string) (api.FileSearchResponse, error) {
	if f.FileSearchFn != nil {
		return f.FileSearchFn(ctx, cwd, query)
	}
	return api.FileSearchResponse{OK: true, CWD: cwd, Entries: []api.FileSearchEntry{}}, nil
}

// File implements app.Backend.
func (f *Fake) File(ctx context.Context, cwd, path string) (api.FileViewResponse, error) {
	if f.FileFn != nil {
		return f.FileFn(ctx, cwd, path)
	}
	return api.FileViewResponse{OK: true, Path: path}, nil
}

// SaveFile implements app.Backend.
func (f *Fake) SaveFile(ctx context.Context, cwd, path, text, revision string) (api.FileViewResponse, error) {
	if f.SaveFileFn != nil {
		return f.SaveFileFn(ctx, cwd, path, text, revision)
	}
	return api.FileViewResponse{OK: true, Path: path, Text: text, Revision: revision, Editable: true}, nil
}

// Skills implements app.Backend.
func (f *Fake) Skills(ctx context.Context, cwd string) (api.SkillsResponse, error) {
	f.Mu.Lock()
	f.SkillCalls++
	f.Mu.Unlock()
	if f.SkillsFn != nil {
		return f.SkillsFn(ctx, cwd)
	}
	return api.SkillsResponse{OK: true, CWD: cwd}, nil
}

// Cost implements app.Backend.
func (f *Fake) Cost(ctx context.Context) (api.CostResponse, error) {
	if f.CostFn != nil {
		return f.CostFn(ctx)
	}
	return api.CostResponse{OK: true}, nil
}

// CostApply implements app.Backend.
func (f *Fake) CostApply(ctx context.Context, keys []string) (api.CostResponse, error) {
	f.Mu.Lock()
	f.CostApplyCalls = append(f.CostApplyCalls, append([]string(nil), keys...))
	f.Mu.Unlock()
	if f.CostApplyFn != nil {
		return f.CostApplyFn(ctx, keys)
	}
	return api.CostResponse{OK: true}, nil
}

// Diag implements app.Backend.
func (f *Fake) Diag(ctx context.Context) (api.DiagResponse, error) {
	if f.DiagFn != nil {
		return f.DiagFn(ctx)
	}
	return api.DiagResponse{OK: true}, nil
}

// RPC implements app.Backend.
func (f *Fake) RPC(ctx context.Context, method string, params any, timeoutMs int) (json.RawMessage, error) {
	f.Mu.Lock()
	f.RPCCalls = append(f.RPCCalls, RPCCall{Method: method, Params: params, Timeout: timeoutMs})
	f.Mu.Unlock()
	if f.RPCFn != nil {
		return f.RPCFn(ctx, method, params, timeoutMs)
	}
	return json.RawMessage(`{}`), nil
}

// RPCWithModelSelection implements app.Backend. It records the top-level retry
// metadata alongside the call; RPCWithSelectionFn wins, and without it the
// call falls back to RPCFn so existing fakes keep working unchanged.
func (f *Fake) RPCWithModelSelection(ctx context.Context, method string, params any, timeoutMs int, selection *api.ModelSelection) (json.RawMessage, error) {
	recorded := selection
	if selection != nil {
		cp := *selection
		recorded = &cp
	}
	f.Mu.Lock()
	f.RPCCalls = append(f.RPCCalls, RPCCall{Method: method, Params: params, Timeout: timeoutMs, ModelSelection: recorded})
	f.Mu.Unlock()
	if f.RPCWithSelectionFn != nil {
		return f.RPCWithSelectionFn(ctx, method, params, timeoutMs, selection)
	}
	if f.RPCFn != nil {
		return f.RPCFn(ctx, method, params, timeoutMs)
	}
	return json.RawMessage(`{}`), nil
}

// Respond implements app.Backend.
func (f *Fake) Respond(ctx context.Context, id json.RawMessage, result any, rpcErr any) error {
	f.Mu.Lock()
	f.RespondCalls = append(f.RespondCalls, RespondCall{ID: id, Result: result, Err: rpcErr})
	f.Mu.Unlock()
	if f.RespondFn != nil {
		return f.RespondFn(ctx, id, result, rpcErr)
	}
	return nil
}

// UploadImage implements app.Backend.
func (f *Fake) UploadImage(ctx context.Context, name string, data []byte) (app.UploadResponse, error) {
	if f.UploadFn != nil {
		return f.UploadFn(ctx, name, data)
	}
	return app.UploadResponse{OK: true, Path: "/uploads/x.png"}, nil
}

// Image implements app.Backend.
func (f *Fake) Image(ctx context.Context, path string) ([]byte, error) {
	if f.ImageFn != nil {
		return f.ImageFn(ctx, path)
	}
	return nil, nil
}

// RemoteImage implements app.Backend.
func (f *Fake) RemoteImage(ctx context.Context, rawURL string) (app.RemoteImage, error) {
	if f.RemoteImageFn != nil {
		return f.RemoteImageFn(ctx, rawURL)
	}
	return app.RemoteImage{}, nil
}

// Md2xPreview implements app.Backend.
func (f *Fake) Md2xPreview(ctx context.Context, cwd, path, theme string) (app.Md2xPreview, error) {
	if f.Md2xPreviewFn != nil {
		return f.Md2xPreviewFn(ctx, cwd, path, theme)
	}
	return app.Md2xPreview{}, nil
}

// Open implements app.Backend.
func (f *Fake) Open(ctx context.Context, req app.OpenRequest) error {
	if f.OpenFn != nil {
		return f.OpenFn(ctx, req)
	}
	return nil
}

// SetOpenPreference implements app.Backend.
func (f *Fake) SetOpenPreference(ctx context.Context, kind, id string) (api.OpenPreferences, error) {
	if f.OpenPreferenceFn != nil {
		return f.OpenPreferenceFn(ctx, kind, id)
	}
	return api.OpenPreferences{}, nil
}

// Reveal implements app.Backend.
func (f *Fake) Reveal(ctx context.Context, path string) error {
	if f.RevealFn != nil {
		return f.RevealFn(ctx, path)
	}
	return nil
}

// OpenTerminal implements app.Backend.
func (f *Fake) OpenTerminal(ctx context.Context, cwd string) error {
	if f.TerminalFn != nil {
		return f.TerminalFn(ctx, cwd)
	}
	return nil
}

// Events implements app.Backend. Without a hook it blocks until ctx ends, so
// the page's subscription goroutine stays alive without emitting anything.
func (f *Fake) Events(ctx context.Context, onEvent func(app.Event), onStatus func(app.ConnStatus)) error {
	if f.EventsFn != nil {
		return f.EventsFn(ctx, onEvent, onStatus)
	}
	<-ctx.Done()
	return errors.New("event stream closed")
}

// LastRPC returns the last recorded call of a method.
func (f *Fake) LastRPC(method string) (RPCCall, bool) {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	for i := len(f.RPCCalls) - 1; i >= 0; i-- {
		if f.RPCCalls[i].Method == method {
			return f.RPCCalls[i], true
		}
	}
	return RPCCall{}, false
}

// RPCCount counts recorded calls of a method.
func (f *Fake) RPCCount(method string) int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	n := 0
	for _, c := range f.RPCCalls {
		if c.Method == method {
			n++
		}
	}
	return n
}

// RespondCount counts recorded approval responses.
func (f *Fake) RespondCount() int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return len(f.RespondCalls)
}

// SaveCount counts recorded settings writes.
func (f *Fake) SaveCount() int {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	return len(f.SaveSetCalls)
}

// LastSave returns the most recent settings patch.
func (f *Fake) LastSave() map[string]any {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	if len(f.SaveSetCalls) == 0 {
		return nil
	}
	return f.SaveSetCalls[len(f.SaveSetCalls)-1]
}
