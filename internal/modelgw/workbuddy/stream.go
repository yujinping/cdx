package workbuddy

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

type chatStream struct {
	body        io.ReadCloser
	reader      *bufio.Reader
	pending     []modelgw.Event
	textStarted bool
	finish      modelgw.FinishReason
	terminal    bool
	closed      bool
	toolsByName map[string]modelgw.Tool
	decoder     dsmlDecoder
	tools       map[int]*upstreamToolState
	dsmlSeq     int
	sawTool     bool
}

type upstreamToolState struct {
	itemID      string
	callID      string
	namespace   string
	name        string
	upstream    string
	arguments   strings.Builder
	kind        modelgw.ToolKind
	started     bool
	completed   bool
	emittedArgs int
}

func newChatStream(body io.ReadCloser) *chatStream {
	return newChatStreamWithTools(body, nil)
}

func newChatStreamWithTools(body io.ReadCloser, tools map[string]modelgw.Tool) *chatStream {
	return &chatStream{
		body: body, reader: bufio.NewReader(body), toolsByName: tools,
		tools: make(map[int]*upstreamToolState),
	}
}

func (s *chatStream) Next(ctx context.Context) (modelgw.Event, error) {
	if event, ok := s.pop(); ok {
		return event, nil
	}
	if s.terminal {
		return modelgw.Event{}, io.EOF
	}
	stop := context.AfterFunc(ctx, func() { _ = s.Close() })
	defer stop()

	for {
		data, err := s.readData()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return modelgw.Event{}, errors.New("WorkBuddy stream ended before completion")
			}
			if ctx.Err() != nil {
				return modelgw.Event{}, ctx.Err()
			}
			return modelgw.Event{}, err
		}
		if strings.TrimSpace(data) == "[DONE]" {
			if err := s.finishStream(); err != nil {
				return modelgw.Event{}, err
			}
			s.terminal = true
			if event, ok := s.pop(); ok {
				return event, nil
			}
			return modelgw.Event{}, io.EOF
		}
		if err := s.applyChunk([]byte(data)); err != nil {
			return modelgw.Event{}, err
		}
		if event, ok := s.pop(); ok {
			return event, nil
		}
	}
}

func (s *chatStream) applyChunk(data []byte) error {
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
	if err := json.Unmarshal(data, &chunk); err != nil {
		return errors.New("WorkBuddy returned an invalid stream chunk")
	}
	for _, choice := range chunk.Choices {
		if choice.Delta.Content != nil && *choice.Delta.Content != "" {
			s.queueDSML(s.decoder.push(*choice.Delta.Content, false))
		}
		for _, fragment := range choice.Delta.ToolCalls {
			s.applyToolFragment(fragment.Index, fragment.ID, fragment.Function.Name, fragment.Function.Arguments)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			s.finish = finishReason(*choice.FinishReason)
		}
	}
	if chunk.Usage != nil && (chunk.Usage.PromptTokens != 0 || chunk.Usage.CompletionTokens != 0 || chunk.Usage.TotalTokens != 0) {
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventUsage, Usage: &modelgw.Usage{
			InputTokens: chunk.Usage.PromptTokens, OutputTokens: chunk.Usage.CompletionTokens, TotalTokens: chunk.Usage.TotalTokens,
		}})
	}
	return nil
}

func (s *chatStream) queueDSML(outputs []dsmlOutput) {
	for _, output := range outputs {
		if output.text != "" {
			s.queueText(output.text)
		}
		if output.isTool {
			s.dsmlSeq++
			itemID := fmt.Sprintf("dsml_%d", s.dsmlSeq)
			callID := fmt.Sprintf("call_dsml_%s_%d", randomHex(8), s.dsmlSeq)
			namespace, name, kind := s.resolveTool(output.toolName)
			s.sawTool = true
			s.pending = append(s.pending,
				modelgw.Event{Kind: modelgw.EventToolCallStarted, ItemID: itemID, ToolCallID: callID, Namespace: namespace, ToolName: name, ToolKind: kind},
				modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: itemID, Delta: output.args},
				modelgw.Event{Kind: modelgw.EventToolCallCompleted, ItemID: itemID, ToolCallID: callID, Namespace: namespace, ToolName: name, ToolKind: kind, Arguments: output.args},
			)
		}
	}
}

func (s *chatStream) queueText(text string) {
	if text == "" {
		return
	}
	if !s.textStarted {
		s.textStarted = true
		s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventOutputStarted, ItemID: "text", OutputKind: modelgw.OutputText})
	}
	s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventTextDelta, ItemID: "text", Delta: text})
}

func (s *chatStream) applyToolFragment(index int, id, name, arguments string) {
	state := s.tools[index]
	if state == nil {
		state = &upstreamToolState{itemID: fmt.Sprintf("tool_%d", index)}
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
	if !state.started && state.upstream != "" && state.callID != "" {
		s.startStructuredTool(state)
	}
	s.flushFunctionArguments(state)
}

func (s *chatStream) startStructuredTool(state *upstreamToolState) {
	namespace, name, kind := s.resolveTool(state.upstream)
	state.namespace, state.name = namespace, name
	state.kind = kind
	state.started = true
	s.pending = append(s.pending, modelgw.Event{
		Kind: modelgw.EventToolCallStarted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: kind,
	})
}

func (s *chatStream) flushFunctionArguments(state *upstreamToolState) {
	if !state.started || state.kind != modelgw.ToolFunction {
		return
	}
	all := state.arguments.String()
	if len(all) <= state.emittedArgs {
		return
	}
	delta := all[state.emittedArgs:]
	state.emittedArgs = len(all)
	s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: delta})
}

func (s *chatStream) finishStream() error {
	s.queueDSML(s.decoder.push("", true))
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
			return errors.New("WorkBuddy tool call completed without a name")
		}
		if state.callID == "" {
			state.callID = fmt.Sprintf("call_tool_%s_%d", randomHex(8), index)
		}
		if !state.started {
			s.startStructuredTool(state)
			s.flushFunctionArguments(state)
		}
		arguments := state.arguments.String()
		if state.kind == modelgw.ToolCustom {
			input, err := customToolInput(arguments)
			if err != nil {
				return err
			}
			if input != "" {
				s.pending = append(s.pending, modelgw.Event{Kind: modelgw.EventToolCallArgumentsDelta, ItemID: state.itemID, Delta: input})
			}
			arguments = input
		}
		state.completed = true
		s.pending = append(s.pending, modelgw.Event{
			Kind: modelgw.EventToolCallCompleted, ItemID: state.itemID, ToolCallID: state.callID, Namespace: state.namespace, ToolName: state.name, ToolKind: state.kind, Arguments: arguments,
		})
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
		return "", errors.New("WorkBuddy returned malformed custom tool input")
	}
	return *wrapper.Input, nil
}

func (s *chatStream) pop() (modelgw.Event, bool) {
	if len(s.pending) == 0 {
		return modelgw.Event{}, false
	}
	event := s.pending[0]
	s.pending = s.pending[1:]
	return event, true
}

func (s *chatStream) readData() (string, error) {
	var data []string
	for {
		line, err := s.reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			if line == "" {
				if len(data) > 0 {
					return strings.Join(data, "\n"), nil
				}
			} else if strings.HasPrefix(line, "data:") {
				value := strings.TrimPrefix(line, "data:")
				value = strings.TrimPrefix(value, " ")
				data = append(data, value)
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

func finishReason(value string) modelgw.FinishReason {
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

func (s *chatStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.body == nil {
		return nil
	}
	if err := s.body.Close(); err != nil {
		return fmt.Errorf("close WorkBuddy stream: %w", err)
	}
	return nil
}
