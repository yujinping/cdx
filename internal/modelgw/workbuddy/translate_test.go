package workbuddy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
)

func TestOpenTranslatesTextImageToolsAndToolHistory(t *testing.T) {
	imageBytes := []byte{0x89, 'P', 'N', 'G', 1, 2}
	imageURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imageBytes)
	captured := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		captured <- body
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
	}))
	defer server.Close()

	adapter := New(Config{BaseURL: server.URL, Realm: RealmCN}, &fakeAccount{current: testCredentials()}, server.Client())
	req := modelgw.TurnRequest{
		Model: modelgw.ModelKey{Instance: "wb", Model: "fixture-model"},
		Items: []modelgw.InputItem{
			{Kind: modelgw.ItemMessage, Role: modelgw.RoleUser, Parts: []modelgw.ContentPart{
				{Kind: modelgw.ContentText, Text: "inspect"},
				{Kind: modelgw.ContentImage, Image: &modelgw.Image{Data: imageBytes, MediaType: "image/png"}},
				{Kind: modelgw.ContentText, Text: " then edit"},
			}},
			{Kind: modelgw.ItemToolCall, CallID: "call_patch", ToolName: "apply_patch", ToolKind: modelgw.ToolCustom, Arguments: "*** Begin Patch"},
			{Kind: modelgw.ItemToolResult, CallID: "call_patch", ToolKind: modelgw.ToolCustom, ToolOutput: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: "done"}}},
		},
		Tools: []modelgw.Tool{
			{Kind: modelgw.ToolFunction, Name: "read_file", Description: "read", Schema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`)},
			{Kind: modelgw.ToolCustom, Name: "apply_patch", Description: "patch files"},
		},
		ToolChoice:      modelgw.ToolChoice{Mode: modelgw.ToolChoiceNamed, Name: "apply_patch"},
		ReasoningEffort: "high",
		MaxOutputTokens: 2048,
	}
	stream, err := adapter.Open(context.Background(), "wb", "fixture-model", req)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	_ = stream.Close()
	body := <-captured

	if body["model"] != "fixture-model" || body["reasoning_effort"] != "high" || body["max_tokens"] != float64(2048) {
		t.Fatalf("upstream body = %#v", body)
	}
	tools, _ := body["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %#v, want function and custom as two chat functions", tools)
	}
	custom := tools[1].(map[string]any)["function"].(map[string]any)
	schema := custom["parameters"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if properties["input"] == nil || custom["name"] != "apply_patch" {
		t.Fatalf("custom tool translation = %#v", custom)
	}
	choice := body["tool_choice"].(map[string]any)
	if choice["function"].(map[string]any)["name"] != "apply_patch" {
		t.Fatalf("tool_choice = %#v", choice)
	}

	messages, _ := body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages = %#v, want user, assistant tool call, tool result", messages)
	}
	user := messages[0].(map[string]any)
	parts := user["content"].([]any)
	if len(parts) != 3 || parts[1].(map[string]any)["type"] != "image_url" {
		t.Fatalf("multimodal content = %#v", parts)
	}
	imageObject := parts[1].(map[string]any)["image_url"].(map[string]any)
	if imageObject["url"] != imageURL {
		t.Fatalf("image URL = %v, want exact data URL", imageObject["url"])
	}
	assistant := messages[1].(map[string]any)
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	function := call["function"].(map[string]any)
	if function["arguments"] != `{"input":"*** Begin Patch"}` {
		t.Fatalf("custom tool history arguments = %v", function["arguments"])
	}
	result := messages[2].(map[string]any)
	if result["role"] != "tool" || result["tool_call_id"] != "call_patch" || result["content"] != "done" {
		t.Fatalf("tool result = %#v", result)
	}
}

func TestChatStreamEmitsFunctionToolFragmentsAndCompletion(t *testing.T) {
	fixture := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_live","type":"function","function":{"name":"read_file","arguments":"{\"path\":"}}]}}]}`,
		"",
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"README.md\"}"}}]},"finish_reason":"tool_calls"}]}`,
		"",
		"data: [DONE]",
		"",
		"",
	}, "\n")
	stream := newChatStreamWithTools(nopReadCloser{strings.NewReader(fixture)}, map[string]modelgw.Tool{})
	events := collectEvents(t, stream)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventToolCallStarted,
		modelgw.EventToolCallArgumentsDelta,
		modelgw.EventToolCallArgumentsDelta,
		modelgw.EventToolCallCompleted,
		modelgw.EventCompleted,
	})
	done := events[3]
	if done.ToolKind != modelgw.ToolFunction || done.ToolCallID != "call_live" || done.Arguments != `{"path":"README.md"}` {
		t.Fatalf("completed tool = %+v", done)
	}
}

func TestChatStreamRestoresCustomToolInputFromStringArgument(t *testing.T) {
	fixture := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_patch","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"*** Begin"}}]}}]}`,
		"",
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":" Patch\"}"}}]},"finish_reason":"tool_calls"}]}`,
		"",
		"data: [DONE]",
		"",
		"",
	}, "\n")
	stream := newChatStreamWithTools(nopReadCloser{strings.NewReader(fixture)}, map[string]modelgw.Tool{
		"apply_patch": {Kind: modelgw.ToolCustom, Name: "apply_patch"},
	})
	events := collectEvents(t, stream)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventToolCallStarted,
		modelgw.EventToolCallArgumentsDelta,
		modelgw.EventToolCallCompleted,
		modelgw.EventCompleted,
	})
	if events[1].Delta != "*** Begin Patch" || events[2].Arguments != "*** Begin Patch" || events[2].ToolKind != modelgw.ToolCustom {
		t.Fatalf("custom tool events = %+v", events)
	}
}

func TestChatStreamHidesSplitDSMLAndPreservesTextAroundIt(t *testing.T) {
	bar := string(rune(0xff5c))
	openCalls := "<" + bar + "DSML" + bar + "function_calls>"
	closeCalls := "</" + bar + "DSML" + bar + "function_calls>"
	openInvoke := "<" + bar + "DSML" + bar + "invoke "
	closeInvoke := "</" + bar + "DSML" + bar + "invoke>"
	openParameter := "<" + bar + "DSML" + bar + "parameter "
	closeParameter := "</" + bar + "DSML" + bar + "parameter>"
	markup := openCalls + openInvoke + `name="read_file">` + openParameter + `name="path" string="true">README.md` + closeParameter + closeInvoke + closeCalls
	first := "before " + markup[:13]
	second := markup[13:] + " after"
	fixture := "data: " + mustJSON(t, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": first}}}}) +
		"\n\ndata: " + mustJSON(t, map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": second}, "finish_reason": "stop"}}}) +
		"\n\ndata: [DONE]\n\n"
	stream := newChatStreamWithTools(nopReadCloser{strings.NewReader(fixture)}, map[string]modelgw.Tool{})
	events := collectEvents(t, stream)
	assertEventKinds(t, events, []modelgw.EventKind{
		modelgw.EventOutputStarted,
		modelgw.EventTextDelta,
		modelgw.EventToolCallStarted,
		modelgw.EventToolCallArgumentsDelta,
		modelgw.EventToolCallCompleted,
		modelgw.EventTextDelta,
		modelgw.EventCompleted,
	})
	var text strings.Builder
	for _, event := range events {
		if event.Kind == modelgw.EventTextDelta {
			text.WriteString(event.Delta)
		}
	}
	if text.String() != "before  after" {
		t.Fatalf("visible text = %q, want DSML removed without dropping surrounding text", text.String())
	}
	if events[2].ToolName != "read_file" || events[4].Arguments != `{"path":"README.md"}` {
		t.Fatalf("DSML tool events = %+v", events)
	}
}

func TestConfiguredCapabilitiesAreScopedToNamedModels(t *testing.T) {
	body, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()
	vision := modelgw.ImageCapability{
		State: modelgw.CapabilitySupported, MaxImages: 2, MaxBytesPerImage: 1024, MaxTotalBytes: 2048,
		MediaTypes: []string{"image/png"}, Sources: []modelgw.ImageSource{modelgw.ImageSourceData},
		Placements: []modelgw.ImagePlacement{modelgw.ImagePlacementMessage},
	}
	adapter := New(Config{
		BaseURL: server.URL, Realm: RealmCN,
		Capabilities: map[modelgw.ModelID]modelgw.ModelCapabilities{"fixture-model": {Vision: vision}},
	}, &fakeAccount{current: testCredentials()}, server.Client())
	models, err := adapter.ListModels(context.Background(), "wb")
	if err != nil {
		t.Fatal(err)
	}
	if models[0].Capabilities.Vision.State != modelgw.CapabilitySupported {
		t.Fatalf("fixture model vision capability = %+v", models[0].Capabilities.Vision)
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

type nopReadCloser struct{ io.Reader }

func (nopReadCloser) Close() error { return nil }
