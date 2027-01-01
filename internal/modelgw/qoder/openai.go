package qoder

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

type chatMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content"`
	ToolCalls  []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type chatToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function chatFunction `json:"function"`
}

type chatFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

func (a *Adapter) openChat(ctx context.Context, model modelgw.ModelID, req modelgw.TurnRequest) (modelgw.TurnStream, error) {
	body, tools, err := translateChatRequest(model, req)
	if err != nil {
		return nil, err
	}
	res, err := a.doRequest(ctx, http.MethodPost, "chat.completions", "/v1/chat/completions", body, "text/event-stream", false)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		defer res.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		return nil, fmt.Errorf("Qoder model interface returned HTTP %d", res.StatusCode)
	}
	if !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/event-stream") {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(res.Header.Get("Content-Type"))), "application/json") {
			return newChatJSONStream(res.Body, tools)
		}
		res.Body.Close()
		return nil, errors.New("Qoder model interface returned an unsupported response")
	}
	return newChatStream(res.Body, tools), nil
}

func translateChatRequest(model modelgw.ModelID, req modelgw.TurnRequest) ([]byte, map[string]modelgw.Tool, error) {
	messages := make([]chatMessage, 0, len(req.Items)+1)
	if strings.TrimSpace(req.Instructions) != "" {
		messages = append(messages, chatMessage{Role: "system", Content: req.Instructions})
	}
	for _, item := range req.Items {
		switch item.Kind {
		case modelgw.ItemMessage:
			content, err := chatContent(item.Parts)
			if err != nil {
				return nil, nil, err
			}
			messages = append(messages, chatMessage{Role: string(item.Role), Content: content})
		case modelgw.ItemToolCall:
			arguments := item.Arguments
			if item.ToolKind == modelgw.ToolCustom {
				encoded, err := json.Marshal(map[string]string{"input": item.Arguments})
				if err != nil {
					return nil, nil, errors.New("could not encode custom tool input")
				}
				arguments = string(encoded)
			}
			call := chatToolCall{ID: item.CallID, Type: "function", Function: chatFunction{Name: modelgw.ProviderToolName(item.Namespace, item.ToolName), Arguments: arguments}}
			if len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
				messages[len(messages)-1].ToolCalls = append(messages[len(messages)-1].ToolCalls, call)
			} else {
				messages = append(messages, chatMessage{Role: "assistant", Content: nil, ToolCalls: []chatToolCall{call}})
			}
		case modelgw.ItemToolResult:
			content, err := chatContent(item.ToolOutput)
			if err != nil {
				return nil, nil, err
			}
			messages = append(messages, chatMessage{Role: "tool", Content: content, ToolCallID: item.CallID})
		default:
			return nil, nil, fmt.Errorf("%w: unsupported Qoder input item", modelgw.ErrUnsupported)
		}
	}

	tools := make([]map[string]any, 0, len(req.Tools))
	toolIndex := make(map[string]modelgw.Tool)
	for _, tool := range req.Tools {
		providerName := modelgw.ProviderToolName(tool.Namespace, tool.Name)
		function := map[string]any{"name": providerName}
		if tool.Description != "" {
			function["description"] = tool.Description
		}
		switch tool.Kind {
		case modelgw.ToolFunction:
			function["parameters"] = tool.Schema
		case modelgw.ToolCustom:
			function["parameters"] = map[string]any{
				"type": "object",
				"properties": map[string]any{
					"input": map[string]any{"type": "string", "description": "The complete free-form tool input."},
				},
				"required":             []string{"input"},
				"additionalProperties": false,
			}
		default:
			return nil, nil, fmt.Errorf("%w: unsupported Qoder tool kind", modelgw.ErrUnsupported)
		}
		toolIndex[providerName] = tool
		tools = append(tools, map[string]any{"type": "function", "function": function})
	}
	body := map[string]any{
		"model": string(model), "messages": messages, "stream": true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	switch req.ToolChoice.Mode {
	case "", modelgw.ToolChoiceAuto, modelgw.ToolChoiceNone, modelgw.ToolChoiceRequired:
		if req.ToolChoice.Mode != "" {
			body["tool_choice"] = string(req.ToolChoice.Mode)
		}
	case modelgw.ToolChoiceNamed:
		body["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": modelgw.ProviderToolName(req.ToolChoice.Namespace, req.ToolChoice.Name)}}
	default:
		return nil, nil, fmt.Errorf("%w: unsupported Qoder tool choice", modelgw.ErrUnsupported)
	}
	if req.ParallelTools != nil {
		body["parallel_tool_calls"] = *req.ParallelTools
	}
	if req.ReasoningEffort != "" {
		body["reasoning_effort"] = req.ReasoningEffort
	}
	if req.MaxOutputTokens > 0 {
		body["max_tokens"] = req.MaxOutputTokens
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, nil, errors.New("could not encode Qoder model request")
	}
	return encoded, toolIndex, nil
}

func chatContent(parts []modelgw.ContentPart) (any, error) {
	hasImage := false
	for _, part := range parts {
		if part.Kind == modelgw.ContentImage {
			hasImage = true
			break
		}
	}
	if !hasImage {
		var text strings.Builder
		for _, part := range parts {
			if part.Kind != modelgw.ContentText {
				return nil, fmt.Errorf("%w: unsupported Qoder content", modelgw.ErrUnsupported)
			}
			text.WriteString(part.Text)
		}
		return text.String(), nil
	}
	content := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Kind {
		case modelgw.ContentText:
			content = append(content, map[string]any{"type": "text", "text": part.Text})
		case modelgw.ContentImage:
			url := part.Image.URL
			if len(part.Image.Data) > 0 {
				url = "data:" + part.Image.MediaType + ";base64," + base64.StdEncoding.EncodeToString(part.Image.Data)
			}
			content = append(content, map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}})
		default:
			return nil, fmt.Errorf("%w: unsupported Qoder content", modelgw.ErrUnsupported)
		}
	}
	return content, nil
}

type chatStream struct {
	body        io.ReadCloser
	reader      *bufio.Reader
	pending     []modelgw.Event
	textStarted bool
	finish      modelgw.FinishReason
	terminal    bool
	closed      bool
	toolsByName map[string]modelgw.Tool
	tools       map[int]*upstreamTool
	sawTool     bool
}

type upstreamTool struct {
	itemID, callID, namespace, name, upstream, kind string
	arguments                                       strings.Builder
	started, completed                              bool
	emitted                                         int
}

func newChatStream(body io.ReadCloser, toolsByName map[string]modelgw.Tool) *chatStream {
	return &chatStream{body: body, reader: bufio.NewReader(body), toolsByName: toolsByName, tools: make(map[int]*upstreamTool)}
}

func (s *chatStream) Next(ctx context.Context) (modelgw.Event, error) {
	if event, ok := pop(&s.pending); ok {
		return event, nil
	}
	if s.terminal {
		return modelgw.Event{}, io.EOF
	}
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()
	for {
		data, err := readSSEData(s.reader)
		if err != nil {
			if ctx.Err() != nil {
				return modelgw.Event{}, ctx.Err()
			}
			return modelgw.Event{}, errors.New("Qoder model stream ended before completion")
		}
		if strings.TrimSpace(data) == "[DONE]" {
			if err := s.complete(); err != nil {
				return modelgw.Event{}, err
			}
			s.terminal = true
			if event, ok := pop(&s.pending); ok {
				return event, nil
			}
			return modelgw.Event{}, io.EOF
		}
		if err := s.apply(data); err != nil {
			return modelgw.Event{}, err
		}
		if event, ok := pop(&s.pending); ok {
			return event, nil
		}
	}
}

func (s *chatStream) apply(data string) error {
	var chunk struct {
		Choices []struct {
			Delta struct {
				Content   *string `json:"content"`
				ToolCalls []struct {
					Index    int    `json:"index"`
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"delta"`
			FinishReason *string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return errors.New("Qoder model stream returned an invalid chunk")
	}
	for _, choice := range chunk.Choices {
		if choice.Delta.Content != nil && *choice.Delta.Content != "" {
			s.queueText(*choice.Delta.Content)
		}
		for _, fragment := range choice.Delta.ToolCalls {
			s.applyTool(fragment.Index, fragment.ID, fragment.Function.Name, fragment.Function.Arguments)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			s.finish = modelFinishReason(*choice.FinishReason)
		}
	}
	if chunk.Usage != nil && (chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 || chunk.Usage.TotalTokens != 0) {
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{
			InputTokens: chunk.Usage.PromptTokens, OutputTokens: chunk.Usage.CompletionTokens, TotalTokens: chunk.Usage.TotalTokens,
		}})
	}
	return nil
}

func (s *chatStream) queueText(text string) {
	if !s.textStarted {
		s.textStarted = true
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text", OutputKind: modelgw.OutputText})
	}
	s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text", Delta: text})
}

func (s *chatStream) applyTool(index int, id, name, arguments string) {
	state := s.tools[index]
	if state == nil {
		state = &upstreamTool{itemID: fmt.Sprintf("tool_%d", index)}
		s.tools[index] = state
	}
	if id != "" {
		state.callID = id
	}
	if name != "" {
		state.upstream = name
	}
	state.arguments.WriteString(arguments)
	s.sawTool = true
	if !state.started && state.callID != "" && state.upstream != "" {
		namespace, canonicalName, kind := s.resolveTool(state.upstream)
		state.namespace, state.name = namespace, canonicalName
		state.kind = string(kind)
		state.started = true
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: kind})
	}
	if state.started && modelgw.ToolKind(state.kind) == modelgw.ToolFunction && state.arguments.Len() > state.emitted {
		all := state.arguments.String()
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: all[state.emitted:]})
		state.emitted = len(all)
	}
}

func (s *chatStream) complete() error {
	indices := make([]int, 0, len(s.tools))
	for index := range s.tools {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	for _, index := range indices {
		state := s.tools[index]
		if state.completed {
			continue
		}
		if state.upstream == "" {
			return errors.New("Qoder tool call completed without a name")
		}
		if state.callID == "" {
			state.callID = "call_" + randomID(8)
		}
		if !state.started {
			namespace, canonicalName, kind := s.resolveTool(state.upstream)
			state.namespace, state.name = namespace, canonicalName
			state.kind = string(kind)
			state.started = true
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: kind})
		}
		arguments := state.arguments.String()
		if modelgw.ToolKind(state.kind) == modelgw.ToolCustom {
			input, err := customToolInput(arguments)
			if err != nil {
				return err
			}
			if input != "" {
				s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: input})
			}
			arguments = input
		} else if state.arguments.Len() > state.emitted {
			all := state.arguments.String()
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: all[state.emitted:]})
		}
		state.completed = true
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallCompleted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: modelgw.ToolKind(state.kind), Arguments: arguments})
	}
	reason := s.finish
	if reason == "" {
		reason = modelgw.FinishStop
	}
	if s.sawTool {
		reason = modelgw.FinishToolCalls
	}
	s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: reason})
	return nil
}

func (s *chatStream) resolveTool(providerName string) (string, string, modelgw.ToolKind) {
	if tool, ok := s.toolsByName[providerName]; ok {
		return tool.Namespace, tool.Name, tool.Kind
	}
	return "", providerName, modelgw.ToolFunction
}

func customToolInput(arguments string) (string, error) {
	if arguments == "" {
		return "", nil
	}
	var wrapper struct {
		Input *string `json:"input"`
	}
	if err := json.Unmarshal([]byte(arguments), &wrapper); err != nil || wrapper.Input == nil {
		return "", errors.New("Qoder returned malformed custom tool input")
	}
	return *wrapper.Input, nil
}

func pop(events *[]modelgw.Event) (modelgw.Event, bool) {
	if len(*events) == 0 {
		return modelgw.Event{}, false
	}
	event := (*events)[0]
	*events = (*events)[1:]
	return event, true
}

func readSSEData(reader *bufio.Reader) (string, error) {
	var data []string
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			if line == "" && len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
			if strings.HasPrefix(line, "data:") {
				data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(data) > 0 {
				return strings.Join(data, "\n"), nil
			}
			return "", err
		}
	}
}

func modelFinishReason(value string) modelgw.FinishReason {
	switch value {
	case "tool_calls", "function_call":
		return modelgw.FinishToolCalls
	case "length":
		return modelgw.FinishLength
	case "content_filter":
		return modelgw.FinishContentFilter
	default:
		return modelgw.FinishStop
	}
}

func randomID(bytes int) string {
	buffer := make([]byte, bytes)
	if _, err := rand.Read(buffer); err != nil {
		return "0000000000000000"[:bytes*2]
	}
	return hex.EncodeToString(buffer)
}

func (s *chatStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.body == nil {
		return nil
	}
	return s.body.Close()
}
