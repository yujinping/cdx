package qoder

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
)

type staticToken string

func (s staticToken) Token(context.Context, string) (string, error) { return string(s), nil }

func TestServiceAccountCachesAndSeparatesScopes(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/service-accounts/tokens" || r.Header.Get("Authorization") != "Bearer sa-test" {
			t.Fatalf("token request = %s %s auth=%q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		var body struct {
			Scope string `json:"scope"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode token body: %v", err)
		}
		calls.Add(1)
		_, _ = io.WriteString(w, `{"accessToken":"sat-`+body.Scope+`","tokenType":"Bearer","expiresIn":3600}`)
	}))
	defer server.Close()

	account := NewServiceAccount("sa-test", server.URL, server.Client())
	first, err := account.Token(context.Background(), "models.read")
	if err != nil {
		t.Fatalf("Token: %v", err)
	}
	again, err := account.Token(context.Background(), "models.read")
	if err != nil || again != first {
		t.Fatalf("cached token = %q, %v; want %q", again, err, first)
	}
	if _, err := account.Token(context.Background(), "chat.completions"); err != nil {
		t.Fatalf("second scope: %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("token requests = %d, want 2", calls.Load())
	}
}

func TestCatalogCapabilitiesArePerModelAndEvidenceBound(t *testing.T) {
	raw, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/service-accounts/models" || r.Header.Get("Authorization") != "Bearer catalog-token" {
			t.Fatalf("catalog request path=%q auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	vision := modelgw.ModelCapabilities{
		Vision: modelgw.ImageCapability{
			State: modelgw.CapabilitySupported, MaxImages: 3, MaxBytesPerImage: 1024, MaxTotalBytes: 2048,
			MediaTypes: []string{"image/png"}, Sources: []modelgw.ImageSource{modelgw.ImageSourceData},
			Placements: []modelgw.ImagePlacement{modelgw.ImagePlacementMessage},
		},
		Tools: modelgw.ToolSupport{Function: modelgw.CapabilitySupported, Custom: modelgw.CapabilitySupported},
	}
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client(), Capabilities: map[modelgw.ModelID]modelgw.ModelCapabilities{
		"openai-vision":  vision,
		"anthropic-text": vision,
	}}, staticToken("catalog-token"))
	if err != nil {
		t.Fatal(err)
	}
	models, err := adapter.ListModels(context.Background(), "instance-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %+v, want three enabled known protocols", models)
	}
	byID := map[modelgw.ModelID]modelgw.Model{}
	for _, model := range models {
		byID[model.Key.Model] = model
	}
	if byID["openai-text"].Capabilities.Vision.State != modelgw.CapabilityUnsupported {
		t.Fatalf("text model vision = %s", byID["openai-text"].Capabilities.Vision.State)
	}
	if got := byID["openai-vision"].Capabilities.Vision.State; got != modelgw.CapabilitySupported {
		t.Fatalf("confirmed vision = %s", got)
	}
	if got := byID["anthropic-text"].Capabilities.Tools.Custom; got != modelgw.CapabilityUnsupported {
		t.Fatalf("anthropic custom tools = %s, want unsupported", got)
	}
	if got := byID["openai-text"].Capabilities.Tools.Function; got != modelgw.CapabilityUnknown {
		t.Fatalf("unconfirmed function tools = %s, want unknown", got)
	}
}

func TestCatalogVisionEvidenceIsSupportedButLimitsRemainUnconfirmed(t *testing.T) {
	raw, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, staticToken("catalog-token"))
	if err != nil {
		t.Fatal(err)
	}
	models, err := adapter.ListModels(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[modelgw.ModelID]modelgw.Model{}
	for _, model := range models {
		byID[model.Key.Model] = model
	}
	if got := byID["openai-vision"].Capabilities.Vision; got.State != modelgw.CapabilitySupported || got.MaxImages != 0 {
		t.Fatalf("catalog-confirmed vision = %+v, want supported with unconfirmed limits", got)
	}
	if got := byID["openai-text"].Capabilities.Vision.State; got != modelgw.CapabilityUnsupported {
		t.Fatalf("catalog-excluded vision = %s, want unsupported", got)
	}
}

func TestConfiguredCapabilityOverrideMergesWithCatalogDefaults(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"models":[{"modelId":"vision","displayName":"Vision","format":"openai","isVl":true,"maxInputTokens":100000,"enabled":true}]}`)
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client(), Capabilities: map[modelgw.ModelID]modelgw.ModelCapabilities{
		"vision": {Vision: modelgw.ImageCapability{
			State: modelgw.CapabilitySupported, MaxImages: 1, MaxBytesPerImage: 1024, MaxTotalBytes: 1024,
			MediaTypes: []string{"image/png"}, Sources: []modelgw.ImageSource{modelgw.ImageSourceData},
			Placements: []modelgw.ImagePlacement{modelgw.ImagePlacementMessage},
		}},
	}}, staticToken("catalog-token"))
	if err != nil {
		t.Fatal(err)
	}
	models, err := adapter.ListModels(context.Background(), "account-a")
	if err != nil {
		t.Fatal(err)
	}
	if got := models[0].Capabilities.Tools.Function; got != modelgw.CapabilityUnknown {
		t.Fatalf("function tools = %q, want the catalog default unknown", got)
	}
}

func TestOpenAITranslatesOrderedVisionToolsAndStream(t *testing.T) {
	var got map[string]any
	stream, err := os.ReadFile("testdata/openai_stream.sse")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/models":
			_, _ = io.WriteString(w, `{"models":[{"modelId":"vision","displayName":"Vision","format":"openai","isVl":true,"maxInputTokens":100000,"enabled":true}]}`)
		case "/v1/chat/completions":
			if r.Header.Get("Authorization") != "Bearer chat-token" {
				t.Fatalf("inference auth = %q", r.Header.Get("Authorization"))
			}
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
				t.Fatalf("decode inference request: %v", err)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write(stream)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, scopeToken{})
	if err != nil {
		t.Fatal(err)
	}
	req := modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "account-a", Model: "vision"},
		Items: []modelgw.InputItem{{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{
			{Kind: modelgw.ContentText, Text: "before"},
			{Kind: modelgw.ContentImage, Image: &modelgw.Image{Data: []byte{1, 2, 3}, MediaType: "image/png"}},
			{Kind: modelgw.ContentText, Text: "after"},
		}}},
		Tools: []modelgw.Tool{{
			Kind: modelgw.ToolCustom, Name: "apply_patch", Description: "patch",
		}},
	}
	turn, err := adapter.Open(context.Background(), "account-a", "vision", req)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer turn.Close()
	events := drainTurn(t, turn)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventOutputStarted, modelgw.EventTextDelta, modelgw.EventTextDelta,
		modelgw.EventToolCallStarted, modelgw.EventToolCallArgumentsDelta, modelgw.EventToolCallArgumentsDelta,
		modelgw.EventUsage, modelgw.EventToolCallCompleted, modelgw.EventCompleted,
	})
	if events[len(events)-1].FinishReason != modelgw.FinishToolCalls {
		t.Fatalf("finish = %s", events[len(events)-1].FinishReason)
	}
	messages := got["messages"].([]any)
	content := messages[0].(map[string]any)["content"].([]any)
	if content[0].(map[string]any)["text"] != "before" || content[2].(map[string]any)["text"] != "after" {
		t.Fatalf("vision content order changed: %#v", content)
	}
	imageURL := content[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if imageURL != "data:image/png;base64,AQID" {
		t.Fatalf("image URL = %q", imageURL)
	}
	tool := got["tools"].([]any)[0].(map[string]any)["function"].(map[string]any)
	if tool["name"] != "apply_patch" {
		t.Fatalf("custom tool was not translated: %#v", tool)
	}
}

type scopeToken struct{}

func (scopeToken) Token(_ context.Context, scope string) (string, error) {
	if scope == "models.read" {
		return "catalog-token", nil
	}
	if scope == "chat.completions" {
		return "chat-token", nil
	}
	return "", errors.New("unexpected scope")
}

func TestAnthropicStreamRequiresExplicitCompletionAndUsage(t *testing.T) {
	stream, err := os.ReadFile("testdata/anthropic_stream.sse")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/models":
			_, _ = io.WriteString(w, `{"models":[{"modelId":"claude","format":"anthropic","isVl":false,"maxInputTokens":100000,"enabled":true}]}`)
		case "/v1/messages":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["max_tokens"].(float64) != 4096 {
				t.Fatalf("max_tokens = %v, want required protocol default", body["max_tokens"])
			}
			if r.Header.Get("anthropic-version") != "2023-06-01" {
				t.Fatalf("anthropic-version = %q", r.Header.Get("anthropic-version"))
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write(stream)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, scopeToken{})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := adapter.Open(context.Background(), "account-a", "claude", modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "account-a", Model: "claude"},
		Items: []modelgw.InputItem{{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "hello"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Close()
	events := drainTurn(t, turn)
	assertEventKinds(t, events, []modelgw.EventKind{modelgw.EventOutputStarted, modelgw.EventTextDelta, modelgw.EventUsage, modelgw.EventCompleted})
}

func TestOpenAIJSONResponseBecomesCompleteModelTurn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/models":
			_, _ = io.WriteString(w, `{"models":[{"modelId":"json-model","format":"openai","enabled":true}]}`)
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":"reading","tool_calls":[{"id":"call-1","type":"function","function":{"name":"lookup","arguments":"{\"q\":1}"}}]}}],"usage":{"prompt_tokens":9,"completion_tokens":4,"total_tokens":13}}`)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, scopeToken{})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := adapter.Open(context.Background(), "account-a", "json-model", modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "account-a", Model: "json-model"},
		Items: []modelgw.InputItem{{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "hello"}}}},
		Tools: []modelgw.Tool{{Kind: modelgw.ToolFunction, Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Close()
	events := drainTurn(t, turn)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventOutputStarted, modelgw.EventTextDelta, modelgw.EventToolCallStarted,
		modelgw.EventToolCallArgumentsDelta, modelgw.EventUsage, modelgw.EventToolCallCompleted,
		modelgw.EventCompleted,
	})
	if events[5].ToolName != "lookup" || events[5].Arguments != `{"q":1}` || events[6].FinishReason != modelgw.FinishToolCalls {
		t.Fatalf("tool/completion = %#v", events[5:])
	}
}

func TestOpenAIRefreshesRejectedServiceTokenBeforeRetryingOnce(t *testing.T) {
	var tokenCalls atomic.Int64
	var modelCalls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/tokens":
			call := tokenCalls.Add(1)
			token := "old-token"
			if call > 2 {
				token = "new-token"
			}
			_, _ = io.WriteString(w, `{"accessToken":"`+token+`","expiresIn":3600}`)
		case "/v1/service-accounts/models":
			_, _ = io.WriteString(w, `{"models":[{"modelId":"retry-model","format":"openai","enabled":true}]}`)
		case "/v1/chat/completions":
			modelCalls.Add(1)
			if r.Header.Get("Authorization") == "Bearer old-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer new-token" {
				t.Fatalf("retry auth = %q", r.Header.Get("Authorization"))
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, NewServiceAccount("service-secret", server.URL, server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	turn, err := adapter.Open(context.Background(), "account-a", "retry-model", modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "account-a", Model: "retry-model"},
		Items: []modelgw.InputItem{{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "hello"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Close()
	events := drainTurn(t, turn)
	if len(events) == 0 || events[len(events)-1].Kind != modelgw.EventCompleted {
		t.Fatalf("events = %+v", events)
	}
	if tokenCalls.Load() != 3 || modelCalls.Load() != 2 {
		t.Fatalf("token calls = %d, model calls = %d, want 3/2", tokenCalls.Load(), modelCalls.Load())
	}
}

func TestAnthropicJSONResponseBecomesCompleteModelTurn(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/service-accounts/models":
			_, _ = io.WriteString(w, `{"models":[{"modelId":"json-claude","format":"anthropic","enabled":true}]}`)
		case "/v1/messages":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_, _ = io.WriteString(w, `{"type":"message","role":"assistant","content":[{"type":"text","text":"reading"},{"type":"tool_use","id":"toolu_1","name":"lookup","input":{"q":1}}],"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":3}}`)
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, scopeToken{})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := adapter.Open(context.Background(), "account-a", "json-claude", modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "account-a", Model: "json-claude"},
		Items: []modelgw.InputItem{{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "hello"}}}},
		Tools: []modelgw.Tool{{Kind: modelgw.ToolFunction, Name: "lookup", Schema: json.RawMessage(`{"type":"object"}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Close()
	events := drainTurn(t, turn)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventOutputStarted, modelgw.EventTextDelta, modelgw.EventToolCallStarted,
		modelgw.EventToolCallArgumentsDelta, modelgw.EventUsage, modelgw.EventToolCallCompleted,
		modelgw.EventCompleted,
	})
	if events[5].ToolName != "lookup" || events[5].Arguments != `{"q":1}` || events[6].FinishReason != modelgw.FinishToolCalls {
		t.Fatalf("tool/completion = %#v", events[5:])
	}
}

func TestNewRejectsCLIAndMissingCredential(t *testing.T) {
	for _, mode := range []string{"cli", "agent", "cloud-agent"} {
		if _, err := New(Config{Mode: mode}, staticToken("x")); err == nil {
			t.Fatalf("mode %q accepted", mode)
		}
	}
	if _, err := New(Config{}, nil); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("missing credential error = %v", err)
	}
}

func TestErrorsDoNotExposeTokenOrResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "secret-token and private prompt body", http.StatusInternalServerError)
	}))
	defer server.Close()
	adapter, err := New(Config{BaseURL: server.URL, HTTPClient: server.Client()}, staticToken("secret-token"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = adapter.ListModels(context.Background(), "account-a")
	if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "prompt") {
		t.Fatalf("error leaked sensitive input: %v", err)
	}
}

func drainTurn(t *testing.T, turn modelgw.TurnStream) []modelgw.Event {
	t.Helper()
	var events []modelgw.Event
	for {
		event, err := turn.Next(context.Background())
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("Next: %v", err)
		}
		events = append(events, event)
	}
}

func assertEventKinds(t *testing.T, events []modelgw.Event, want []modelgw.EventKind) {
	t.Helper()
	if len(events) != len(want) {
		t.Fatalf("event kinds = %v, want %v", events, want)
	}
	for i := range want {
		if events[i].Kind != want[i] {
			t.Fatalf("event %d = %s, want %s", i, events[i].Kind, want[i])
		}
	}
}
