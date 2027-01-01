package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/yujinping/cdx/internal/modelgw"
)

type responseWireRequest struct {
	Model              string            `json:"model"`
	ClientMetadata     map[string]any    `json:"client_metadata"`
	Input              json.RawMessage   `json:"input"`
	Instructions       string            `json:"instructions"`
	Tools              []json.RawMessage `json:"tools"`
	ToolChoice         json.RawMessage   `json:"tool_choice"`
	ParallelToolCalls  *bool             `json:"parallel_tool_calls"`
	Reasoning          *wireReasoning    `json:"reasoning"`
	Include            []string          `json:"include"`
	PromptCacheKey     string            `json:"prompt_cache_key"`
	MaxOutputTokens    int               `json:"max_output_tokens"`
	Stream             *bool             `json:"stream"`
	PreviousResponseID string            `json:"previous_response_id"`
	Store              *bool             `json:"store"`
}

type wireReasoning struct {
	Effort  string `json:"effort"`
	Summary string `json:"summary"`
}

func decodeRequest(w http.ResponseWriter, r *http.Request, maxBytes int64, instance modelgw.InstanceID) (modelgw.TurnRequest, bool, error) {
	var wire responseWireRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return modelgw.TurnRequest{}, false, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return modelgw.TurnRequest{}, false, errors.New("request body must contain one JSON value")
		}
		return modelgw.TurnRequest{}, false, err
	}
	if wire.Model == "" {
		return modelgw.TurnRequest{}, false, errors.New("model is required")
	}
	if wire.PreviousResponseID != "" {
		return modelgw.TurnRequest{}, false, errors.New("previous_response_id is unsupported because this gateway is stateless")
	}
	if wire.Store != nil && *wire.Store {
		return modelgw.TurnRequest{}, false, errors.New("store=true is unsupported because this gateway is stateless")
	}
	for _, include := range wire.Include {
		if include != "reasoning.encrypted_content" {
			return modelgw.TurnRequest{}, false, errors.New("this gateway does not support requesting additional response output")
		}
	}
	if wire.MaxOutputTokens < 0 {
		return modelgw.TurnRequest{}, false, errors.New("max_output_tokens must not be negative")
	}
	items, err := parseWireInput(wire.Input)
	if err != nil {
		return modelgw.TurnRequest{}, false, err
	}
	tools, err := parseWireTools(wire.Tools)
	if err != nil {
		return modelgw.TurnRequest{}, false, err
	}
	choice, err := parseWireToolChoice(wire.ToolChoice)
	if err != nil {
		return modelgw.TurnRequest{}, false, err
	}
	request := modelgw.TurnRequest{
		Model:           modelgw.ModelKey{Instance: instance, Model: modelgw.ModelID(wire.Model)},
		Instructions:    wire.Instructions,
		Items:           items,
		Tools:           tools,
		ToolChoice:      choice,
		ParallelTools:   wire.ParallelToolCalls,
		MaxOutputTokens: wire.MaxOutputTokens,
	}
	if wire.Reasoning != nil {
		if wire.Reasoning.Summary != "" && wire.Reasoning.Summary != "none" {
			return modelgw.TurnRequest{}, false, errors.New("reasoning summaries are not supported")
		}
		request.ReasoningEffort = wire.Reasoning.Effort
	}
	stream := wire.Stream != nil && *wire.Stream
	return request, stream, nil
}

func parseWireInput(raw json.RawMessage) ([]modelgw.InputItem, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, errors.New("input is required")
	}
	raw = bytes.TrimSpace(raw)
	if raw[0] == '"' {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return nil, errors.New("input string is invalid")
		}
		return []modelgw.InputItem{{
			Kind:  modelgw.ItemMessage,
			Role:  modelgw.RoleUser,
			Parts: []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: text}},
		}}, nil
	}
	if raw[0] == '{' {
		item, err := parseWireInputItem(raw)
		if err != nil {
			return nil, err
		}
		return []modelgw.InputItem{item}, nil
	}
	if raw[0] != '[' {
		return nil, errors.New("input must be a string, object, or array")
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("input array is invalid")
	}
	items := make([]modelgw.InputItem, 0, len(entries))
	for index, entry := range entries {
		item, err := parseWireInputItem(entry)
		if err != nil {
			return nil, fmt.Errorf("input item %d: %w", index, err)
		}
		items = append(items, item)
	}
	return items, nil
}

func parseWireInputItem(raw json.RawMessage) (modelgw.InputItem, error) {
	fields, err := objectFields(raw)
	if err != nil {
		return modelgw.InputItem{}, err
	}
	kind, _ := rawString(fields["type"])
	if kind == "" && fields["role"] != nil {
		kind = "message"
	}
	switch kind {
	case "message":
		return parseWireMessage(fields)
	case "function_call":
		return parseWireToolCall(fields, modelgw.ToolFunction)
	case "custom_tool_call":
		return parseWireToolCall(fields, modelgw.ToolCustom)
	case "function_call_output", "custom_tool_call_output":
		return parseWireToolOutput(fields, kind)
	default:
		return modelgw.InputItem{}, fmt.Errorf("unsupported input item type %q", kind)
	}
}

func parseWireMessage(fields map[string]json.RawMessage) (modelgw.InputItem, error) {
	if err := rejectUnknown(fields, "type", "role", "content", "id", "status"); err != nil {
		return modelgw.InputItem{}, err
	}
	roleText, err := requiredString(fields["role"], "message role")
	if err != nil {
		return modelgw.InputItem{}, err
	}
	role := modelgw.Role(roleText)
	switch role {
	case modelgw.RoleSystem, modelgw.RoleDeveloper, modelgw.RoleUser, modelgw.RoleAssistant:
	default:
		return modelgw.InputItem{}, fmt.Errorf("unsupported message role %q", roleText)
	}
	parts, err := parseWireContent(fields["content"], true)
	if err != nil {
		return modelgw.InputItem{}, err
	}
	if role != modelgw.RoleUser {
		for _, part := range parts {
			if part.Kind == modelgw.ContentImage {
				return modelgw.InputItem{}, errors.New("image content is only supported in user messages")
			}
		}
	}
	return modelgw.InputItem{Kind: modelgw.ItemMessage, Role: role, Parts: parts}, nil
}

func parseWireContent(raw json.RawMessage, allowImages bool) ([]modelgw.ContentPart, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("[]")) {
		return nil, nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []modelgw.ContentPart{{Kind: modelgw.ContentText, Text: text}}, nil
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, errors.New("message content must be a string or array")
	}
	parts := make([]modelgw.ContentPart, 0, len(entries))
	for index, entry := range entries {
		fields, err := objectFields(entry)
		if err != nil {
			return nil, fmt.Errorf("content %d: %w", index, err)
		}
		kind, _ := rawString(fields["type"])
		switch kind {
		case "input_text", "output_text", "text":
			if err := rejectUnknown(fields, "type", "text", "annotations"); err != nil {
				return nil, fmt.Errorf("content %d: %w", index, err)
			}
			text, err := requiredString(fields["text"], "text content")
			if err != nil {
				return nil, fmt.Errorf("content %d: %w", index, err)
			}
			parts = append(parts, modelgw.ContentPart{Kind: modelgw.ContentText, Text: text})
		case "input_image", "image_url", "image":
			if !allowImages {
				return nil, errors.New("image input is not supported here")
			}
			if err := rejectUnknown(fields, "type", "image_url", "media_type", "detail"); err != nil {
				return nil, fmt.Errorf("content %d: %w", index, err)
			}
			image, err := parseWireImage(fields)
			if err != nil {
				return nil, fmt.Errorf("content %d: %w", index, err)
			}
			parts = append(parts, modelgw.ContentPart{Kind: modelgw.ContentImage, Image: image})
		default:
			return nil, fmt.Errorf("content %d has unsupported type %q", index, kind)
		}
	}
	return parts, nil
}

func parseWireImage(fields map[string]json.RawMessage) (*modelgw.Image, error) {
	raw := fields["image_url"]
	if len(raw) == 0 {
		raw = fields["image"]
	}
	if len(raw) == 0 {
		return nil, errors.New("image input has no image_url")
	}
	imageURL, err := imageURLString(raw)
	if err != nil {
		return nil, err
	}
	mediaType, _ := rawString(fields["media_type"])
	if strings.HasPrefix(imageURL, "data:") {
		image, err := decodeDataImage(imageURL)
		if err != nil {
			return nil, err
		}
		if mediaType != "" && !strings.EqualFold(mediaType, image.MediaType) {
			return nil, errors.New("image media_type does not match data URL")
		}
		return image, nil
	}
	parsed, err := url.Parse(imageURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("image input only accepts inline data or an http(s) URL")
	}
	return &modelgw.Image{URL: imageURL, MediaType: mediaType}, nil
}

func imageURLString(raw json.RawMessage) (string, error) {
	var value string
	if json.Unmarshal(raw, &value) == nil {
		if value == "" {
			return "", errors.New("image URL is empty")
		}
		return value, nil
	}
	fields, err := objectFields(raw)
	if err != nil {
		return "", errors.New("image_url must be a string or object")
	}
	if err := rejectUnknown(fields, "url"); err != nil {
		return "", err
	}
	value, err = requiredString(fields["url"], "image URL")
	if err != nil {
		return "", err
	}
	return value, nil
}

func decodeDataImage(value string) (*modelgw.Image, error) {
	header, payload, ok := strings.Cut(strings.TrimPrefix(value, "data:"), ",")
	if !ok {
		return nil, errors.New("image data URL has no payload")
	}
	fields := strings.Split(header, ";")
	if len(fields) < 2 || !strings.EqualFold(fields[len(fields)-1], "base64") {
		return nil, errors.New("image data URL must be base64 encoded")
	}
	mediaType := fields[0]
	if !strings.HasPrefix(strings.ToLower(mediaType), "image/") {
		return nil, errors.New("data URL does not describe an image")
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(data) == 0 {
		return nil, errors.New("image data URL is not valid base64")
	}
	return &modelgw.Image{Data: data, MediaType: mediaType}, nil
}

func parseWireToolCall(fields map[string]json.RawMessage, kind modelgw.ToolKind) (modelgw.InputItem, error) {
	if err := rejectUnknown(fields, "type", "id", "status", "call_id", "namespace", "name", "arguments", "input"); err != nil {
		return modelgw.InputItem{}, err
	}
	callID, _ := rawString(fields["call_id"])
	if callID == "" {
		callID, _ = rawString(fields["id"])
	}
	name, err := requiredString(fields["name"], "tool call name")
	if err != nil {
		return modelgw.InputItem{}, err
	}
	if callID == "" {
		return modelgw.InputItem{}, errors.New("tool call is missing call_id")
	}
	namespace, _ := rawString(fields["namespace"])
	arguments := ""
	if kind == modelgw.ToolCustom {
		arguments, _ = rawString(fields["input"])
	} else if raw := fields["arguments"]; len(raw) > 0 {
		if value, ok := rawString(raw); ok {
			arguments = value
		} else {
			arguments = string(raw)
		}
	}
	return modelgw.InputItem{Kind: modelgw.ItemToolCall, CallID: callID, Namespace: modelgw.NormalizeNamespace(namespace), ToolName: name, ToolKind: kind, Arguments: arguments}, nil
}

func parseWireToolOutput(fields map[string]json.RawMessage, itemType string) (modelgw.InputItem, error) {
	if err := rejectUnknown(fields, "type", "id", "status", "call_id", "namespace", "output"); err != nil {
		return modelgw.InputItem{}, err
	}
	callID, err := requiredString(fields["call_id"], "tool output call_id")
	if err != nil {
		return modelgw.InputItem{}, err
	}
	parts, err := parseWireContent(fields["output"], true)
	if err != nil {
		return modelgw.InputItem{}, err
	}
	kind := modelgw.ToolFunction
	if itemType == "custom_tool_call_output" {
		kind = modelgw.ToolCustom
	}
	namespace, _ := rawString(fields["namespace"])
	return modelgw.InputItem{Kind: modelgw.ItemToolResult, CallID: callID, Namespace: modelgw.NormalizeNamespace(namespace), ToolKind: kind, ToolOutput: parts}, nil
}

func parseWireTools(rawTools []json.RawMessage) ([]modelgw.Tool, error) {
	return parseWireToolsInNamespace(rawTools, "")
}

func parseWireToolsInNamespace(rawTools []json.RawMessage, namespace string) ([]modelgw.Tool, error) {
	tools := make([]modelgw.Tool, 0, len(rawTools))
	for index, raw := range rawTools {
		fields, err := objectFields(raw)
		if err != nil {
			return nil, fmt.Errorf("tool %d: %w", index, err)
		}
		if kind, _ := rawString(fields["type"]); kind == "namespace" {
			if err := rejectUnknown(fields, "type", "name", "description", "tools"); err != nil {
				return nil, fmt.Errorf("tool %d: %w", index, err)
			}
			name, err := requiredString(fields["name"], "tool namespace")
			if err != nil {
				return nil, fmt.Errorf("tool %d: %w", index, err)
			}
			var members []json.RawMessage
			if err := json.Unmarshal(fields["tools"], &members); err != nil || len(members) == 0 {
				return nil, fmt.Errorf("tool %d: namespace tools must be a non-empty array", index)
			}
			nested, err := parseWireToolsInNamespace(members, name)
			if err != nil {
				return nil, fmt.Errorf("tool %d: %w", index, err)
			}
			tools = append(tools, nested...)
			continue
		}
		tool, err := parseWireTool(raw, namespace)
		if err != nil {
			return nil, fmt.Errorf("tool %d: %w", index, err)
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

func parseWireTool(raw json.RawMessage, namespace string) (modelgw.Tool, error) {
	fields, err := objectFields(raw)
	if err != nil {
		return modelgw.Tool{}, err
	}
	kind, _ := rawString(fields["type"])
	switch kind {
	case "function":
		source := fields
		if nested, ok := fields["function"]; ok {
			source, err = objectFields(nested)
			if err != nil {
				return modelgw.Tool{}, errors.New("function tool definition is invalid")
			}
		}
		name, err := requiredString(source["name"], "function tool name")
		if err != nil {
			return modelgw.Tool{}, err
		}
		schema := source["parameters"]
		if len(bytes.TrimSpace(schema)) == 0 {
			return modelgw.Tool{}, errors.New("function tool has no parameters")
		}
		description, _ := rawString(source["description"])
		strict, _ := rawBool(source["strict"])
		return modelgw.Tool{Kind: modelgw.ToolFunction, Namespace: modelgw.NormalizeNamespace(namespace), Name: name, Description: description, Schema: append(json.RawMessage(nil), schema...), Strict: strict}, nil
	case "custom":
		if err := rejectUnknown(fields, "type", "name", "description", "format"); err != nil {
			return modelgw.Tool{}, err
		}
		name, err := requiredString(fields["name"], "custom tool name")
		if err != nil {
			return modelgw.Tool{}, err
		}
		description, _ := rawString(fields["description"])
		return modelgw.Tool{Kind: modelgw.ToolCustom, Namespace: modelgw.NormalizeNamespace(namespace), Name: name, Description: description, Format: append(json.RawMessage(nil), fields["format"]...)}, nil
	default:
		return modelgw.Tool{}, fmt.Errorf("unsupported tool type %q", kind)
	}
}

func parseWireToolChoice(raw json.RawMessage) (modelgw.ToolChoice, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return modelgw.ToolChoice{}, nil
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		switch value {
		case "auto":
			return modelgw.ToolChoice{Mode: modelgw.ToolChoiceAuto}, nil
		case "none":
			return modelgw.ToolChoice{Mode: modelgw.ToolChoiceNone}, nil
		case "required":
			return modelgw.ToolChoice{Mode: modelgw.ToolChoiceRequired}, nil
		default:
			return modelgw.ToolChoice{}, fmt.Errorf("unsupported tool_choice %q", value)
		}
	}
	fields, err := objectFields(raw)
	if err != nil {
		return modelgw.ToolChoice{}, errors.New("tool_choice must be a string or object")
	}
	kind, _ := rawString(fields["type"])
	if kind != "function" && kind != "custom" {
		return modelgw.ToolChoice{}, fmt.Errorf("unsupported tool_choice type %q", kind)
	}
	name, err := requiredString(fields["name"], "tool_choice name")
	if err != nil {
		return modelgw.ToolChoice{}, err
	}
	namespace, _ := rawString(fields["namespace"])
	return modelgw.ToolChoice{Mode: modelgw.ToolChoiceNamed, Namespace: modelgw.NormalizeNamespace(namespace), Name: name}, nil
}

func objectFields(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&fields); err != nil || fields == nil {
		return nil, errors.New("value must be a JSON object")
	}
	return fields, nil
}

func rejectUnknown(fields map[string]json.RawMessage, allowed ...string) error {
	allowedSet := make(map[string]bool, len(allowed))
	for _, key := range allowed {
		allowedSet[key] = true
	}
	for key := range fields {
		if !allowedSet[key] {
			return fmt.Errorf("unsupported field %q", key)
		}
	}
	return nil
}

func rawString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", false
	}
	return value, true
}

func rawBool(raw json.RawMessage) (bool, bool) {
	if len(raw) == 0 {
		return false, false
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, false
	}
	return value, true
}

func requiredString(raw json.RawMessage, label string) (string, error) {
	value, ok := rawString(raw)
	if !ok || value == "" {
		return "", fmt.Errorf("%s must be a non-empty string", label)
	}
	return value, nil
}

var fallbackID atomic.Uint64

func newPublicID(prefix string) string {
	var random [12]byte
	if _, err := rand.Read(random[:]); err == nil {
		return prefix + "_" + hex.EncodeToString(random[:])
	}
	return fmt.Sprintf("%s_%x", prefix, fallbackID.Add(1))
}

type sseResponseEvent struct {
	kind string
	data map[string]any
}

type responsesCodec struct {
	responseID  string
	model       string
	nextIndex   int
	slots       []map[string]any
	messages    map[string]*messageState
	tools       map[string]*toolState
	pendingTool map[string]bool
	usage       modelgw.Usage
	completed   map[string]any
	done        bool
}

type messageState struct {
	itemID      string
	outputIndex int
	text        strings.Builder
	closed      bool
}

type toolState struct {
	itemID      string
	outputIndex int
	callID      string
	namespace   string
	name        string
	kind        modelgw.ToolKind
	arguments   strings.Builder
	streamed    bool
	completed   bool
}

func newResponsesCodec(responseID, model string) *responsesCodec {
	return &responsesCodec{
		responseID:  responseID,
		model:       model,
		messages:    make(map[string]*messageState),
		tools:       make(map[string]*toolState),
		pendingTool: make(map[string]bool),
	}
}

func (c *responsesCodec) start() []sseResponseEvent {
	return []sseResponseEvent{
		{kind: "response.created", data: map[string]any{"type": "response.created", "response": c.responseShell("in_progress")}},
		{kind: "response.in_progress", data: map[string]any{"type": "response.in_progress", "response": c.responseShell("in_progress")}},
	}
}

func (c *responsesCodec) apply(event modelgw.Event) ([]sseResponseEvent, bool, error) {
	if c.done {
		return nil, false, errors.New("model emitted an event after completion")
	}
	var output []sseResponseEvent
	switch event.Kind {
	case modelgw.EventOutputStarted:
		if event.ItemID == "" || event.OutputKind == "" {
			return nil, false, errors.New("output start event is incomplete")
		}
		switch event.OutputKind {
		case modelgw.OutputText:
			closed, err := c.closeMessages()
			if err != nil {
				return nil, false, err
			}
			output = append(output, closed...)
			started, err := c.startMessage(event.ItemID)
			if err != nil {
				return nil, false, err
			}
			output = append(output, started...)
		case modelgw.OutputToolCall:
			if c.pendingTool[event.ItemID] {
				return nil, false, errors.New("duplicate output start")
			}
			c.pendingTool[event.ItemID] = true
		default:
			return nil, false, fmt.Errorf("unsupported output kind %q", event.OutputKind)
		}
	case modelgw.EventTextDelta:
		message := c.messages[event.ItemID]
		if message == nil || message.closed {
			return nil, false, errors.New("text delta has no started output")
		}
		message.text.WriteString(event.Delta)
		output = append(output, sseResponseEvent{kind: "response.output_text.delta", data: map[string]any{
			"type": "response.output_text.delta", "item_id": message.itemID, "output_index": message.outputIndex,
			"content_index": 0, "delta": event.Delta,
		}})
	case modelgw.EventToolCallStarted:
		if event.ItemID == "" || event.ToolCallID == "" || event.ToolName == "" || event.ToolKind == "" {
			return nil, false, errors.New("tool call start event is incomplete")
		}
		closed, err := c.closeMessages()
		if err != nil {
			return nil, false, err
		}
		output = append(output, closed...)
		started, err := c.startTool(event)
		if err != nil {
			return nil, false, err
		}
		output = append(output, started)
	case modelgw.EventToolCallArgumentsDelta:
		tool := c.tools[event.ItemID]
		if tool == nil || tool.completed {
			return nil, false, errors.New("tool argument delta has no started call")
		}
		tool.arguments.WriteString(event.Delta)
		tool.streamed = true
		output = append(output, toolDelta(tool, event.Delta))
	case modelgw.EventToolCallCompleted:
		done, err := c.completeTool(event)
		if err != nil {
			return nil, false, err
		}
		output = append(output, done...)
	case modelgw.EventUsage:
		if event.Usage == nil {
			return nil, false, errors.New("usage event has no usage")
		}
		c.usage = *event.Usage
	case modelgw.EventCompleted:
		closed, err := c.closeMessages()
		if err != nil {
			return nil, false, err
		}
		output = append(output, closed...)
		if len(c.pendingTool) > 0 {
			return nil, false, errors.New("model completed with an unfinished tool call")
		}
		for _, tool := range c.tools {
			if !tool.completed {
				return nil, false, errors.New("model completed with an unfinished tool call")
			}
		}
		c.completed = c.responseShell("completed")
		c.done = true
		output = append(output, sseResponseEvent{kind: "response.completed", data: map[string]any{
			"type": "response.completed", "response": c.completed,
		}})
		return output, true, nil
	default:
		return nil, false, fmt.Errorf("unsupported model event %q", event.Kind)
	}
	return output, false, nil
}

func (c *responsesCodec) startMessage(adapterItemID string) ([]sseResponseEvent, error) {
	if c.messages[adapterItemID] != nil {
		return nil, errors.New("duplicate message output")
	}
	index := c.allocateSlot()
	state := &messageState{itemID: fmt.Sprintf("msg_%s_%d", c.responseID, index), outputIndex: index}
	c.messages[adapterItemID] = state
	return []sseResponseEvent{
		{kind: "response.output_item.added", data: map[string]any{
			"type": "response.output_item.added", "output_index": index,
			"item": map[string]any{"id": state.itemID, "type": "message", "role": "assistant", "status": "in_progress", "content": []any{}},
		}},
		{kind: "response.content_part.added", data: map[string]any{
			"type": "response.content_part.added", "item_id": state.itemID, "output_index": index, "content_index": 0,
			"part": map[string]any{"type": "output_text", "text": "", "annotations": []any{}},
		}},
	}, nil
}

func (c *responsesCodec) closeMessages() ([]sseResponseEvent, error) {
	var output []sseResponseEvent
	for _, state := range c.messages {
		if state.closed {
			continue
		}
		text := state.text.String()
		state.closed = true
		output = append(output,
			sseResponseEvent{kind: "response.output_text.done", data: map[string]any{
				"type": "response.output_text.done", "item_id": state.itemID, "output_index": state.outputIndex,
				"content_index": 0, "text": text,
			}},
			sseResponseEvent{kind: "response.content_part.done", data: map[string]any{
				"type": "response.content_part.done", "item_id": state.itemID, "output_index": state.outputIndex,
				"content_index": 0, "part": map[string]any{"type": "output_text", "text": text, "annotations": []any{}},
			}},
		)
		item := map[string]any{
			"id": state.itemID, "type": "message", "role": "assistant", "status": "completed",
			"content": []any{map[string]any{"type": "output_text", "text": text, "annotations": []any{}}},
		}
		c.slots[state.outputIndex] = item
		output = append(output, sseResponseEvent{kind: "response.output_item.done", data: map[string]any{
			"type": "response.output_item.done", "output_index": state.outputIndex, "item": item,
		}})
	}
	return output, nil
}

func (c *responsesCodec) startTool(event modelgw.Event) (sseResponseEvent, error) {
	if c.tools[event.ItemID] != nil {
		return sseResponseEvent{}, errors.New("duplicate tool call output")
	}
	if c.pendingTool[event.ItemID] {
		delete(c.pendingTool, event.ItemID)
	}
	index := c.allocateSlot()
	itemID := fmt.Sprintf("fc_%s_%d", c.responseID, index)
	itemType := "function_call"
	item := map[string]any{
		"id": itemID, "type": itemType, "status": "in_progress", "call_id": event.ToolCallID,
		"name": event.ToolName, "arguments": "",
	}
	if event.ToolKind == modelgw.ToolCustom {
		itemID = fmt.Sprintf("ct_%s_%d", c.responseID, index)
		itemType = "custom_tool_call"
		item = map[string]any{
			"id": itemID, "type": itemType, "status": "in_progress", "call_id": event.ToolCallID,
			"name": event.ToolName, "input": "",
		}
	} else if event.ToolKind != modelgw.ToolFunction {
		return sseResponseEvent{}, fmt.Errorf("unsupported tool kind %q", event.ToolKind)
	}
	if namespace := modelgw.NormalizeNamespace(event.Namespace); namespace != "" {
		item["namespace"] = namespace
	}
	state := &toolState{itemID: itemID, outputIndex: index, callID: event.ToolCallID, namespace: modelgw.NormalizeNamespace(event.Namespace), name: event.ToolName, kind: event.ToolKind}
	c.tools[event.ItemID] = state
	return sseResponseEvent{kind: "response.output_item.added", data: map[string]any{
		"type": "response.output_item.added", "output_index": index, "item": item,
	}}, nil
}

func (c *responsesCodec) completeTool(event modelgw.Event) ([]sseResponseEvent, error) {
	state := c.tools[event.ItemID]
	if state == nil || state.completed {
		return nil, errors.New("tool completion has no started call")
	}
	arguments := event.Arguments
	if arguments == "" {
		arguments = state.arguments.String()
	} else if state.arguments.Len() > 0 && state.arguments.String() != arguments {
		return nil, errors.New("completed tool arguments differ from streamed arguments")
	}
	var output []sseResponseEvent
	if !state.streamed && arguments != "" {
		output = append(output, toolDelta(state, arguments))
	}
	state.arguments.Reset()
	state.arguments.WriteString(arguments)
	state.completed = true
	if state.kind == modelgw.ToolCustom {
		output = append(output, sseResponseEvent{kind: "response.custom_tool_call_input.done", data: map[string]any{
			"type": "response.custom_tool_call_input.done", "item_id": state.itemID, "call_id": state.callID,
			"output_index": state.outputIndex, "input": arguments,
		}})
	} else {
		output = append(output, sseResponseEvent{kind: "response.function_call_arguments.done", data: map[string]any{
			"type": "response.function_call_arguments.done", "item_id": state.itemID, "output_index": state.outputIndex,
			"name": state.name, "arguments": arguments,
		}})
	}
	itemType, payloadKey := "function_call", "arguments"
	if state.kind == modelgw.ToolCustom {
		itemType, payloadKey = "custom_tool_call", "input"
	}
	item := map[string]any{
		"id": state.itemID, "type": itemType, "status": "completed", "call_id": state.callID,
		"name": state.name, payloadKey: arguments,
	}
	if state.namespace != "" {
		item["namespace"] = state.namespace
	}
	c.slots[state.outputIndex] = item
	output = append(output, sseResponseEvent{kind: "response.output_item.done", data: map[string]any{
		"type": "response.output_item.done", "output_index": state.outputIndex, "item": item,
	}})
	return output, nil
}

func toolDelta(state *toolState, delta string) sseResponseEvent {
	if state.kind == modelgw.ToolCustom {
		return sseResponseEvent{kind: "response.custom_tool_call_input.delta", data: map[string]any{
			"type": "response.custom_tool_call_input.delta", "item_id": state.itemID, "call_id": state.callID,
			"output_index": state.outputIndex, "delta": delta,
		}}
	}
	return sseResponseEvent{kind: "response.function_call_arguments.delta", data: map[string]any{
		"type": "response.function_call_arguments.delta", "item_id": state.itemID,
		"output_index": state.outputIndex, "delta": delta,
	}}
}

func (c *responsesCodec) allocateSlot() int {
	index := len(c.slots)
	c.slots = append(c.slots, nil)
	return index
}

func (c *responsesCodec) responseShell(status string) map[string]any {
	output := make([]map[string]any, 0, len(c.slots))
	for _, slot := range c.slots {
		if slot != nil {
			output = append(output, slot)
		}
	}
	return map[string]any{
		"id": c.responseID, "object": "response", "status": status, "model": c.model, "output": output,
		"usage": map[string]any{
			"input_tokens": c.usage.InputTokens, "input_tokens_details": map[string]any{"cached_tokens": 0},
			"output_tokens": c.usage.OutputTokens, "output_tokens_details": map[string]any{"reasoning_tokens": 0},
			"total_tokens": c.usage.TotalTokens,
		},
	}
}

func (c *responsesCodec) completedResponse() map[string]any {
	return c.completed
}

func (c *responsesCodec) failed() sseResponseEvent {
	return sseResponseEvent{kind: "response.failed", data: map[string]any{
		"type": "response.failed", "response": map[string]any{
			"id": c.responseID, "object": "response", "status": "failed",
			"error": map[string]any{"code": "upstream_error", "message": "model provider request failed"},
		},
	}}
}
