package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
)

func TestHandlerRequiresThisRunToken(t *testing.T) {
	adapter := &httpFakeAdapter{models: []modelgw.Model{httpTextModel()}}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	body := `{"model":"model-a","input":"hello","stream":true}`

	for _, authorization := range []string{"", "Bearer wrong"} {
		req := httptest.NewRequest(http.MethodPost, "/providers/a/v1/responses", strings.NewReader(body))
		req.Header.Set("Authorization", authorization)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status with %q = %d, want 401", authorization, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret-token") {
			t.Fatal("unauthorized response leaked the gateway token")
		}
	}
}

func TestHandlerStreamsTextAsResponsesEvents(t *testing.T) {
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{httpTextModel()},
		stream: httpStreamEvents(
			modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text_1", OutputKind: modelgw.OutputText},
			modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text_1", Delta: "hello"},
			modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{InputTokens: 2, OutputTokens: 1, TotalTokens: 3}},
			modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop},
		),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	rec := serveAuthorized(t, handler, `{"model":"model-a","input":"hi","stream":true}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", got)
	}
	events := parseSSE(t, rec.Body.Bytes())
	assertSSETypes(t, events, []string{
		"response.created",
		"response.in_progress",
		"response.output_item.added",
		"response.content_part.added",
		"response.output_text.delta",
		"response.output_text.done",
		"response.content_part.done",
		"response.output_item.done",
		"response.completed",
	})
	if got := eventValue(t, events[len(events)-1].data, "response", "usage", "total_tokens"); got != float64(3) {
		t.Fatalf("completed total_tokens = %v, want 3", got)
	}
}

func TestHandlerStreamsFunctionToolCall(t *testing.T) {
	model := httpTextModel()
	model.Capabilities.Tools.Function = modelgw.CapabilitySupported
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{model},
		stream: httpStreamEvents(
			modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: "call_1", ToolCallID: "call_real", ToolName: "shell", ToolKind: modelgw.ToolFunction},
			modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: "call_1", Delta: `{"command":"pwd"}`},
			modelgw.Event{Kind: modelgw.EventToolCallCompleted, ItemID: "call_1", ToolCallID: "call_real", ToolName: "shell", ToolKind: modelgw.ToolFunction, Arguments: `{"command":"pwd"}`},
			modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishToolCalls},
		),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	body := `{"model":"model-a","input":"hi","stream":true,"tools":[{"type":"function","name":"shell","parameters":{"type":"object"}}]}`
	rec := serveAuthorized(t, handler, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	events := parseSSE(t, rec.Body.Bytes())
	assertSSETypes(t, events, []string{
		"response.created",
		"response.in_progress",
		"response.output_item.added",
		"response.function_call_arguments.delta",
		"response.function_call_arguments.done",
		"response.output_item.done",
		"response.completed",
	})
	added := findEvent(t, events, "response.output_item.added")
	if got := eventValue(t, added, "item", "call_id"); got != "call_real" {
		t.Fatalf("function call_id = %v, want call_real", got)
	}
}

func TestHandlerNonStreamReturnsCompletedResponse(t *testing.T) {
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{httpTextModel()},
		stream: httpStreamEvents(
			modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text_1", OutputKind: modelgw.OutputText},
			modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text_1", Delta: "complete"},
			modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop},
		),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	rec := serveAuthorized(t, handler, `{"model":"model-a","input":"hi","stream":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v; body = %s", err, rec.Body.String())
	}
	if response["status"] != "completed" {
		t.Fatalf("status = %v, want completed", response["status"])
	}
	if got := nestedValue(response, "output", 0, "content", 0, "text"); got != "complete" {
		t.Fatalf("output text = %v, want complete", got)
	}
}

func TestHandlerDecodesDataURLImagesWithoutChangingOrder(t *testing.T) {
	model := httpTextModel()
	model.Capabilities.Vision = completeDataVision()
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{model},
		stream: httpStreamEvents(modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop}),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	image := []byte{0x89, 'P', 'N', 'G', 1, 2}
	dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	body := `{"model":"model-a","stream":false,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"before"},{"type":"input_image","image_url":"` + dataURL + `"},{"type":"input_text","text":"after"}]}]}`
	rec := serveAuthorized(t, handler, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got := adapter.lastRequest()
	if len(got.Items) != 1 || len(got.Items[0].Parts) != 3 {
		t.Fatalf("adapter request items = %+v", got.Items)
	}
	parts := got.Items[0].Parts
	if parts[0].Text != "before" || parts[2].Text != "after" || parts[1].Kind != modelgw.ContentImage {
		t.Fatalf("content order = %+v", parts)
	}
	if !bytes.Equal(parts[1].Image.Data, image) || parts[1].Image.MediaType != "image/png" {
		t.Fatalf("decoded image = %+v, want original bytes and image/png", parts[1].Image)
	}
}

func TestHandlerRejectsImageBeforeAdapterWhenModelCannotSee(t *testing.T) {
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{httpTextModel()},
		stream: httpStreamEvents(modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop}),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	body := `{"model":"model-a","stream":false,"input":[{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,AQ=="}]}]}`
	rec := serveAuthorized(t, handler, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body = %s", rec.Code, rec.Body.String())
	}
	if adapter.openCalls() != 0 {
		t.Fatalf("adapter Open calls = %d, want 0", adapter.openCalls())
	}
	if strings.Contains(rec.Body.String(), "AQ==") {
		t.Fatal("error leaked image bytes")
	}
}

func TestHandlerReportsFailureAfterStreamStarted(t *testing.T) {
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{httpTextModel()},
		stream: httpStreamEventsWithError(errors.New("upstream reset"),
			modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text_1", OutputKind: modelgw.OutputText},
			modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text_1", Delta: "partial"},
		),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	rec := serveAuthorized(t, handler, `{"model":"model-a","input":"hi","stream":true}`)
	events := parseSSE(t, rec.Body.Bytes())
	last := events[len(events)-1]
	if last.event != "response.failed" {
		t.Fatalf("last event = %q, want response.failed; body = %s", last.event, rec.Body.String())
	}
	if adapter.openCalls() != 1 {
		t.Fatalf("adapter Open calls = %d, want exactly one", adapter.openCalls())
	}
}

func TestHandlerRejectsUnsupportedRequestShapeBeforeAdapter(t *testing.T) {
	tests := []string{
		`{"model":"model-a","input":"hi","previous_response_id":"resp_old"}`,
		`{"model":"model-a","input":"hi","unknown_field":true}`,
		`{"model":"","input":"hi"}`,
		`not-json`,
	}
	for _, body := range tests {
		adapter := &httpFakeAdapter{models: []modelgw.Model{httpTextModel()}}
		handler := newHTTPTestHandler(t, "secret-token", adapter)
		rec := serveAuthorized(t, handler, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400; response = %s", body, rec.Code, rec.Body.String())
		}
		if adapter.openCalls() != 0 {
			t.Fatalf("body %q opened adapter", body)
		}
	}
}

func TestHandlerAcceptsOnlyNoOpReasoningAndIncludeOptions(t *testing.T) {
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{httpTextModel()},
		stream: httpStreamEvents(modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop}),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	rec := serveAuthorized(t, handler, `{"model":"model-a","input":"hi","stream":false,"client_metadata":{"session":"opaque"},"include":["reasoning.encrypted_content"],"prompt_cache_key":"session-cache-key","reasoning":{"effort":"none","summary":"none"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("no-op options status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, body := range []string{
		`{"model":"model-a","input":"hi","stream":false,"include":["file_search_call.results"]}`,
		`{"model":"model-a","input":"hi","stream":false,"reasoning":{"effort":"none","summary":"auto"}}`,
	} {
		rec := serveAuthorized(t, handler, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("unsupported option %q status = %d, want 400; body = %s", body, rec.Code, rec.Body.String())
		}
	}
}

func TestHandlerUnwrapsCodexDefaultToolNamespace(t *testing.T) {
	model := httpTextModel()
	model.Capabilities.Tools = modelgw.ToolSupport{Function: modelgw.CapabilitySupported, Custom: modelgw.CapabilitySupported}
	adapter := &httpFakeAdapter{
		models: []modelgw.Model{model},
		stream: httpStreamEvents(modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop}),
	}
	handler := newHTTPTestHandler(t, "secret-token", adapter)
	body := `{"model":"model-a","input":"hi","stream":false,"tools":[{"type":"namespace","name":"functions","description":"","tools":[{"type":"function","name":"shell","description":"run","strict":false,"parameters":{"type":"object"}},{"type":"custom","name":"apply_patch","description":"patch","format":{"type":"grammar","syntax":"lark","definition":"start: \"x\""}}]}]}`
	rec := serveAuthorized(t, handler, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	tools := adapter.lastRequest().Tools
	if len(tools) != 2 || tools[0].Name != "shell" || tools[0].Kind != modelgw.ToolFunction || tools[1].Name != "apply_patch" || tools[1].Kind != modelgw.ToolCustom {
		t.Fatalf("unwrapped tools = %+v", tools)
	}

	adapter = &httpFakeAdapter{
		models: []modelgw.Model{model},
		stream: httpStreamEvents(modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: modelgw.FinishStop}),
	}
	handler = newHTTPTestHandler(t, "secret-token", adapter)
	rec = serveAuthorized(t, handler, strings.Replace(body, `"name":"functions"`, `"name":"collaboration"`, 1))
	if rec.Code != http.StatusOK {
		t.Fatalf("named namespace status = %d, body = %s", rec.Code, rec.Body.String())
	}
	tools = adapter.lastRequest().Tools
	if len(tools) != 2 || tools[0].Namespace != "collaboration" || tools[1].Namespace != "collaboration" {
		t.Fatalf("named tools = %+v", tools)
	}
}

func TestHandlerEnforcesBodyLimit(t *testing.T) {
	adapter := &httpFakeAdapter{models: []modelgw.Model{httpTextModel()}}
	handler := newHTTPTestHandlerWithLimits(t, "secret-token", adapter, Limits{MaxBodyBytes: 16})
	rec := serveAuthorized(t, handler, `{"model":"model-a","input":"too long for the limit"}`)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413; body = %s", rec.Code, rec.Body.String())
	}
}

func newHTTPTestHandler(t *testing.T, token string, adapter modelgw.Adapter) http.Handler {
	t.Helper()
	return newHTTPTestHandlerWithLimits(t, token, adapter, Limits{MaxBodyBytes: 1 << 20})
}

func newHTTPTestHandlerWithLimits(t *testing.T, token string, adapter modelgw.Adapter, limits Limits) http.Handler {
	t.Helper()
	registry := modelgw.NewRegistry()
	if err := registry.Register("a", adapter); err != nil {
		t.Fatal(err)
	}
	return New(modelgw.NewGateway(registry), token, limits)
}

func serveAuthorized(t *testing.T, handler http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/providers/a/v1/responses", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func httpTextModel() modelgw.Model {
	return modelgw.Model{
		Key:           modelgw.ModelKey{Instance: "a", Model: "model-a"},
		DisplayName:   "Model A",
		ContextWindow: 100000,
	}
}

func completeDataVision() modelgw.ImageCapability {
	return modelgw.ImageCapability{
		State:            modelgw.CapabilitySupported,
		MaxImages:        4,
		MaxBytesPerImage: 1024,
		MaxTotalBytes:    4096,
		MediaTypes:       []string{"image/png"},
		Sources:          []modelgw.ImageSource{modelgw.ImageSourceData},
		Placements:       []modelgw.ImagePlacement{modelgw.ImagePlacementMessage},
	}
}

type httpFakeAdapter struct {
	mu     sync.Mutex
	models []modelgw.Model
	stream modelgw.TurnStream
	req    modelgw.TurnRequest
	opened int
}

func (a *httpFakeAdapter) ListModels(context.Context, modelgw.InstanceID) ([]modelgw.Model, error) {
	return append([]modelgw.Model(nil), a.models...), nil
}

func (a *httpFakeAdapter) Open(_ context.Context, _ modelgw.InstanceID, _ modelgw.ModelID, req modelgw.TurnRequest) (modelgw.TurnStream, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.opened++
	a.req = req
	if a.stream == nil {
		return nil, errors.New("no fake stream")
	}
	return a.stream, nil
}

func (a *httpFakeAdapter) openCalls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.opened
}

func (a *httpFakeAdapter) lastRequest() modelgw.TurnRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.req
}

type httpEventStream struct {
	events []modelgw.Event
	index  int
	err    error
}

func httpStreamEvents(events ...modelgw.Event) *httpEventStream {
	return &httpEventStream{events: append([]modelgw.Event(nil), events...)}
}

func httpStreamEventsWithError(err error, events ...modelgw.Event) *httpEventStream {
	return &httpEventStream{events: append([]modelgw.Event(nil), events...), err: err}
}

func (s *httpEventStream) Next(ctx context.Context) (modelgw.Event, error) {
	if err := ctx.Err(); err != nil {
		return modelgw.Event{}, err
	}
	if s.index < len(s.events) {
		event := s.events[s.index]
		s.index++
		return event, nil
	}
	if s.err != nil {
		return modelgw.Event{}, s.err
	}
	return modelgw.Event{}, io.EOF
}

func (s *httpEventStream) Close() error { return nil }

type sseEvent struct {
	event string
	data  map[string]any
}

func parseSSE(t *testing.T, body []byte) []sseEvent {
	t.Helper()
	scanner := bufio.NewScanner(bytes.NewReader(body))
	var events []sseEvent
	var event string
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			var data map[string]any
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &data); err != nil {
				t.Fatalf("decode SSE data %q: %v", line, err)
			}
			events = append(events, sseEvent{event: event, data: data})
			event = ""
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan SSE: %v", err)
	}
	return events
}

func assertSSETypes(t *testing.T, events []sseEvent, want []string) {
	t.Helper()
	got := make([]string, len(events))
	for i, event := range events {
		got[i] = event.event
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("SSE events = %v, want %v", got, want)
	}
}

func findEvent(t *testing.T, events []sseEvent, kind string) map[string]any {
	t.Helper()
	for _, event := range events {
		if event.event == kind {
			return event.data
		}
	}
	t.Fatalf("missing SSE event %q", kind)
	return nil
}

func eventValue(t *testing.T, event map[string]any, path ...string) any {
	t.Helper()
	var value any = event
	for _, key := range path {
		object, ok := value.(map[string]any)
		if !ok {
			t.Fatalf("value at %v is not an object", path)
		}
		value = object[key]
	}
	return value
}

func nestedValue(object map[string]any, keys ...any) any {
	var value any = object
	for _, key := range keys {
		switch typed := key.(type) {
		case string:
			value = value.(map[string]any)[typed]
		case int:
			value = value.([]any)[typed]
		}
	}
	return value
}
