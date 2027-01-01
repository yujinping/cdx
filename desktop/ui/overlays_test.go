package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"reflect"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

// defaultSettingsFake answers GET /api/settings with the server defaults, as
// the kernel does when nothing has been changed yet.
func defaultSettingsFake(f *apptest.Fake) {
	f.SettingsFn = func(context.Context) (api.SettingsResponse, error) {
		return api.SettingsResponse{OK: true, Settings: api.Settings{
			GitIgnoreFilter:         true,
			KeepTitleOnShortCommand: true,
			PinnedMax:               3,
			AttentionReadLimit:      3,
			DefaultPermission:       "workspace-write",
		}}, nil
	}
}

// clickRole clicks the hit with the given role and label.
func clickRole(t *testing.T, d *vapp.Driver, role gfx.Role, label string) {
	t.Helper()
	for _, h := range d.Snapshot().Hits {
		if h.Role == role && h.Label == label && !h.Container {
			b := h.Bounds
			if err := d.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("click %s %q: %v", role, label, err)
			}
			return
		}
	}
	t.Fatalf("hit role=%s label=%q not found", role, label)
}

// scrollAt sends a wheel gesture at a window point and repaints.
func scrollAt(t *testing.T, d *vapp.Driver, x, y, dy float32) {
	t.Helper()
	if err := d.Scroll(gfx.ScrollEvent{X: x, Y: y, DeltaY: dy, Precise: true}); err != nil {
		t.Fatalf("scroll: %v", err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
}

// focusLabel is the label of the focused hit, "" when nothing is focused.
func focusLabel(snap vapp.Snapshot) string {
	for _, h := range snap.Hits {
		if h.ID == snap.Focused {
			return h.Label
		}
	}
	return ""
}

func savedField(calls []map[string]any, key string) (any, bool) {
	for i := len(calls) - 1; i >= 0; i-- {
		if v, ok := calls[i][key]; ok {
			return v, true
		}
	}
	return nil, false
}

// ------------------------------------------------------------ settings panel

func TestSettingsModalGeneralToggles(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	d := openDriver(t, m)

	clickHit(t, d, "设置")
	if !m.settingsOpen {
		t.Fatal("设置 button did not open the settings modal")
	}
	snap := d.Snapshot()
	for _, want := range []string{"设置", "常规", "优化"} {
		if !hasText(snap, want) {
			t.Errorf("settings modal is missing text %q", want)
		}
	}
	for _, want := range []string{
		"会话区收起过程", "短指令不更改会话标题", "回合完成后弹出桌面通知",
		"隐藏 .gitignore 忽略的文件", "会话区显示「变更」",
	} {
		if !hasHit(snap, want) {
			t.Errorf("settings modal is missing switch %q", want)
		}
	}
	if hasHit(snap, "显示花费") {
		t.Fatal("显示花费 switch must not be rendered")
	}
	if !hasTextContaining(snap, "默认开启，整个工作区生效") {
		t.Fatalf("gitignore description should match Web's 默认开启 copy: %v", labelValues(snap))
	}

	// Server-side switch goes through POST /api/settings.
	clickHit(t, d, "隐藏 .gitignore 忽略的文件")
	if len(f.SaveSetCalls) != 1 {
		t.Fatalf("SaveSettings calls = %v, want 1", f.SaveSetCalls)
	}
	if v, _ := savedField(f.SaveSetCalls, "gitIgnoreFilter"); v != false {
		t.Fatalf("gitIgnoreFilter = %v, want false", v)
	}

	clickHit(t, d, "完成")
	if m.settingsOpen {
		t.Fatal("完成 did not close the settings modal")
	}
}

func TestSettingsSelectsSaveThroughAPI(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	d := openDriver(t, m)
	clickHit(t, d, "设置")

	// Like the Web dialog the modal is 600px tall and the general tab scrolls,
	// so the selects sit below the fold until the pane is scrolled down.
	scrollAt(t, d, 600, 400, 200)
	clickRole(t, d, gfx.RoleCombobox, "新会话默认权限")
	clickRole(t, d, gfx.RoleOption, "完全权限")
	if v, _ := savedField(f.SaveSetCalls, "defaultPermission"); v != "full-access" {
		t.Fatalf("defaultPermission = %v, want full-access", v)
	}

	scrollAt(t, d, 600, 400, 200)
	clickRole(t, d, gfx.RoleCombobox, "工作区置顶上限")
	clickRole(t, d, gfx.RoleOption, "5")
	if v, _ := savedField(f.SaveSetCalls, "pinnedMax"); v != 5 {
		t.Fatalf("pinnedMax = %v, want 5", v)
	}

	// The general tab is long enough to scroll: 已读条数 sits below the fold
	// until the panel is scrolled down.
	scrollAt(t, d, 600, 400, 600)
	clickRole(t, d, gfx.RoleCombobox, "已读条数")
	clickRole(t, d, gfx.RoleOption, "0")
	if v, _ := savedField(f.SaveSetCalls, "attentionReadLimit"); v != 0 {
		t.Fatalf("attentionReadLimit = %v, want 0", v)
	}
}

func TestSettingsOptimizeTabLoadsCostAndApplies(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	costCalls := 0
	f.CostFn = func(context.Context) (api.CostResponse, error) {
		costCalls++
		return api.CostResponse{
			OK: true, Provider: "openai", Model: "gpt-5", ConfigPath: "/home/u/.codex/config.toml",
			Items: []api.CostConfigItem{
				{
					Key: "model_reasoning_effort", Label: "推理强度",
					Current: json.RawMessage(`"high"`), Recommended: json.RawMessage(`"medium"`),
					Why: "长上下文更省", Status: "different", Apply: true, Editable: true,
				},
				{
					Key: "history_max_bytes", Label: "历史上限",
					Current: json.RawMessage(`1024`), Why: "只读项", Status: "info", Editable: false,
				},
			},
			Pricing: api.CostPricing{Currency: "USD", Timezone: "UTC", PeakStart: 9, PeakEnd: 21, Source: "built-in", File: "/pricing.json"},
		}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "设置")
	clickRole(t, d, gfx.RoleTab, "优化")

	if m.S.Cost == nil {
		t.Fatal("优化 tab did not load /api/cost")
	}
	snap := d.Snapshot()
	for _, want := range []string{"配置体检", "推理强度", "长上下文更省", "价格与写入", "gpt-5"} {
		if !hasTextContaining(snap, want) {
			t.Errorf("optimize tab is missing %q", want)
		}
	}

	// The editable row that recommends a change starts checked; applying
	// sends its key to /api/cost/apply.
	clickHit(t, d, "应用选中项（1）")
	if len(f.CostApplyCalls) != 1 || !reflect.DeepEqual(f.CostApplyCalls[0], []string{"model_reasoning_effort"}) {
		t.Fatalf("CostApply calls = %v, want [[model_reasoning_effort]]", f.CostApplyCalls)
	}

	// 重新检查 reloads the config review.
	before := costCalls
	clickHit(t, d, "重新检查")
	if costCalls != before+1 {
		t.Fatalf("重新检查 called /api/cost %d times, want 1 more", costCalls-before)
	}

	// The cache-break guard is a local preference in the fixed action bar.
	if !m.Local.CacheBreakWarn {
		t.Fatal("cache break warning should default to on")
	}
	clickHit(t, d, "缓存破坏提醒")
	if m.Local.CacheBreakWarn {
		t.Fatal("缓存破坏提醒 did not toggle the local preference")
	}
}

// TestSettingsOptimizeTabMatchesWeb: the optimize pane mirrors the Web UI's
// #pane-cost — a subtitle, section headings, three-column rows with status
// pills and an accent recommendation, the pricing note and the footer action
// bar — and has no 完成 button.
func TestSettingsOptimizeTabMatchesWeb(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	f.CostFn = func(context.Context) (api.CostResponse, error) {
		return api.CostResponse{
			OK: true, Provider: "aliyun-bailian", Model: "deepseek-v4.1-flash-1214",
			ConfigPath: home + "/.codex/config.toml", BackupsDir: home + "/.config/cdx/states/backups",
			Items: []api.CostConfigItem{
				{
					Key: "tool_output_token_limit", Label: "单次工具输出上限",
					Current: json.RawMessage(`10000`), Recommended: json.RawMessage(`10000`), Unit: "tokens",
					Why:    "cat 大文件、跑测试、git diff 的输出只存一份；不设上限时历史每轮都会重发。",
					Status: "ok", Editable: true,
				},
				{
					Key: "project_doc_max_bytes", Label: "AGENTS.md 注入上限",
					Current: json.RawMessage(`32768`), Recommended: json.RawMessage(`16384`), Unit: "bytes",
					Why:    "避免项目说明文件反复进入每一轮请求。",
					Status: "different", Editable: true, Apply: true,
				},
				{
					Key: "model_context_window", Label: "模型上下文窗口",
					Current: json.RawMessage(`1000000`), Why: "按模型实际值设置；cdx 不会替你改这一项。",
					Status: "info",
				},
			},
			Pricing: api.CostPricing{
				Currency: "CNY", Timezone: "Asia/Shanghai", PeakStart: 8, PeakEnd: 22,
				Source: "built-in", File: home + "/.config/cdx/pricing.json",
			},
		}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "设置")
	clickRole(t, d, gfx.RoleTab, "优化")
	snap := d.Snapshot()

	for _, want := range []string{
		"aliyun-bailian · deepseek-v4.1-flash-1214 · ~/.codex/config.toml",
		"配置体检", "价格与写入",
		"单次工具输出上限", "tool_output_token_limit", "已符合",
		"10.0k tokens", "→ 10.0k tokens",
		"AGENTS.md 注入上限", "与建议不同", "32.8k bytes", "→ 16.4k bytes",
		"模型上下文窗口", "只读", "1.0M",
		"价格：内置 · CNY/百万 tokens · 忙时 8:00–22:00 · Asia/Shanghai",
		"~/.config/cdx/pricing.json", "~/.config/cdx/states/backups",
		"为避免当前会话缓存失效，应用后不热加载，新会话生效。",
		"缓存破坏提醒", "重新检查", "应用选中项（1）",
	} {
		if !hasTextContaining(snap, want) {
			t.Errorf("optimize tab is missing %q", want)
		}
	}
	for _, old := range []string{"当前：", "建议："} {
		if hasTextContaining(snap, old) {
			t.Errorf("optimize tab still renders the old %q rows", old)
		}
	}
	for _, l := range snap.Labels {
		if l.Value == "ok" || l.Value == "different" || l.Value == "info" {
			t.Errorf("raw status %q still rendered", l.Value)
		}
	}
	// The read-only row has no recommendation arrow.
	if hasTextContaining(snap, "→ 1000000") || hasTextContaining(snap, "→ 1.0M") {
		t.Error("read-only row should not show a recommendation")
	}
	// 优化 Tab 没有完成按钮；常规 Tab 才有。
	if _, ok := hitByLabel(snap, "完成"); ok {
		t.Error("optimize tab still renders 完成")
	}
	clickRole(t, d, gfx.RoleTab, "常规")
	if _, ok := hitByLabel(d.Snapshot(), "完成"); !ok {
		t.Error("常规 tab lost 完成")
	}
}

// TestSettingsOptimizeApplyDisabledWithoutSelection: the apply button reads
// 应用选中项 (no count) and is disabled when nothing is checked.
func TestSettingsOptimizeApplyDisabledWithoutSelection(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	f.CostFn = func(context.Context) (api.CostResponse, error) {
		return api.CostResponse{OK: true, Items: []api.CostConfigItem{
			{Key: "k", Label: "只读项", Current: json.RawMessage(`1`), Status: "info"},
		}}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "设置")
	clickRole(t, d, gfx.RoleTab, "优化")
	hit, ok := hitByLabel(d.Snapshot(), "应用选中项")
	if !ok {
		t.Fatal("no 应用选中项 button")
	}
	if !hit.Disabled {
		t.Error("应用选中项 should be disabled with no selection")
	}
	if hasTextContaining(d.Snapshot(), "应用选中项（0）") {
		t.Error("empty selection should not show a count")
	}
}

func TestOpenSettingsTabOptimizeFromComposer(t *testing.T) {
	m, f := newTestModel(t)
	defaultSettingsFake(f)
	m.openSettingsTab("optimize")
	if !m.settingsOpen || m.settingsTab != settingsTabOptimize {
		t.Fatalf("openSettingsTab(optimize) → open=%v tab=%q", m.settingsOpen, m.settingsTab)
	}
	m.openSettingsTab("general")
	if m.settingsTab != settingsTabGeneral {
		t.Fatalf("openSettingsTab(general) → tab=%q", m.settingsTab)
	}
}

// ----------------------------------------------------------- approval cards

func commandApproval(id string, cmd string) api.PendingRequest {
	params := map[string]any{"command": []string{"sh", "-c", cmd}, "cwd": "/work", "reason": "清理临时文件"}
	raw, _ := json.Marshal(params)
	return api.PendingRequest{ID: json.RawMessage(id), ThreadID: "t-1", Method: "item/commandExecution/requestApproval", Params: raw}
}

func TestApprovalCardCommandDecision(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	m.S.AddPending(commandApproval(`7`, "rm -rf /tmp/x"))
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	for _, want := range []string{"需要批准：执行命令", "sh -c rm -rf /tmp/x", "清理临时文件"} {
		if !hasText(snap, want) {
			t.Errorf("approval card is missing %q", want)
		}
	}
	if !hasTextContaining(snap, "递归删除") {
		t.Error("high-risk command is not marked")
	}
	for _, want := range []string{"允许一次", "本会话都允许", "拒绝", "取消本回合"} {
		if !hasHit(snap, want) {
			t.Errorf("approval card is missing button %q", want)
		}
	}

	clickHit(t, d, "允许一次")
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Respond calls = %d, want 1", len(f.RespondCalls))
	}
	if got := f.RespondCalls[0].Result.(map[string]any)["decision"]; got != "accept" {
		t.Fatalf("decision = %v, want accept", got)
	}
	if len(m.S.Pending) != 0 {
		t.Fatal("approved request is still pending")
	}
}

func TestApprovalCardSessionAndCancel(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	m.S.AddPending(commandApproval(`8`, "ls"))
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "本会话都允许")
	if len(f.RespondCalls) != 1 || f.RespondCalls[0].Result.(map[string]any)["decision"] != "acceptForSession" {
		t.Fatalf("Respond calls = %+v, want acceptForSession", f.RespondCalls)
	}

	m.S.AddPending(commandApproval(`9`, "ls"))
	d.Paint()
	clickHit(t, d, "取消本回合")
	if len(f.RespondCalls) != 2 || f.RespondCalls[1].Result.(map[string]any)["decision"] != "cancel" {
		t.Fatalf("Respond calls = %+v, want cancel", f.RespondCalls)
	}
}

func TestApprovalEscapeDeniesFirst(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	m.S.AddPending(commandApproval(`11`, "ls"))
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	// Move the keyboard focus into the card (the first 允许一次 button).
	for i := 0; i < 40 && focusLabel(d.Snapshot()) != "允许一次"; i++ {
		if err := d.Key(gfx.KeyTab, 0); err != nil {
			t.Fatal(err)
		}
	}
	if got := focusLabel(d.Snapshot()); got != "允许一次" {
		t.Fatalf("focus never reached the approval card (focused %q)", got)
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Escape sent %d responses, want 1", len(f.RespondCalls))
	}
	if got := f.RespondCalls[0].Result.(map[string]any)["decision"]; got != "decline" {
		t.Fatalf("Escape decision = %v, want decline", got)
	}
	if len(m.S.Pending) != 0 {
		t.Fatal("Escape left the request pending")
	}
}

func TestApprovalCardOtherThreadAndPermissions(t *testing.T) {
	m, f := newTestModel(t)
	m.S.CurrentID = "t-current"
	m.S.Threads = []app.ThreadRow{{ID: "t-2", Name: "另一个会话"}}
	d := openDriver(t, m)

	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`21`), ThreadID: "t-2", Method: "item/permissions/requestApproval",
		Params: json.RawMessage(`{"reason":"需要读写 ~/notes","permissions":{"fileSystem":{"write":["/notes"]}}}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "另一个会话") {
		t.Error("a request from another thread is not tagged with its thread")
	}
	if !hasText(snap, "请求额外权限") {
		t.Error("permissions card title is missing")
	}
	clickHit(t, d, "本会话允许")
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Respond calls = %d, want 1", len(f.RespondCalls))
	}
	res := f.RespondCalls[0].Result.(map[string]any)
	if res["scope"] != "session" {
		t.Fatalf("scope = %v, want session", res["scope"])
	}
}

func TestApprovalCardUserInputSubmit(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`31`), ThreadID: "t-1", Method: "item/tool/requestUserInput",
		Params: json.RawMessage(`{"questions":[{"id":"q1","header":"部署环境","question":"部署到哪个环境？","options":[{"label":"staging","description":"预发"},{"label":"prod","description":"生产"}]}]}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "部署到哪个环境？") {
		t.Fatal("user input question is not shown")
	}
	clickHit(t, d, "staging")
	clickHit(t, d, "提交")
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Respond calls = %d, want 1", len(f.RespondCalls))
	}
	result := f.RespondCalls[0].Result.(map[string]any)
	answers := result["answers"].(map[string]any)
	q := answers["q1"].(map[string]any)
	if !reflect.DeepEqual(q["answers"], []string{"staging"}) {
		t.Fatalf("answers = %v, want [staging]", q["answers"])
	}
}

func TestApprovalCardUserInputSkip(t *testing.T) {
	m, f := newTestModel(t)
	d := openDriver(t, m)

	m.S.AddPending(api.PendingRequest{
		ID: json.RawMessage(`32`), ThreadID: "t-1", Method: "item/tool/requestUserInput",
		Params: json.RawMessage(`{"questions":[{"id":"q1","question":"选一个"}]}`),
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "跳过")
	if len(f.RespondCalls) != 1 {
		t.Fatalf("Respond calls = %d, want 1", len(f.RespondCalls))
	}
	if _, ok := f.RespondCalls[0].Result.(map[string]any)["answers"]; !ok {
		t.Fatalf("skip result = %v, want an empty answers map", f.RespondCalls[0].Result)
	}
}

// --------------------------------------------------------------- search bar

func searchModel(t *testing.T) (*Model, *apptest.Fake, *vapp.Driver) {
	t.Helper()
	m, f := newTestModel(t)
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1"}
	f.SearchFn = func(context.Context, string, string, int) (api.ThreadSearchResponse, error) {
		return api.ThreadSearchResponse{OK: true, Available: true, Matches: []api.ThreadSearchHit{
			{TurnID: "turn-1", ItemID: "item-1", Role: "assistant", Snippet: "…hello world…"},
		}}, nil
	}
	return m, f, openDriver(t, m)
}

func TestSearchBarShowsHitsAndJumps(t *testing.T) {
	m, _, d := searchModel(t)

	if _, err := d.ShortcutChord(vui.Primary, 'f'); err != nil {
		t.Fatal(err)
	}
	if !m.searchOpen {
		t.Fatal("Cmd+F did not open the search bar")
	}
	clickHit(t, d, "会话内搜索")
	if err := d.Type("hello"); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "1 条") {
		t.Errorf("search hit count is missing: %v", snap.Labels)
	}
	if !hasText(snap, "…hello world…") {
		t.Errorf("search snippet is missing: %v", snap.Labels)
	}
	clickHit(t, d, "…hello world…")
	target := m.S.Search.Target
	if target == nil || target.TurnID != "turn-1" || target.ItemID != "item-1" || !target.Highlight {
		t.Fatalf("search jump target = %+v, want turn-1/item-1", target)
	}

	clickHit(t, d, "关闭搜索")
	if m.searchOpen || m.S.Search.Query != "" || m.S.Search.Hits != nil {
		t.Fatal("closing search must reset the query and hits")
	}
}

func TestSearchJumpPagesEarlierTurns(t *testing.T) {
	m, f, d := searchModel(t)
	// The target turn is older than the loaded window.
	m.S.Current = &app.Conversation{ThreadID: "t1", HasEarlier: true, Cursor: "c1"}
	f.RPCFn = func(context.Context, string, any, int) (json.RawMessage, error) {
		return json.RawMessage(`{"data":[{"id":"turn-1","status":"completed","items":[{"id":"item-1","type":"agentMessage","text":"hello world"}]}],"nextCursor":null}`), nil
	}
	d.Paint()

	m.toggleSearch()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "会话内搜索")
	if err := d.Type("hello"); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "…hello world…")
	if m.S.Search.Target == nil {
		t.Fatal("jump target was not set")
	}
	if !m.S.ItemLoaded(*m.S.Search.Target) {
		t.Fatalf("jump did not page earlier turns: turns=%d", len(m.S.Current.Turns))
	}
}

func TestSearchUnavailableAndEmpty(t *testing.T) {
	m, f := newTestModel(t)
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1"}
	f.SearchFn = func(context.Context, string, string, int) (api.ThreadSearchResponse, error) {
		return api.ThreadSearchResponse{OK: true, Available: false}, nil
	}
	d := openDriver(t, m)
	m.toggleSearch()
	d.Paint()
	clickHit(t, d, "会话内搜索")
	if err := d.Type("hello"); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "该会话暂不支持全文搜索") {
		t.Errorf("unavailable search is not explained: %v", d.Snapshot().Labels)
	}

	f.SearchFn = func(context.Context, string, string, int) (api.ThreadSearchResponse, error) {
		return api.ThreadSearchResponse{OK: true, Available: true}, nil
	}
	if err := d.Type("!"); err != nil {
		t.Fatal(err)
	}
	if !hasText(d.Snapshot(), "没有匹配") {
		t.Errorf("empty search result is not explained: %v", d.Snapshot().Labels)
	}
}

// ------------------------------------------------------------ command palette

func TestPaletteFiltersAndOpensThread(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Threads = []app.ThreadRow{
		{ID: "t1", Name: "桌面重构", Cwd: "/work/a"},
		{ID: "t2", Name: "别的会话", Cwd: "/work/b"},
	}
	f.RPCFn = func(context.Context, string, any, int) (json.RawMessage, error) {
		return json.RawMessage(`{"data":[]}`), nil
	}
	d := openDriver(t, m)

	if _, err := d.ShortcutChord(vui.Primary, 'k'); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "快速切换会话") {
		t.Fatal("palette query placeholder is missing")
	}
	if !hasText(snap, "桌面重构") || !hasText(snap, "别的会话") {
		t.Fatalf("palette does not list both threads: %v", snap.Labels)
	}

	// Type into the palette query: only the matching thread stays.
	clickHit(t, d, "切换会话")
	if err := d.Type("桌面"); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	if !hasText(snap, "桌面重构") {
		t.Fatalf("filtered palette lost the matching thread: %v", snap.Labels)
	}
	if hasHit(snap, "别的会话") {
		t.Fatalf("filtered palette still shows a non-matching thread: %v", snap.Labels)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if m.S.CurrentID != "t1" {
		t.Fatalf("Enter opened %q, want t1", m.S.CurrentID)
	}
	if m.paletteOpen {
		t.Fatal("palette stayed open after choosing")
	}
}

// The quick switch is a bare overlay (no dialog chrome) like the Web's
// #quick-switch: a press on the dimmed area closes it without switching.
func TestPaletteBackdropClickCloses(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Threads = []app.ThreadRow{{ID: "t1", Name: "桌面重构", Cwd: "/work/a"}}
	d := openDriver(t, m)

	if _, err := d.ShortcutChord(vui.Primary, 'k'); err != nil {
		t.Fatal(err)
	}
	if !m.paletteOpen {
		t.Fatal("Cmd+K did not open the palette")
	}
	// The panel is 620px wide centred at the top; (40, 400) is the backdrop.
	if err := d.Click(40, 400); err != nil {
		t.Fatal(err)
	}
	if m.paletteOpen {
		t.Fatal("clicking the backdrop did not close the palette")
	}
	if m.S.CurrentID != "" {
		t.Fatalf("backdrop click switched to %q", m.S.CurrentID)
	}
}

// --------------------------------------------------------------- diagnostics

func TestDiagModalShowsNumbers(t *testing.T) {
	m, f := newTestModel(t)
	rss := int64(45 << 20)
	f.DiagFn = func(context.Context) (api.DiagResponse, error) {
		return api.DiagResponse{
			OK: true, CdxRssBytes: 123 << 20, AppServer: api.DiagAppServer{PID: 99, RSSBytes: &rss},
			Goroutines: 42, UptimeMs: 3661000, Threads: 7,
		}, nil
	}
	m.S.Threads = []app.ThreadRow{{ID: "a"}, {ID: "b"}}
	m.S.AddPending(commandApproval(`1`, "ls"))
	d := openDriver(t, m)

	// 诊断 moved out of the top bar to the menu bar command; the modal still
	// reports the runtime numbers when opened.
	if hasHit(d.Snapshot(), "诊断") {
		t.Fatal("the top bar should not carry a 诊断 button")
	}
	m.openDiag()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.diagOpen {
		t.Fatal("openDiag did not open the diagnostic modal")
	}
	snap := d.Snapshot()
	for _, want := range []string{
		"123.0 MB", "99", "45.0 MB", "42", "1 小时 1 分", "7", "本地",
	} {
		if !hasTextContaining(snap, want) {
			t.Errorf("diagnostics is missing %q: %v", want, snap.Labels)
		}
	}
}

func TestFormatDiagValues(t *testing.T) {
	if got := formatBytes(123 << 20); got != "123.0 MB" {
		t.Errorf("formatBytes = %q", got)
	}
	if got := formatBytes(1536); got != "1.5 KB" {
		t.Errorf("formatBytes(1536) = %q", got)
	}
	if got := formatUptime(42_000); got != "42 秒" {
		t.Errorf("formatUptime(42s) = %q", got)
	}
	if got := formatUptime(200_000); got != "3 分 20 秒" {
		t.Errorf("formatUptime(3m20s) = %q", got)
	}
	if got := formatUptime(3_661_000); got != "1 小时 1 分" {
		t.Errorf("formatUptime(1h1m) = %q", got)
	}
}

// ------------------------------------------------------------- image preview

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImagePreviewOpensAndCloses(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	if err := m.openImagePreview("shot.png", tinyPNG(t)); err != nil {
		t.Fatalf("openImagePreview: %v", err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.viewer.preview.IsOpen() {
		t.Fatal("image preview did not open")
	}
	if !hasText(d.Snapshot(), "shot.png") {
		t.Errorf("image preview title is missing: %v", d.Snapshot().Labels)
	}
	if m.viewer.bitmap.Width != 3 || m.viewer.bitmap.Height != 2 {
		t.Fatalf("bitmap = %dx%d, want 3x2", m.viewer.bitmap.Width, m.viewer.bitmap.Height)
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if m.viewer.preview.IsOpen() {
		t.Fatal("Escape did not close the image preview")
	}
}

func TestImagePreviewRejectsGarbage(t *testing.T) {
	m, _ := newTestModel(t)
	if err := m.openImagePreview("bad.bin", []byte("not an image")); err == nil {
		t.Fatal("garbage bytes should not open a preview")
	}
	if m.viewer.preview.IsOpen() {
		t.Fatal("the preview opened for an undecodable image")
	}
}

func TestBitmapFromImageIsPremultipliedBGRA(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	img.Set(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 128})
	bmp := bitmapFromImage(img)
	if bmp.Width != 2 || bmp.Height != 1 || bmp.Stride != 8 {
		t.Fatalf("bitmap = %dx%d stride %d, want 2x1 stride 8", bmp.Width, bmp.Height, bmp.Stride)
	}
	// Premultiplied (200*128/255≈100, 100*128/255≈50, 50*128/255≈25), BGRA order.
	want := []byte{25, 50, 100, 128}
	if !bytes.Equal(bmp.Pix[:4], want) {
		t.Fatalf("pixel = %v, want %v", bmp.Pix[:4], want)
	}
}

func TestFormatConfigValue(t *testing.T) {
	cases := map[string]string{
		`"medium"`: "medium",
		`999`:      "999",
		`2048`:     "2.0k",
		`10000`:    "10.0k",
		`1000000`:  "1.0M",
		`true`:     "true",
		``:         "未设置",
	}
	for raw, want := range cases {
		if got := formatConfigValue(json.RawMessage(raw), ""); !strings.Contains(got, want) {
			t.Errorf("formatConfigValue(%s) = %q, want %q", raw, got, want)
		}
	}
}
