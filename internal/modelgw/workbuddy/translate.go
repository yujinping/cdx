package workbuddy

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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

func translateRequest(model modelgw.ModelID, req modelgw.TurnRequest) ([]byte, map[string]modelgw.Tool, error) {
	messages := make([]chatMessage, 0, len(req.Items)+1)
	if strings.TrimSpace(req.Instructions) != "" {
		messages = append(messages, chatMessage{Role: "system", Content: req.Instructions})
	}

	appendToolCall := func(item modelgw.InputItem) error {
		arguments := item.Arguments
		if item.ToolKind == modelgw.ToolCustom {
			encoded, err := json.Marshal(map[string]string{"input": item.Arguments})
			if err != nil {
				return errors.New("could not encode custom tool input")
			}
			arguments = string(encoded)
		}
		call := chatToolCall{ID: item.CallID, Type: "function", Function: chatFunction{Name: modelgw.ProviderToolName(item.Namespace, item.ToolName), Arguments: arguments}}
		if len(messages) > 0 && messages[len(messages)-1].Role == "assistant" {
			messages[len(messages)-1].ToolCalls = append(messages[len(messages)-1].ToolCalls, call)
		} else {
			messages = append(messages, chatMessage{Role: "assistant", Content: nil, ToolCalls: []chatToolCall{call}})
		}
		return nil
	}

	for _, item := range req.Items {
		switch item.Kind {
		case modelgw.ItemMessage:
			content, err := wireContent(item.Parts)
			if err != nil {
				return nil, nil, err
			}
			role := string(item.Role)
			if role == "developer" {
				role = "system"
			}
			messages = append(messages, chatMessage{Role: role, Content: content})
		case modelgw.ItemToolCall:
			if err := appendToolCall(item); err != nil {
				return nil, nil, err
			}
		case modelgw.ItemToolResult:
			content, err := wireContent(item.ToolOutput)
			if err != nil {
				return nil, nil, err
			}
			messages = append(messages, chatMessage{Role: "tool", Content: content, ToolCallID: item.CallID})
		default:
			return nil, nil, fmt.Errorf("%w: unsupported WorkBuddy input item", modelgw.ErrUnsupported)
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
			return nil, nil, fmt.Errorf("%w: unsupported WorkBuddy tool kind", modelgw.ErrUnsupported)
		}
		toolIndex[providerName] = tool
		tools = append(tools, map[string]any{"type": "function", "function": function})
	}

	body := map[string]any{
		"model":          string(model),
		"messages":       messages,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if req.ToolChoice.Mode != "" {
		switch req.ToolChoice.Mode {
		case modelgw.ToolChoiceAuto, modelgw.ToolChoiceNone, modelgw.ToolChoiceRequired:
			body["tool_choice"] = string(req.ToolChoice.Mode)
		case modelgw.ToolChoiceNamed:
			body["tool_choice"] = map[string]any{"type": "function", "function": map[string]any{"name": modelgw.ProviderToolName(req.ToolChoice.Namespace, req.ToolChoice.Name)}}
		}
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
		return nil, nil, errors.New("could not encode WorkBuddy request")
	}
	return encoded, toolIndex, nil
}

func wireContent(parts []modelgw.ContentPart) (any, error) {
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
				return nil, fmt.Errorf("%w: unsupported WorkBuddy content", modelgw.ErrUnsupported)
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
			return nil, fmt.Errorf("%w: unsupported WorkBuddy content", modelgw.ErrUnsupported)
		}
	}
	return content, nil
}
