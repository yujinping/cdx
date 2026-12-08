package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CostPrice is CNY per million tokens for one billing period.
type CostPrice struct {
	Input       float64 `json:"input"`
	CachedInput float64 `json:"cachedInput"`
	Output      float64 `json:"output"`
}

type CostModelPrice struct {
	Label   string    `json:"label"`
	Peak    CostPrice `json:"peak"`
	OffPeak CostPrice `json:"offPeak"`
}

type CostPricing struct {
	Currency  string                    `json:"currency"`
	Timezone  string                    `json:"timezone"`
	PeakStart int                       `json:"peakStart"`
	PeakEnd   int                       `json:"peakEnd"`
	Models    map[string]CostModelPrice `json:"models"`
	Source    string                    `json:"source"`
	File      string                    `json:"file"`
	Note      string                    `json:"note,omitempty"`
}

type costPricingOverride struct {
	Currency  string                    `json:"currency"`
	Timezone  string                    `json:"timezone"`
	PeakStart *int                      `json:"peakStart"`
	PeakEnd   *int                      `json:"peakEnd"`
	Models    map[string]CostModelPrice `json:"models"`
}

// defaultCostPricing mirrors docs/codex-token-cost.md: Bailian Beijing
// deepseek-v4.1-flash-1017, CNY per million tokens.
func defaultCostPricing() CostPricing {
	return CostPricing{
		Currency:  "CNY",
		Timezone:  "Asia/Shanghai",
		PeakStart: 8,
		PeakEnd:   22,
		Models: map[string]CostModelPrice{
			"deepseek-v4.1-flash-1017": {
				Label:   "百炼 DeepSeek V4.1 Flash",
				Peak:    CostPrice{Input: 2, CachedInput: 0.04, Output: 8},
				OffPeak: CostPrice{Input: 1, CachedInput: 0.02, Output: 4},
			},
		},
		Source: "builtin",
	}
}

// LoadCostPricing merges ~/.codex-web/pricing.json over the built-in table.
// A malformed file is ignored and reported through Note so the UI keeps working.
func (s *Store) LoadCostPricing() CostPricing {
	p := defaultCostPricing()
	p.File = filepath.Join(s.StateDir, "pricing.json")
	raw, err := os.ReadFile(p.File)
	if err != nil {
		return p
	}
	var ov costPricingOverride
	if err := json.Unmarshal(raw, &ov); err != nil {
		p.Note = "pricing.json 解析失败，已使用内置价格"
		return p
	}
	if strings.TrimSpace(ov.Currency) != "" {
		p.Currency = strings.TrimSpace(ov.Currency)
	}
	if strings.TrimSpace(ov.Timezone) != "" {
		p.Timezone = strings.TrimSpace(ov.Timezone)
	}
	if ov.PeakStart != nil && *ov.PeakStart >= 0 && *ov.PeakStart <= 24 {
		p.PeakStart = *ov.PeakStart
	}
	if ov.PeakEnd != nil && *ov.PeakEnd >= 0 && *ov.PeakEnd <= 24 {
		p.PeakEnd = *ov.PeakEnd
	}
	for model, mp := range ov.Models {
		if strings.TrimSpace(model) == "" {
			continue
		}
		p.Models[model] = mp
	}
	p.Source = "override"
	return p
}

// costConfigItem describes one recommended config key. Current uses nil when
// the key is absent from the effective config.
type costConfigItem struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Current     any    `json:"current"`
	Recommended any    `json:"recommended"`
	Unit        string `json:"unit,omitempty"`
	Why         string `json:"why"`
	Status      string `json:"status"`
	Apply       bool   `json:"apply"`
	Editable    bool   `json:"editable"`
}

var costRecommended = map[string]any{
	"tool_output_token_limit":        10000,
	"model_auto_compact_token_limit": 200000,
	"project_doc_max_bytes":          16384,
	"model_reasoning_effort":         "medium",
	"model_verbosity":                "low",
}

var costItemMeta = []struct {
	Key   string
	Label string
	Unit  string
	Why   string
}{
	{"tool_output_token_limit", "单次工具输出上限", "tokens", "cat 大文件、跑测试、git diff 的输出只存一份；不设上限时历史每轮都会重发。"},
	{"model_auto_compact_token_limit", "自动压缩阈值", "tokens", "百万窗口不必等自然爆；20 万是缓存价 2% 下的稳妥平衡点。"},
	{"project_doc_max_bytes", "AGENTS.md 注入上限", "bytes", "避免项目说明文件反复进入每一轮请求。"},
	{"model_reasoning_effort", "推理强度", "", "输出比输入贵 4 倍且思维链计入输出；medium 先压输出。"},
	{"model_verbosity", "输出详略", "", "low 减少不必要的解释性输出。"},
}

func costStatus(current, recommended any) string {
	if current == nil || strings.TrimSpace(fmt.Sprint(current)) == "" {
		return "unset"
	}
	if fmt.Sprint(current) == fmt.Sprint(recommended) {
		return "ok"
	}
	return "different"
}

func buildCostItems(cfg map[string]any) []costConfigItem {
	items := make([]costConfigItem, 0, len(costItemMeta))
	for _, meta := range costItemMeta {
		rec := costRecommended[meta.Key]
		cur, ok := cfg[meta.Key]
		if !ok {
			cur = nil
		}
		items = append(items, costConfigItem{
			Key:         meta.Key,
			Label:       meta.Label,
			Current:     cur,
			Recommended: rec,
			Unit:        meta.Unit,
			Why:         meta.Why,
			Status:      costStatus(cur, rec),
			Apply:       costStatus(cur, rec) != "ok",
			Editable:    true,
		})
	}
	// model_context_window has no universal recommended value; show it as info.
	items = append(items, costConfigItem{
		Key:         "model_context_window",
		Label:       "模型上下文窗口",
		Current:     cfg["model_context_window"],
		Recommended: nil,
		Why:         "按模型实际值设置；cdx 不会替你改这一项。",
		Status:      "info",
		Apply:       false,
		Editable:    false,
	})
	return items
}

type costConfigResponse struct {
	OK              bool             `json:"ok"`
	CodexHome       string           `json:"codexHome"`
	ConfigPath      string           `json:"configPath"`
	ConfigVersion   string           `json:"configVersion"`
	Provider        string           `json:"provider"`
	Model           string           `json:"model"`
	Items           []costConfigItem `json:"items"`
	Pricing         CostPricing      `json:"pricing"`
	BackupsDir      string           `json:"backupsDir"`
	ReloadsSessions bool             `json:"reloadsSessions"`
}

func (s *Server) readCostConfig(ctx context.Context) (map[string]any, string, string, error) {
	info, err := s.cfg.Client.EnsureReady(ctx)
	if err != nil {
		return nil, "", "", err
	}
	raw, err := s.cfg.Client.Call(ctx, "config/read", map[string]any{
		"includeLayers": true,
		"cwd":           s.cfg.CWD,
	}, 25*time.Second)
	if err != nil {
		return nil, "", "", err
	}
	var res map[string]any
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, "", "", err
	}
	cfg, _ := res["config"].(map[string]any)
	if cfg == nil {
		cfg = map[string]any{}
	}
	version := ""
	file := ""
	if layers, ok := res["layers"].([]any); ok {
		for _, l := range layers {
			lm, _ := l.(map[string]any)
			name, _ := lm["name"].(map[string]any)
			if str(name["type"]) == "user" {
				version = str(lm["version"])
				file = str(name["file"])
				break
			}
		}
	}
	if file == "" {
		home := str(info["codexHome"])
		if home == "" {
			home = os.Getenv("CODEX_HOME")
		}
		if home == "" {
			if u, err := os.UserHomeDir(); err == nil {
				home = filepath.Join(u, ".codex")
			}
		}
		if home != "" {
			file = filepath.Join(home, "config.toml")
		}
	}
	return cfg, version, file, nil
}

func (s *Server) handleCostConfig(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	cfg, version, file, err := s.readCostConfig(ctx)
	if err != nil {
		fail(w, 502, "读取 Codex 配置失败: "+err.Error())
		return
	}
	info, _ := s.cfg.Client.EnsureReady(ctx)
	codexHome := str(info["codexHome"])
	sendJSON(w, 200, costConfigResponse{
		OK:              true,
		CodexHome:       codexHome,
		ConfigPath:      file,
		ConfigVersion:   version,
		Provider:        str(cfg["model_provider"]),
		Model:           str(cfg["model"]),
		Items:           buildCostItems(cfg),
		Pricing:         s.store.LoadCostPricing(),
		BackupsDir:      filepath.Join(s.store.StateDir, "backups"),
		ReloadsSessions: false,
	})
}

func (s *Server) handleCostApply(w http.ResponseWriter, r *http.Request) {
	body, err := readJSONBody(r, 64<<10)
	if err != nil {
		fail(w, statusOf(err), err.Error())
		return
	}
	var keys []string
	if raw, ok := body["keys"]; ok {
		_ = json.Unmarshal(raw, &keys)
	}
	if len(keys) == 0 {
		for k := range costRecommended {
			keys = append(keys, k)
		}
	}
	edits := make([]map[string]any, 0, len(keys))
	changed := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if seen[key] {
			continue
		}
		seen[key] = true
		value, ok := costRecommended[key]
		if !ok {
			fail(w, 400, "不支持的配置项: "+key)
			return
		}
		edits = append(edits, map[string]any{
			"keyPath":       key,
			"mergeStrategy": "upsert",
			"value":         value,
		})
		changed = append(changed, key)
	}
	if len(edits) == 0 {
		sendJSON(w, 200, map[string]any{"ok": true, "changed": []string{}})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	_, version, file, err := s.readCostConfig(ctx)
	if err != nil {
		fail(w, 502, "读取 Codex 配置失败: "+err.Error())
		return
	}
	backup := ""
	if file != "" {
		if data, err := os.ReadFile(file); err == nil {
			dir := filepath.Join(s.store.StateDir, "backups")
			if err := os.MkdirAll(dir, 0o700); err == nil {
				name := fmt.Sprintf("config.toml.%s", time.Now().Format("20060102-150405.000000000"))
				backup = filepath.Join(dir, name)
				if err := os.WriteFile(backup, data, 0o600); err != nil {
					backup = ""
				}
			}
		}
	}
	params := map[string]any{
		"edits":            edits,
		"reloadUserConfig": false,
	}
	if version != "" {
		params["expectedVersion"] = version
	}
	raw, err := s.cfg.Client.Call(ctx, "config/batchWrite", params, 30*time.Second)
	if err != nil {
		fail(w, 502, "写入 Codex 配置失败: "+err.Error())
		return
	}
	s.store.Audit("cost.config.apply", map[string]any{
		"keys": changed, "file": file, "backup": backup,
	})
	var result any
	_ = json.Unmarshal(raw, &result)
	sendJSON(w, 200, map[string]any{
		"ok":         true,
		"changed":    changed,
		"backupPath": backup,
		"filePath":   file,
		"result":     result,
		"note":       "配置已写入；为避免当前会话缓存失效，cdx 没有热加载，新会话生效。",
	})
}
