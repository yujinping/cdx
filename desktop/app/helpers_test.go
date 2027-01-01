package app

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

type rpcCall struct {
	Method         string
	Params         any
	ModelSelection *api.ModelSelection
}

type respondCall struct {
	ID     json.RawMessage
	Result any
	Err    any
}

type threadActionCall struct {
	ThreadID string
	Action   string
	Body     map[string]any
}

type fsCall struct {
	Path  string
	Files bool
}

// fakeBackend implements Backend with injectable hooks and call recording.
type fakeBackend struct {
	mu sync.Mutex

	healthFn           func(context.Context) (api.Health, error)
	bootstrapFn        func(context.Context) (api.Bootstrap, error)
	pendingFn          func(context.Context) (api.PendingResponse, error)
	codexVerFn         func(context.Context) (api.CodexVersionResponse, error)
	threadsFn          func(context.Context, ThreadsQuery) (api.ThreadsResponse, error)
	searchFn           func(context.Context, string, string, int) (api.ThreadSearchResponse, error)
	usageFn            func(context.Context, string) (api.ThreadUsageResponse, error)
	changesFn          func(context.Context, string) (api.ThreadChangesResponse, error)
	actionFn           func(context.Context, string, string, map[string]any) (json.RawMessage, error)
	settingsFn         func(context.Context) (api.SettingsResponse, error)
	saveSetFn          func(context.Context, map[string]any) (api.SettingsResponse, error)
	workspacesFn       func(context.Context) (api.WorkspacesResponse, error)
	wsOpFn             func(context.Context, string, string) (api.WorkspacesResponse, error)
	gitStatusFn        func(context.Context, string) (api.GitStatusResponse, error)
	gitDiffFn          func(context.Context, GitDiffQuery) (api.GitDiffResponse, error)
	gitBranchFn        func(context.Context, string) (api.GitBranchesResponse, error)
	gitCheckFn         func(context.Context, string, string) (api.GitBranchesResponse, error)
	fsFn               func(context.Context, string, bool) (api.FSResponse, error)
	filesFn            func(context.Context, string, string) (api.FilesResponse, error)
	fileSearchFn       func(context.Context, string, string) (api.FileSearchResponse, error)
	fileFn             func(context.Context, string, string) (api.FileViewResponse, error)
	saveFileFn         func(context.Context, string, string, string, string) (api.FileViewResponse, error)
	skillsFn           func(context.Context, string) (api.SkillsResponse, error)
	costFn             func(context.Context) (api.CostResponse, error)
	costApplyFn        func(context.Context, []string) (api.CostResponse, error)
	diagFn             func(context.Context) (api.DiagResponse, error)
	rpcFn              func(context.Context, string, any, int) (json.RawMessage, error)
	rpcWithSelectionFn func(context.Context, string, any, int, *api.ModelSelection) (json.RawMessage, error)
	respondFn          func(context.Context, json.RawMessage, any, any) error
	uploadFn           func(context.Context, string, []byte) (UploadResponse, error)
	imageFn            func(context.Context, string) ([]byte, error)
	remoteImageFn      func(context.Context, string) (RemoteImage, error)
	md2xPreviewFn      func(context.Context, string, string, string) (Md2xPreview, error)
	openFn             func(context.Context, OpenRequest) error
	openPreferenceFn   func(context.Context, string, string) (api.OpenPreferences, error)
	revealFn           func(context.Context, string) error
	terminalFn         func(context.Context, string) error
	eventsFn           func(context.Context, func(Event), func(ConnStatus)) error

	rpcCalls       []rpcCall
	respondCalls   []respondCall
	actionCalls    []threadActionCall
	saveSetCalls   []map[string]any
	fsCalls        []fsCall
	gitStatusCalls []string
	gitDiffCalls   []GitDiffQuery
	gitCheckCalls  []string
	wsOpCalls      []string
	skillCalls     int
	threadsCalls   []ThreadsQuery
	searchCalls    int
	costApplyCalls [][]string
}

func (f *fakeBackend) recordRPC(method string, params any) {
	f.mu.Lock()
	f.rpcCalls = append(f.rpcCalls, rpcCall{Method: method, Params: params})
	f.mu.Unlock()
}

func (f *fakeBackend) Health(ctx context.Context) (api.Health, error) {
	if f.healthFn != nil {
		return f.healthFn(ctx)
	}
	return api.Health{OK: true}, nil
}

func (f *fakeBackend) Bootstrap(ctx context.Context) (api.Bootstrap, error) {
	if f.bootstrapFn != nil {
		return f.bootstrapFn(ctx)
	}
	return api.Bootstrap{OK: true, Version: "v1", CWD: "/work", DefaultModel: "m1"}, nil
}

func (f *fakeBackend) Pending(ctx context.Context) (api.PendingResponse, error) {
	if f.pendingFn != nil {
		return f.pendingFn(ctx)
	}
	return api.PendingResponse{OK: true}, nil
}

func (f *fakeBackend) CodexVersion(ctx context.Context) (api.CodexVersionResponse, error) {
	if f.codexVerFn != nil {
		return f.codexVerFn(ctx)
	}
	return api.CodexVersionResponse{}, nil
}

func (f *fakeBackend) Threads(ctx context.Context, q ThreadsQuery) (api.ThreadsResponse, error) {
	f.mu.Lock()
	f.threadsCalls = append(f.threadsCalls, q)
	f.mu.Unlock()
	if f.threadsFn != nil {
		return f.threadsFn(ctx, q)
	}
	return api.ThreadsResponse{OK: true}, nil
}

func (f *fakeBackend) ThreadSearch(ctx context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error) {
	f.mu.Lock()
	f.searchCalls++
	f.mu.Unlock()
	if f.searchFn != nil {
		return f.searchFn(ctx, threadID, query, limit)
	}
	return api.ThreadSearchResponse{OK: true}, nil
}

func (f *fakeBackend) ThreadUsage(ctx context.Context, threadID string) (api.ThreadUsageResponse, error) {
	if f.usageFn != nil {
		return f.usageFn(ctx, threadID)
	}
	return api.ThreadUsageResponse{OK: true}, nil
}

func (f *fakeBackend) ThreadChanges(ctx context.Context, threadID string) (api.ThreadChangesResponse, error) {
	if f.changesFn != nil {
		return f.changesFn(ctx, threadID)
	}
	return api.ThreadChangesResponse{OK: true}, nil
}

func (f *fakeBackend) ThreadAction(ctx context.Context, threadID, action string, body map[string]any) (json.RawMessage, error) {
	f.mu.Lock()
	f.actionCalls = append(f.actionCalls, threadActionCall{ThreadID: threadID, Action: action, Body: body})
	f.mu.Unlock()
	if f.actionFn != nil {
		return f.actionFn(ctx, threadID, action, body)
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeBackend) Settings(ctx context.Context) (api.SettingsResponse, error) {
	if f.settingsFn != nil {
		return f.settingsFn(ctx)
	}
	return api.SettingsResponse{OK: true}, nil
}

func (f *fakeBackend) SaveSettings(ctx context.Context, patch map[string]any) (api.SettingsResponse, error) {
	f.mu.Lock()
	cp := map[string]any{}
	for k, v := range patch {
		cp[k] = v
	}
	f.saveSetCalls = append(f.saveSetCalls, cp)
	f.mu.Unlock()
	if f.saveSetFn != nil {
		return f.saveSetFn(ctx, patch)
	}
	return api.SettingsResponse{OK: true}, nil
}

func (f *fakeBackend) Workspaces(ctx context.Context) (api.WorkspacesResponse, error) {
	if f.workspacesFn != nil {
		return f.workspacesFn(ctx)
	}
	return api.WorkspacesResponse{OK: true}, nil
}

func (f *fakeBackend) WorkspaceOp(ctx context.Context, op, path string) (api.WorkspacesResponse, error) {
	f.mu.Lock()
	f.wsOpCalls = append(f.wsOpCalls, op+"|"+path)
	f.mu.Unlock()
	if f.wsOpFn != nil {
		return f.wsOpFn(ctx, op, path)
	}
	return api.WorkspacesResponse{OK: true}, nil
}

func (f *fakeBackend) GitStatus(ctx context.Context, cwd string) (api.GitStatusResponse, error) {
	f.mu.Lock()
	f.gitStatusCalls = append(f.gitStatusCalls, cwd)
	f.mu.Unlock()
	if f.gitStatusFn != nil {
		return f.gitStatusFn(ctx, cwd)
	}
	return api.GitStatusResponse{OK: true, Repo: true, CWD: cwd}, nil
}

func (f *fakeBackend) GitDiff(ctx context.Context, q GitDiffQuery) (api.GitDiffResponse, error) {
	f.mu.Lock()
	f.gitDiffCalls = append(f.gitDiffCalls, q)
	f.mu.Unlock()
	if f.gitDiffFn != nil {
		return f.gitDiffFn(ctx, q)
	}
	return api.GitDiffResponse{OK: true, Path: q.Path, Staged: q.Staged}, nil
}

func (f *fakeBackend) GitBranches(ctx context.Context, cwd string) (api.GitBranchesResponse, error) {
	if f.gitBranchFn != nil {
		return f.gitBranchFn(ctx, cwd)
	}
	return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd}, nil
}

func (f *fakeBackend) GitCheckout(ctx context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
	f.mu.Lock()
	f.gitCheckCalls = append(f.gitCheckCalls, branch)
	f.mu.Unlock()
	if f.gitCheckFn != nil {
		return f.gitCheckFn(ctx, cwd, branch)
	}
	return api.GitBranchesResponse{OK: true, Repo: true, CWD: cwd, Branch: branch}, nil
}

func (f *fakeBackend) FS(ctx context.Context, path string, files bool) (api.FSResponse, error) {
	f.mu.Lock()
	f.fsCalls = append(f.fsCalls, fsCall{Path: path, Files: files})
	f.mu.Unlock()
	if f.fsFn != nil {
		return f.fsFn(ctx, path, files)
	}
	return api.FSResponse{OK: true, Path: path}, nil
}

func (f *fakeBackend) ModelgwLogin(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return api.ModelgwLoginResponse{OK: true, Status: "pending"}, nil
}

func (f *fakeBackend) ModelgwLoginStatus(ctx context.Context, instance string) (api.ModelgwLoginResponse, error) {
	return api.ModelgwLoginResponse{OK: true, Status: "authorized"}, nil
}

func (f *fakeBackend) ModelgwLogout(ctx context.Context, instance string) error { return nil }

func (f *fakeBackend) Files(ctx context.Context, cwd, query string) (api.FilesResponse, error) {
	if f.filesFn != nil {
		return f.filesFn(ctx, cwd, query)
	}
	return api.FilesResponse{OK: true, CWD: cwd}, nil
}

func (f *fakeBackend) FileSearch(ctx context.Context, cwd, query string) (api.FileSearchResponse, error) {
	if f.fileSearchFn != nil {
		return f.fileSearchFn(ctx, cwd, query)
	}
	return api.FileSearchResponse{OK: true, CWD: cwd, Entries: []api.FileSearchEntry{}}, nil
}

func (f *fakeBackend) File(ctx context.Context, cwd, path string) (api.FileViewResponse, error) {
	if f.fileFn != nil {
		return f.fileFn(ctx, cwd, path)
	}
	return api.FileViewResponse{OK: true, Path: path}, nil
}

func (f *fakeBackend) SaveFile(ctx context.Context, cwd, path, text, revision string) (api.FileViewResponse, error) {
	if f.saveFileFn != nil {
		return f.saveFileFn(ctx, cwd, path, text, revision)
	}
	return api.FileViewResponse{OK: true, Path: path, Text: text, Revision: revision, Editable: true}, nil
}

func (f *fakeBackend) Skills(ctx context.Context, cwd string) (api.SkillsResponse, error) {
	f.mu.Lock()
	f.skillCalls++
	f.mu.Unlock()
	if f.skillsFn != nil {
		return f.skillsFn(ctx, cwd)
	}
	return api.SkillsResponse{OK: true, CWD: cwd}, nil
}

func (f *fakeBackend) Cost(ctx context.Context) (api.CostResponse, error) {
	if f.costFn != nil {
		return f.costFn(ctx)
	}
	return api.CostResponse{OK: true}, nil
}

func (f *fakeBackend) CostApply(ctx context.Context, keys []string) (api.CostResponse, error) {
	f.mu.Lock()
	f.costApplyCalls = append(f.costApplyCalls, keys)
	f.mu.Unlock()
	if f.costApplyFn != nil {
		return f.costApplyFn(ctx, keys)
	}
	return api.CostResponse{OK: true}, nil
}

func (f *fakeBackend) Diag(ctx context.Context) (api.DiagResponse, error) {
	if f.diagFn != nil {
		return f.diagFn(ctx)
	}
	return api.DiagResponse{OK: true}, nil
}

func (f *fakeBackend) RPC(ctx context.Context, method string, params any, timeoutMs int) (json.RawMessage, error) {
	f.recordRPC(method, params)
	if f.rpcFn != nil {
		return f.rpcFn(ctx, method, params, timeoutMs)
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeBackend) RPCWithModelSelection(ctx context.Context, method string, params any, timeoutMs int, selection *api.ModelSelection) (json.RawMessage, error) {
	f.mu.Lock()
	f.rpcCalls = append(f.rpcCalls, rpcCall{Method: method, Params: params, ModelSelection: selection})
	f.mu.Unlock()
	if f.rpcWithSelectionFn != nil {
		return f.rpcWithSelectionFn(ctx, method, params, timeoutMs, selection)
	}
	if f.rpcFn != nil {
		return f.rpcFn(ctx, method, params, timeoutMs)
	}
	return json.RawMessage(`{}`), nil
}

func (f *fakeBackend) Respond(ctx context.Context, id json.RawMessage, result any, rpcErr any) error {
	f.mu.Lock()
	f.respondCalls = append(f.respondCalls, respondCall{ID: id, Result: result, Err: rpcErr})
	f.mu.Unlock()
	if f.respondFn != nil {
		return f.respondFn(ctx, id, result, rpcErr)
	}
	return nil
}

func (f *fakeBackend) UploadImage(ctx context.Context, name string, data []byte) (UploadResponse, error) {
	if f.uploadFn != nil {
		return f.uploadFn(ctx, name, data)
	}
	return UploadResponse{OK: true, Path: "/uploads/x.png"}, nil
}

func (f *fakeBackend) Image(ctx context.Context, path string) ([]byte, error) {
	if f.imageFn != nil {
		return f.imageFn(ctx, path)
	}
	return nil, nil
}

func (f *fakeBackend) RemoteImage(ctx context.Context, rawURL string) (RemoteImage, error) {
	if f.remoteImageFn != nil {
		return f.remoteImageFn(ctx, rawURL)
	}
	return RemoteImage{}, nil
}

func (f *fakeBackend) Md2xPreview(ctx context.Context, cwd, path, theme string) (Md2xPreview, error) {
	if f.md2xPreviewFn != nil {
		return f.md2xPreviewFn(ctx, cwd, path, theme)
	}
	return Md2xPreview{}, nil
}

func (f *fakeBackend) Open(ctx context.Context, req OpenRequest) error {
	if f.openFn != nil {
		return f.openFn(ctx, req)
	}
	return nil
}

func (f *fakeBackend) SetOpenPreference(ctx context.Context, kind, id string) (api.OpenPreferences, error) {
	if f.openPreferenceFn != nil {
		return f.openPreferenceFn(ctx, kind, id)
	}
	return api.OpenPreferences{}, nil
}

func (f *fakeBackend) Reveal(ctx context.Context, path string) error {
	if f.revealFn != nil {
		return f.revealFn(ctx, path)
	}
	return nil
}

func (f *fakeBackend) OpenTerminal(ctx context.Context, cwd string) error {
	if f.terminalFn != nil {
		return f.terminalFn(ctx, cwd)
	}
	return nil
}

func (f *fakeBackend) Events(ctx context.Context, onEvent func(Event), onStatus func(ConnStatus)) error {
	if f.eventsFn != nil {
		return f.eventsFn(ctx, onEvent, onStatus)
	}
	return errors.New("not implemented")
}

func (f *fakeBackend) lastRPC(method string) (rpcCall, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.rpcCalls) - 1; i >= 0; i-- {
		if f.rpcCalls[i].Method == method {
			return f.rpcCalls[i], true
		}
	}
	return rpcCall{}, false
}

func (f *fakeBackend) rpcCount(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.rpcCalls {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (f *fakeBackend) respondCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.respondCalls)
}

// testState builds a State with a fake backend, an in-memory local config and
// an open thread "t1" so event tests can start immediately.
func testState() (*State, *fakeBackend) {
	b := &fakeBackend{}
	s := New(b, nil)
	s.CurrentID = "t1"
	s.Current = &Conversation{ThreadID: "t1", Title: "测试会话", Cwd: "/work"}
	s.Threads = []ThreadRow{{ID: "t1", Name: "测试会话", Cwd: "/work"}}
	s.WorkDir = "/work"
	s.Permission = "workspace-write"
	return s, b
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func params(m map[string]any) json.RawMessage { return mustJSON(m) }

func apiPending(id int, method, tid string) api.PendingRequest {
	raw, _ := json.Marshal(id)
	return api.PendingRequest{
		ID:       raw,
		Method:   method,
		Params:   json.RawMessage(`{}`),
		ThreadID: tid,
	}
}

func strPtr(s string) *string { return &s }

func newTestState(t *testing.T, b Backend) *State {
	t.Helper()
	if b == nil {
		b = &fakeBackend{}
	}
	return New(b, platform.DefaultLocalConfig())
}

func newLocalState(t *testing.T, b Backend) (*State, *platform.LocalConfig) {
	t.Helper()
	if b == nil {
		b = &fakeBackend{}
	}
	cfg := platform.LoadLocalConfig(filepath.Join(t.TempDir(), "config.json"))
	return New(b, cfg), cfg
}

var errTest = errors.New("测试错误")
