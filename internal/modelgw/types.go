package modelgw

import (
	"context"
	"encoding/json"
)

type InstanceID string
type ModelID string

// ModelKey is the routing identity. Display names are not part of identity.
type ModelKey struct {
	Instance InstanceID
	Model    ModelID
}

type CapabilityState string

const (
	CapabilityUnknown     CapabilityState = "unknown"
	CapabilityUnsupported CapabilityState = "unsupported"
	CapabilitySupported   CapabilityState = "supported"
)

type ImageSource string

const (
	ImageSourceData ImageSource = "data"
	ImageSourceURL  ImageSource = "url"
)

type ImagePlacement string

const (
	ImagePlacementMessage    ImagePlacement = "message"
	ImagePlacementToolResult ImagePlacement = "tool_result"
)

type ToolKind string

const (
	ToolFunction ToolKind = "function"
	ToolCustom   ToolKind = "custom"
)

type ToolChoiceMode string

const (
	ToolChoiceAuto     ToolChoiceMode = "auto"
	ToolChoiceNone     ToolChoiceMode = "none"
	ToolChoiceRequired ToolChoiceMode = "required"
	ToolChoiceNamed    ToolChoiceMode = "tool"
)

type ItemKind string

const (
	ItemMessage    ItemKind = "message"
	ItemToolCall   ItemKind = "tool_call"
	ItemToolResult ItemKind = "tool_result"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleDeveloper Role = "developer"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type ContentKind string

const (
	ContentText  ContentKind = "text"
	ContentImage ContentKind = "image"
)

type Image struct {
	Data      []byte
	MediaType string
	URL       string
}

type ContentPart struct {
	Kind  ContentKind
	Text  string
	Image *Image
}

type InputItem struct {
	Kind       ItemKind
	Role       Role
	Parts      []ContentPart
	CallID     string
	Namespace  string
	ToolName   string
	ToolKind   ToolKind
	Arguments  string
	ToolOutput []ContentPart
}

type Tool struct {
	Kind        ToolKind
	Namespace   string
	Name        string
	Description string
	Schema      json.RawMessage
	Format      json.RawMessage
	Strict      bool
}

type ToolChoice struct {
	Mode      ToolChoiceMode
	Namespace string
	Name      string
}

type TurnRequest struct {
	Model           ModelKey
	Instructions    string
	Items           []InputItem
	Tools           []Tool
	ToolChoice      ToolChoice
	ParallelTools   *bool
	ReasoningEffort string
	MaxOutputTokens int
}

type ToolSupport struct {
	Function CapabilityState
	Custom   CapabilityState
}

type ImageCapability struct {
	State            CapabilityState
	MaxImages        int
	MaxBytesPerImage int64
	MaxTotalBytes    int64
	MediaTypes       []string
	Sources          []ImageSource
	Placements       []ImagePlacement
}

type ModelCapabilities struct {
	Vision ImageCapability
	Tools  ToolSupport
}

type Model struct {
	Key           ModelKey
	DisplayName   string
	ContextWindow int
	Capabilities  ModelCapabilities
}

type OutputKind string

const (
	OutputText     OutputKind = "text"
	OutputToolCall OutputKind = "tool_call"
)

type EventKind string

const (
	EventOutputStarted          EventKind = "output_started"
	EventTextDelta              EventKind = "text_delta"
	EventToolCallStarted        EventKind = "tool_call_started"
	EventToolCallArgumentsDelta EventKind = "tool_call_arguments_delta"
	EventToolCallCompleted      EventKind = "tool_call_completed"
	EventUsage                  EventKind = "usage"
	EventCompleted              EventKind = "completed"
)

type FinishReason string

const (
	FinishStop          FinishReason = "stop"
	FinishToolCalls     FinishReason = "tool_calls"
	FinishLength        FinishReason = "length"
	FinishContentFilter FinishReason = "content_filter"
)

type Usage struct {
	InputTokens  int64
	OutputTokens int64
	TotalTokens  int64
}

type Event struct {
	Kind         EventKind
	ItemID       string
	OutputKind   OutputKind
	Delta        string
	ToolCallID   string
	Namespace    string
	ToolName     string
	ToolKind     ToolKind
	Arguments    string
	Usage        *Usage
	FinishReason FinishReason
}

// TurnStream yields one model turn. A normal stream emits EventCompleted and then
// returns io.EOF. Any error before that normal completion means the turn failed.
type TurnStream interface {
	Next(context.Context) (Event, error)
	Close() error
}
