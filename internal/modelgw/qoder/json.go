package qoder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/yujinping/cdx/internal/modelgw"
)

const maxJSONResponseBytes = 4 << 20

type bufferedStream struct {
	events []modelgw.Event
	closed bool
}

func (s *bufferedStream) Next(ctx context.Context) (modelgw.Event, error) {
	if s.closed || len(s.events) == 0 {
		return modelgw.Event{}, io.EOF
	}
	event := s.events[0]
	s.events = s.events[1:]
	return event, nil
}

func (s *bufferedStream) Close() error {
	s.closed = true
	return nil
}

func newChatJSONStream(body io.ReadCloser, tools map[string]modelgw.Tool) (modelgw.TurnStream, error) {
	defer body.Close()
	raw, err := readJSONResponse(body)
	if err != nil {
		return nil, err
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content   json.RawMessage `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int64 `json:"prompt_tokens"`
			CompletionTokens int64 `json:"completion_tokens"`
			TotalTokens      int64 `json:"total_tokens"`
		} `json:"usage"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, errors.New("Qoder model interface returned invalid JSON")
	}
	if len(bytes.TrimSpace(response.Error)) > 0 && string(bytes.TrimSpace(response.Error)) != "null" {
		return nil, errors.New("Qoder model interface returned an error response")
	}
	if len(response.Choices) == 0 {
		return nil, errors.New("Qoder model interface returned no choices")
	}
	choice := response.Choices[0]
	events := make([]modelgw.Event, 0)
	text, err := openAIContent(choice.Message.Content)
	if err != nil {
		return nil, err
	}
	if text != "" {
		events = append(events,
			modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text", OutputKind: modelgw.OutputText},
			modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text", Delta: text},
		)
	}
	type completedTool struct {
		itemID, callID, namespace, name string
		kind                            modelgw.ToolKind
		arguments                       string
	}
	completed := make([]completedTool, 0, len(choice.Message.ToolCalls))
	for index, call := range choice.Message.ToolCalls {
		if call.Function.Name == "" {
			return nil, errors.New("Qoder tool call has no name")
		}
		callID := call.ID
		if callID == "" {
			callID = "call_" + randomID(8)
		}
		namespace, name, kind := resolveTool(tools, call.Function.Name)
		itemID := fmt.Sprintf("tool_%d", index)
		events = append(events, modelgw.Event{
			Kind: modelgw.EventToolCallStarted, ItemID: itemID, ToolCallID: callID,
			Namespace: namespace, ToolName: name, ToolKind: kind,
		})
		arguments := call.Function.Arguments
		if kind == modelgw.ToolCustom {
			input, err := customToolInput(arguments)
			if err != nil {
				return nil, err
			}
			if input != "" {
				events = append(events, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: itemID, Delta: input})
			}
			arguments = input
		} else if arguments != "" {
			events = append(events, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: itemID, Delta: arguments})
		}
		completed = append(completed, completedTool{itemID: itemID, callID: callID, namespace: namespace, name: name, kind: kind, arguments: arguments})
	}
	if response.Usage != nil && (response.Usage.PromptTokens != 0 || response.Usage.CompletionTokens != 0 || response.Usage.TotalTokens != 0) {
		events = append(events, modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{
			InputTokens: response.Usage.PromptTokens, OutputTokens: response.Usage.CompletionTokens, TotalTokens: response.Usage.TotalTokens,
		}})
	}
	for _, tool := range completed {
		events = append(events, modelgw.Event{
			Kind: modelgw.EventToolCallCompleted, ItemID: tool.itemID, ToolCallID: tool.callID,
			Namespace: tool.namespace, ToolName: tool.name, ToolKind: tool.kind, Arguments: tool.arguments,
		})
	}
	reason := modelFinishReason(choice.FinishReason)
	if len(completed) > 0 {
		reason = modelgw.FinishToolCalls
	}
	events = append(events, modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: reason})
	return &bufferedStream{events: events}, nil
}

func openAIContent(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", nil
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return "", errors.New("Qoder model interface returned unsupported message content")
	}
	return text, nil
}

func newMessagesJSONStream(body io.ReadCloser, tools map[string]modelgw.Tool) (modelgw.TurnStream, error) {
	defer body.Close()
	raw, err := readJSONResponse(body)
	if err != nil {
		return nil, err
	}
	var response struct {
		Type    string `json:"type"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, errors.New("Qoder model interface returned invalid JSON")
	}
	if response.Type == "error" {
		return nil, errors.New("Qoder model interface returned an error response")
	}
	if response.Type != "message" {
		return nil, errors.New("Qoder model interface returned an unsupported response")
	}
	events := make([]modelgw.Event, 0)
	type completedTool struct {
		itemID, callID, namespace, name, arguments string
		kind                                       modelgw.ToolKind
	}
	completed := make([]completedTool, 0)
	textStarted := false
	for index, block := range response.Content {
		switch block.Type {
		case "text":
			if block.Text != "" {
				if !textStarted {
					textStarted = true
					events = append(events, modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text", OutputKind: modelgw.OutputText})
				}
				events = append(events, modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text", Delta: block.Text})
			}
		case "tool_use":
			if block.ID == "" || block.Name == "" {
				return nil, errors.New("Qoder tool call is incomplete")
			}
			arguments, err := compactToolObject(block.Input)
			if err != nil {
				return nil, err
			}
			namespace, name, kind := resolveTool(tools, block.Name)
			itemID := fmt.Sprintf("tool_%d", index)
			events = append(events, modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: itemID, ToolCallID: block.ID, Namespace: namespace, ToolName: name, ToolKind: kind})
			if arguments != "" {
				events = append(events, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: itemID, Delta: arguments})
			}
			completed = append(completed, completedTool{itemID: itemID, callID: block.ID, namespace: namespace, name: name, kind: kind, arguments: arguments})
		default:
			return nil, errors.New("Qoder model interface returned unsupported content")
		}
	}
	if response.Usage.InputTokens != 0 || response.Usage.OutputTokens != 0 {
		events = append(events, modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{
			InputTokens: response.Usage.InputTokens, OutputTokens: response.Usage.OutputTokens,
			TotalTokens: response.Usage.InputTokens + response.Usage.OutputTokens,
		}})
	}
	for _, tool := range completed {
		events = append(events, modelgw.Event{Kind: modelgw.EventToolCallCompleted, ItemID: tool.itemID, ToolCallID: tool.callID, Namespace: tool.namespace, ToolName: tool.name, ToolKind: tool.kind, Arguments: tool.arguments})
	}
	reason := anthropicFinishReason(response.StopReason)
	if len(completed) > 0 {
		reason = modelgw.FinishToolCalls
	}
	events = append(events, modelgw.Event{Kind: modelgw.EventCompleted, FinishReason: reason})
	return &bufferedStream{events: events}, nil
}

func compactToolObject(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return "", errors.New("Qoder tool call has no object input")
	}
	var object map[string]any
	if err := json.Unmarshal(trimmed, &object); err != nil || object == nil {
		return "", errors.New("Qoder tool call input is not an object")
	}
	compact, err := json.Marshal(object)
	if err != nil {
		return "", errors.New("Qoder tool call input could not be encoded")
	}
	return string(compact), nil
}

func resolveTool(tools map[string]modelgw.Tool, providerName string) (string, string, modelgw.ToolKind) {
	if tool, ok := tools[providerName]; ok {
		return tool.Namespace, tool.Name, tool.Kind
	}
	return "", providerName, modelgw.ToolFunction
}

func readJSONResponse(body io.Reader) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxJSONResponseBytes+1))
	if err != nil || len(raw) > maxJSONResponseBytes {
		return nil, errors.New("Qoder model interface returned an unreadable JSON response")
	}
	return raw, nil
}
