package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/yujinping/cdx/api"
)

func TestFmtTokens(t *testing.T) {
	cases := []struct {
		in   int64
		want string
	}{
		{0, ""}, {-5, ""}, {999, "999"}, {1000, "1.0k"}, {1500, "1.5k"},
		{1_000_000, "1.0M"}, {2_345_678, "2.3M"},
	}
	for _, c := range cases {
		if got := FmtTokens(c.in); got != c.want {
			t.Errorf("FmtTokens(%d) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := exactTokens(1234567); got != "1,234,567" {
		t.Errorf("exactTokens = %q", got)
	}
	if got := exactTokens(999); got != "999" {
		t.Errorf("exactTokens small = %q", got)
	}
}

func TestPctLabel(t *testing.T) {
	if got := PctLabel(0); got != "0.0%" {
		t.Errorf("0 = %q", got)
	}
	if got := PctLabel(42.34); got != "42.3%" {
		t.Errorf("42.34 = %q", got)
	}
	if got := PctLabel(100); got != "100%" {
		t.Errorf("100 = %q", got)
	}
	if got := PctLabel(120); got != "100%" {
		t.Errorf("120 = %q", got)
	}
	if got := PctLabel(-3); got != "0.0%" {
		t.Errorf("-3 = %q", got)
	}
}

func TestCacheHitOf(t *testing.T) {
	if hit := cacheHitOf(0, 0, "本轮"); hit != nil {
		t.Fatalf("zero input should have no hit: %+v", hit)
	}
	hit := cacheHitOf(1000, 900, "本轮")
	if hit == nil || hit.Pct < 89.9 || hit.Label != "90%" {
		t.Fatalf("hit = %+v", hit)
	}
	// 99.x% must never round to 100% unless truly full.
	hit = cacheHitOf(100000, 99960, "本轮")
	if hit.Label != "99.9%" {
		t.Fatalf("near-full label = %q", hit.Label)
	}
	hit = cacheHitOf(1000, 1000, "本轮")
	if hit.Label != "100.0%" || hit.Pct != 100 {
		t.Fatalf("full hit = %+v", hit)
	}
	// cached > input clamps.
	hit = cacheHitOf(100, 500, "本次请求")
	if hit.Cached != 100 || hit.Pct != 100 || hit.Scope != "本次请求" {
		t.Fatalf("clamped hit = %+v", hit)
	}
	// negative input/cached clamp to zero.
	if hit := cacheHitOf(-1, 5, ""); hit != nil {
		t.Fatalf("negative input = %+v", hit)
	}
	hit = cacheHitOf(100, -5, "")
	if hit.Cached != 0 || hit.Pct != 0 || hit.Scope != "" {
		t.Fatalf("negative cached = %+v", hit)
	}
}

func TestUsageChoicesAndResolvePick(t *testing.T) {
	choices := UsageChoices(0, nil, nil)
	if len(choices) != 3 {
		t.Fatalf("choices = %+v", choices)
	}
	for _, c := range choices {
		if c.Available {
			t.Fatalf("empty usage should have no available choice: %+v", c)
		}
	}
	if got := ResolveStatPick("ctx", choices); got != "" {
		t.Fatalf("resolve empty = %q", got)
	}

	snap := &api.UsageSnapshot{
		Total:              api.TokenCounts{InputTokens: 1000, CachedInputTokens: 900, TotalTokens: 1200},
		Last:               api.TokenCounts{InputTokens: 500, CachedInputTokens: 400, OutputTokens: 100, TotalTokens: 600},
		ModelContextWindow: 10000,
	}
	snapTok := snap.Total.TotalTokens
	hit := cacheHitOf(snap.Last.InputTokens, snap.Last.CachedInputTokens, "本轮")
	ctxStat := contextStatOf(snap)
	choices = UsageChoices(snapTok, hit, ctxStat)
	if !choices[0].Available || choices[0].Value != "tokens" || choices[0].Label != "1.2k tok" {
		t.Fatalf("tokens choice = %+v", choices[0])
	}
	if !choices[1].Available || choices[1].Label != "缓存命中 80%" || !strings.Contains(choices[1].Tip, "本轮") {
		t.Fatalf("cache choice = %+v", choices[1])
	}
	if !choices[2].Available || choices[2].Label != "5.0%" || choices[2].MenuLabel != "上下文 5.0%" {
		t.Fatalf("ctx choice = %+v", choices[2])
	}
	if choices[2].Pct < 4.99 || choices[2].Pct > 5.01 {
		t.Fatalf("ctx choice Pct = %v, want 5.0", choices[2].Pct)
	}
	if got := ResolveStatPick("cache", choices); got != "cache" {
		t.Fatalf("saved available = %q", got)
	}
	if got := ResolveStatPick("tokens", choices); got != "tokens" {
		t.Fatalf("saved available = %q", got)
	}
	// Saved choice unavailable falls back to the first available one.
	if got := ResolveStatPick("cache", UsageChoices(1200, nil, nil)); got != "tokens" {
		t.Fatalf("fallback = %q", got)
	}

	// Context tone thresholds.
	for _, c := range []struct {
		used int64
		tone string
	}{{7000, ""}, {7500, "warn"}, {9200, "bad"}} {
		cs := UsageChoices(1, nil, contextStatOf(&api.UsageSnapshot{ModelContextWindow: 10000, Last: api.TokenCounts{InputTokens: c.used}}))
		if cs[2].Tone != c.tone {
			t.Errorf("used %d tone = %q, want %q", c.used, cs[2].Tone, c.tone)
		}
	}
	// last.TotalTokens fallback when InputTokens is 0.
	if st := contextStatOf(&api.UsageSnapshot{ModelContextWindow: 1000, Last: api.TokenCounts{TotalTokens: 250}}); st == nil || st.Used != 250 {
		t.Fatalf("fallback stat = %+v", st)
	}
}

func TestSetUsageSnapshotCachesPerThreadAndCapsuleSwitch(t *testing.T) {
	s, _ := testState()
	s.Usage.Capsule = "ctx"
	snap := &api.UsageSnapshot{
		Total:              api.TokenCounts{InputTokens: 2000, CachedInputTokens: 1000, TotalTokens: 2500},
		Last:               api.TokenCounts{InputTokens: 1000, CachedInputTokens: 500, OutputTokens: 100, TotalTokens: 1100},
		ModelContextWindow: 10000,
	}
	s.setUsageSnapshot(snap)
	if s.Usage.Snapshot == nil || s.Usage.Snapshot.Total.TotalTokens != 2500 {
		t.Fatalf("snapshot = %+v", s.Usage.Snapshot)
	}
	if s.usageByThread["t1"].Total.TotalTokens != 2500 {
		t.Fatalf("cached snapshot = %+v", s.usageByThread["t1"])
	}
	if s.Usage.Pick != "ctx" || s.Usage.Choices[2].Label != "10.0%" {
		t.Fatalf("pick = %q choices = %+v", s.Usage.Pick, s.Usage.Choices)
	}
	if err := s.SetUsageCapsule("tok"); err != nil {
		t.Fatal(err)
	}
	if s.Usage.Pick != "tokens" || s.Usage.Capsule != "tokens" {
		t.Fatalf("capsule tok pick = %q capsule=%q", s.Usage.Pick, s.Usage.Capsule)
	}
	if err := s.SetUsageCapsule("cache"); err != nil {
		t.Fatal(err)
	}
	if s.Usage.Pick != "cache" {
		t.Fatalf("capsule cache pick = %q", s.Usage.Pick)
	}
	// nil snapshot clears and empties the pill.
	s.setUsageSnapshot(nil)
	if s.Usage.Snapshot != nil || s.Usage.Pick != "" {
		t.Fatalf("cleared = %+v", s.Usage)
	}
}

func TestLoadUsageKeepsNewer(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"

	older := &api.UsageSnapshot{Total: api.TokenCounts{TotalTokens: 100}}
	newer := &api.UsageSnapshot{Total: api.TokenCounts{TotalTokens: 500}}
	calls := 0
	b.usageFn = func(_ context.Context, id string) (api.ThreadUsageResponse, error) {
		calls++
		if id != "t1" {
			return api.ThreadUsageResponse{OK: true, Usage: &api.UsageSnapshot{Total: api.TokenCounts{TotalTokens: 77}}}, nil
		}
		if calls == 1 {
			return api.ThreadUsageResponse{OK: true, Usage: newer}, nil
		}
		return api.ThreadUsageResponse{OK: true, Usage: older}, nil
	}
	if err := s.LoadUsage(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if s.Usage.Snapshot.Total.TotalTokens != 500 {
		t.Fatalf("wrong initial = %+v", s.Usage.Snapshot)
	}
	// A stale smaller snapshot must not overwrite the newer one.
	if err := s.LoadUsage(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	if s.Usage.Snapshot.Total.TotalTokens != 500 {
		t.Fatalf("older overwrote newer = %+v", s.Usage.Snapshot)
	}
	// Background thread snapshot is cached without touching current usage.
	if err := s.LoadUsage(context.Background(), "t2"); err != nil {
		t.Fatal(err)
	}
	if s.usageByThread["t2"].Total.TotalTokens != 77 {
		t.Fatalf("t2 cache = %+v", s.usageByThread["t2"])
	}
	if s.Usage.Snapshot.Total.TotalTokens != 500 {
		t.Fatalf("current usage changed = %+v", s.Usage.Snapshot)
	}
	// Empty thread id is a no-op.
	if err := s.LoadUsage(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestPriceForPeakOffPeakAndTimezone(t *testing.T) {
	s, _ := testState()
	peak := api.CostPrice{Input: 2, CachedInput: 0.5, Output: 8}
	off := api.CostPrice{Input: 1, CachedInput: 0.25, Output: 4}
	s.Boot = &api.Bootstrap{DefaultModel: "m1", Pricing: api.CostPricing{
		Currency:  "USD",
		Timezone:  "Asia/Shanghai",
		PeakStart: 9,
		PeakEnd:   18,
		Models: map[string]api.CostModelPrice{
			"m1":       {Label: "M1", Peak: peak, OffPeak: off},
			"m1-alias": {Label: "Alias", Peak: peak, OffPeak: off},
			"M1-UPPER": {Label: "Upper", Peak: peak, OffPeak: off},
		},
	}}
	// Peak hours in Asia/Shanghai: 10:00 CST == 02:00 UTC.
	peakTime := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	got, ok := s.priceFor("m1", peakTime)
	if !ok || got != peak {
		t.Fatalf("peak price = %+v ok=%v", got, ok)
	}
	offTime := time.Date(2026, 1, 1, 15, 0, 0, 0, time.UTC) // 23:00 CST
	got, ok = s.priceFor("m1", offTime)
	if !ok || got != off {
		t.Fatalf("off-peak price = %+v ok=%v", got, ok)
	}
	// Empty model falls back to bootstrap default model.
	if got, ok := s.priceFor("", offTime); !ok || got != off {
		t.Fatalf("default model price = %+v ok=%v", got, ok)
	}
	// Case-insensitive match.
	if got, ok := s.priceFor("m1-upper", peakTime); !ok || got != peak {
		t.Fatalf("case-insensitive = %+v ok=%v", got, ok)
	}
	// Unknown model falls back to some price entry.
	if _, ok := s.priceFor("unknown-model", peakTime); !ok {
		t.Fatal("unknown model should fall back to first entry")
	}

	// Wrap-around peak window (22 -> 6), evaluated in Asia/Shanghai (UTC+8).
	s.Boot.Pricing.PeakStart = 22
	s.Boot.Pricing.PeakEnd = 6
	if got, _ := s.priceFor("m1", time.Date(2026, 1, 1, 14, 0, 0, 0, time.UTC)); got != peak { // 22:00 CST
		t.Fatalf("wrap late night = %+v", got)
	}
	if got, _ := s.priceFor("m1", time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)); got != off { // 20:00 CST
		t.Fatalf("wrap evening = %+v", got)
	}
	if got, _ := s.priceFor("m1", time.Date(2026, 1, 1, 21, 0, 0, 0, time.UTC)); got != peak { // 05:00 CST
		t.Fatalf("wrap morning = %+v", got)
	}

	// Equal start/end means flat pricing (no peak switch).
	s.Boot.Pricing.PeakStart = 0
	s.Boot.Pricing.PeakEnd = 0
	if got, _ := s.priceFor("m1", offTime); got != peak {
		t.Fatalf("flat pricing = %+v", got)
	}

	// No pricing table at all.
	empty := New(&fakeBackend{}, nil)
	if _, ok := empty.priceFor("m1", peakTime); ok {
		t.Fatal("expected no price without table")
	}
}

func TestComputeCostAndFormatCost(t *testing.T) {
	s, _ := testState()
	s.Model = "m1"
	s.Now = func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	s.Boot = &api.Bootstrap{Pricing: api.CostPricing{
		Currency:  "USD",
		PeakStart: 0,
		PeakEnd:   0,
		Models: map[string]api.CostModelPrice{
			"m1": {Peak: api.CostPrice{Input: 4, CachedInput: 1, Output: 10}, OffPeak: api.CostPrice{Input: 2, CachedInput: 0.5, Output: 5}},
		},
	}}
	snap := &api.UsageSnapshot{
		Total: api.TokenCounts{InputTokens: 1_000_000, CachedInputTokens: 500_000, OutputTokens: 100_000},
		Last:  api.TokenCounts{InputTokens: 100_000, CachedInputTokens: 50_000, OutputTokens: 10_000},
	}
	s.setUsageSnapshot(snap)
	cost := s.Usage.Cost
	if cost == nil {
		t.Fatal("no cost computed")
	}
	// Total: uncached 500k * 4 + cached 500k * 1 + output 100k * 10 = 2 + 0.5 + 1 = 3.5
	if cost.Total < 3.49 || cost.Total > 3.51 {
		t.Fatalf("total = %v", cost.Total)
	}
	// Turn: uncached 50k * 4 + cached 50k * 1 + output 10k * 10 = 0.2 + 0.05 + 0.1 = 0.35
	if cost.Turn < 0.349 || cost.Turn > 0.351 {
		t.Fatalf("turn = %v", cost.Turn)
	}
	// Saved: 0.5M * (4-1) = 1.5
	if cost.CacheSaved < 1.49 || cost.CacheSaved > 1.51 {
		t.Fatalf("saved = %v", cost.CacheSaved)
	}
	if cost.Currency != "USD" {
		t.Fatalf("currency = %q", cost.Currency)
	}

	if got := FormatCost(1.23456, "USD"); got != "$1.2346" {
		t.Errorf("USD = %q", got)
	}
	if got := FormatCost(1.23456, "CNY"); got != "¥1.2346" {
		t.Errorf("CNY = %q", got)
	}
	if got := FormatCost(1.23456, "rmb"); got != "¥1.2346" {
		t.Errorf("rmb = %q", got)
	}
	if got := FormatCost(1.23456, "EUR"); got != "1.2346 EUR" {
		t.Errorf("EUR = %q", got)
	}
	if got := FormatCost(1.23456, ""); got != "1.2346" {
		t.Errorf("no currency = %q", got)
	}
}

func TestRefreshCostAndCostApply(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	b.costFn = func(context.Context) (api.CostResponse, error) {
		return api.CostResponse{OK: true, Pricing: api.CostPricing{
			Currency: "CNY",
			Models:   map[string]api.CostModelPrice{"m1": {Peak: api.CostPrice{Input: 1}}},
		}}, nil
	}
	if err := s.RefreshCost(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.Cost == nil || s.Cost.Pricing.Currency != "CNY" {
		t.Fatalf("cost = %+v", s.Cost)
	}
	s.Model = "m1"
	s.setUsageSnapshot(&api.UsageSnapshot{Total: api.TokenCounts{InputTokens: 1_000_000}})
	if s.Usage.Cost == nil || s.Usage.Cost.Currency != "CNY" {
		t.Fatalf("usage cost = %+v", s.Usage.Cost)
	}

	b.costApplyFn = func(_ context.Context, keys []string) (api.CostResponse, error) {
		return api.CostResponse{OK: true}, nil
	}
	if err := s.CostApply(context.Background(), []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if len(b.costApplyCalls) != 1 || len(b.costApplyCalls[0]) != 2 {
		t.Fatalf("apply calls = %+v", b.costApplyCalls)
	}
	if len(s.Toasts) == 0 || !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "已写入 2 项") {
		t.Fatalf("toast = %+v", s.Toasts)
	}

	b.costApplyFn = func(_ context.Context, keys []string) (api.CostResponse, error) {
		return api.CostResponse{}, errTest
	}
	if err := s.CostApply(context.Background(), []string{"x"}); err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(s.Toasts[len(s.Toasts)-1].Message, "写入配置失败") {
		t.Fatalf("toast = %+v", s.Toasts)
	}

	b.costFn = func(context.Context) (api.CostResponse, error) { return api.CostResponse{}, errTest }
	if err := s.RefreshCost(context.Background()); err == nil {
		t.Fatal("expected refresh error")
	}
}
