package modelgw

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestValidateRequestAcceptsTextOnly(t *testing.T) {
	model := testModel(CapabilitySupported, ToolSupport{})
	req := TurnRequest{
		Model: model.Key,
		Items: []InputItem{{
			Kind: ItemMessage,
			Role: RoleUser,
			Parts: []ContentPart{{
				Kind: ContentText,
				Text: "hello",
			}},
		}},
	}

	if err := ValidateRequest(model, req); err != nil {
		t.Fatalf("ValidateRequest() error = %v, want nil", err)
	}
}

func TestValidateRequestRejectsWrongModelKey(t *testing.T) {
	model := testModel(CapabilitySupported, ToolSupport{})
	req := TurnRequest{
		Model: ModelKey{Instance: "other", Model: "same-model"},
		Items: []InputItem{messageText("hello")},
	}

	if err := ValidateRequest(model, req); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("ValidateRequest() error = %v, want ErrInvalidRequest", err)
	}
}

func TestValidateRequestVisionState(t *testing.T) {
	tests := []struct {
		name  string
		state CapabilityState
		want  error
	}{
		{name: "unknown is not supported", state: CapabilityUnknown, want: ErrUnsupported},
		{name: "unsupported", state: CapabilityUnsupported, want: ErrUnsupported},
		{name: "supported", state: CapabilitySupported, want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := testModel(tt.state, ToolSupport{})
			req := TurnRequest{
				Model: model.Key,
				Items: []InputItem{messageWithImage()},
			}
			err := ValidateRequest(model, req)
			if !errors.Is(err, tt.want) {
				t.Fatalf("ValidateRequest() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestValidateRequestRequiresConfirmedVisionLimits(t *testing.T) {
	model := testModel(CapabilitySupported, ToolSupport{})
	model.Capabilities.Vision.MaxImages = 0
	req := TurnRequest{Model: model.Key, Items: []InputItem{messageWithImage()}}

	if err := ValidateRequest(model, req); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ValidateRequest() error = %v, want incomplete vision limits to be unsupported", err)
	}
}

func TestValidateRequestEnforcesImageCountBytesFormatAndSource(t *testing.T) {
	base := testModel(CapabilitySupported, ToolSupport{})
	base.Capabilities.Vision.MaxImages = 1
	base.Capabilities.Vision.MaxBytesPerImage = 3
	base.Capabilities.Vision.MaxTotalBytes = 3
	base.Capabilities.Vision.MediaTypes = []string{"image/png"}
	base.Capabilities.Vision.Sources = []ImageSource{ImageSourceData}

	tests := []struct {
		name  string
		items []InputItem
		want  error
	}{
		{
			name: "too many",
			items: []InputItem{{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{
				{Kind: ContentImage, Image: &Image{Data: []byte{1}, MediaType: "image/png"}},
				{Kind: ContentImage, Image: &Image{Data: []byte{2}, MediaType: "image/png"}},
			}}},
			want: ErrUnsupported,
		},
		{
			name: "too large",
			items: []InputItem{{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{
				{Kind: ContentImage, Image: &Image{Data: []byte{1, 2, 3, 4}, MediaType: "image/png"}},
			}}},
			want: ErrUnsupported,
		},
		{
			name: "media type",
			items: []InputItem{{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{
				{Kind: ContentImage, Image: &Image{Data: []byte{1}, MediaType: "image/jpeg"}},
			}}},
			want: ErrUnsupported,
		},
		{
			name: "source",
			items: []InputItem{{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{
				{Kind: ContentImage, Image: &Image{URL: "https://example.test/a.png", MediaType: "image/png"}},
			}}},
			want: ErrUnsupported,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRequest(base, TurnRequest{Model: base.Key, Items: tt.items})
			if !errors.Is(err, tt.want) {
				t.Fatalf("ValidateRequest() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestValidateRequestChecksEachToolKind(t *testing.T) {
	tests := []struct {
		name    string
		support ToolSupport
		tool    Tool
		want    error
	}{
		{
			name: "function unsupported",
			tool: Tool{Kind: ToolFunction, Name: "shell", Schema: json.RawMessage(`{}`)},
			want: ErrUnsupported,
		},
		{
			name:    "function supported",
			support: ToolSupport{Function: CapabilitySupported},
			tool:    Tool{Kind: ToolFunction, Name: "shell", Schema: json.RawMessage(`{}`)},
		},
		{
			name:    "custom unsupported despite function",
			support: ToolSupport{Function: CapabilitySupported},
			tool:    Tool{Kind: ToolCustom, Name: "apply_patch"},
			want:    ErrUnsupported,
		},
		{
			name:    "custom supported",
			support: ToolSupport{Function: CapabilitySupported, Custom: CapabilitySupported},
			tool:    Tool{Kind: ToolCustom, Name: "apply_patch"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			model := testModel(CapabilityUnknown, tt.support)
			req := TurnRequest{Model: model.Key, Items: []InputItem{messageText("hi")}, Tools: []Tool{tt.tool}}
			err := ValidateRequest(model, req)
			if !errors.Is(err, tt.want) {
				t.Fatalf("ValidateRequest() error = %v, want errors.Is(_, %v)", err, tt.want)
			}
		})
	}
}

func TestValidateRequestRejectsImageAndToolBeforeReturningRequest(t *testing.T) {
	model := testModel(CapabilitySupported, ToolSupport{Function: CapabilityUnknown})
	req := TurnRequest{
		Model: model.Key,
		Items: []InputItem{messageWithImage()},
		Tools: []Tool{{Kind: ToolFunction, Name: "shell", Schema: json.RawMessage(`{}`)}},
	}

	if err := ValidateRequest(model, req); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("ValidateRequest() error = %v, want unsupported tool to reject the combined request", err)
	}
}

func testModel(vision CapabilityState, tools ToolSupport) Model {
	return Model{
		Key:         ModelKey{Instance: "work", Model: "model-a"},
		DisplayName: "Model A",
		Capabilities: ModelCapabilities{
			Vision: ImageCapability{
				State:            vision,
				MaxImages:        4,
				MaxBytesPerImage: 1024,
				MaxTotalBytes:    4096,
				MediaTypes:       []string{"image/png", "image/jpeg"},
				Sources:          []ImageSource{ImageSourceData, ImageSourceURL},
				Placements:       []ImagePlacement{ImagePlacementMessage, ImagePlacementToolResult},
			},
			Tools: tools,
		},
	}
}

func messageText(text string) InputItem {
	return InputItem{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{{Kind: ContentText, Text: text}}}
}

func messageWithImage() InputItem {
	return InputItem{Kind: ItemMessage, Role: RoleUser, Parts: []ContentPart{
		{Kind: ContentText, Text: "look"},
		{Kind: ContentImage, Image: &Image{Data: []byte{1, 2}, MediaType: "image/png"}},
	}}
}
