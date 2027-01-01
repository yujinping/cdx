package workbuddy

import (
	"encoding/json"
	"strings"

	"github.com/yujinping/cdx/internal/modelgw"
)

type catalogModel struct {
	id            string
	name          string
	contextWindow int
	supportsTools bool
}

func parseCatalog(body []byte) ([]catalogModel, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	var models []catalogModel
	seen := make(map[string]bool)
	collectCatalog(root, &models, seen)
	return models, nil
}

func collectCatalog(value any, models *[]catalogModel, seen map[string]bool) {
	switch typed := value.(type) {
	case map[string]any:
		if list, ok := typed["models"].([]any); ok {
			appendCatalog(list, models, seen)
		}
		for key, child := range typed {
			if key != "models" {
				collectCatalog(child, models, seen)
			}
		}
	case []any:
		hasIDs := false
		for _, item := range typed {
			object, ok := item.(map[string]any)
			if ok && object["id"] != nil {
				hasIDs = true
				break
			}
		}
		if hasIDs {
			appendCatalog(typed, models, seen)
		} else {
			for _, child := range typed {
				collectCatalog(child, models, seen)
			}
		}
	}
}

func appendCatalog(items []any, models *[]catalogModel, seen map[string]bool) {
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok || boolField(object, "disabled") {
			continue
		}
		id := strings.TrimSpace(stringField(object, "id"))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(stringField(object, "name"))
		if name == "" {
			name = id
		}
		*models = append(*models, catalogModel{
			id:            id,
			name:          name,
			contextWindow: int(numberField(object, "maxInputTokens", "contextWindow")),
			supportsTools: boolField(object, "supportsToolCall") || boolField(object, "supportsTools"),
		})
	}
}

func modelFromCatalog(instance modelgw.InstanceID, model catalogModel, overrides map[modelgw.ModelID]modelgw.ModelCapabilities) modelgw.Model {
	capabilities := modelgw.ModelCapabilities{
		Vision: modelgw.ImageCapability{State: modelgw.CapabilityUnknown},
		Tools: modelgw.ToolSupport{
			Function: modelgw.CapabilityUnknown,
			Custom:   modelgw.CapabilityUnknown,
		},
	}
	if model.supportsTools {
		capabilities.Tools.Function = modelgw.CapabilitySupported
		capabilities.Tools.Custom = modelgw.CapabilitySupported
	}
	if override, ok := overrides[modelgw.ModelID(model.id)]; ok {
		if override.Vision.State != "" {
			capabilities.Vision = override.Vision
		}
		if override.Tools.Function != "" {
			capabilities.Tools.Function = override.Tools.Function
		}
		if override.Tools.Custom != "" {
			capabilities.Tools.Custom = override.Tools.Custom
		}
	}
	return modelgw.Model{
		Key:           modelgw.ModelKey{Instance: instance, Model: modelgw.ModelID(model.id)},
		DisplayName:   model.name,
		ContextWindow: model.contextWindow,
		Capabilities:  capabilities,
	}
}

func stringField(object map[string]any, key string) string {
	value, _ := object[key].(string)
	return value
}

func boolField(object map[string]any, key string) bool {
	value, _ := object[key].(bool)
	return value
}

func numberField(object map[string]any, keys ...string) int64 {
	for _, key := range keys {
		switch value := object[key].(type) {
		case float64:
			return int64(value)
		case int64:
			return value
		case json.Number:
			number, _ := value.Int64()
			return number
		}
	}
	return 0
}
