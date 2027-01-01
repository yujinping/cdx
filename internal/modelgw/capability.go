package modelgw

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

var (
	ErrInvalidRequest = errors.New("invalid model request")
	ErrUnsupported    = errors.New("unsupported model capability")
)

// ValidateRequest rejects a request before an adapter can contact an upstream.
// Unknown capability is deliberately not treated as support.
func ValidateRequest(model Model, req TurnRequest) error {
	if model.Key.Instance == "" || model.Key.Model == "" {
		return fmt.Errorf("%w: model key is incomplete", ErrInvalidRequest)
	}
	if req.Model != model.Key {
		return fmt.Errorf("%w: request model does not match resolved model", ErrInvalidRequest)
	}
	if req.MaxOutputTokens < 0 {
		return fmt.Errorf("%w: max output tokens must not be negative", ErrInvalidRequest)
	}

	images := 0
	var totalImageBytes int64
	for index, item := range req.Items {
		switch item.Kind {
		case ItemMessage:
			if !validRole(item.Role) {
				return fmt.Errorf("%w: item %d has invalid message role %q", ErrInvalidRequest, index, item.Role)
			}
			if err := validateParts(item.Parts); err != nil {
				return fmt.Errorf("item %d: %w", index, err)
			}
			partImages, bytes := countImages(item.Parts)
			images += partImages
			totalImageBytes += bytes
		case ItemToolCall:
			if item.CallID == "" || item.ToolName == "" || !validToolKind(item.ToolKind) {
				return fmt.Errorf("%w: item %d has incomplete tool call", ErrInvalidRequest, index)
			}
			if len(item.Parts) != 0 || len(item.ToolOutput) != 0 {
				return fmt.Errorf("%w: tool call item %d cannot contain message content", ErrInvalidRequest, index)
			}
		case ItemToolResult:
			if item.CallID == "" {
				return fmt.Errorf("%w: tool result item %d has no call ID", ErrInvalidRequest, index)
			}
			if err := validateParts(item.ToolOutput); err != nil {
				return fmt.Errorf("item %d: %w", index, err)
			}
			partImages, bytes := countImages(item.ToolOutput)
			images += partImages
			totalImageBytes += bytes
		default:
			return fmt.Errorf("%w: item %d has invalid kind %q", ErrInvalidRequest, index, item.Kind)
		}
	}

	seenTools := make(map[string]bool, len(req.Tools))
	for index, tool := range req.Tools {
		if !validToolKind(tool.Kind) || tool.Name == "" {
			return fmt.Errorf("%w: tool %d is incomplete", ErrInvalidRequest, index)
		}
		name := ProviderToolName(tool.Namespace, tool.Name)
		if seenTools[name] {
			return fmt.Errorf("%w: duplicate provider tool name %q", ErrInvalidRequest, name)
		}
		seenTools[name] = true
		if tool.Kind == ToolFunction && len(tool.Schema) == 0 {
			return fmt.Errorf("%w: function tool %q has no schema", ErrInvalidRequest, tool.Name)
		}
		if tool.Kind == ToolCustom && len(tool.Schema) != 0 {
			return fmt.Errorf("%w: custom tool %q cannot declare a JSON schema", ErrInvalidRequest, tool.Name)
		}
		if tool.Kind == ToolFunction && len(tool.Format) != 0 {
			return fmt.Errorf("%w: function tool %q cannot declare a freeform format", ErrInvalidRequest, tool.Name)
		}
	}
	if err := validateToolChoice(req.ToolChoice, req.Tools); err != nil {
		return err
	}

	if err := validateToolCapabilities(model.Capabilities.Tools, req.Tools, req.ToolChoice); err != nil {
		return err
	}
	if images > 0 {
		if err := validateImages(model.Capabilities.Vision, req.Items, images, totalImageBytes); err != nil {
			return err
		}
	}
	return nil
}

func validateToolCapabilities(capabilities ToolSupport, tools []Tool, choice ToolChoice) error {
	required := make(map[ToolKind]bool)
	for _, tool := range tools {
		required[tool.Kind] = true
	}
	if choice.Mode == ToolChoiceRequired || choice.Mode == ToolChoiceNamed {
		for _, tool := range tools {
			if choice.Mode == ToolChoiceRequired || tool.Name == choice.Name {
				required[tool.Kind] = true
			}
		}
	}
	if required[ToolFunction] && capabilities.Function != CapabilitySupported {
		return fmt.Errorf("%w: function tools are not supported", ErrUnsupported)
	}
	if required[ToolCustom] && capabilities.Custom != CapabilitySupported {
		return fmt.Errorf("%w: Codex custom tools are not supported", ErrUnsupported)
	}
	return nil
}

func validateImages(cap ImageCapability, items []InputItem, count int, totalBytes int64) error {
	if cap.State != CapabilitySupported {
		return fmt.Errorf("%w: image input is %s", ErrUnsupported, cap.State)
	}
	if cap.MaxImages <= 0 || cap.MaxBytesPerImage <= 0 || cap.MaxTotalBytes <= 0 ||
		len(cap.MediaTypes) == 0 || len(cap.Sources) == 0 || len(cap.Placements) == 0 {
		return fmt.Errorf("%w: image capability has unconfirmed limits", ErrUnsupported)
	}
	if count > cap.MaxImages {
		return fmt.Errorf("%w: %d images exceeds model limit %d", ErrUnsupported, count, cap.MaxImages)
	}
	if totalBytes > cap.MaxTotalBytes {
		return fmt.Errorf("%w: image bytes exceed model total limit", ErrUnsupported)
	}

	for _, item := range items {
		parts := item.Parts
		placement := ImagePlacementMessage
		if item.Kind == ItemToolResult {
			parts = item.ToolOutput
			placement = ImagePlacementToolResult
		}
		for _, part := range parts {
			if part.Kind != ContentImage {
				continue
			}
			if !containsPlacement(cap.Placements, placement) {
				return fmt.Errorf("%w: images are not supported in %s", ErrUnsupported, placement)
			}
			if !containsString(cap.MediaTypes, part.Image.MediaType) {
				return fmt.Errorf("%w: image media type %q is not supported", ErrUnsupported, part.Image.MediaType)
			}
			source := imageSource(part.Image)
			if !containsSource(cap.Sources, source) {
				return fmt.Errorf("%w: image source %q is not supported", ErrUnsupported, source)
			}
			if source == ImageSourceData && int64(len(part.Image.Data)) > cap.MaxBytesPerImage {
				return fmt.Errorf("%w: image exceeds per-image byte limit", ErrUnsupported)
			}
		}
	}
	return nil
}

func validateParts(parts []ContentPart) error {
	for index, part := range parts {
		switch part.Kind {
		case ContentText:
			if part.Image != nil {
				return fmt.Errorf("%w: text content %d has image payload", ErrInvalidRequest, index)
			}
		case ContentImage:
			if part.Image == nil {
				return fmt.Errorf("%w: image content %d has no payload", ErrInvalidRequest, index)
			}
			if !validImage(part.Image) {
				return fmt.Errorf("%w: image content %d has invalid source", ErrInvalidRequest, index)
			}
		default:
			return fmt.Errorf("%w: content %d has invalid kind %q", ErrInvalidRequest, index, part.Kind)
		}
	}
	return nil
}

func validImage(image *Image) bool {
	if image.MediaType == "" {
		return false
	}
	hasData := len(image.Data) > 0
	hasURL := image.URL != ""
	if hasData == hasURL {
		return false
	}
	if !hasURL {
		return true
	}
	parsed, err := url.Parse(image.URL)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func imageSource(image *Image) ImageSource {
	if len(image.Data) > 0 {
		return ImageSourceData
	}
	return ImageSourceURL
}

func countImages(parts []ContentPart) (int, int64) {
	count := 0
	var bytes int64
	for _, part := range parts {
		if part.Kind == ContentImage {
			count++
			bytes += int64(len(part.Image.Data))
		}
	}
	return count, bytes
}

func validateToolChoice(choice ToolChoice, tools []Tool) error {
	switch choice.Mode {
	case "", ToolChoiceAuto, ToolChoiceNone, ToolChoiceRequired:
		if choice.Name != "" || choice.Namespace != "" {
			return fmt.Errorf("%w: only a named tool choice can have a name", ErrInvalidRequest)
		}
	case ToolChoiceNamed:
		found := false
		for _, tool := range tools {
			if tool.Name == choice.Name && NormalizeNamespace(tool.Namespace) == NormalizeNamespace(choice.Namespace) {
				found = true
				break
			}
		}
		if choice.Name == "" || !found {
			return fmt.Errorf("%w: named tool choice does not refer to a declared tool", ErrInvalidRequest)
		}
	default:
		return fmt.Errorf("%w: invalid tool choice %q", ErrInvalidRequest, choice.Mode)
	}
	return nil
}

func validRole(role Role) bool {
	switch role {
	case RoleSystem, RoleDeveloper, RoleUser, RoleAssistant:
		return true
	default:
		return false
	}
}

func validToolKind(kind ToolKind) bool {
	return kind == ToolFunction || kind == ToolCustom
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

func containsSource(values []ImageSource, want ImageSource) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsPlacement(values []ImagePlacement, want ImagePlacement) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
