package app

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

// UsageChoice is one of the three pill variants (tokens/cache/context).
type UsageChoice struct {
	Value     string // "tokens" | "cache" | "ctx"
	Available bool
	Label     string
	MenuLabel string
	Tip       string
	Tone      string // "" | "warn" | "bad"
	Pct       float64 // 上下文占比，仅 "ctx" 有值（0–100），供 UI 画环形进度
}

// CostSummary is the cost panel: this turn, session total, and what cache
// hits saved compared with full input price.
type CostSummary struct {
	Currency   string
	Turn       float64
	Total      float64
	CacheSaved float64
}

// UsageState is the usage pill, the snapshot behind it, and the cost summary.
type UsageState struct {
	Snapshot *api.UsageSnapshot
	Capsule  string // "tokens" | "cache" | "ctx" (the saved preference)
	Choices  []UsageChoice
	Pick     string // resolved choice shown now
	ShowCost bool
	Cost     *CostSummary

	cacheBreakWarn bool
}

func newUsageState(local *platform.LocalConfig) UsageState {
	capsule := "ctx"
	showCost := false
	cacheWarn := true
	if local != nil {
		showCost = local.ShowCost
		cacheWarn = local.CacheBreakWarn
		switch local.UsageCapsule {
		case "tok":
			capsule = "tokens"
		case "cache":
			capsule = "cache"
		}
	}
	return UsageState{Capsule: capsule, ShowCost: showCost, cacheBreakWarn: cacheWarn}
}

// FmtTokens formats a token count the same way as public/stats.js fmtTokens.
func FmtTokens(n int64) string {
	if n <= 0 {
		return ""
	}
	v := float64(n)
	switch {
	case v >= 1e6:
		return fmt.Sprintf("%.1fM", v/1e6)
	case v >= 1e3:
		return fmt.Sprintf("%.1fk", v/1e3)
	default:
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
}

func exactTokens(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	lead := len(s) % 3
	if lead > 0 {
		b.WriteString(s[:lead])
	}
	for i := lead; i < len(s); i += 3 {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// PctLabel formats a percentage: one decimal, and 100% only when truly full.
func PctLabel(pct float64) string {
	p := math.Max(0, math.Min(100, pct))
	if p >= 100 {
		return "100%"
	}
	return fmt.Sprintf("%.1f%%", p)
}

type cacheHit struct {
	Pct    float64
	Label  string
	Input  int64
	Cached int64
	Scope  string
}

func cacheHitOf(inputRaw, cachedRaw int64, scope string) *cacheHit {
	input := inputRaw
	if input < 0 {
		input = 0
	}
	if input == 0 {
		return nil
	}
	cached := cachedRaw
	if cached < 0 {
		cached = 0
	}
	if cached > input {
		cached = input
	}
	pct := math.Max(0, math.Min(100, float64(cached)/float64(input)*100))
	shown := math.Min(99.9, pct)
	if cached >= input {
		shown = 100
	}
	label := fmt.Sprintf("%.0f%%", math.Round(shown))
	if shown >= 99 {
		label = fmt.Sprintf("%.1f%%", shown)
	}
	return &cacheHit{Pct: pct, Label: label, Input: input, Cached: cached, Scope: scope}
}

type ctxStat struct {
	Used int64
	Win  int64
	Pct  float64
}

func contextStatOf(snap *api.UsageSnapshot) *ctxStat {
	if snap == nil || snap.ModelContextWindow <= 0 {
		return nil
	}
	last := snap.Last
	used := last.InputTokens
	if used == 0 {
		used = last.TotalTokens
	}
	if used <= 0 {
		return nil
	}
	pct := math.Max(0, math.Min(100, float64(used)/float64(snap.ModelContextWindow)*100))
	return &ctxStat{Used: used, Win: snap.ModelContextWindow, Pct: pct}
}

// UsageChoices builds the three pill options (all three are always returned;
// Available says whether a value exists).
func UsageChoices(tokens int64, hit *cacheHit, ctx *ctxStat) []UsageChoice {
	tok := FmtTokens(tokens)
	choices := []UsageChoice{{
		Value:     "tokens",
		Available: tok != "",
		Label:     map[bool]string{true: tok + " tok", false: "累计 tok"}[tok != ""],
		MenuLabel: map[bool]string{true: "累计 tok " + tok, false: "累计 tok"}[tok != ""],
		Tip:       map[bool]string{true: "本次会话累计 " + exactTokens(tokens) + " tokens", false: ""}[tok != ""],
	}}
	if hit != nil {
		uncached := hit.Input - hit.Cached
		if uncached < 0 {
			uncached = 0
		}
		scope := hit.Scope
		if scope == "" {
			scope = "本轮"
		}
		choices = append(choices, UsageChoice{
			Value:     "cache",
			Available: true,
			Label:     "缓存命中 " + hit.Label,
			MenuLabel: "缓存命中 " + hit.Label,
			Tip: fmt.Sprintf("%s输入 %s tokens：缓存 %s / 未缓存 %s，命中 %s；长上下文前缀命中时接近 100%% 属正常",
				scope, FmtTokens(hit.Input), FmtTokens(hit.Cached), FmtTokens(uncached), hit.Label),
		})
	} else {
		choices = append(choices, UsageChoice{Value: "cache", Available: false, Label: "缓存命中 —", MenuLabel: "缓存命中 —"})
	}
	if ctx != nil {
		pct := math.Max(0, math.Min(100, ctx.Pct))
		label := PctLabel(pct)
		tone := ""
		if pct >= 92 {
			tone = "bad"
		} else if pct >= 75 {
			tone = "warn"
		}
		choices = append(choices, UsageChoice{
			Value:     "ctx",
			Available: true,
			Label:     label,
			MenuLabel: "上下文 " + label,
			Tip:       fmt.Sprintf("本轮输入 %s / %s tokens（不含生成输出）", FmtTokens(ctx.Used), FmtTokens(ctx.Win)),
			Tone:      tone,
			Pct:       pct,
		})
	} else {
		choices = append(choices, UsageChoice{Value: "ctx", Available: false, Label: "上下文 —", MenuLabel: "上下文 —"})
	}
	return choices
}

// ResolveStatPick uses the saved choice when available, otherwise the first
// available one (never overriding the saved choice).
func ResolveStatPick(saved string, choices []UsageChoice) string {
	first := ""
	for _, c := range choices {
		if !c.Available {
			continue
		}
		if first == "" {
			first = c.Value
		}
		if c.Value == saved {
			return saved
		}
	}
	return first
}

// setUsageSnapshot installs the current thread's usage and recomputes the pill
// and the cost summary.
func (s *State) setUsageSnapshot(snap *api.UsageSnapshot) {
	if snap == nil {
		s.Usage.Snapshot = nil
	} else {
		cp := *snap
		s.Usage.Snapshot = &cp
		if s.CurrentID != "" {
			s.usageByThread[s.CurrentID] = cp
		}
	}
	s.recomputeUsage()
}

// recomputeUsage rebuilds Choices/Pick/Cost from the snapshot and preferences.
func (s *State) recomputeUsage() {
	snap := s.Usage.Snapshot
	var tokens int64
	var hit *cacheHit
	var ctx *ctxStat
	if snap != nil {
		tokens = snap.Total.TotalTokens
		scope := "本次请求"
		if s.Current != nil && s.Current.Running {
			scope = "本轮"
		}
		hit = cacheHitOf(snap.Last.InputTokens, snap.Last.CachedInputTokens, scope)
		ctx = contextStatOf(snap)
	}
	s.Usage.Choices = UsageChoices(tokens, hit, ctx)
	s.Usage.Pick = ResolveStatPick(s.Usage.Capsule, s.Usage.Choices)
	s.Usage.Cost = s.computeCost()
}

// LoadUsage fetches /api/thread-usage and restores it only when the server
// snapshot is newer (more total tokens) than the local one.
func (s *State) LoadUsage(ctx context.Context, threadID string) error {
	if threadID == "" {
		return nil
	}
	resp, err := s.Backend.ThreadUsage(ctx, threadID)
	if err != nil || !resp.OK || resp.Usage == nil {
		return err
	}
	s.applyUsage(threadID, resp.Usage)
	return nil
}

// applyUsage restores a fetched usage snapshot: the current thread keeps the
// larger total (a slower response must not shrink it), other threads only
// update their cache.
func (s *State) applyUsage(threadID string, usage *api.UsageSnapshot) {
	if threadID == "" || usage == nil {
		return
	}
	if threadID != s.CurrentID {
		s.usageByThread[threadID] = *usage
		return
	}
	cur := int64(0)
	if s.Usage.Snapshot != nil {
		cur = s.Usage.Snapshot.Total.TotalTokens
	}
	if usage.Total.TotalTokens > cur {
		s.setUsageSnapshot(usage)
	}
}

// ------------------------------------------------------------- cost

func (s *State) pricing() *api.CostPricing {
	if s.Cost != nil && len(s.Cost.Pricing.Models) > 0 {
		return &s.Cost.Pricing
	}
	if s.Boot != nil && len(s.Boot.Pricing.Models) > 0 {
		return &s.Boot.Pricing
	}
	return nil
}

func (s *State) priceFor(model string, now time.Time) (api.CostPrice, bool) {
	p := s.pricing()
	if p == nil {
		return api.CostPrice{}, false
	}
	key := model
	if key == "" && s.Boot != nil {
		key = s.Boot.DefaultModel
	}
	mp, ok := p.Models[key]
	if !ok {
		// Try a case-insensitive match, then the first model in the table.
		for k, v := range p.Models {
			if strings.EqualFold(k, key) {
				mp, ok = v, true
				break
			}
		}
	}
	if !ok {
		for _, v := range p.Models {
			mp, ok = v, true
			break
		}
	}
	if !ok {
		return api.CostPrice{}, false
	}
	price := mp.Peak
	if p.PeakStart != p.PeakEnd {
		hour := now.Hour()
		loc := now.Location()
		if p.Timezone != "" {
			if l, err := time.LoadLocation(p.Timezone); err == nil {
				loc = l
			}
		}
		hour = now.In(loc).Hour()
		inPeak := false
		if p.PeakStart <= p.PeakEnd {
			inPeak = hour >= p.PeakStart && hour < p.PeakEnd
		} else {
			inPeak = hour >= p.PeakStart || hour < p.PeakEnd
		}
		if !inPeak {
			price = mp.OffPeak
		}
	}
	return price, true
}

func (s *State) computeCost() *CostSummary {
	snap := s.Usage.Snapshot
	p := s.pricing()
	if snap == nil || p == nil {
		return nil
	}
	price, ok := s.priceFor(s.Model, s.now())
	if !ok {
		return nil
	}
	total := tokenCost(snap.Total, price)
	turn := tokenCost(snap.Last, price)
	cached := float64(snap.Total.CachedInputTokens) / 1e6
	saved := cached * (price.Input - price.CachedInput)
	if saved < 0 {
		saved = 0
	}
	return &CostSummary{
		Currency:   p.Currency,
		Turn:       turn,
		Total:      total,
		CacheSaved: saved,
	}
}

func tokenCost(c api.TokenCounts, price api.CostPrice) float64 {
	uncached := c.InputTokens - c.CachedInputTokens
	if uncached < 0 {
		uncached = 0
	}
	return (float64(uncached)*price.Input + float64(c.CachedInputTokens)*price.CachedInput + float64(c.OutputTokens)*price.Output) / 1e6
}

// FormatCost renders a cost with the currency symbol used by the pricing table.
func FormatCost(amount float64, currency string) string {
	switch strings.ToUpper(currency) {
	case "USD":
		return fmt.Sprintf("$%.4f", amount)
	case "CNY", "RMB":
		return fmt.Sprintf("¥%.4f", amount)
	}
	if currency != "" {
		return fmt.Sprintf("%.4f %s", amount, currency)
	}
	return fmt.Sprintf("%.4f", amount)
}

// RefreshCost loads /api/cost (config review items + pricing).
func (s *State) RefreshCost(ctx context.Context) error {
	res, err := s.Backend.Cost(ctx)
	if err != nil {
		return err
	}
	s.Cost = &res
	s.recomputeUsage()
	return nil
}

// CostApply writes the selected config items via POST /api/cost/apply.
func (s *State) CostApply(ctx context.Context, keys []string) error {
	res, err := s.Backend.CostApply(ctx, keys)
	if err != nil {
		s.Toast("写入配置失败：" + err.Error())
		return err
	}
	s.Cost = &res
	s.recomputeUsage()
	s.Toast("已写入 " + itoa(len(keys)) + " 项配置")
	return nil
}
