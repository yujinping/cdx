package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type modelCall struct {
	method string
	params map[string]any
}

type modelRPCStub struct {
	mu    sync.Mutex
	calls []modelCall
}

func (s *modelRPCStub) record(method string, params map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := map[string]any{}
	for k, v := range params {
		copied[k] = v
	}
	s.calls = append(s.calls, modelCall{method: method, params: copied})
}

func (s *modelRPCStub) callsFor(method string) []modelCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []modelCall{}
	for _, c := range s.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
}

func newModelChoicesKernel(t *testing.T, handler func(method string, params map[string]any) (any, error)) (*Kernel, *modelRPCStub) {
	t.Helper()
	return newModelChoicesKernelConfig(t, nil, handler)
}

func newModelChoicesKernelConfig(t *testing.T, configure func(*Config), handler func(method string, params map[string]any) (any, error)) (*Kernel, *modelRPCStub) {
	t.Helper()
	stub := &modelRPCStub{}
	cfg := Config{StateDir: t.TempDir(), CWD: t.TempDir()}
	if configure != nil {
		configure(&cfg)
	}
	k := New(cfg)
	k.SetRPCCall(func(ctx context.Context, method string, params any, timeout time.Duration) (json.RawMessage, error) {
		p, _ := params.(map[string]any)
		stub.record(method, p)
		res, err := handler(method, p)
		if err != nil {
			return nil, err
		}
		raw, merr := json.Marshal(res)
		if merr != nil {
			t.Fatalf("marshal %s response: %v", method, merr)
		}
		return raw, nil
	})
	return k, stub
}

func TestModelChoicesUsesConfigSourcesWithoutAppServer(t *testing.T) {
	dir := t.TempDir()
	catalog := writeModelCatalogFixture(t, dir, "catalog.json",
		catalogEntry("cfg-a", "Config A", "a", "low", []string{"low"}, "list"),
		catalogEntry("cfg-hidden", "Hidden", "", "", nil, "hide"),
		catalogEntry("cfg-b", "Config B", "b", "high", []string{"high"}, "list"),
	)
	writeModelTestFile(t, dir, "config.toml", fmt.Sprintf(`model = "cfg-b"
model_provider = "cfg-provider"
model_catalog_json = %q

[model_providers.cfg-provider]
name = "Config Provider"
`, catalog))
	k, calls := newModelChoicesKernelConfig(t, func(cfg *Config) {
		cfg.ModelConfigDir = dir
	}, func(method string, params map[string]any) (any, error) {
		return nil, fmt.Errorf("app-server must not be queried, got %s %v", method, params)
	})

	choices := k.ModelChoices(context.Background(), "legacy-provider", "legacy-model")
	if len(calls.callsFor("modelProvider/list")) != 0 || len(calls.callsFor("model/list")) != 0 {
		t.Fatalf("config discovery must bypass app-server model queries: %+v", calls.calls)
	}
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want cfg-a and cfg-b", choices)
	}
	for i, value := range []string{"cfg-a", "cfg-b"} {
		choice := choices[i]
		if choice.SourceID != "base" || choice.SourceLabel != "base" || choice.ProviderID != "cfg-provider" ||
			choice.ProviderName != "Config Provider" || choice.Value != value {
			t.Fatalf("choices[%d] = %+v, want base cfg-provider/%s", i, choice, value)
		}
		if choice.Disabled || choice.DisabledReason != "" {
			t.Fatalf("choices[%d] = %+v, want enabled", i, choice)
		}
	}
	if choices[1].IsDefault != true || choices[0].IsDefault != false {
		t.Fatalf("choices = %+v, want configured cfg-b default", choices)
	}
	for _, choice := range choices {
		if choice.Value == "legacy-model" || choice.Value == "cfg-hidden" {
			t.Fatalf("unexpected choice %+v", choice)
		}
	}
}

func TestModelChoicesFallsBackWhenConfigDirHasNoSources(t *testing.T) {
	k, calls := newModelChoicesKernelConfig(t, func(cfg *Config) {
		cfg.ModelConfigDir = t.TempDir()
	}, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a"), nil
		case "model/list":
			return modelCatalog(modelItem("only-a", nil)), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "provider-a", "")
	if len(choices) != 1 || choices[0].ProviderID != "provider-a" || choices[0].Value != "only-a" {
		t.Fatalf("choices = %+v, want legacy app-server path", choices)
	}
	if len(calls.callsFor("modelProvider/list")) != 1 {
		t.Fatalf("modelProvider/list calls = %d, want legacy fallback call", len(calls.callsFor("modelProvider/list")))
	}
}

func modelItem(value string, extra map[string]any) map[string]any {
	item := map[string]any{"model": value}
	for k, v := range extra {
		item[k] = v
	}
	return item
}

func modelCatalog(items ...map[string]any) map[string]any {
	data := make([]any, 0, len(items))
	for _, item := range items {
		data = append(data, item)
	}
	return map[string]any{"data": data}
}

func providerCatalog(ids ...string) map[string]any {
	data := make([]any, 0, len(ids))
	for i, id := range ids {
		data = append(data, map[string]any{"id": id, "name": fmt.Sprintf("Name-%d", i)})
	}
	return map[string]any{"data": data, "defaultProviderId": ids[0]}
}

func TestModelChoicesPairsEachListWithItsProvider(t *testing.T) {
	k, calls := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return map[string]any{
				"data": []any{
					map[string]any{"id": "provider-a", "name": "Alpha"},
					map[string]any{"id": "provider-b", "name": "Beta"},
				},
				"defaultProviderId": "provider-a",
			}, nil
		case "model/list":
			switch str(params["modelProvider"]) {
			case "provider-a":
				return modelCatalog(modelItem("only-a", nil)), nil
			case "provider-b":
				return modelCatalog(modelItem("only-b", nil)), nil
			}
		}
		return nil, fmt.Errorf("unexpected method %s %v", method, params)
	})

	choices := k.ModelChoices(context.Background(), "provider-a", "")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want 2", choices)
	}
	if choices[0].ProviderID != "provider-a" || choices[0].ProviderName != "Alpha" || choices[0].Value != "only-a" {
		t.Fatalf("choices[0] = %+v, want provider-a Alpha only-a", choices[0])
	}
	if choices[1].ProviderID != "provider-b" || choices[1].ProviderName != "Beta" || choices[1].Value != "only-b" {
		t.Fatalf("choices[1] = %+v, want provider-b Beta only-b", choices[1])
	}
	lists := calls.callsFor("model/list")
	if len(lists) != 2 {
		t.Fatalf("model/list calls = %d, want 2", len(lists))
	}
	if str(lists[0].params["modelProvider"]) != "provider-a" || str(lists[1].params["modelProvider"]) != "provider-b" {
		t.Fatalf("model/list params = %+v, want provider-a then provider-b", lists)
	}
}

func TestModelChoicesKeepsSameModelAcrossProviders(t *testing.T) {
	k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a", "provider-b"), nil
		case "model/list":
			return modelCatalog(modelItem("shared", nil)), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "", "")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want two shared entries", choices)
	}
	if choices[0].ProviderID != "provider-a" || choices[0].Value != "shared" {
		t.Fatalf("choices[0] = %+v, want provider-a shared", choices[0])
	}
	if choices[1].ProviderID != "provider-b" || choices[1].Value != "shared" {
		t.Fatalf("choices[1] = %+v, want provider-b shared", choices[1])
	}
}

func TestModelChoicesTrustsRepeatedBackendCatalog(t *testing.T) {
	k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a", "provider-b"), nil
		case "model/list":
			return modelCatalog(modelItem("shared", nil), modelItem("extra", nil)), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "", "")
	if len(choices) != 4 {
		t.Fatalf("choices = %+v, want 4 (two per provider)", choices)
	}
	want := []struct{ provider, value string }{
		{"provider-a", "shared"}, {"provider-a", "extra"},
		{"provider-b", "shared"}, {"provider-b", "extra"},
	}
	for i, w := range want {
		if choices[i].ProviderID != w.provider || choices[i].Value != w.value {
			t.Fatalf("choices[%d] = %+v, want %s/%s", i, choices[i], w.provider, w.value)
		}
	}
}

func TestModelChoicesSkipsFailedProvider(t *testing.T) {
	k, calls := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a", "provider-b"), nil
		case "model/list":
			switch str(params["modelProvider"]) {
			case "provider-a":
				return modelCatalog(modelItem("only-a", nil)), nil
			case "provider-b":
				return nil, errors.New("provider-b catalog unavailable")
			}
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "provider-a", "")
	if len(choices) != 1 || choices[0].ProviderID != "provider-a" || choices[0].Value != "only-a" {
		t.Fatalf("choices = %+v, want only provider-a/only-a", choices)
	}
	if lists := calls.callsFor("model/list"); len(lists) != 2 {
		t.Fatalf("model/list calls = %d, want 2", len(lists))
	}
}

func TestModelChoicesFallsBackWhenProvidersUnsupported(t *testing.T) {
	k, calls := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return nil, errors.New("method not found: modelProvider/list")
		case "model/list":
			if _, has := params["modelProvider"]; has {
				return nil, fmt.Errorf("legacy model/list must not carry modelProvider: %v", params)
			}
			return modelCatalog(modelItem("legacy-a", nil), modelItem("legacy-b", nil)), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "cfg-provider", "")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want 2 legacy entries", choices)
	}
	for i, value := range []string{"legacy-a", "legacy-b"} {
		if choices[i].ProviderID != "cfg-provider" || choices[i].ProviderName != "cfg-provider" || choices[i].Value != value {
			t.Fatalf("choices[%d] = %+v, want cfg-provider/%s", i, choices[i], value)
		}
	}
	if lists := calls.callsFor("model/list"); len(lists) != 1 {
		t.Fatalf("model/list calls = %d, want exactly 1 legacy call", len(lists))
	}
	if providers := calls.callsFor("modelProvider/list"); len(providers) != 1 {
		t.Fatalf("modelProvider/list calls = %d, want 1", len(providers))
	}
}

func TestModelChoicesAddsConfiguredPairOnce(t *testing.T) {
	t.Run("missing from catalog is appended", func(t *testing.T) {
		k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "modelProvider/list":
				return providerCatalog("provider-a"), nil
			case "model/list":
				return modelCatalog(modelItem("other", nil)), nil
			}
			return nil, fmt.Errorf("unexpected method %s", method)
		})

		choices := k.ModelChoices(context.Background(), "provider-a", "configured-model")
		if len(choices) != 2 {
			t.Fatalf("choices = %+v, want catalog entry plus configured pair", choices)
		}
		last := choices[1]
		if last.ProviderID != "provider-a" || last.ProviderName != "Name-0" || last.Value != "configured-model" || last.Label != "configured-model" {
			t.Fatalf("configured choice = %+v, want provider-a/Name-0/configured-model", last)
		}
	})

	t.Run("present in catalog is not duplicated", func(t *testing.T) {
		k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "modelProvider/list":
				return providerCatalog("provider-a"), nil
			case "model/list":
				return modelCatalog(modelItem("configured-model", nil)), nil
			}
			return nil, fmt.Errorf("unexpected method %s", method)
		})

		choices := k.ModelChoices(context.Background(), "provider-a", "configured-model")
		if len(choices) != 1 {
			t.Fatalf("choices = %+v, want exactly one configured-model", choices)
		}
	})

	t.Run("same model under another provider still adds configured pair", func(t *testing.T) {
		k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
			switch method {
			case "modelProvider/list":
				return providerCatalog("provider-a"), nil
			case "model/list":
				return modelCatalog(modelItem("shared", nil)), nil
			}
			return nil, fmt.Errorf("unexpected method %s", method)
		})

		choices := k.ModelChoices(context.Background(), "provider-b", "shared")
		if len(choices) != 2 {
			t.Fatalf("choices = %+v, want provider-a/shared plus provider-b/shared", choices)
		}
		last := choices[1]
		if last.ProviderID != "provider-b" || last.ProviderName != "provider-b" || last.Value != "shared" {
			t.Fatalf("configured choice = %+v, want provider-b/shared", last)
		}
	})
}

func TestModelChoicesFiltersHiddenAndDeduplicatesWithinProvider(t *testing.T) {
	k, _ := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a"), nil
		case "model/list":
			return modelCatalog(
				modelItem("hidden-model", map[string]any{"hidden": true}),
				modelItem("visible", map[string]any{
					"displayName":            "Visible Model",
					"description":            "desc",
					"isDefault":              true,
					"defaultReasoningEffort": "high",
					"supportedReasoningEfforts": []any{
						map[string]any{"reasoningEffort": "low"},
						map[string]any{"reasoningEffort": "high"},
					},
				}),
				modelItem("visible", map[string]any{"displayName": "Duplicate"}),
				map[string]any{"id": "id-only"},
				map[string]any{"id": ""},
			), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "provider-a", "")
	if len(choices) != 2 {
		t.Fatalf("choices = %+v, want visible and id-only", choices)
	}
	first := choices[0]
	if first.Value != "visible" || first.Label != "Visible Model" || first.Description != "desc" ||
		!first.IsDefault || first.DefaultEffort != "high" || len(first.Efforts) != 2 ||
		first.Efforts[0] != "low" || first.Efforts[1] != "high" {
		t.Fatalf("first choice = %+v, want parsed metadata", first)
	}
	if choices[1].Value != "id-only" || choices[1].Label != "id-only" {
		t.Fatalf("second choice = %+v, want id fallback", choices[1])
	}
	if choices[1].Efforts == nil {
		t.Fatalf("efforts should be an empty slice, not nil")
	}
}

func TestModelChoicesFallsBackWhenAllProvidersFail(t *testing.T) {
	k, calls := newModelChoicesKernel(t, func(method string, params map[string]any) (any, error) {
		switch method {
		case "modelProvider/list":
			return providerCatalog("provider-a", "provider-b"), nil
		case "model/list":
			if _, scoped := params["modelProvider"]; scoped {
				return nil, errors.New("all provider catalogs unavailable")
			}
			return modelCatalog(modelItem("legacy", nil)), nil
		}
		return nil, fmt.Errorf("unexpected method %s", method)
	})

	choices := k.ModelChoices(context.Background(), "cfg-provider", "")
	if len(choices) != 1 || choices[0].ProviderID != "cfg-provider" || choices[0].Value != "legacy" {
		t.Fatalf("choices = %+v, want legacy fallback attributed to cfg-provider", choices)
	}
	if lists := calls.callsFor("model/list"); len(lists) != 3 {
		t.Fatalf("model/list calls = %d, want 2 provider calls plus 1 legacy fallback", len(lists))
	}
}
