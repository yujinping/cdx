package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedRPC struct {
	method string
	params map[string]any
}

type rpcRecorder struct {
	mu    sync.Mutex
	calls []recordedRPC
	reply func(method string, params map[string]any) (any, error)
}

func (r *rpcRecorder) record(t *testing.T, method string, params any) map[string]any {
	t.Helper()
	m := map[string]any{}
	switch p := params.(type) {
	case nil:
	case json.RawMessage:
		if len(p) > 0 {
			if err := json.Unmarshal(p, &m); err != nil {
				t.Fatalf("decode %s params %s: %v", method, p, err)
			}
		}
	case map[string]any:
		for key, value := range p {
			m[key] = value
		}
	default:
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatalf("marshal %s params: %v", method, err)
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("decode %s params %s: %v", method, raw, err)
		}
	}
	r.mu.Lock()
	r.calls = append(r.calls, recordedRPC{method: method, params: m})
	r.mu.Unlock()
	return m
}

func (r *rpcRecorder) methods() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.calls))
	for _, call := range r.calls {
		out = append(out, call.method)
	}
	return out
}

func (r *rpcRecorder) callsTo(method string) []recordedRPC {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []recordedRPC{}
	for _, call := range r.calls {
		if call.method == method {
			out = append(out, call)
		}
	}
	return out
}

func newRPCRecorderKernel(t *testing.T, reply func(method string, params map[string]any) (any, error)) (*Kernel, *rpcRecorder) {
	t.Helper()
	rec := &rpcRecorder{reply: reply}
	k := New(Config{StateDir: t.TempDir(), CWD: t.TempDir()})
	k.SetRPCCall(func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
		p := rec.record(t, method, params)
		res, err := rec.reply(method, p)
		if err != nil {
			return nil, err
		}
		raw, merr := json.Marshal(res)
		if merr != nil {
			t.Fatalf("marshal %s response: %v", method, merr)
		}
		return raw, nil
	})
	return k, rec
}

func assertJSONEqual(t *testing.T, label string, got json.RawMessage, want string) {
	t.Helper()
	var gotVal, wantVal any
	if err := json.Unmarshal(got, &gotVal); err != nil {
		t.Fatalf("%s: decode got %s: %v", label, got, err)
	}
	if err := json.Unmarshal([]byte(want), &wantVal); err != nil {
		t.Fatalf("%s: decode want %s: %v", label, want, err)
	}
	if !reflect.DeepEqual(gotVal, wantVal) {
		t.Fatalf("%s = %s, want %s", label, got, want)
	}
}

func assertParamsEqual(t *testing.T, label string, got map[string]any, want map[string]any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s = %#v, want %#v", label, got, want)
	}
}

func assertNoSelectionLeak(t *testing.T, label string, params map[string]any) {
	t.Helper()
	if _, has := params["modelProvider"]; has {
		t.Fatalf("%s leaked modelProvider: %#v", label, params)
	}
	if _, has := params["modelSelection"]; has {
		t.Fatalf("%s leaked modelSelection: %#v", label, params)
	}
}

func TestRPCWithSelectionResumesAndRetriesTurn(t *testing.T) {
	turnAttempts := 0
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "turn/start":
			turnAttempts++
			if turnAttempts == 1 {
				return nil, errors.New("thread not found: t1")
			}
			return map[string]any{"turn": map[string]any{"id": "turn-2"}}, nil
		case "thread/resume":
			return map[string]any{
				"thread":        map[string]any{"id": "t1"},
				"model":         "m-b",
				"modelProvider": "provider-b",
			}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	params := json.RawMessage(`{"threadId":"t1","model":"m-b","input":[{"type":"text","text":"hi"}]}`)
	selection := &ModelSelection{Provider: "provider-b", Model: "m-b"}

	raw, err := k.RPCWithModelSelection(context.Background(), "turn/start", params, time.Second, selection)
	if err != nil {
		t.Fatalf("RPCWithModelSelection: %v", err)
	}
	assertJSONEqual(t, "retry response", raw, `{"turn":{"id":"turn-2"}}`)

	wantMethods := []string{"turn/start", "thread/resume", "turn/start"}
	if got := calls.methods(); !reflect.DeepEqual(got, wantMethods) {
		t.Fatalf("method order = %v, want %v", got, wantMethods)
	}
	resumes := calls.callsTo("thread/resume")
	if len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	assertParamsEqual(t, "resume params", resumes[0].params, map[string]any{
		"threadId":      "t1",
		"model":         "m-b",
		"modelProvider": "provider-b",
	})
	turns := calls.callsTo("turn/start")
	if len(turns) != 2 {
		t.Fatalf("turn/start calls = %d, want 2", len(turns))
	}
	originalTurn := map[string]any{
		"threadId": "t1",
		"model":    "m-b",
		"input":    []any{map[string]any{"type": "text", "text": "hi"}},
	}
	for i, call := range turns {
		assertNoSelectionLeak(t, fmt.Sprintf("turn/start #%d", i+1), call.params)
		assertParamsEqual(t, fmt.Sprintf("turn/start #%d params", i+1), call.params, originalTurn)
	}
	if selection.Provider != "provider-b" || selection.Model != "m-b" {
		t.Fatalf("selection mutated: %+v", *selection)
	}
}

func TestRPCWithSelectionStopsWhenResumeProviderDiffers(t *testing.T) {
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "turn/start":
			return nil, errors.New("thread not found: t1")
		case "thread/resume":
			return map[string]any{
				"thread":        map[string]any{"id": "t1"},
				"model":         "m-b",
				"modelProvider": "provider-a",
			}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	selection := &ModelSelection{Provider: "provider-b", Model: "m-b"}
	_, err := k.RPCWithModelSelection(context.Background(), "turn/start", json.RawMessage(`{"threadId":"t1","model":"m-b"}`), time.Second, selection)
	if err == nil {
		t.Fatal("expected provider mismatch error")
	}
	if !strings.Contains(err.Error(), "provider-b") || !strings.Contains(err.Error(), "provider-a") {
		t.Fatalf("error must carry both providers: %v", err)
	}
	if turns := calls.callsTo("turn/start"); len(turns) != 1 {
		t.Fatalf("turn/start calls = %d, want 1 (no retry): %v", len(turns), calls.methods())
	}
	if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	if selection.Provider != "provider-b" || selection.Model != "m-b" {
		t.Fatalf("selection mutated: %+v", *selection)
	}
}

func TestRPCWithSelectionStopsWhenResumeOmitsProvider(t *testing.T) {
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "turn/start":
			return nil, errors.New("thread not found: t1")
		case "thread/resume":
			return map[string]any{
				"thread": map[string]any{"id": "t1"},
				"model":  "m-b",
			}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	selection := &ModelSelection{Provider: "provider-b", Model: "m-b"}
	_, err := k.RPCWithModelSelection(context.Background(), "turn/start", json.RawMessage(`{"threadId":"t1","model":"m-b"}`), time.Second, selection)
	if err == nil {
		t.Fatal("expected missing provider error")
	}
	if !strings.Contains(err.Error(), "provider-b") || !strings.Contains(err.Error(), "modelProvider") {
		t.Fatalf("error must name requested provider and modelProvider: %v", err)
	}
	if turns := calls.callsTo("turn/start"); len(turns) != 1 {
		t.Fatalf("turn/start calls = %d, want 1 (no retry): %v", len(turns), calls.methods())
	}
	if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	if selection.Provider != "provider-b" || selection.Model != "m-b" {
		t.Fatalf("selection mutated: %+v", *selection)
	}
}

func TestRPCWithoutSelectionKeepsThreadIDOnlyResume(t *testing.T) {
	turnAttempts := 0
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "turn/start":
			turnAttempts++
			if turnAttempts == 1 {
				return nil, errors.New("thread not found: t1")
			}
			return map[string]any{"turn": map[string]any{"id": "turn-2"}}, nil
		case "thread/resume":
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "m-b"}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	params := json.RawMessage(`{"threadId":"t1","model":"m-b"}`)

	raw, err := k.RPC(context.Background(), "turn/start", params, time.Second)
	if err != nil {
		t.Fatalf("RPC: %v", err)
	}
	assertJSONEqual(t, "retry response", raw, `{"turn":{"id":"turn-2"}}`)
	wantMethods := []string{"turn/start", "thread/resume", "turn/start"}
	if got := calls.methods(); !reflect.DeepEqual(got, wantMethods) {
		t.Fatalf("method order = %v, want %v", got, wantMethods)
	}
	resumes := calls.callsTo("thread/resume")
	if len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	assertParamsEqual(t, "resume params", resumes[0].params, map[string]any{"threadId": "t1"})
	for i, call := range calls.callsTo("turn/start") {
		assertNoSelectionLeak(t, fmt.Sprintf("turn/start #%d", i+1), call.params)
		assertParamsEqual(t, fmt.Sprintf("turn/start #%d params", i+1), call.params, map[string]any{
			"threadId": "t1",
			"model":    "m-b",
		})
	}
}

func TestRPCWithIncompleteSelectionKeepsThreadIDOnlyResume(t *testing.T) {
	turnAttempts := 0
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "turn/start":
			turnAttempts++
			if turnAttempts == 1 {
				return nil, errors.New("thread not found: t1")
			}
			return map[string]any{"turn": map[string]any{"id": "turn-2"}}, nil
		case "thread/resume":
			return map[string]any{"thread": map[string]any{"id": "t1"}}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	// Missing provider: incomplete selection must not send a half pair.
	selection := &ModelSelection{Model: "m-b"}
	raw, err := k.RPCWithModelSelection(context.Background(), "turn/start", json.RawMessage(`{"threadId":"t1","model":"m-b"}`), time.Second, selection)
	if err != nil {
		t.Fatalf("RPCWithModelSelection: %v", err)
	}
	assertJSONEqual(t, "retry response", raw, `{"turn":{"id":"turn-2"}}`)
	resumes := calls.callsTo("thread/resume")
	if len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	assertParamsEqual(t, "resume params", resumes[0].params, map[string]any{"threadId": "t1"})
	if selection.Provider != "" || selection.Model != "m-b" {
		t.Fatalf("selection mutated: %+v", *selection)
	}
}

func TestRPCValidatesStandaloneExplicitResume(t *testing.T) {
	resumeParams := json.RawMessage(`{"threadId":"t1","model":"m-b","modelProvider":"provider-b"}`)

	t.Run("matching provider returns response unchanged", func(t *testing.T) {
		resp := `{"thread":{"id":"t1"},"model":"m-b","modelProvider":"provider-b","cwd":"/repo"}`
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{
				"thread":        map[string]any{"id": "t1"},
				"model":         "m-b",
				"modelProvider": "provider-b",
				"cwd":           "/repo",
			}, nil
		})
		raw, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, nil)
		if err != nil {
			t.Fatalf("thread/resume: %v", err)
		}
		assertJSONEqual(t, "resume response", raw, resp)
		if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
		assertParamsEqual(t, "resume params", calls.callsTo("thread/resume")[0].params, map[string]any{
			"threadId":      "t1",
			"model":         "m-b",
			"modelProvider": "provider-b",
		})
	})

	t.Run("different provider errors with both values", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{
				"thread":        map[string]any{"id": "t1"},
				"modelProvider": "provider-a",
			}, nil
		})
		_, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, nil)
		if err == nil {
			t.Fatal("expected provider mismatch error")
		}
		if !strings.Contains(err.Error(), "provider-b") || !strings.Contains(err.Error(), "provider-a") {
			t.Fatalf("error must carry both providers: %v", err)
		}
		if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
	})

	t.Run("missing provider errors", func(t *testing.T) {
		k, _ := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "m-b"}, nil
		})
		_, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, nil)
		if err == nil {
			t.Fatal("expected missing provider error")
		}
		if !strings.Contains(err.Error(), "provider-b") || !strings.Contains(err.Error(), "modelProvider") {
			t.Fatalf("error must name requested provider and modelProvider: %v", err)
		}
	})

	t.Run("request without provider skips validation", func(t *testing.T) {
		resp := `{"thread":{"id":"t1"},"model":"m-b"}`
		k, _ := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "m-b"}, nil
		})
		raw, err := k.RPCWithModelSelection(context.Background(), "thread/resume", json.RawMessage(`{"threadId":"t1"}`), time.Second, nil)
		if err != nil {
			t.Fatalf("thread/resume: %v", err)
		}
		assertJSONEqual(t, "resume response", raw, resp)
	})
}

func writeThreadModelConfigFixture(t *testing.T) (string, ModelSelection) {
	t.Helper()
	dir := t.TempDir()
	baseCatalog := writeModelCatalogFixture(t, dir, "base-catalog.json",
		catalogEntry("base-a", "Base A", "base a", "low", []string{"low"}, "list"),
	)
	wbCatalog := writeModelCatalogFixture(t, dir, "wb2api-catalog.json",
		catalogEntry("wb-a", "WorkBuddy A", "wb a", "low", []string{"low"}, "list"),
		catalogEntry("wb-b", "WorkBuddy B", "wb b", "medium", []string{"medium"}, "list"),
	)
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "base-a"
model_provider = "bailian"
model_catalog_json = %q
model_reasoning_effort = "high"
approval_policy = "never"

[hooks]
on_start = "base-hook"

[mcp_servers.base]
command = "base-mcp"

[model_providers.bailian]
name = "Bailian"
base_url = "https://bailian.invalid/v1"
env_key = "BAILIAN_KEY"
experimental_bearer_token = "base-secret"
`, baseCatalog))
	writeModelTestFile(t, dir, "wb2api.config.toml", fmt.Sprintf(`model = "wb-a"
model_provider = "wb2api"
model_catalog_json = %q
model_reasoning_effort = "medium"
sandbox_mode = "danger-full-access"

[hooks]
on_start = "wb-hook"

[mcp_servers.wb]
command = "wb-mcp"

[model_providers.wb2api]
name = "WorkBuddy"
base_url = "https://wb.invalid/v1"
env_key = "WB_KEY"
experimental_bearer_token = "wb-secret"

[model_providers.extra]
name = "Extra"
base_url = "https://extra.invalid/v1"
`, wbCatalog))
	return dir, ModelSelection{Source: "wb2api", Provider: "wb2api", Model: "wb-b"}
}

func threadModelConfigWantLayer(dir string) map[string]any {
	return map[string]any{
		"model":                  "wb-b",
		"model_provider":         "wb2api",
		"model_catalog_json":     filepath.Join(dir, "wb2api-catalog.json"),
		"model_reasoning_effort": "medium",
		"model_providers": map[string]any{
			"wb2api": map[string]any{
				"name":                      "WorkBuddy",
				"base_url":                  "https://wb.invalid/v1",
				"env_key":                   "WB_KEY",
				"experimental_bearer_token": "wb-secret",
			},
		},
	}
}

func assertNoSourceMetadataLeak(t *testing.T, label string, params map[string]any) {
	t.Helper()
	for _, key := range []string{"source", "modelSelection", "modelSource"} {
		if _, has := params[key]; has {
			t.Fatalf("%s leaked %s: %#v", label, key, params)
		}
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("%s marshal: %v", label, err)
	}
	text := string(raw)
	for _, forbidden := range []string{"wb-hook", "wb-mcp", "base-hook", "base-mcp"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("%s leaked non-model profile setting %q: %s", label, forbidden, text)
		}
	}
}

func TestThreadModelConfigStartAndResumeInjectSameLayer(t *testing.T) {
	dir, selection := writeThreadModelConfigFixture(t)
	wantLayer := threadModelConfigWantLayer(dir)
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "thread/start":
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
		case "thread/resume":
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
		default:
			return nil, fmt.Errorf("unexpected method %s", method)
		}
	})
	k.cfg.ModelConfigDir = dir

	startParams := json.RawMessage(`{"cwd":"/tmp"}`)
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", startParams, time.Second, &selection); err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	resumeParams := json.RawMessage(`{"threadId":"t1","model":"old","modelProvider":"old-provider"}`)
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, &selection); err != nil {
		t.Fatalf("thread/resume: %v", err)
	}

	starts := calls.callsTo("thread/start")
	if len(starts) != 1 {
		t.Fatalf("thread/start calls = %d, want 1", len(starts))
	}
	resumes := calls.callsTo("thread/resume")
	if len(resumes) != 1 {
		t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
	}
	for label, call := range map[string]map[string]any{"thread/start": starts[0].params, "thread/resume": resumes[0].params} {
		assertNoSourceMetadataLeak(t, label, call)
		if call["model"] != "wb-b" || call["modelProvider"] != "wb2api" {
			t.Fatalf("%s top-level model/provider = %v/%v, want wb-b/wb2api", label, call["model"], call["modelProvider"])
		}
		config, ok := call["config"].(map[string]any)
		if !ok {
			t.Fatalf("%s config = %#v, want object", label, call["config"])
		}
		assertParamsEqual(t, label+" config", config, wantLayer)
		if _, has := call["experimental_bearer_token"]; has {
			t.Fatalf("%s leaked provider credentials at top level: %#v", label, call)
		}
	}
	if starts[0].params["cwd"] != "/tmp" {
		t.Fatalf("thread/start lost cwd: %#v", starts[0].params)
	}
	if resumes[0].params["threadId"] != "t1" {
		t.Fatalf("thread/resume lost threadId: %#v", resumes[0].params)
	}
	if selection.Source != "wb2api" || selection.Provider != "wb2api" || selection.Model != "wb-b" {
		t.Fatalf("selection mutated: %+v", selection)
	}
}

func TestThreadModelConfigMergesCallerConfig(t *testing.T) {
	dir, selection := writeThreadModelConfigFixture(t)
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		return map[string]any{"thread": map[string]any{"id": "t1"}, "modelProvider": "wb2api"}, nil
	})
	k.cfg.ModelConfigDir = dir

	params := json.RawMessage(`{
		"cwd": "/tmp",
		"model": "old",
		"modelProvider": "old-provider",
		"config": {
			"sandbox_mode": "workspace-write",
			"model": "old",
			"model_providers": {
				"other": {"name": "Other", "env_key": "OTHER_KEY"},
				"wb2api": {"name": "Stale", "base_url": "https://stale.invalid/v1"}
			}
		}
	}`)
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", params, time.Second, &selection); err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	callsList := calls.callsTo("thread/start")
	if len(callsList) != 1 {
		t.Fatalf("thread/start calls = %d, want 1", len(callsList))
	}
	got := callsList[0].params
	assertNoSourceMetadataLeak(t, "thread/start", got)
	config, ok := got["config"].(map[string]any)
	if !ok {
		t.Fatalf("config = %#v", got["config"])
	}
	if config["sandbox_mode"] != "workspace-write" {
		t.Fatalf("caller config key lost: %#v", config)
	}
	if config["model"] != "wb-b" || config["model_provider"] != "wb2api" || config["model_catalog_json"] != filepath.Join(dir, "wb2api-catalog.json") {
		t.Fatalf("model keys not overridden: %#v", config)
	}
	providers, ok := config["model_providers"].(map[string]any)
	if !ok {
		t.Fatalf("model_providers = %#v", config["model_providers"])
	}
	if _, has := providers["other"]; !has {
		t.Fatalf("caller provider lost: %#v", providers)
	}
	assertParamsEqual(t, "selected provider", providers["wb2api"].(map[string]any), map[string]any{
		"name":                      "WorkBuddy",
		"base_url":                  "https://wb.invalid/v1",
		"env_key":                   "WB_KEY",
		"experimental_bearer_token": "wb-secret",
	})
	if len(providers) != 2 {
		t.Fatalf("model_providers = %#v, want caller other plus selected provider only", providers)
	}
}

func TestThreadModelConfigKeepsLegacyCallsUnchanged(t *testing.T) {
	dir, _ := writeThreadModelConfigFixture(t)
	t.Run("start without selection", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}}, nil
		})
		k.cfg.ModelConfigDir = dir
		params := json.RawMessage(`{"cwd":"/tmp","model":"base-a","modelProvider":"bailian"}`)
		if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", params, time.Second, nil); err != nil {
			t.Fatalf("thread/start: %v", err)
		}
		assertParamsEqual(t, "thread/start params", calls.callsTo("thread/start")[0].params, map[string]any{
			"cwd":           "/tmp",
			"model":         "base-a",
			"modelProvider": "bailian",
		})
	})
	t.Run("start with source-less selection", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}}, nil
		})
		k.cfg.ModelConfigDir = dir
		selection := &ModelSelection{Provider: "bailian", Model: "base-a"}
		params := json.RawMessage(`{"cwd":"/tmp","model":"base-a","modelProvider":"bailian"}`)
		if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", params, time.Second, selection); err != nil {
			t.Fatalf("thread/start: %v", err)
		}
		assertParamsEqual(t, "thread/start params", calls.callsTo("thread/start")[0].params, map[string]any{
			"cwd":           "/tmp",
			"model":         "base-a",
			"modelProvider": "bailian",
		})
	})
	t.Run("resume with source-less selection", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "modelProvider": "bailian"}, nil
		})
		k.cfg.ModelConfigDir = dir
		selection := &ModelSelection{Provider: "bailian", Model: "base-a"}
		params := json.RawMessage(`{"threadId":"t1","model":"base-a","modelProvider":"bailian"}`)
		if _, err := k.RPCWithModelSelection(context.Background(), "thread/resume", params, time.Second, selection); err != nil {
			t.Fatalf("thread/resume: %v", err)
		}
		assertParamsEqual(t, "thread/resume params", calls.callsTo("thread/resume")[0].params, map[string]any{
			"threadId":      "t1",
			"model":         "base-a",
			"modelProvider": "bailian",
		})
	})
}

func TestThreadModelConfigBaseSourceInjectsBaseLayer(t *testing.T) {
	dir, _ := writeThreadModelConfigFixture(t)
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		return map[string]any{"thread": map[string]any{"id": "t1"}, "modelProvider": "bailian"}, nil
	})
	k.cfg.ModelConfigDir = dir
	selection := &ModelSelection{Source: "base", Provider: "bailian", Model: "base-a"}
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/start", json.RawMessage(`{"cwd":"/tmp"}`), time.Second, selection); err != nil {
		t.Fatalf("thread/start: %v", err)
	}
	got := calls.callsTo("thread/start")[0].params
	assertNoSourceMetadataLeak(t, "thread/start", got)
	assertParamsEqual(t, "base config", got["config"].(map[string]any), map[string]any{
		"model":                  "base-a",
		"model_provider":         "bailian",
		"model_catalog_json":     filepath.Join(dir, "base-catalog.json"),
		"model_reasoning_effort": "high",
		"model_providers": map[string]any{
			"bailian": map[string]any{
				"name":                      "Bailian",
				"base_url":                  "https://bailian.invalid/v1",
				"env_key":                   "BAILIAN_KEY",
				"experimental_bearer_token": "base-secret",
			},
		},
	})
}

func TestThreadModelConfigTurnStartDoesNotInjectButRetryResumeDoes(t *testing.T) {
	dir, selection := writeThreadModelConfigFixture(t)
	wantLayer := threadModelConfigWantLayer(dir)
	turnParams := json.RawMessage(`{"threadId":"t1","model":"wb-b","input":[{"type":"text","text":"hi"}]}`)

	t.Run("retries once with model layer", func(t *testing.T) {
		turnAttempts := 0
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "turn/start":
				turnAttempts++
				if turnAttempts == 1 {
					return nil, errors.New("thread not found: t1")
				}
				return map[string]any{"turn": map[string]any{"id": "turn-2"}}, nil
			case "thread/resume":
				return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
			default:
				return nil, fmt.Errorf("unexpected method %s", method)
			}
		})
		k.cfg.ModelConfigDir = dir
		raw, err := k.RPCWithModelSelection(context.Background(), "turn/start", turnParams, time.Second, &selection)
		if err != nil {
			t.Fatalf("turn/start: %v", err)
		}
		assertJSONEqual(t, "retry response", raw, `{"turn":{"id":"turn-2"}}`)
		wantMethods := []string{"turn/start", "thread/resume", "turn/start"}
		if got := calls.methods(); !reflect.DeepEqual(got, wantMethods) {
			t.Fatalf("method order = %v, want %v", got, wantMethods)
		}
		resumes := calls.callsTo("thread/resume")
		if len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
		assertNoSourceMetadataLeak(t, "thread/resume", resumes[0].params)
		assertParamsEqual(t, "thread/resume params", resumes[0].params, map[string]any{
			"threadId":      "t1",
			"model":         "wb-b",
			"modelProvider": "wb2api",
			"config":        wantLayer,
		})
		for i, call := range calls.callsTo("turn/start") {
			assertNoSourceMetadataLeak(t, fmt.Sprintf("turn/start #%d", i+1), call.params)
			if _, has := call.params["config"]; has {
				t.Fatalf("turn/start #%d must not include config: %#v", i+1, call.params)
			}
			assertParamsEqual(t, fmt.Sprintf("turn/start #%d params", i+1), call.params, map[string]any{
				"threadId": "t1",
				"model":    "wb-b",
				"input":    []any{map[string]any{"type": "text", "text": "hi"}},
			})
		}
	})

	t.Run("retries at most once", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "turn/start":
				return nil, errors.New("thread not found: t1")
			case "thread/resume":
				return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
			default:
				return nil, fmt.Errorf("unexpected method %s", method)
			}
		})
		k.cfg.ModelConfigDir = dir
		if _, err := k.RPCWithModelSelection(context.Background(), "turn/start", turnParams, time.Second, &selection); err == nil {
			t.Fatal("expected retry turn error")
		}
		wantMethods := []string{"turn/start", "thread/resume", "turn/start"}
		if got := calls.methods(); !reflect.DeepEqual(got, wantMethods) {
			t.Fatalf("method order = %v, want %v", got, wantMethods)
		}
	})

	t.Run("resume failure stops before retry", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "turn/start":
				return nil, errors.New("thread not found: t1")
			case "thread/resume":
				return nil, errors.New("resume failed")
			default:
				return nil, fmt.Errorf("unexpected method %s", method)
			}
		})
		k.cfg.ModelConfigDir = dir
		if _, err := k.RPCWithModelSelection(context.Background(), "turn/start", turnParams, time.Second, &selection); err == nil {
			t.Fatal("expected resume failure")
		}
		if turns := calls.callsTo("turn/start"); len(turns) != 1 {
			t.Fatalf("turn/start calls = %d, want 1 (no retry)", len(turns))
		}
		if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
		assertParamsEqual(t, "thread/resume params", calls.callsTo("thread/resume")[0].params, map[string]any{
			"threadId":      "t1",
			"model":         "wb-b",
			"modelProvider": "wb2api",
			"config":        wantLayer,
		})
	})

	t.Run("resume provider mismatch stops before retry", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "turn/start":
				return nil, errors.New("thread not found: t1")
			case "thread/resume":
				return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "other-provider"}, nil
			default:
				return nil, fmt.Errorf("unexpected method %s", method)
			}
		})
		k.cfg.ModelConfigDir = dir
		_, err := k.RPCWithModelSelection(context.Background(), "turn/start", turnParams, time.Second, &selection)
		if err == nil {
			t.Fatal("expected provider mismatch error")
		}
		if !strings.Contains(err.Error(), "wb2api") || !strings.Contains(err.Error(), "other-provider") {
			t.Fatalf("error must carry both providers: %v", err)
		}
		if turns := calls.callsTo("turn/start"); len(turns) != 1 {
			t.Fatalf("turn/start calls = %d, want 1 (no retry)", len(turns))
		}
	})
}

func TestThreadModelConfigRejectsInvalidSelectionsBeforeRPC(t *testing.T) {
	dir, valid := writeThreadModelConfigFixture(t)
	brokenCatalog := filepath.Join(dir, "missing-catalog.json")
	writeModelTestFile(t, dir, "broken.config.toml", fmt.Sprintf(`model = "broken-a"
model_provider = "broken"
model_catalog_json = %q

[model_providers.broken]
name = "Broken"
base_url = "https://broken.invalid/v1"
`, brokenCatalog))

	cases := []struct {
		name      string
		selection *ModelSelection
	}{
		{"unknown source", &ModelSelection{Source: "ghost", Provider: "wb2api", Model: "wb-b"}},
		{"provider mismatch", &ModelSelection{Source: "wb2api", Provider: "bailian", Model: "wb-b"}},
		{"model outside source catalog", &ModelSelection{Source: "wb2api", Provider: "wb2api", Model: "ghost-model"}},
		{"disabled source", &ModelSelection{Source: "broken", Provider: "broken", Model: "broken-a"}},
	}
	for _, tc := range cases {
		for _, method := range []string{"thread/start", "thread/resume", "turn/start"} {
			t.Run(tc.name+"/"+method, func(t *testing.T) {
				k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
					return map[string]any{"thread": map[string]any{"id": "t1"}}, nil
				})
				k.cfg.ModelConfigDir = dir
				params := json.RawMessage(`{"threadId":"t1","cwd":"/tmp"}`)
				_, err := k.RPCWithModelSelection(context.Background(), method, params, time.Second, tc.selection)
				if err == nil {
					t.Fatalf("%s with %s: expected error", method, tc.name)
				}
				if got := calls.methods(); len(got) != 0 {
					t.Fatalf("%s with %s called RPC before failing: %v", method, tc.name, got)
				}
				if strings.Contains(err.Error(), "wb-secret") || strings.Contains(err.Error(), "base-secret") {
					t.Fatalf("%s with %s leaked credentials: %v", method, tc.name, err)
				}
			})
		}
	}
	if valid.Source == "" {
		t.Fatal("fixture selection missing source")
	}
}

func TestThreadModelConfigDirectResumeVerifiesProvider(t *testing.T) {
	dir, selection := writeThreadModelConfigFixture(t)
	resumeParams := json.RawMessage(`{"threadId":"t1","model":"wb-b","modelProvider":"wb2api"}`)

	t.Run("matching provider returns response", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
		})
		k.cfg.ModelConfigDir = dir
		raw, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, &selection)
		if err != nil {
			t.Fatalf("thread/resume: %v", err)
		}
		assertJSONEqual(t, "resume response", raw, `{"thread":{"id":"t1"},"model":"wb-b","modelProvider":"wb2api"}`)
		resumes := calls.callsTo("thread/resume")
		if len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
		assertParamsEqual(t, "resume config", resumes[0].params["config"].(map[string]any), threadModelConfigWantLayer(dir))
	})

	t.Run("mismatched provider fails", func(t *testing.T) {
		k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "other-provider"}, nil
		})
		k.cfg.ModelConfigDir = dir
		_, err := k.RPCWithModelSelection(context.Background(), "thread/resume", resumeParams, time.Second, &selection)
		if err == nil {
			t.Fatal("expected provider mismatch error")
		}
		if !strings.Contains(err.Error(), "wb2api") || !strings.Contains(err.Error(), "other-provider") {
			t.Fatalf("error must carry both providers: %v", err)
		}
		if resumes := calls.callsTo("thread/resume"); len(resumes) != 1 {
			t.Fatalf("thread/resume calls = %d, want 1", len(resumes))
		}
	})
}

func TestThreadModelConfigResumeOverridesCallerProviderForVerification(t *testing.T) {
	dir, selection := writeThreadModelConfigFixture(t)
	k, calls := newRPCRecorderKernel(t, func(method string, params map[string]any) (any, error) {
		if got := params["modelProvider"]; got != "wb2api" {
			return map[string]any{"thread": map[string]any{"id": "t1"}, "modelProvider": got}, nil
		}
		return map[string]any{"thread": map[string]any{"id": "t1"}, "model": "wb-b", "modelProvider": "wb2api"}, nil
	})
	k.cfg.ModelConfigDir = dir
	params := json.RawMessage(`{"threadId":"t1","model":"old","modelProvider":"old-provider"}`)
	if _, err := k.RPCWithModelSelection(context.Background(), "thread/resume", params, time.Second, &selection); err != nil {
		t.Fatalf("thread/resume: %v", err)
	}
	got := calls.callsTo("thread/resume")[0].params
	if got["modelProvider"] != "wb2api" || got["model"] != "wb-b" {
		t.Fatalf("thread/resume top-level = %v/%v, want wb-b/wb2api", got["model"], got["modelProvider"])
	}
}
