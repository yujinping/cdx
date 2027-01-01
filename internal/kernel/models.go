package kernel

import (
	"context"
	"encoding/json"
	"time"
)

// ModelChoice 是选单里的一个「provider + 模型」有序对。选项相等要求
// ProviderID 与 Value 都相等；同一模型由两个 provider 返回时保留为两项，
// 去重只发生在同一 provider 内。
type ModelChoice struct {
	ProviderID     string
	ProviderName   string
	Value          string
	Label          string
	Description    string
	IsDefault      bool
	DefaultEffort  string
	Efforts        []string
	SourceID       string
	SourceLabel    string
	Disabled       bool
	DisabledReason string
	VisionInput    string
	FunctionTools  string
	CustomTools    string
	InstanceID     string
	AdapterName    string
}

const (
	modelProviderListTimeout = 20 * time.Second
	modelListTimeout         = 20 * time.Second
)

type modelProviderEntry struct {
	id   string
	name string
}

// ModelChoices 把 Codex 的 provider 与模型目录组合成带来源的模型对。
// 目录不可用时不返回 error：已成功拿到的目录照常返回，当前配置的模型对
// 总会补成可选项；单个 provider 失败只丢弃它自己的目录。
func (k *Kernel) ModelChoices(ctx context.Context, currentProvider, currentModel string) []ModelChoice {
	choices := []ModelChoice{}
	configured := false
	if k.cfg.ModelConfigDir != "" {
		if sources, err := discoverModelConfigSources(k.cfg.ModelConfigDir); err == nil && len(sources) > 0 {
			choices = modelChoicesFromSources(sources, currentProvider, currentModel)
			configured = true
		}
	}
	if !configured {
		if k.rpcCall == nil {
			choices = appendConfiguredChoice(choices, currentProvider, currentProvider, currentModel)
		} else {
			providers, err := k.listModelProviders(ctx)
			if err != nil || len(providers) == 0 {
				// 旧协议或 provider 列表不可用：退回一次无参 model/list，全部归当前 provider。
				models, lerr := k.listModelsForProvider(ctx, "")
				if lerr == nil {
					choices = appendModelChoices(choices, currentProvider, currentProvider, models)
				}
				choices = appendConfiguredChoice(choices, currentProvider, currentProvider, currentModel)
			} else {
				providerNames := map[string]string{}
				succeeded := 0
				for _, provider := range providers {
					providerNames[provider.id] = provider.name
					models, lerr := k.listModelsForProvider(ctx, provider.id)
					if lerr != nil {
						continue
					}
					succeeded++
					name := provider.name
					if name == "" {
						name = provider.id
					}
					choices = appendModelChoices(choices, provider.id, name, models)
				}
				if succeeded == 0 {
					// 全部 provider 查询失败：退回无参 model/list，归当前配置 provider。
					models, lerr := k.listModelsForProvider(ctx, "")
					if lerr == nil {
						choices = appendModelChoices(choices, currentProvider, currentProvider, models)
					}
				}
				configuredName := currentProvider
				if name := providerNames[currentProvider]; name != "" {
					configuredName = name
				}
				choices = appendConfiguredChoice(choices, currentProvider, configuredName, currentModel)
			}
		}
	}
	choices = append(choices, k.managedModelChoices(ctx)...)
	return choices
}

func (k *Kernel) listModelProviders(ctx context.Context) ([]modelProviderEntry, error) {
	raw, err := k.rpcCall(ctx, "modelProvider/list", map[string]any{}, modelProviderListTimeout)
	if err != nil {
		return nil, err
	}
	var res struct {
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	entries := []modelProviderEntry{}
	seen := map[string]bool{}
	for _, item := range res.Data {
		provider, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id := str(provider["id"])
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		entries = append(entries, modelProviderEntry{id: id, name: str(provider["name"])})
	}
	return entries, nil
}

func (k *Kernel) listModelsForProvider(ctx context.Context, providerID string) ([]ModelChoice, error) {
	params := map[string]any{}
	if providerID != "" {
		params["modelProvider"] = providerID
	}
	raw, err := k.rpcCall(ctx, "model/list", params, modelListTimeout)
	if err != nil {
		return nil, err
	}
	var res struct {
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	models := []ModelChoice{}
	for _, item := range res.Data {
		m, ok := item.(map[string]any)
		if !ok || truthy(m["hidden"]) {
			continue
		}
		value := str(m["model"])
		if value == "" {
			value = str(m["id"])
		}
		if value == "" {
			continue
		}
		label := str(m["displayName"])
		if label == "" {
			label = value
		}
		efforts := []string{}
		if list, ok := m["supportedReasoningEfforts"].([]any); ok {
			for _, e := range list {
				if em, ok := e.(map[string]any); ok {
					if v := str(em["reasoningEffort"]); v != "" {
						efforts = append(efforts, v)
					}
				}
			}
		}
		models = append(models, ModelChoice{
			Value: value, Label: label, Description: str(m["description"]),
			IsDefault: truthy(m["isDefault"]), DefaultEffort: str(m["defaultReasoningEffort"]),
			Efforts: efforts,
		})
	}
	return models, nil
}

func appendModelChoices(choices []ModelChoice, providerID, providerName string, models []ModelChoice) []ModelChoice {
	for _, model := range models {
		model.ProviderID = providerID
		model.ProviderName = providerName
		if hasModelChoice(choices, providerID, model.Value) {
			continue
		}
		choices = append(choices, model)
	}
	return choices
}

func appendConfiguredChoice(choices []ModelChoice, providerID, providerName, model string) []ModelChoice {
	if model == "" || hasModelChoice(choices, providerID, model) {
		return choices
	}
	if providerName == "" {
		providerName = providerID
	}
	return append(choices, ModelChoice{
		ProviderID: providerID, ProviderName: providerName,
		Value: model, Label: model, Efforts: []string{},
	})
}

func hasModelChoice(choices []ModelChoice, providerID, value string) bool {
	for _, choice := range choices {
		if choice.ProviderID == providerID && choice.Value == value {
			return true
		}
	}
	return false
}
