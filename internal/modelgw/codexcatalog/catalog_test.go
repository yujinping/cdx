package codexcatalog

import (
	"encoding/json"
	"testing"

	"github.com/yujinping/cdx/internal/modelgw"
)

func TestBuildIncludesCompleteCatalogAndConservativeCapabilities(t *testing.T) {
	raw, err := Build([]modelgw.Model{{
		Key:           modelgw.ModelKey{Instance: "acct", Model: "vision"},
		DisplayName:   "Vision",
		ContextWindow: 128000,
		Capabilities: modelgw.ModelCapabilities{
			Vision: modelgw.ImageCapability{State: modelgw.CapabilitySupported},
			Tools:  modelgw.ToolSupport{Function: modelgw.CapabilitySupported, Custom: modelgw.CapabilityUnknown},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(raw, &document); err != nil || len(document.Models) != 1 {
		t.Fatalf("catalog = %s, %v", raw, err)
	}
	model := document.Models[0]
	required := []string{
		"slug", "display_name", "description", "default_reasoning_level", "supported_reasoning_levels",
		"shell_type", "visibility", "supported_in_api", "priority", "additional_speed_tiers",
		"service_tiers", "default_service_tier", "availability_nux", "upgrade",
		"include_skills_usage_instructions", "include_plugin_usage_instructions", "include_apps_usage_instructions",
		"supports_reasoning_summary_parameter", "default_reasoning_summary", "support_verbosity",
		"default_verbosity", "apply_patch_tool_type", "web_search_tool_type", "truncation_policy",
		"supports_image_detail_original", "context_window", "max_context_window", "auto_compact_token_limit",
		"comp_hash", "effective_context_window_percent", "experimental_supported_tools", "input_modalities",
		"supports_search_tool", "deferred_message_user_tools", "supports_experimental_context",
		"use_responses_lite", "supports_reasoning_effort_updates", "node_repl_auto_review_required",
		"node_repl_disabled", "auto_review_model_override", "model_specialty", "tool_mode",
		"multi_agent_version", "multi_agent_reasoning_effort", "multi_agent_tools_in_code_mode",
		"code_mode_all_tools_schema", "guardian", "model_messages",
	}
	for _, key := range required {
		if _, ok := model[key]; !ok {
			t.Errorf("catalog model lacks %q: %s", key, raw)
		}
	}
	if model["shell_type"] != "shell_command" {
		t.Fatalf("shell_type = %#v", model["shell_type"])
	}
	if model["apply_patch_tool_type"] != nil {
		t.Fatalf("unknown custom tools were advertised: %#v", model["apply_patch_tool_type"])
	}
	modalities := model["input_modalities"].([]any)
	if len(modalities) != 2 || modalities[1] != "image" {
		t.Fatalf("input modalities = %#v", modalities)
	}
}
