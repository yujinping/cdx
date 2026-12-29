package kernel

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
