package qoder

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

func (a *Adapter) openMessages(ctx context.Context, model modelgw.ModelID, req modelgw.TurnRequest) (modelgw.TurnStream, error) {
	body, err := translateMessagesRequest(model, req)
	if err != nil {
		return nil, err
	}
	res, err := a.doRequest(ctx, http.MethodPost, "chat.completions", "/v1/messages", body, "text/event-stream", true)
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
			return newMessagesJSONStream(res.Body, toolIndex(req.Tools))
		}
		res.Body.Close()
		return nil, errors.New("Qoder model interface returned an unsupported response")
	}
	return newMessagesStream(res.Body, toolIndex(req.Tools)), nil
}

func translateMessagesRequest(model modelgw.ModelID, req modelgw.TurnRequest) ([]byte, error) {
	if req.ReasoningEffort != "" {
		return nil, fmt.Errorf("%w: reasoning effort is not verified for the Qoder anthropic protocol", modelgw.ErrUnsupported)
	}
	type block = map[string]any
	type message struct {
		Role    string  `json:"role"`
		Content []block `json:"content"`
	}
	messages := make([]message, 0, len(req.Items))
	appendMessage := func(role string, content ...block) {
		if len(content) == 0 {
			return
		}
		if len(messages) > 0 && messages[len(messages)-1].Role == role && role != "assistant" {
			messages[len(messages)-1].Content = append(messages[len(messages)-1].Content, content...)
			return
		}
		messages = append(messages, message{Role: role, Content: content})
	}

	for _, item := range req.Items {
		switch item.Kind {
		case modelgw.ItemMessage:
			content, err := messagesContent(item.Parts)
			if err != nil {
				return nil, err
			}
			appendMessage(string(item.Role), content...)
		case modelgw.ItemToolCall:
			if item.ToolKind != modelgw.ToolFunction {
				return nil, fmt.Errorf("%w: custom tools cannot be represented by the Qoder anthropic protocol", modelgw.ErrUnsupported)
			}
			var input any
			if err := json.Unmarshal([]byte(item.Arguments), &input); err != nil {
				return nil, fmt.Errorf("%w: invalid tool call arguments in history", modelgw.ErrInvalidRequest)
			}
			appendMessage("assistant", block{"type": "tool_use", "id": item.CallID, "name": modelgw.ProviderToolName(item.Namespace, item.ToolName), "input": input})
		case modelgw.ItemToolResult:
			content, err := messagesContent(item.ToolOutput)
			if err != nil {
				return nil, err
			}
			appendMessage("user", block{"type": "tool_result", "tool_use_id": item.CallID, "content": content})
		default:
			return nil, fmt.Errorf("%w: unsupported Qoder input item", modelgw.ErrUnsupported)
		}
	}
	tools := make([]map[string]any, 0, len(req.Tools))
	for _, tool := range req.Tools {
		if tool.Kind != modelgw.ToolFunction {
			return nil, fmt.Errorf("%w: custom tools cannot be represented by the Qoder anthropic protocol", modelgw.ErrUnsupported)
		}
		definition := map[string]any{"name": modelgw.ProviderToolName(tool.Namespace, tool.Name), "input_schema": tool.Schema}
		if tool.Description != "" {
			definition["description"] = tool.Description
		}
		tools = append(tools, definition)
	}
	body := map[string]any{
		"model": string(model), "messages": messages, "max_tokens": req.MaxOutputTokens, "stream": true,
	}
	if body["max_tokens"].(int) <= 0 {
		body["max_tokens"] = 4096
	}
	if strings.TrimSpace(req.Instructions) != "" {
		body["system"] = req.Instructions
	}
	if len(tools) > 0 && req.ToolChoice.Mode != modelgw.ToolChoiceNone {
		body["tools"] = tools
		switch req.ToolChoice.Mode {
		case "", modelgw.ToolChoiceAuto:
			body["tool_choice"] = map[string]any{"type": "auto"}
		case modelgw.ToolChoiceRequired:
			body["tool_choice"] = map[string]any{"type": "any"}
		case modelgw.ToolChoiceNamed:
			body["tool_choice"] = map[string]any{"type": "tool", "name": modelgw.ProviderToolName(req.ToolChoice.Namespace, req.ToolChoice.Name)}
		default:
			return nil, fmt.Errorf("%w: unsupported Qoder tool choice", modelgw.ErrUnsupported)
		}
		if req.ParallelTools != nil && !*req.ParallelTools {
			choice := body["tool_choice"].(map[string]any)
			choice["disable_parallel_tool_use"] = true
		}
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, errors.New("could not encode Qoder model request")
	}
	return encoded, nil
}

func messagesContent(parts []modelgw.ContentPart) ([]map[string]any, error) {
	content := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Kind {
		case modelgw.ContentText:
			content = append(content, map[string]any{"type": "text", "text": part.Text})
		case modelgw.ContentImage:
			source := map[string]any{}
			if len(part.Image.Data) > 0 {
				source["type"] = "base64"
				source["media_type"] = part.Image.MediaType
				source["data"] = base64.StdEncoding.EncodeToString(part.Image.Data)
			} else {
				source["type"] = "url"
				source["url"] = part.Image.URL
			}
			content = append(content, map[string]any{"type": "image", "source": source})
		default:
			return nil, fmt.Errorf("%w: unsupported Qoder content", modelgw.ErrUnsupported)
		}
	}
	return content, nil
}

type messagesStream struct {
	body        io.ReadCloser
	reader      *bufio.Reader
	pending     []modelgw.Event
	text        bool
	terminal    bool
	closed      bool
	inputTok    int64
	outputTok   int64
	stopReason  modelgw.FinishReason
	tools       map[int]*upstreamTool
	toolsByName map[string]modelgw.Tool
}

func newMessagesStream(body io.ReadCloser, toolsByName map[string]modelgw.Tool) *messagesStream {
	return &messagesStream{body: body, reader: bufio.NewReader(body), tools: make(map[int]*upstreamTool), toolsByName: toolsByName}
}

func toolIndex(tools []modelgw.Tool) map[string]modelgw.Tool {
	index := make(map[string]modelgw.Tool, len(tools))
	for _, tool := range tools {
		index[modelgw.ProviderToolName(tool.Namespace, tool.Name)] = tool
	}
	return index
}

func (s *messagesStream) Next(ctx context.Context) (modelgw.Event, error) {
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
		if err := s.apply(data); err != nil {
			return modelgw.Event{}, err
		}
		if event, ok := pop(&s.pending); ok {
			return event, nil
		}
		if s.terminal {
			return modelgw.Event{}, io.EOF
		}
	}
}

func (s *messagesStream) apply(data string) error {
	var event struct {
		Type    string `json:"type"`
		Index   int    `json:"index"`
		Message struct {
			Usage struct {
				InputTokens  int64 `json:"input_tokens"`
				OutputTokens int64 `json:"output_tokens"`
			} `json:"usage"`
		} `json:"message"`
		ContentBlock struct {
			Type string `json:"type"`
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"content_block"`
		Delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
			StopReason  string `json:"stop_reason"`
		} `json:"delta"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(data), &event); err != nil {
		return errors.New("Qoder model stream returned an invalid event")
	}
	switch event.Type {
	case "message_start":
		s.inputTok = event.Message.Usage.InputTokens
		s.outputTok = event.Message.Usage.OutputTokens
	case "content_block_start":
		switch event.ContentBlock.Type {
		case "text":
			if !s.text {
				s.text = true
				s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text", OutputKind: modelgw.OutputText})
			}
		case "tool_use":
			namespace, name, kind := resolveAnthropicTool(s.toolsByName, event.ContentBlock.Name)
			state := &upstreamTool{itemID: fmt.Sprintf("tool_%d", event.Index), callID: event.ContentBlock.ID, namespace: namespace, name: name, kind: string(kind), started: true}
			s.tools[event.Index] = state
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: kind})
		}
	case "content_block_delta":
		switch event.Delta.Type {
		case "text_delta":
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text", Delta: event.Delta.Text})
		case "input_json_delta":
			if state := s.tools[event.Index]; state != nil {
				state.arguments.WriteString(event.Delta.PartialJSON)
				s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: event.Delta.PartialJSON})
			}
		}
	case "content_block_stop":
		if state := s.tools[event.Index]; state != nil && !state.completed {
			state.completed = true
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallCompleted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: modelgw.ToolKind(state.kind), Arguments: state.arguments.String()})
		}
	case "message_delta":
		if event.Usage.InputTokens != 0 {
			s.inputTok = event.Usage.InputTokens
		}
		if event.Usage.OutputTokens != 0 {
			s.outputTok = event.Usage.OutputTokens
		}
		s.stopReason = anthropicFinishReason(event.Delta.StopReason)
	case "message_stop":
		if s.inputTok != 0 || s.outputTok != 0 {
			s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{
				InputTokens: s.inputTok, OutputTokens: s.outputTok, TotalTokens: s.inputTok + s.outputTok,
			}})
		}
		reason := s.stopReason
		if reason == "" {
			reason = modelgw.FinishStop
		}
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: reason})
		s.terminal = true
	case "error":
		return errors.New("Qoder model stream returned an error event")
	}
	return nil
}

func resolveAnthropicTool(index map[string]modelgw.Tool, providerName string) (string, string, modelgw.ToolKind) {
	if tool, ok := index[providerName]; ok {
		return tool.Namespace, tool.Name, tool.Kind
	}
	return "", providerName, modelgw.ToolFunction
}

func anthropicFinishReason(value string) modelgw.FinishReason {
	switch value {
	case "tool_use":
		return modelgw.FinishToolCalls
	case "max_tokens":
		return modelgw.FinishLength
	case "refusal":
		return modelgw.FinishContentFilter
	case "end_turn", "stop_sequence":
		return modelgw.FinishStop
	default:
		return modelgw.FinishStop
	}
}

func (s *messagesStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.body == nil {
		return nil
	}
	return s.body.Close()
}
