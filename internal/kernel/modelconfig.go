package kernel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const (
	modelConfigBaseFile      = "config.toml"
	modelConfigProfileSuffix = ".config.toml"
	modelSourceBaseID        = "base"
	modelSourceBaseLabel     = "base"
	modelSourceProfilePrefix = "profile:"
)

var (
	errModelCatalogMissing    = errors.New("模型目录不存在")
	errModelCatalogUnreadable = errors.New("模型目录不可读")
	errModelCatalogInvalid    = errors.New("模型目录 JSON 无效")
)

// modelConfigSource 是 $CODEX_HOME 中一份模型配置来源（基础 config.toml 或
// <name>.config.toml profile）的快照。Layer 只包含模型相关的配置层，可能带有
// provider 的内联凭据，永远只留在后端。
type modelConfigSource struct {
	ID             string
	Label          string
	ProviderID     string
	ProviderName   string
	Model          string
	CatalogPath    string
	Layer          map[string]any
	DisabledReason string
}

// modelConfigFile 是一份 Codex 配置里与模型选择有关的键。
type modelConfigFile struct {
	Model                string
	ModelProvider        string
	ModelCatalogJSON     string
	ModelReasoningEffort string
	ModelProviders       map[string]map[string]any
}

type modelCatalogEntry struct {
	Slug                     string `json:"slug"`
	DisplayName              string `json:"display_name"`
	Description              string `json:"description"`
	DefaultReasoningLevel    string `json:"default_reasoning_level"`
	SupportedReasoningLevels []struct {
		Effort string `json:"effort"`
	} `json:"supported_reasoning_levels"`
	Visibility string `json:"visibility"`
}

// discoverModelConfigSources 读取 dir 下的基础 config.toml 与直属
// <name>.config.toml profile，按「基础 → profile 覆盖」生成每个来源的模型层。
// 单个来源的解析或校验失败只禁用该来源，不返回错误；只有目录级读取失败才返回
// error，让调用方回退到旧的 app-server 路径。
func discoverModelConfigSources(dir string) ([]modelConfigSource, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return nil, nil
	}

	var baseCfg modelConfigFile
	baseOK := false
	baseBroken := false
	baseData, err := os.ReadFile(filepath.Join(dir, modelConfigBaseFile))
	switch {
	case err == nil:
		baseCfg, err = parseModelConfigFile(baseData)
		if err != nil {
			baseBroken = true
		} else {
			baseOK = true
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return nil, err
	}

	profiles, err := filepath.Glob(filepath.Join(dir, "*"+modelConfigProfileSuffix))
	if err != nil {
		return nil, err
	}
	sort.Strings(profiles)

	sources := []modelConfigSource{}
	if baseOK {
		sources = append(sources, buildModelConfigSource(modelSourceBaseID, modelSourceBaseLabel, baseCfg, dir))
	} else if baseBroken {
		sources = append(sources, modelConfigSource{
			ID:             modelSourceBaseID,
			Label:          modelSourceBaseLabel,
			DisabledReason: "基础配置文件解析失败",
		})
	}

	for _, path := range profiles {
		name := strings.TrimSuffix(filepath.Base(path), modelConfigProfileSuffix)
		if name == "" {
			continue
		}
		id := name
		label := name
		if name == modelSourceBaseID {
			id = modelSourceProfilePrefix + name
			label = id
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			sources = append(sources, modelConfigSource{ID: id, Label: label, DisabledReason: "配置文件不可读"})
			continue
		}
		profileCfg, perr := parseModelConfigFile(data)
		if perr != nil {
			sources = append(sources, modelConfigSource{ID: id, Label: label, DisabledReason: "配置文件解析失败"})
			continue
		}
		effective := overlayModelConfig(baseCfg, profileCfg)
		sources = append(sources, buildModelConfigSource(id, label, effective, dir))
	}
	return sources, nil
}

func parseModelConfigFile(data []byte) (modelConfigFile, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return modelConfigFile{}, err
	}
	cfg := modelConfigFile{
		Model:                str(raw["model"]),
		ModelProvider:        str(raw["model_provider"]),
		ModelCatalogJSON:     str(raw["model_catalog_json"]),
		ModelReasoningEffort: str(raw["model_reasoning_effort"]),
	}
	if providers, ok := raw["model_providers"].(map[string]any); ok {
		cfg.ModelProviders = make(map[string]map[string]any, len(providers))
		for id, value := range providers {
			if def, ok := value.(map[string]any); ok {
				cfg.ModelProviders[id] = def
			}
		}
	}
	return cfg, nil
}

func overlayModelConfig(base, profile modelConfigFile) modelConfigFile {
	effective := base
	if profile.Model != "" {
		effective.Model = profile.Model
	}
	if profile.ModelProvider != "" {
		effective.ModelProvider = profile.ModelProvider
	}
	if profile.ModelCatalogJSON != "" {
		effective.ModelCatalogJSON = profile.ModelCatalogJSON
	}
	if profile.ModelReasoningEffort != "" {
		effective.ModelReasoningEffort = profile.ModelReasoningEffort
	}
	merged := make(map[string]map[string]any, len(base.ModelProviders)+len(profile.ModelProviders))
	for id, def := range base.ModelProviders {
		merged[id] = def
	}
	for id, def := range profile.ModelProviders {
		baseDef, exists := merged[id]
		if !exists {
			merged[id] = def
			continue
		}
		combined := make(map[string]any, len(baseDef)+len(def))
		for key, value := range baseDef {
			combined[key] = value
		}
		for key, value := range def {
			combined[key] = value
		}
		merged[id] = combined
	}
	effective.ModelProviders = merged
	return effective
}

func buildModelConfigSource(id, label string, cfg modelConfigFile, dir string) modelConfigSource {
	src := modelConfigSource{
		ID:           id,
		Label:        label,
		ProviderID:   cfg.ModelProvider,
		ProviderName: cfg.ModelProvider,
		Model:        cfg.Model,
	}
	var providerDef map[string]any
	if cfg.ModelProvider != "" {
		providerDef = cfg.ModelProviders[cfg.ModelProvider]
		if providerDef == nil {
			src.DisabledReason = "缺少 provider 定义：" + cfg.ModelProvider
		} else if name := str(providerDef["name"]); name != "" {
			src.ProviderName = name
		}
	}
	if cfg.ModelCatalogJSON != "" {
		catalogPath := cfg.ModelCatalogJSON
		if !filepath.IsAbs(catalogPath) {
			catalogPath = filepath.Join(dir, catalogPath)
		}
		src.CatalogPath = catalogPath
		if src.DisabledReason == "" {
			if _, err := loadModelCatalog(catalogPath); err != nil {
				src.DisabledReason = err.Error()
			}
		}
	}
	if src.DisabledReason != "" {
		return src
	}
	layer := map[string]any{}
	if cfg.Model != "" {
		layer["model"] = cfg.Model
	}
	if cfg.ModelProvider != "" {
		layer["model_provider"] = cfg.ModelProvider
	}
	if cfg.ModelCatalogJSON != "" {
		layer["model_catalog_json"] = src.CatalogPath
	}
	if cfg.ModelReasoningEffort != "" {
		layer["model_reasoning_effort"] = cfg.ModelReasoningEffort
	}
	if providerDef != nil {
		layer["model_providers"] = map[string]any{cfg.ModelProvider: providerDef}
	}
	src.Layer = layer
	return src
}

func loadModelCatalog(path string) ([]modelCatalogEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errModelCatalogMissing
		}
		return nil, errModelCatalogUnreadable
	}
	var doc struct {
		Models *[]modelCatalogEntry `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || doc.Models == nil {
		return nil, errModelCatalogInvalid
	}
	entries := make([]modelCatalogEntry, 0, len(*doc.Models))
	seen := map[string]bool{}
	for _, entry := range *doc.Models {
		if entry.Visibility != "" && entry.Visibility != "list" {
			continue
		}
		if entry.Slug == "" || seen[entry.Slug] {
			continue
		}
		seen[entry.Slug] = true
		entries = append(entries, entry)
	}
	return entries, nil
}

// modelChoicesFromSources 把配置来源转换成选单条目：同一来源内按模型 ID 去重，
// 不同来源即使 provider 相同也各自保留。每个来源当前配置的模型总会出现并标为
// 默认兜底；来源被禁用时该兜底项同样标为 Disabled 并带原因。
func modelChoicesFromSources(sources []modelConfigSource, currentProvider, currentModel string) []ModelChoice {
	choices := []ModelChoice{}
	if len(sources) == 0 {
		return appendConfiguredChoice(choices, currentProvider, currentProvider, currentModel)
	}
	for _, source := range sources {
		providerName := source.ProviderName
		if providerName == "" {
			providerName = source.ProviderID
		}
		start := len(choices)
		disabled := source.DisabledReason != ""
		reason := source.DisabledReason
		if !disabled && source.CatalogPath != "" {
			entries, err := loadModelCatalog(source.CatalogPath)
			if err != nil {
				disabled = true
				reason = err.Error()
			} else {
				for _, entry := range entries {
					label := entry.DisplayName
					if label == "" {
						label = entry.Slug
					}
					efforts := []string{}
					for _, level := range entry.SupportedReasoningLevels {
						if level.Effort != "" {
							efforts = append(efforts, level.Effort)
						}
					}
					choices = append(choices, ModelChoice{
						ProviderID:    source.ProviderID,
						ProviderName:  providerName,
						Value:         entry.Slug,
						Label:         label,
						Description:   entry.Description,
						IsDefault:     entry.Slug == source.Model,
						DefaultEffort: entry.DefaultReasoningLevel,
						Efforts:       efforts,
						SourceID:      source.ID,
						SourceLabel:   source.Label,
					})
				}
			}
		}
		if source.Model == "" {
			continue
		}
		configuredIndex := -1
		for i := start; i < len(choices); i++ {
			if choices[i].Value == source.Model {
				configuredIndex = i
				break
			}
		}
		effort := str(source.Layer["model_reasoning_effort"])
		if disabled {
			if configuredIndex >= 0 {
				choice := &choices[configuredIndex]
				choice.IsDefault = true
				choice.Disabled = true
				choice.DisabledReason = reason
				continue
			}
			choices = append(choices, ModelChoice{
				ProviderID:     source.ProviderID,
				ProviderName:   providerName,
				Value:          source.Model,
				Label:          source.Model,
				IsDefault:      true,
				Efforts:        []string{},
				SourceID:       source.ID,
				SourceLabel:    source.Label,
				Disabled:       true,
				DisabledReason: reason,
			})
			continue
		}
		if configuredIndex >= 0 {
			choice := &choices[configuredIndex]
			choice.IsDefault = true
			if effort != "" {
				choice.DefaultEffort = effort
			}
			continue
		}
		fallback := ModelChoice{
			ProviderID:   source.ProviderID,
			ProviderName: providerName,
			Value:        source.Model,
			Label:        source.Model,
			IsDefault:    true,
			Efforts:      []string{},
			SourceID:     source.ID,
			SourceLabel:  source.Label,
		}
		if effort != "" {
			fallback.DefaultEffort = effort
		}
		choices = append(choices, fallback)
	}
	return choices
}

// modelConfigLayer 按来源快照验证 (source, provider, model) 并返回只含模型相关
// 键的配置层：有效 model、model_provider、model_catalog_json、可选的
// model_reasoning_effort 与选中的单个 provider 定义。未知来源、来源被禁用、
// provider 与来源不符或模型不在来源目录中时返回错误；错误文案不含凭据或路径。
func (k *Kernel) modelConfigLayer(ctx context.Context, selection ModelSelection) (map[string]any, error) {
	if !selection.complete() {
		return nil, errors.New("模型选择不完整")
	}
	if strings.HasPrefix(selection.Source, modelSourceManagedPrefix) {
		return k.managedModelLayer(ctx, selection)
	}
	sources, err := discoverModelConfigSources(k.cfg.ModelConfigDir)
	if err != nil {
		return nil, errors.New("读取模型配置失败")
	}
	var source *modelConfigSource
	for i := range sources {
		if sources[i].ID == selection.Source {
			source = &sources[i]
			break
		}
	}
	if source == nil {
		return nil, fmt.Errorf("未知模型来源：%q", selection.Source)
	}
	if source.DisabledReason != "" {
		return nil, fmt.Errorf("模型来源 %q 不可用：%s", selection.Source, source.DisabledReason)
	}
	if source.ProviderID == "" || selection.Provider != source.ProviderID {
		return nil, fmt.Errorf("模型来源 %q 的 provider 不匹配：请求 %q，来源 %q", selection.Source, selection.Provider, source.ProviderID)
	}
	ok, err := sourceSupportsModel(*source, selection.Model)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("模型 %q 不在模型来源 %q 的目录中", selection.Model, selection.Source)
	}
	return cloneModelLayer(*source, selection.Model), nil
}

// sourceSupportsModel 判断模型是否属于来源：配置里当前写出的模型总是可用
// （即便不在显式目录中，作为可恢复兜底），其余模型必须出现在来源自己的目录。
func sourceSupportsModel(source modelConfigSource, model string) (bool, error) {
	if model == "" {
		return false, nil
	}
	if model == source.Model {
		return true, nil
	}
	if source.CatalogPath == "" {
		return false, nil
	}
	entries, err := loadModelCatalog(source.CatalogPath)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Slug == model {
			return true, nil
		}
	}
	return false, nil
}

// cloneModelLayer 从来源快照复制只含模型键的层，模型使用本次选中的值。
func cloneModelLayer(source modelConfigSource, model string) map[string]any {
	layer := map[string]any{"model": model}
	for _, key := range []string{"model_provider", "model_catalog_json", "model_reasoning_effort"} {
		if value, ok := source.Layer[key]; ok {
			layer[key] = value
		}
	}
	if providers, ok := source.Layer["model_providers"].(map[string]any); ok {
		if def, ok := providers[source.ProviderID]; ok {
			layer["model_providers"] = map[string]any{source.ProviderID: cloneModelProviderDef(def)}
		}
	}
	return layer
}

func cloneModelProviderDef(def any) any {
	obj, ok := def.(map[string]any)
	if !ok {
		return def
	}
	out := make(map[string]any, len(obj))
	for key, value := range obj {
		out[key] = value
	}
	return out
}
