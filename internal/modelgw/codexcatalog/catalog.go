package codexcatalog

import (
	"encoding/json"

	"github.com/yujinping/cdx/internal/modelgw"
)

type modelMessages struct {
	InstructionsTemplate string `json:"instructions_template"`
}

type truncationPolicy struct {
	Mode  string `json:"mode"`
	Limit int    `json:"limit"`
}

type modelEntry struct {
	Slug                              string           `json:"slug"`
	DisplayName                       string           `json:"display_name"`
	Description                       string           `json:"description"`
	DefaultReasoningLevel             any              `json:"default_reasoning_level"`
	SupportedReasoningLevels          []any            `json:"supported_reasoning_levels"`
	ShellType                         string           `json:"shell_type"`
	Visibility                        string           `json:"visibility"`
	SupportedInAPI                    bool             `json:"supported_in_api"`
	Priority                          int              `json:"priority"`
	AdditionalSpeedTiers              []string         `json:"additional_speed_tiers"`
	ServiceTiers                      []any            `json:"service_tiers"`
	DefaultServiceTier                any              `json:"default_service_tier"`
	AvailabilityNux                   any              `json:"availability_nux"`
	Upgrade                           any              `json:"upgrade"`
	IncludeSkillsUsageInstructions    bool             `json:"include_skills_usage_instructions"`
	IncludePluginUsageInstructions    bool             `json:"include_plugin_usage_instructions"`
	IncludeAppsUsageInstructions      bool             `json:"include_apps_usage_instructions"`
	SupportsReasoningSummaryParameter bool             `json:"supports_reasoning_summary_parameter"`
	DefaultReasoningSummary           string           `json:"default_reasoning_summary"`
	SupportVerbosity                  bool             `json:"support_verbosity"`
	DefaultVerbosity                  any              `json:"default_verbosity"`
	ApplyPatchToolType                any              `json:"apply_patch_tool_type"`
	WebSearchToolType                 string           `json:"web_search_tool_type"`
	TruncationPolicy                  truncationPolicy `json:"truncation_policy"`
	SupportsImageDetailOriginal       bool             `json:"supports_image_detail_original"`
	ContextWindow                     int              `json:"context_window"`
	MaxContextWindow                  int              `json:"max_context_window"`
	AutoCompactTokenLimit             any              `json:"auto_compact_token_limit"`
	CompHash                          any              `json:"comp_hash"`
	EffectiveContextWindowPercent     int              `json:"effective_context_window_percent"`
	ExperimentalSupportedTools        []string         `json:"experimental_supported_tools"`
	InputModalities                   []string         `json:"input_modalities"`
	SupportsSearchTool                bool             `json:"supports_search_tool"`
	DeferredMessageUserTools          bool             `json:"deferred_message_user_tools"`
	SupportsExperimentalContext       bool             `json:"supports_experimental_context"`
	UseResponsesLite                  bool             `json:"use_responses_lite"`
	SupportsReasoningEffortUpdates    bool             `json:"supports_reasoning_effort_updates"`
	NodeReplAutoReviewRequired        bool             `json:"node_repl_auto_review_required"`
	NodeReplDisabled                  bool             `json:"node_repl_disabled"`
	AutoReviewModelOverride           any              `json:"auto_review_model_override"`
	ModelSpecialty                    any              `json:"model_specialty"`
	ToolMode                          string           `json:"tool_mode"`
	MultiAgentVersion                 any              `json:"multi_agent_version"`
	MultiAgentReasoningEffort         any              `json:"multi_agent_reasoning_effort"`
	MultiAgentToolsInCodeMode         any              `json:"multi_agent_tools_in_code_mode"`
	CodeModeAllToolsSchema            any              `json:"code_mode_all_tools_schema"`
	Guardian                          any              `json:"guardian"`
	ModelMessages                     modelMessages    `json:"model_messages"`
}

type document struct {
	Models []modelEntry `json:"models"`
}

// Build produces the complete Codex model catalog schema for cdx-managed models.
func Build(models []modelgw.Model) ([]byte, error) {
	entries := make([]modelEntry, 0, len(models))
	for _, model := range models {
		displayName := model.DisplayName
		if displayName == "" {
			displayName = string(model.Key.Model)
		}
		modalities := []string{"text"}
		if model.Capabilities.Vision.State == modelgw.CapabilitySupported {
			modalities = append(modalities, "image")
		}
		shellType := "disabled"
		if model.Capabilities.Tools.Function == modelgw.CapabilitySupported {
			shellType = "shell_command"
		}
		var applyPatchToolType any
		if model.Capabilities.Tools.Custom == modelgw.CapabilitySupported {
			applyPatchToolType = "freeform"
		}
		entries = append(entries, modelEntry{
			Slug:                              string(model.Key.Model),
			DisplayName:                       displayName,
			Description:                       "由 cdx 本地模型网关提供",
			SupportedReasoningLevels:          []any{},
			ShellType:                         shellType,
			Visibility:                        "list",
			SupportedInAPI:                    true,
			Priority:                          100,
			AdditionalSpeedTiers:              []string{},
			ServiceTiers:                      []any{},
			IncludeSkillsUsageInstructions:    false,
			IncludePluginUsageInstructions:    false,
			IncludeAppsUsageInstructions:      false,
			SupportsReasoningSummaryParameter: false,
			DefaultReasoningSummary:           "none",
			ApplyPatchToolType:                applyPatchToolType,
			WebSearchToolType:                 "text",
			TruncationPolicy:                  truncationPolicy{Mode: "bytes", Limit: 10000},
			ContextWindow:                     model.ContextWindow,
			MaxContextWindow:                  model.ContextWindow,
			EffectiveContextWindowPercent:     95,
			ExperimentalSupportedTools:        []string{},
			InputModalities:                   modalities,
			ToolMode:                          "direct",
			ModelMessages: modelMessages{
				InstructionsTemplate: "You are Codex. Use the available tools to complete the user's task.",
			},
		})
	}
	return json.Marshal(document{Models: entries})
}
