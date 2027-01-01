package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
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

// sendFake answers thread/start and turn/start so Send can complete.
func sendFake(f *apptest.Fake) {
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			return json.RawMessage(`{"thread":{"id":"t1"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"u1"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
}

// testImagePNG builds a tiny valid PNG for clipboard and drop tests.
func testImagePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func hitByLabel(s vapp.Snapshot, label string) (gfx.Hit, bool) {
	for _, h := range s.Hits {
		if h.Label == label && !h.Container {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

func countToastContaining(m *Model, want string) int {
	n := 0
	for _, tt := range m.S.Toasts {
		if strings.Contains(tt.Message, want) {
			n++
		}
	}
	return n
}

// 普通 Enter 发送并清空输入框，运行中显示停止按钮，Cmd+. 触发停止。
func TestComposerEnterSendsAndPrimaryDotStops(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("hello"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	if got := f.RPCCount("turn/start"); got != 1 {
		t.Fatalf("turn/start calls = %d, want 1", got)
	}
	if m.draft != "" || m.draftField.Text() != "" || m.S.Draft() != "" {
		t.Fatalf("draft not cleared: mirror=%q field=%q state=%q", m.draft, m.draftField.Text(), m.S.Draft())
	}
	if m.S.Current == nil || !m.S.Current.Running {
		t.Fatalf("conversation is not running: %+v", m.S.Current)
	}
	if !hasHit(d.Snapshot(), "停止") {
		t.Fatal("运行中空输入应显示「停止」按钮")
	}

	if _, err := d.ShortcutChord(vui.Primary, '.'); err != nil {
		t.Fatal(err)
	}
	if got := f.RPCCount("turn/interrupt"); got != 1 {
		t.Fatalf("turn/interrupt calls = %d, want 1", got)
	}
}

func TestComposerDefaultInputHasTwoLines(t *testing.T) {
	m, _ := newTestModel(t)
	d := openDriver(t, m)

	checkHeight := func(stage string) {
		t.Helper()
		hit, ok := hitByLabel(d.Snapshot(), "消息")
		if !ok {
			t.Fatalf("%s: 找不到输入框「消息」", stage)
		}
		want := float32(2*23.2 + 14)
		if hit.Bounds.Height < want {
			t.Fatalf("%s: input height = %.1f, want at least %.1f for two lines", stage, hit.Bounds.Height, want)
		}
	}

	checkHeight("empty")
	clickHit(t, d, "消息")
	if err := d.Type("one line"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	checkHeight("one line draft")
}

// Shift+Enter 换行，Cmd/Ctrl+Enter 发送。
func TestComposerShiftEnterNewlineAndPrimaryEnterSends(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("line1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if err := d.Type("line2"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := m.draftField.Text(); got != "line1\nline2" {
		t.Fatalf("Shift+Enter draft = %q, want line1\\nline2", got)
	}
	if got := f.RPCCount("turn/start"); got != 0 {
		t.Fatalf("Shift+Enter 不应发送，turn/start calls = %d", got)
	}

	if err := d.Key(gfx.KeyEnter, vui.Primary); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := f.RPCCount("turn/start"); got != 1 {
		t.Fatalf("Primary+Enter 应发送，turn/start calls = %d", got)
	}
}

// 运行中 Enter 入队，队列显示并可移除。
func TestComposerEnterQueuesWhileRunning(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	m.S.CurrentID = "t-1"
	m.S.Current = &app.Conversation{ThreadID: "t-1", Running: true, TurnID: "u1"}
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("next"); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	if got := f.RPCCount("turn/start"); got != 0 {
		t.Fatalf("运行中入队不应调用 turn/start: %d", got)
	}
	if len(m.S.Current.Queue) != 1 || m.S.Current.Queue[0].Text != "next" {
		t.Fatalf("queue = %+v", m.S.Current.Queue)
	}
	if m.draftField.Text() != "" || m.S.Draft() != "" {
		t.Fatalf("入队后 draft 未清空: field=%q state=%q", m.draftField.Text(), m.S.Draft())
	}
	if countToastContaining(m, "已加入队列") != 1 {
		t.Fatalf("toasts = %+v", m.S.Toasts)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "排队 1") || !hasTextContaining(snap, "next") {
		t.Fatalf("队列行未显示: labels=%v", labelValues(snap))
	}
	clickHit(t, d, "✕")
	if len(m.S.Current.Queue) != 0 {
		t.Fatalf("点击 ✕ 后 queue = %+v", m.S.Current.Queue)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasTextContaining(d.Snapshot(), "排队 1") {
		t.Fatal("移除后队列行仍显示")
	}
}

func labelValues(s vapp.Snapshot) []string {
	out := make([]string, 0, len(s.Labels))
	for _, l := range s.Labels {
		out = append(out, l.Value)
	}
	return out
}

// 队列条目可插队到当前回合。
func TestComposerQueueSteer(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	m.S.CurrentID = "t-1"
	m.S.Current = &app.Conversation{
		ThreadID: "t-1", Running: true, TurnID: "u1",
		Queue: []app.QueuedMessage{{Text: "插队消息"}},
	}
	d := openDriver(t, m)
	if !hasHit(d.Snapshot(), "插队") {
		t.Fatal("运行中回合的队列条目应可插队")
	}
	clickHit(t, d, "插队")
	if got := f.RPCCount("turn/steer"); got != 1 {
		t.Fatalf("turn/steer calls = %d, want 1", got)
	}
	if len(m.S.Current.Queue) != 0 {
		t.Fatalf("插队后 queue = %+v", m.S.Current.Queue)
	}
}

// 输入 @ma 弹出文件补全，↓ 选择第二项，Enter 插入 @Makefile。
func TestComposerFileCompletionInsert(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	f.FilesFn = func(_ context.Context, cwd, query string) (api.FilesResponse, error) {
		return api.FilesResponse{OK: true, CWD: cwd, Files: []string{"main.go", "Makefile"}}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	if err := d.Type("see @ma"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Completion.Open || len(m.S.Completion.Items) != 2 {
		t.Fatalf("completion = %+v", m.S.Completion)
	}
	snap := d.Snapshot()
	if !hasHit(snap, "main.go") || !hasHit(snap, "Makefile") {
		t.Fatalf("文件补全未显示: %v", labelValues(snap))
	}
	if err := d.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := m.draftField.Text(); got != "see @Makefile " {
		t.Fatalf("补全后 draft = %q, want %q", got, "see @Makefile ")
	}
	if m.S.Completion.Open {
		t.Fatalf("补全未关闭: %+v", m.S.Completion)
	}
	if got := f.RPCCount("turn/start"); got != 0 {
		t.Fatalf("接受补全不应发送: turn/start calls = %d", got)
	}
}

// / 触发技能补全；发送时 /review 转成 $review 并带显式 skill 输入项。
func TestComposerSkillCompletionAndSendConversion(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	f.SkillsFn = func(_ context.Context, cwd string) (api.SkillsResponse, error) {
		return api.SkillsResponse{OK: true, CWD: cwd, Skills: []api.Skill{{
			Name: "review", Path: "/skills/review/SKILL.md", ShortDescription: "代码审查",
		}}}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	if err := d.Type("/re"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.S.Completion.Open || len(m.S.Completion.Items) != 1 {
		t.Fatalf("completion = %+v", m.S.Completion)
	}
	if !hasTextContaining(d.Snapshot(), "/review") {
		t.Fatalf("技能补全未显示: %v", labelValues(d.Snapshot()))
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := m.draftField.Text(); got != "/review " {
		t.Fatalf("接受技能补全后 draft = %q", got)
	}
	if m.S.Completion.Open {
		t.Fatalf("补全未关闭: %+v", m.S.Completion)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	call, ok := f.LastRPC("turn/start")
	if !ok {
		t.Fatal("没有调用 turn/start")
	}
	raw, err := json.Marshal(call.Params)
	if err != nil {
		t.Fatal(err)
	}
	body := string(raw)
	for _, want := range []string{"$review", `"type":"skill"`, `"name":"review"`, `/skills/review/SKILL.md`} {
		if !strings.Contains(body, want) {
			t.Errorf("turn/start params missing %q: %s", want, body)
		}
	}
}

// /cost 不发送消息，直接打开设置「优化」Tab。
func TestComposerCostCommandOpensOptimizeTab(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	defaultSettingsFake(f)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	if err := d.Type("/cost"); err != nil {
		t.Fatal(err)
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.settingsOpen || m.settingsTab != settingsTabOptimize {
		t.Fatalf("open=%v tab=%q, want settings optimize", m.settingsOpen, m.settingsTab)
	}
	if m.S.Draft() != "" || m.draftField.Text() != "" {
		t.Fatalf("draft 未清空: state=%q field=%q", m.S.Draft(), m.draftField.Text())
	}
	if got := f.RPCCount("turn/start"); got != 0 {
		t.Fatalf("/cost 不应发送: turn/start calls = %d", got)
	}
}

// 同一张图片粘贴两次只提示一次「相同图片已在附件中」。
func TestComposerPasteDuplicateImageToastsOnce(t *testing.T) {
	m, f := newTestModel(t)
	png := testImagePNG(t)
	f.UploadFn = func(_ context.Context, name string, data []byte) (app.UploadResponse, error) {
		return app.UploadResponse{OK: true, Path: "/uploads/a.png"}, nil
	}
	d := openDriver(t, m)
	clickHit(t, d, "消息")

	for i := 0; i < 2; i++ {
		if err := d.SetClipboardImage(png); err != nil {
			t.Fatalf("SetClipboardImage: %v", err)
		}
		if _, err := d.ShortcutChord(vui.Primary, 'v'); err != nil {
			t.Fatalf("paste %d: %v", i, err)
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	imgs := m.S.DraftImages()
	if len(imgs) != 1 || imgs[0] != "/uploads/a.png" {
		t.Fatalf("DraftImages = %v", imgs)
	}
	if got := countToastContaining(m, "相同图片已在附件中"); got != 1 {
		t.Fatalf("重复提示 = %d 次, want 1; toasts=%+v", got, m.S.Toasts)
	}
	if !hasTextContaining(d.Snapshot(), "图片 clipboard.png") {
		t.Fatalf("附件卡片未显示: %v", labelValues(d.Snapshot()))
	}

	// 附件卡片可移除。
	clickHit(t, d, "✕")
	if len(m.S.DraftImages()) != 0 {
		t.Fatalf("移除后 DraftImages = %v", m.S.DraftImages())
	}
}

// 切换完全权限必须先在确认弹窗里勾选；生效后只有危险色权限选择器，没有红条。
func TestComposerFullAccessNeedsAckAndUsesDangerPicker(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Permission = "workspace-write"
	d := openDriver(t, m)

	clickHit(t, d, "工作区内修改")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "完全权限")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.composer.riskOpen {
		t.Fatal("选择完全权限后应打开确认弹窗")
	}
	if m.S.Permission != "workspace-write" {
		t.Fatalf("确认前权限已改变: %q", m.S.Permission)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "确认启用完全权限？") ||
		!hasTextWrapped(snap, "启用完全权限后，智能体将不受工作区限制：可以读写任意文件、访问网络，并在不再询问的情况下执行命令。仅建议在你信任当前任务时使用。") {
		t.Fatalf("确认弹窗文案缺失: %v", labelValues(snap))
	}
	hit, ok := hitByLabel(snap, "启用完全权限")
	if !ok {
		t.Fatal("弹窗缺少「启用完全权限」按钮")
	}
	if !hit.Disabled {
		t.Fatal("未勾选时「启用完全权限」应禁用")
	}
	b := hit.Bounds
	if err := d.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if m.S.Permission != "workspace-write" {
		t.Fatalf("未勾选点击应不生效: %q", m.S.Permission)
	}

	clickHit(t, d, "我已了解风险，并愿意继续")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.composer.riskAck {
		t.Fatal("勾选没有记录")
	}
	clickHit(t, d, "启用完全权限")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Permission != "full-access" {
		t.Fatalf("权限 = %q, want full-access", m.S.Permission)
	}
	if m.composer.riskOpen {
		t.Fatal("确认后弹窗应关闭")
	}
	snap = d.Snapshot()
	if hasTextContaining(snap, "完全权限已开启") || hasHit(snap, "退出完全权限") {
		t.Fatalf("full-access strip must not render: %v", labelValues(snap))
	}
	hit, ok = hitByLabel(snap, "完全权限")
	if !ok {
		t.Fatalf("找不到完全权限触发器: %v", labelValues(snap))
	}
	assertPaintedRGB(t, snap, triggerIconClip(hit), gfx.RGB24(0xdc2626)) // 菜单同款 danger 红（浅色主题）

	clickHit(t, d, "完全权限")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "工作区内修改")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Permission != "workspace-write" {
		t.Fatalf("退出完全权限后 = %q", m.S.Permission)
	}
	if hasTextContaining(d.Snapshot(), "完全权限已开启") {
		t.Fatal("退出后红条仍显示")
	}
}

// 新会话开始前可以切换分支；会话开始后分支只读显示。
func TestComposerBranchPickerOnlyBeforeSessionStarts(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work"
	f.GitBranchFn = func(_ context.Context, cwd string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{
			OK: true, Repo: true, CWD: cwd, Branch: "main",
			Branches: []api.GitBranch{{Name: "main", Current: true}, {Name: "dev"}},
		}, nil
	}
	f.GitCheckFn = func(_ context.Context, cwd, branch string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{
			OK: true, Repo: true, CWD: cwd, Branch: branch,
			Branches: []api.GitBranch{{Name: "main"}, {Name: branch, Current: true}},
		}, nil
	}
	d := openDriver(t, m)
	if !hasHit(d.Snapshot(), "main") {
		t.Fatalf("分支下拉未显示: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "main")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "dev")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(f.GitCheckCalls) != 1 || f.GitCheckCalls[0] != "dev" {
		t.Fatalf("GitCheckout calls = %v, want [dev]", f.GitCheckCalls)
	}
	if got := countToastContaining(m, "已切换到分支 dev"); got != 1 {
		t.Fatalf("toasts = %+v", m.S.Toasts)
	}
	if !hasHit(d.Snapshot(), "dev") {
		t.Fatalf("切换后分支下拉 = %v", labelValues(d.Snapshot()))
	}

	m.S.CurrentID = "t-1"
	m.S.Current = &app.Conversation{ThreadID: "t-1", Cwd: "/work"}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if hasHit(snap, "dev") {
		t.Fatal("会话开始后分支不应可点")
	}
	if !hasTextContaining(snap, "dev") {
		t.Fatalf("会话开始后仍应只读显示分支: %v", labelValues(snap))
	}
}

// 新会话前工作区可选；隐藏与不存在的目录被过滤。
func TestComposerWorkspacePickerFiltersChoices(t *testing.T) {
	m, f := newTestModel(t)
	m.S.WorkDir = "/work/w1"
	m.S.Workspaces = []api.WorkspaceView{
		{Path: "/work/w1", Exists: true},
		{Path: "/work/w2", Exists: true},
		{Path: "/work/hidden", Exists: true},
		{Path: "/work/gone", Exists: false},
	}
	m.S.Hidden = []string{"/work/hidden"}
	f.GitBranchFn = func(_ context.Context, cwd string) (api.GitBranchesResponse, error) {
		return api.GitBranchesResponse{OK: true, Repo: false, CWD: cwd}, nil
	}
	d := openDriver(t, m)
	if !hasHit(d.Snapshot(), "w1") {
		t.Fatalf("工作区下拉未显示: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "w1")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasHit(snap, "w2") {
		t.Fatalf("可选工作区 w2 未显示: %v", labelValues(snap))
	}
	if hasHit(snap, "hidden") || hasHit(snap, "gone") {
		t.Fatal("隐藏或不存在的工作区不应出现")
	}
	if !hasTextContaining(snap, "/work/w1") || !hasTextContaining(snap, "/work/w2") {
		t.Fatalf("workspace picker is missing full-path descriptions: %v", labelValues(snap))
	}
	for _, action := range []string{"置顶工作区", "取消置顶", "复制工作区路径", "在文件管理器显示", "移出工作区", "添加工作区…"} {
		if hasHit(snap, action) {
			t.Fatalf("workspace picker still contains management action %q", action)
		}
	}
	clickHit(t, d, "w2")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.WorkDir != "/work/w2" {
		t.Fatalf("WorkDir = %q, want /work/w2", m.S.WorkDir)
	}
}

// 拖入图片作为附件，非图片忽略。
func TestComposerDropImages(t *testing.T) {
	m, f := newTestModel(t)
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(pngPath, testImagePNG(t), 0o644); err != nil {
		t.Fatal(err)
	}
	txtPath := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(txtPath, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	var uploaded []string
	f.UploadFn = func(_ context.Context, name string, data []byte) (app.UploadResponse, error) {
		uploaded = append(uploaded, name)
		return app.UploadResponse{OK: true, Path: "/uploads/64e855f.png"}, nil
	}
	d := openDriver(t, m)
	hit, ok := hitByLabel(d.Snapshot(), "消息")
	if !ok {
		t.Fatal("找不到输入框「消息」")
	}
	x, y := hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2

	accepted, err := d.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: x, Y: y})
	if err != nil {
		t.Fatal(err)
	}
	if !accepted || !m.composer.drop.Over() {
		t.Fatalf("拖入悬停未接管: accepted=%v over=%v", accepted, m.composer.drop.Over())
	}
	accepted, err = d.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: []string{pngPath, txtPath}})
	if err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("拖入未被输入框接管")
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if len(uploaded) != 1 || uploaded[0] != "shot.png" {
		t.Fatalf("uploaded = %v, want [shot.png]", uploaded)
	}
	imgs := m.S.DraftImages()
	if len(imgs) != 1 || imgs[0] != "/uploads/64e855f.png" {
		t.Fatalf("DraftImages = %v", imgs)
	}
	if !hasTextContaining(d.Snapshot(), "图片 shot.png") {
		t.Fatalf("附件卡片应显示原始文件名: %v", labelValues(d.Snapshot()))
	}
}

// 用量胶囊可在候选间切换；轮次显示 n 轮 / n+ 轮。
func TestComposerUsageCapsuleAndTurns(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{ID: "a"}}, HasEarlier: true}
	m.S.Usage.Snapshot = &api.UsageSnapshot{
		Total:              api.TokenCounts{InputTokens: 2000, CachedInputTokens: 1000, TotalTokens: 2500},
		Last:               api.TokenCounts{InputTokens: 1000, CachedInputTokens: 500, OutputTokens: 100},
		ModelContextWindow: 10000,
	}
	if err := m.S.SetUsageCapsule("tok"); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	snap := d.Snapshot()
	if !hasHit(snap, "2.5k tok") {
		t.Fatalf("用量胶囊未显示: %v", labelValues(snap))
	}
	if !hasTextContaining(snap, "1+ 轮") {
		t.Fatalf("轮次显示缺失: %v", labelValues(snap))
	}
	clickHit(t, d, "2.5k tok")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "上下文 10.0%")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Usage.Pick != "ctx" {
		t.Fatalf("Pick = %q, want ctx", m.S.Usage.Pick)
	}
	if m.Local.UsageCapsule != "context" {
		t.Fatalf("Local.UsageCapsule = %q, want context", m.Local.UsageCapsule)
	}
	if !hasHit(d.Snapshot(), "10.0%") {
		t.Fatalf("切换后用量胶囊 = %v", labelValues(d.Snapshot()))
	}
}

// The old local 显示花费 switch is gone, so its independent cost row is gone
// even when an old config still carries the compatibility fields.
func TestComposerDoesNotRenderLegacyCostRow(t *testing.T) {
	m, _ := newTestModel(t)
	// The cost line lives in the branch bar above the composer, which needs a
	// workspace to show.
	m.S.WorkDir = "/work"
	m.S.Usage.ShowCost = true
	m.S.Usage.Cost = &app.CostSummary{Currency: "USD", Turn: 1.23456, Total: 10}
	d := openDriver(t, m)
	if hasTextContaining(d.Snapshot(), "本轮 $1.2346") {
		t.Fatalf("legacy cost row should not render: %v", labelValues(d.Snapshot()))
	}
}

// 模型与推理强度下拉可切换。
func TestComposerModelAndEffortPickers(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Boot = &api.Bootstrap{Models: []api.Model{
		{Value: "gpt-5", Label: "GPT-5", Description: "默认模型", DefaultEffort: "medium", Efforts: []string{"low", "medium", "high"}},
		{Value: "gpt-5-mini", Label: "GPT-5 Mini", Description: "更快", Efforts: []string{"low", "high"}},
	}}
	m.S.Model = "gpt-5"
	d := openDriver(t, m)
	snap := d.Snapshot()
	// 未挑选前，强度触发器显示模型的 defaultEffort（与 Web 的 buildEffortOptions 一致）。
	if !hasHit(snap, "GPT-5") || !hasHit(snap, "中") {
		t.Fatalf("模型/强度触发器缺失: %v", labelValues(snap))
	}
	clickHit(t, d, "GPT-5")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "provider 未确认")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "GPT-5 Mini")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Model != "gpt-5-mini" {
		t.Fatalf("Model = %q, want gpt-5-mini", m.S.Model)
	}
	if !hasHit(d.Snapshot(), "GPT-5 Mini") {
		t.Fatalf("模型触发器未更新: %v", labelValues(d.Snapshot()))
	}
	// 新模型没有 defaultEffort，触发器回到「默认」。
	clickHit(t, d, "默认")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "高")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Effort != "high" {
		t.Fatalf("Effort = %q, want high", m.S.Effort)
	}
	if !hasHit(d.Snapshot(), "高") {
		t.Fatalf("强度触发器未更新: %v", labelValues(d.Snapshot()))
	}
	// 显式选回「默认」：这次不再回落到模型默认值。
	clickHit(t, d, "高")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "默认")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if m.S.Effort != "" || !hasHit(d.Snapshot(), "默认") {
		t.Fatalf("Effort = %q, 触发器 = %v", m.S.Effort, labelValues(d.Snapshot()))
	}
}

// 回合结束后的 AutoSend 会在下一次绘制发出。
func TestComposerAutoSendAfterTurnCompletes(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1"}
	m.S.AutoSend = &app.QueuedMessage{Text: "自动发送"}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := f.RPCCount("turn/start"); got != 1 {
		t.Fatalf("AutoSend turn/start calls = %d, want 1", got)
	}
	if m.S.AutoSend != nil {
		t.Fatalf("AutoSend 未清空: %+v", m.S.AutoSend)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := f.RPCCount("turn/start"); got != 1 {
		t.Fatalf("再次绘制不应重发: turn/start calls = %d", got)
	}
}

// pairPickerBoot 是 A/B 两个 provider 的目录：shared 同名不合并。
func pairPickerBoot() *api.Bootstrap {
	return &api.Bootstrap{Models: []api.Model{
		{Value: "shared", Label: "Shared", Provider: "A", ProviderLabel: "服务商甲"},
		{Value: "only-a", Label: "Only A", Provider: "A", ProviderLabel: "服务商甲"},
		{Value: "shared", Label: "Shared", Provider: "B", ProviderLabel: "服务商乙"},
		{Value: "only-b", Label: "Only B", Provider: "B", ProviderLabel: "服务商乙"},
	}}
}

// switchPickerModel 准备已有历史、provider 确认为 A 的线程，用户显式选了
// (B, shared)；Fake 按 resume→turn 应答并记录全部 RPC。
func switchPickerModel(t *testing.T) (*Model, *apptest.Fake) {
	t.Helper()
	m, f := newTestModel(t)
	m.S.Boot = pairPickerBoot()
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1", ModelProvider: "A", Turns: []app.Turn{{ID: "turn1"}}}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Cwd: "/work"}}
	m.S.WorkDir = "/work"
	m.S.SetModelChoice(api.ModelSelection{Provider: "B", Model: "shared"})
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"},"model":"old-model","modelProvider":"B"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"u2"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	return m, f
}

func checkedHits(s vapp.Snapshot, label string) int {
	n := 0
	for _, h := range s.Hits {
		if h.Label == label && !h.Container && h.Checked {
			n++
		}
	}
	return n
}

func rpcMethods(f *apptest.Fake) []string {
	f.Mu.Lock()
	defer f.Mu.Unlock()
	var out []string
	for _, c := range f.RPCCalls {
		out = append(out, c.Method)
	}
	return out
}

// 一级菜单只列 provider，展开后二级菜单列出该 provider 的模型；同名模型
// 保留两项，只勾当前对，点击模型只改待发送选择，不发任何 RPC。
func TestModelPickerUsesProviderSubmenusAndCarriesProviderLabels(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Boot = pairPickerBoot()
	m.S.Model = "shared"
	m.S.ModelProvider = "A"
	d := openDriver(t, m)

	clickHit(t, d, "服务商甲 · Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	for _, want := range []string{"服务商甲", "服务商乙"} {
		if !hasHit(snap, want) {
			t.Fatalf("一级菜单缺少 provider %q: %v", want, labelValues(snap))
		}
	}
	for _, hidden := range []string{"Only A", "Only B"} {
		if hasHit(snap, hidden) {
			t.Fatalf("一级菜单不应平铺模型 %q: %v", hidden, labelValues(snap))
		}
	}

	clickHit(t, d, "服务商甲")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	for _, want := range []string{"Shared", "Only A"} {
		if !hasHit(snap, want) {
			t.Fatalf("二级菜单缺少服务商甲的模型 %q: %v", want, labelValues(snap))
		}
	}
	if hasHit(snap, "Only B") {
		t.Fatalf("服务商甲的二级菜单混入另一个 provider: %v", labelValues(snap))
	}
	if n := checkedHits(snap, "Shared"); n != 1 {
		t.Fatalf("当前对 (A, shared) 勾选数 = %d, want 1", n)
	}

	clickHit(t, d, "服务商乙")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	for _, want := range []string{"Shared", "Only B"} {
		if !hasHit(snap, want) {
			t.Fatalf("二级菜单缺少服务商乙的模型 %q: %v", want, labelValues(snap))
		}
	}
	if hasHit(snap, "Only A") {
		t.Fatalf("服务商乙的二级菜单混入另一个 provider: %v", labelValues(snap))
	}
	if n := checkedHits(snap, "Shared"); n != 0 {
		t.Fatalf("非当前对 (B, shared) 不应勾选: %d", n)
	}

	clickHit(t, d, "Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if choice := m.S.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
		t.Fatalf("选择 = %+v, want (\"\", B, shared)", choice)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("点击菜单不应发 RPC: %v", calls)
	}
	if hasTextWrapped(d.Snapshot(), "上下文将发送给") {
		t.Fatal("仅选择模型不应弹确认")
	}
	if !hasHit(d.Snapshot(), "服务商乙 · Shared") {
		t.Fatalf("触发器未显示新选择: %v", labelValues(d.Snapshot()))
	}
}

// 键盘同样可以进入 provider 子菜单并选择其中的模型。
func TestModelPickerUsesKeyboardModelSubmenu(t *testing.T) {
	m, _ := newTestModel(t)
	m.S.Boot = pairPickerBoot()
	m.S.Model = "shared"
	m.S.ModelProvider = "A"
	d := openDriver(t, m)

	clickHit(t, d, "服务商甲 · Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasHit(d.Snapshot(), "Only A") {
		t.Fatalf("一级菜单不应预先展开模型: %v", labelValues(d.Snapshot()))
	}
	for _, key := range []gfx.Key{gfx.KeyDown, gfx.KeyRight} {
		if err := d.Key(key, 0); err != nil {
			t.Fatalf("press %v: %v", key, err)
		}
		if err := d.Paint(); err != nil {
			t.Fatalf("paint after %v: %v", key, err)
		}
	}
	if !hasHit(d.Snapshot(), "Only A") {
		t.Fatalf("Right 未展开 provider 子菜单: %v", labelValues(d.Snapshot()))
	}
	if err := d.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasHit(d.Snapshot(), "Only A") {
		t.Fatalf("Left 未退出 provider 子菜单: %v", labelValues(d.Snapshot()))
	}
	for _, key := range []gfx.Key{gfx.KeyRight, gfx.KeyDown, gfx.KeyEnter} {
		if err := d.Key(key, 0); err != nil {
			t.Fatalf("press %v: %v", key, err)
		}
		if err := d.Paint(); err != nil {
			t.Fatalf("paint after %v: %v", key, err)
		}
	}
	if choice := m.S.ModelChoice(); choice.Provider != "A" || choice.Model != "only-a" {
		t.Fatalf("键盘选择 = %+v, want (A, only-a)", choice)
	}
	if !hasHit(d.Snapshot(), "服务商甲 · Only A") {
		t.Fatalf("触发器未显示键盘选择: %v", labelValues(d.Snapshot()))
	}
}

// 线程返回、目录已消失的模型对也要出现在菜单里，带 provider 且勾选。
func TestModelPickerIncludesSessionOnlyPair(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Boot = pairPickerBoot()
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t9","name":"九","model":"retired","modelProvider":"B"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if err := m.S.OpenThread(context.Background(), "t9"); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)

	clickHit(t, d, "B · retired")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "服务商乙")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if n := checkedHits(snap, "retired"); n != 1 {
		t.Fatalf("会话模型对勾选数 = %d, want 1: %v", n, labelValues(snap))
	}
	if !hasTextContaining(snap, "来自该会话") {
		t.Fatalf("会话模型对缺少来源说明: %v", labelValues(snap))
	}
}

// 历史线程 A 显式选 B 后点发送：先确认（零 RPC、草稿保留），取消仍零
// RPC，确认后按 resume→turn 发送。
func TestProviderSwitchSendConfirmsBeforeRPC(t *testing.T) {
	m, f := switchPickerModel(t)
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("换 provider"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "发送")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextWrapped(snap, "当前会话上下文将发送给服务商乙") {
		t.Fatalf("首帧缺少确认文案: %v", labelValues(snap))
	}
	if !hasTextContaining(snap, "服务商甲") {
		t.Fatalf("确认框未显示当前 provider: %v", labelValues(snap))
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("确认前不应有 RPC: %v", calls)
	}
	if m.S.Draft() != "换 provider" {
		t.Fatalf("确认前草稿被清: %q", m.S.Draft())
	}

	clickHit(t, d, "取消")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("取消后不应有 RPC: %v", calls)
	}
	if hasTextWrapped(d.Snapshot(), "上下文将发送给") {
		t.Fatal("取消后确认框仍打开")
	}
	if m.S.Draft() != "换 provider" {
		t.Fatalf("取消后草稿丢失: %q", m.S.Draft())
	}
	if choice := m.S.ModelChoice(); choice.Provider != "B" || choice.Model != "shared" {
		t.Fatalf("取消改了选择: %+v", choice)
	}

	clickHit(t, d, "发送")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "确认切换")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	methods := rpcMethods(f)
	if len(methods) != 2 || methods[0] != "thread/resume" || methods[1] != "turn/start" {
		t.Fatalf("确认后 RPC = %v, want [thread/resume turn/start]", methods)
	}
	params, ok := f.RPCCalls[0].Params.(map[string]any)
	if !ok || params["threadId"] != "t1" || params["model"] != "shared" || params["modelProvider"] != "B" {
		t.Fatalf("resume params = %+v", f.RPCCalls[0].Params)
	}
	if m.S.Draft() != "" || m.draftField.Text() != "" {
		t.Fatalf("确认后草稿未清: state=%q field=%q", m.S.Draft(), m.draftField.Text())
	}
}

// auto-send 遇到同一情况也先弹框；取消保留消息且不再每帧追问。
func TestProviderSwitchAutoSendAsksFirstAndCancelKeepsMessage(t *testing.T) {
	m, f := switchPickerModel(t)
	m.S.AutoSend = &app.QueuedMessage{Text: "自动发送"}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextWrapped(d.Snapshot(), "当前会话上下文将发送给服务商乙") {
		t.Fatalf("auto-send 未先弹确认: %v", labelValues(d.Snapshot()))
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("确认前不应有 RPC: %v", calls)
	}
	if m.S.AutoSend == nil {
		t.Fatal("确认前 AutoSend 被清")
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("再次绘制不应绕过确认: %v", calls)
	}

	clickHit(t, d, "取消")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("取消后不应有 RPC: %v", calls)
	}
	if hasTextWrapped(d.Snapshot(), "上下文将发送给") {
		t.Fatal("取消后每帧重新弹框")
	}
	if m.S.AutoSend == nil {
		t.Fatal("取消不应丢掉 AutoSend 消息")
	}
}

// auto-send 的确认走 SendConfirmed：优先消费 AutoSend，按 resume→turn。
func TestProviderSwitchAutoSendConfirmSends(t *testing.T) {
	m, f := switchPickerModel(t)
	m.S.AutoSend = &app.QueuedMessage{Text: "自动发送"}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "确认切换")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	methods := rpcMethods(f)
	if len(methods) != 2 || methods[0] != "thread/resume" || methods[1] != "turn/start" {
		t.Fatalf("确认后 RPC = %v, want [thread/resume turn/start]", methods)
	}
	if m.S.AutoSend != nil {
		t.Fatalf("确认后 AutoSend 未消费: %+v", m.S.AutoSend)
	}
}

// 确认时回合仍在运行：提示 ErrTurnRunning，草稿与确认框都保留，稍后可再
// 确认成功。
func TestProviderSwitchConfirmWhileRunningAsksAgainLater(t *testing.T) {
	m, f := switchPickerModel(t)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	if err := d.Type("稍后再发"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "发送")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	m.S.Current.Running = true
	clickHit(t, d, "确认切换")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("运行中确认不应有 RPC: %v", calls)
	}
	if m.S.Draft() != "稍后再发" {
		t.Fatalf("运行中确认丢了草稿: %q", m.S.Draft())
	}
	if countToastContaining(m, "当前回合仍在运行") == 0 {
		t.Fatal("缺少 ErrTurnRunning 提示")
	}
	if !hasTextWrapped(d.Snapshot(), "上下文将发送给") {
		t.Fatal("运行中确认后应保留确认框以便稍后再确认")
	}

	m.S.Current.Running = false
	clickHit(t, d, "确认切换")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	methods := rpcMethods(f)
	if len(methods) != 2 || methods[0] != "thread/resume" || methods[1] != "turn/start" {
		t.Fatalf("再次确认 RPC = %v, want [thread/resume turn/start]", methods)
	}
	if m.S.Draft() != "" {
		t.Fatalf("再次确认后草稿未清: %q", m.S.Draft())
	}
}

// sourcePickerBoot 是 base / wb2api 两个来源：provider 显示名都是「百炼」，
// shared 两边都有只靠来源区分；profile 的 glm-5.3 是不可用的禁用项。
func sourcePickerBoot() *api.Bootstrap {
	return &api.Bootstrap{
		OK: true, CWD: "/work", Provider: "A", DefaultModel: "shared", DefaultSource: "base",
		Models: []api.Model{
			{Value: "shared", Label: "Shared", Provider: "A", ProviderLabel: "百炼", Source: "base", SourceLabel: "基础"},
			{Value: "only-base", Label: "Only Base", Provider: "A", ProviderLabel: "百炼", Source: "base", SourceLabel: "基础"},
			{Value: "shared", Label: "Shared", Provider: "A", ProviderLabel: "百炼", Source: "wb2api", SourceLabel: "wb2api"},
			{Value: "glm-5.3", Label: "GLM 5.3", Provider: "A", ProviderLabel: "百炼", Source: "wb2api", SourceLabel: "wb2api",
				Disabled: true, DisabledReason: "目录不可用"},
		},
	}
}

// 一级菜单按 (source, provider) 分组并用 sourceLabel 消歧；展开后二级菜单
// 只列该组的模型，当前项按完整三元组勾选，点击只改待发送选择，无 RPC。
func TestModelPickerGroupsBySourceAndMarksTriple(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Boot = sourcePickerBoot()
	m.S.SetModelChoice(api.ModelSelection{Source: "base", Provider: "A", Model: "shared"})
	d := openDriver(t, m)

	if !hasHit(d.Snapshot(), "百炼 · 基础 · Shared") {
		t.Fatalf("触发器未显示当前三元组: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "百炼 · 基础 · Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	for _, want := range []string{"百炼（基础）", "百炼（wb2api）"} {
		if !hasHit(snap, want) {
			t.Fatalf("菜单缺少按来源消歧的分组标签 %q: %v", want, labelValues(snap))
		}
	}
	for _, hidden := range []string{"Only Base", "GLM 5.3"} {
		if hasHit(snap, hidden) {
			t.Fatalf("一级菜单不应平铺模型 %q: %v", hidden, labelValues(snap))
		}
	}

	clickHit(t, d, "百炼（基础）")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	for _, want := range []string{"Shared", "Only Base"} {
		if !hasHit(snap, want) {
			t.Fatalf("基础来源的二级菜单缺少模型 %q: %v", want, labelValues(snap))
		}
	}
	if hasHit(snap, "GLM 5.3") {
		t.Fatalf("基础来源的二级菜单混入另一个来源: %v", labelValues(snap))
	}
	if n := checkedHits(snap, "Shared"); n != 1 {
		t.Fatalf("当前三元组 (base, A, shared) 勾选数 = %d, want 1", n)
	}

	clickHit(t, d, "百炼（wb2api）")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap = d.Snapshot()
	for _, want := range []string{"Shared", "GLM 5.3"} {
		if !hasHit(snap, want) {
			t.Fatalf("wb2api 来源的二级菜单缺少模型 %q: %v", want, labelValues(snap))
		}
	}
	if hasHit(snap, "Only Base") {
		t.Fatalf("wb2api 来源的二级菜单混入另一个来源: %v", labelValues(snap))
	}
	if n := checkedHits(snap, "Shared"); n != 0 {
		t.Fatalf("同名同 provider 的另一来源不应勾选: %d", n)
	}

	clickHit(t, d, "Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if choice := m.S.ModelChoice(); choice.Source != "wb2api" || choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("选择 = %+v, want (wb2api, A, shared)", choice)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("点击菜单不应发 RPC: %v", calls)
	}
	if !hasHit(d.Snapshot(), "百炼 · wb2api · Shared") {
		t.Fatalf("触发器未显示新三元组: %v", labelValues(d.Snapshot()))
	}
}

// 禁用项展示禁用原因且不可提交：点击既不改变选择也不发 RPC。
func TestModelPickerDisabledItemShowsReasonAndIsNotSelectable(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Boot = sourcePickerBoot()
	m.S.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "shared"})
	d := openDriver(t, m)

	clickHit(t, d, "百炼 · wb2api · Shared")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "百炼（wb2api）")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	hit, ok := hitByLabel(d.Snapshot(), "GLM 5.3")
	if !ok {
		t.Fatalf("菜单缺少禁用项: %v", labelValues(d.Snapshot()))
	}
	if !hit.Disabled {
		t.Fatalf("禁用项未标记 Disabled: %+v", hit)
	}
	if !strings.Contains(hit.Description, "目录不可用") {
		t.Fatalf("禁用项未展示原因: %q", hit.Description)
	}
	clickHit(t, d, "GLM 5.3")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if choice := m.S.ModelChoice(); choice.Source != "wb2api" || choice.Provider != "A" || choice.Model != "shared" {
		t.Fatalf("禁用项改了选择: %+v", choice)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("点击禁用项不应发 RPC: %v", calls)
	}
}

// 跨来源同 provider 的确认框用来源名消歧；取消零 RPC，确认后 resume 顶层
// 带完整三元组、成功后才更新已确认来源。
func TestProviderSwitchCrossSourceShowsSourceAndResumes(t *testing.T) {
	m, f := newTestModel(t)
	m.S.Boot = sourcePickerBoot()
	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1", ModelProvider: "A", ModelSource: "base", Turns: []app.Turn{{ID: "turn1"}}}
	m.S.Threads = []app.ThreadRow{{ID: "t1", Cwd: "/work"}}
	m.S.WorkDir = "/work"
	m.S.SetModelChoice(api.ModelSelection{Source: "wb2api", Provider: "A", Model: "shared"})
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1"},"modelProvider":"A"}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"u2"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	d := openDriver(t, m)

	clickHit(t, d, "消息")
	if err := d.Type("跨来源"); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "发送")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextWrapped(snap, "当前会话上下文将发送给百炼 · wb2api") {
		t.Fatalf("确认文案缺少来源消歧: %v", labelValues(snap))
	}
	if !hasTextContaining(snap, "百炼 · 基础") {
		t.Fatalf("确认框未显示当前来源: %v", labelValues(snap))
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("确认前不应有 RPC: %v", calls)
	}

	clickHit(t, d, "取消")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if calls := rpcMethods(f); len(calls) != 0 {
		t.Fatalf("取消后不应有 RPC: %v", calls)
	}

	clickHit(t, d, "发送")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "确认切换")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	methods := rpcMethods(f)
	if len(methods) != 2 || methods[0] != "thread/resume" || methods[1] != "turn/start" {
		t.Fatalf("确认后 RPC = %v, want [thread/resume turn/start]", methods)
	}
	resume, ok := f.LastRPC("thread/resume")
	if !ok || resume.ModelSelection == nil || resume.ModelSelection.Source != "wb2api" ||
		resume.ModelSelection.Provider != "A" || resume.ModelSelection.Model != "shared" {
		t.Fatalf("resume envelope = %+v", resume.ModelSelection)
	}
	if m.S.Current.ModelSource != "wb2api" || m.S.Current.ModelProvider != "A" {
		t.Fatalf("confirmed thread = (%q, %q), want (wb2api, A)", m.S.Current.ModelSource, m.S.Current.ModelProvider)
	}
}

func TestModelMenuDescriptionOnlyHintsVisionSupport(t *testing.T) {
	model := api.Model{
		Description: "由 cdx 提供", VisionInput: "unknown", FunctionTools: "supported", CustomTools: "unsupported",
	}
	if got, want := modelMenuDescription(model), "由 cdx 提供"; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
	model.VisionInput = "supported"
	if got, want := modelMenuDescription(model), "由 cdx 提供 · 支持图片"; got != want {
		t.Fatalf("vision description = %q, want %q", got, want)
	}
	model.Disabled = true
	model.DisabledReason = "账号已撤销"
	if got, want := modelMenuDescription(model), "账号已撤销 · 支持图片"; got != want {
		t.Fatalf("disabled description = %q, want %q", got, want)
	}
}

func TestPermissionPresetIconsShareTheShieldAndDifferByColor(t *testing.T) {
	for _, value := range []string{"read-only", "workspace-write", "full-access", ""} {
		if got := permissionPresetIcon(value); !reflect.DeepEqual(got, Shield) {
			t.Errorf("permissionPresetIcon(%q) must be the shared shield-with-check glyph", value)
		}
	}
	light := gfx.Theme{
		Success: gfx.RGB24(0x16a34a), Warning: gfx.RGB24(0xd97706), Danger: gfx.RGB24(0xe7000b),
		Background: gfx.RGB24(0xffffff),
	}
	dark := gfx.Theme{
		Success: gfx.RGB24(0x22c55e), Warning: gfx.RGB24(0xf59e0b), Danger: gfx.RGB24(0xff6467),
		Background: gfx.RGB24(0x111111),
	}
	if got := permissionPresetColor(light, "read-only"); got != gfx.RGB24(0x15803d) {
		t.Errorf("read-only light colour = %+v, want the darker green", got)
	}
	if got := permissionPresetColor(dark, "read-only"); got != gfx.RGB24(0x3f9a61) {
		t.Errorf("read-only dark colour = %+v, want the darker green", got)
	}
	if got := permissionPresetColor(light, "workspace-write"); got != gfx.RGB24(0xb45309) {
		t.Errorf("workspace-write light colour = %+v, want the darker amber", got)
	}
	if got := permissionPresetColor(dark, "workspace-write"); got != gfx.RGB24(0xc08a2e) {
		t.Errorf("workspace-write dark colour = %+v, want the darker amber", got)
	}
	if got := permissionPresetColor(light, "full-access"); got != light.Danger {
		t.Errorf("full-access light colour = %+v, want the menu's destructive red %+v", got, light.Danger)
	}
	if got := permissionPresetColor(dark, "full-access"); got != dark.Danger {
		t.Errorf("full-access dark colour = %+v, want the menu's destructive red %+v", got, dark.Danger)
	}
}

func TestSendButtonIconFollowsRunningAndInput(t *testing.T) {
	cases := []struct {
		running, hasInput bool
		want              gfx.Icon
	}{
		{true, false, StopSquare},
		{true, true, ArrowUp},
		{false, false, ArrowUp},
		{false, true, ArrowUp},
	}
	for _, c := range cases {
		if got := sendButtonIcon(c.running, c.hasInput); !reflect.DeepEqual(got, c.want) {
			t.Errorf("sendButtonIcon(%v, %v): %d commands, want %d", c.running, c.hasInput, len(got.Commands), len(c.want.Commands))
		}
	}
	if len(StopSquare.Commands) == 0 || StopSquare.Stroke != 0 {
		t.Fatal("stop glyph must be the Web UI's filled square (Stroke 0)")
	}
}

// 运行中：空输入是「停止」；一打字就回到「发送」（排队），清空后又回到「停止」。
func TestComposerStopButtonTurnsBackIntoSendWhenTyping(t *testing.T) {
	m, f := newTestModel(t)
	sendFake(f)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	if err := d.Type("hello"); err != nil {
		t.Fatal(err)
	}
	_ = d.Paint()
	_ = d.Key(gfx.KeyEnter, 0)
	_ = d.Paint()
	if !hasHit(d.Snapshot(), "停止") || hasHit(d.Snapshot(), "发送") {
		t.Fatalf("running with an empty composer must offer 停止: %v", labelValues(d.Snapshot()))
	}
	if err := d.Type("next"); err != nil {
		t.Fatal(err)
	}
	_ = d.Paint()
	if hasHit(d.Snapshot(), "停止") || !hasHit(d.Snapshot(), "发送") {
		t.Fatalf("typing during a running turn must offer 发送: %v", labelValues(d.Snapshot()))
	}
	m.draftField.SetText("")
	_ = d.Paint()
	if !hasHit(d.Snapshot(), "停止") || hasHit(d.Snapshot(), "发送") {
		t.Fatalf("clearing the composer must return 停止: %v", labelValues(d.Snapshot()))
	}
}
