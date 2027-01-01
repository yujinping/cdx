package ui

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

// newChatModel mounts the page with one conversation open.
func newChatModel(t *testing.T, cur *app.Conversation) (*Model, *apptest.Fake, *vapp.Driver) {
	t.Helper()
	m, f := newTestModel(t)
	if cur != nil {
		m.S.CurrentID = cur.ThreadID
		m.S.Current = cur
	}
	return m, f, openDriver(t, m)
}

func TestChatEmptyState(t *testing.T) {
	m, _, d := newChatModel(t, nil)
	snap := d.Snapshot()
	if !hasText(snap, "让 AI 动手") {
		t.Fatal("empty conversation is missing 让 AI 动手")
	}
	if !hasText(snap, "在左侧工作区树里选一个目录，然后描述任务。它") ||
		!hasText(snap, "会读代码、改文件、跑命令，需要权限时先问你。") {
		t.Fatalf("empty description is not balanced into two controlled lines: %v", labelValues(snap))
	}
	for _, want := range []string{"介绍这个项目", "跑测试并修复", "Review 改动"} {
		if !hasHit(snap, want) {
			t.Fatalf("empty conversation is missing starter chip %q: %v", want, snap.Hits)
		}
	}
	if hasHit(snap, "跳到最新") {
		t.Fatal("the empty conversation must not offer 跳到最新")
	}
	// A starter chip fills the composer with its prompt.
	clickHit(t, d, "介绍这个项目")
	if got := m.S.Draft(); got == "" || got != m.draftField.Text() {
		t.Fatalf("starter chip did not fill the composer: state=%q field=%q", got, m.draftField.Text())
	}

	m.S.CurrentID = "t1"
	m.S.Current = &app.Conversation{ThreadID: "t1", LoadError: "boom"}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "加载会话失败：boom") {
		t.Fatal("load error is not shown")
	}
}

func TestUserMessageAndEdit(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Cwd: "/work", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "userMessage", Text: "第一问"}}},
	}}
	m, f, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasText(snap, "YOU") || !hasTextContaining(snap, "第一问") {
		t.Fatal("user message is not rendered")
	}
	if !hasHit(snap, "编辑") {
		t.Fatal("user message is missing the 编辑 button")
	}

	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/start":
			return json.RawMessage(`{"thread":{"id":"t2","cwd":"/work"}}`), nil
		case "turn/start":
			return json.RawMessage(`{"turn":{"id":"tn"}}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	clickHit(t, d, "编辑")
	if f.RPCCount("turn/start") < 1 {
		t.Fatal("编辑 did not resend the message")
	}
	if !hasToastContaining(m, "已回到这条消息之前") {
		t.Fatalf("toasts = %+v", m.S.Toasts)
	}
}

func hasToastContaining(m *Model, want string) bool {
	for _, tt := range m.S.Toasts {
		if strings.Contains(tt.Message, want) {
			return true
		}
	}
	return false
}

func TestAssistantMarkdownAndCopy(t *testing.T) {
	md := "# 标题\n\n正文内容\n\n```go\nfmt.Println(1)\n```\n"
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "userMessage", Text: "问"},
			{ID: "i2", Type: "agentMessage", Text: md},
		}},
	}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasTextContaining(snap, "标题") || !hasTextContaining(snap, "正文内容") {
		t.Fatal("markdown answer is not rendered")
	}
	clickHit(t, d, "复制")
	if got := d.Clipboard(); got != md {
		t.Fatalf("clipboard = %q, want the raw markdown", got)
	}
}

func TestStreamingUpdate(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "agentMessage", Text: "正在", Streaming: true},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	if !hasTextContaining(d.Snapshot(), "正在") {
		t.Fatal("initial streaming text is missing")
	}
	m.S.Current.Turns[0].Items[0].Text = "正在输出完成"
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "正在输出完成") {
		t.Fatal("streaming update is not rendered")
	}
}

func TestThinkMarkupSplitAndFold(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "agentMessage", Text: "<think>内部思路</think>回答正文"},
		}},
	}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasTextContaining(snap, "回答正文") {
		t.Fatal("answer body is missing")
	}
	if hasTextContaining(snap, "内部思路") {
		t.Fatal("thinking must be folded by default")
	}
	if !hasHit(snap, "展开思考") {
		t.Fatal("missing 展开思考 button")
	}
	clickHit(t, d, "展开思考")
	if !hasTextContaining(d.Snapshot(), "内部思路") {
		t.Fatal("thinking did not expand")
	}
	clickHit(t, d, "收起思考")
	if hasTextContaining(d.Snapshot(), "内部思路") {
		t.Fatal("thinking did not collapse again")
	}
}

func TestReasoningFold(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "reasoning", SummaryText: "摘要内容", ContentText: "完整思维链"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "思考完成") {
		t.Fatal("reasoning header missing")
	}
	if hasTextContaining(snap, "完整思维链") {
		t.Fatal("reasoning content must start folded")
	}
	clickHit(t, d, "展开思考")
	snap = d.Snapshot()
	if !hasTextContaining(snap, "原始思维链") || !hasTextContaining(snap, "完整思维链") {
		t.Fatal("reasoning did not expand")
	}
}

func TestCommandExecutionCard(t *testing.T) {
	exit := 0
	dur := int64(1200)
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "commandExecution", Status: "completed",
				Command: []string{"go", "test", "./..."}, AggregatedOutput: "PASS\nok\n",
				ExitCode: &exit, DurationMs: &dur},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "运行测试") {
		t.Fatal("command intent missing")
	}
	if !hasTextContaining(snap, "输出 3 行 · exit 0 · 1.2s") {
		t.Fatal("command stats missing")
	}
	if hasTextContaining(snap, "PASS") {
		t.Fatal("completed command output must start folded")
	}
	clickHit(t, d, "展开输出")
	if !hasTextContaining(d.Snapshot(), "PASS") {
		t.Fatal("command output did not expand")
	}
	clickHit(t, d, "收起输出")
	if hasTextContaining(d.Snapshot(), "PASS") {
		t.Fatal("command output did not collapse")
	}
}

func TestCommandRunningEmptyOutput(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "commandExecution", Status: "inProgress",
				Command: []string{"go", "test", "./..."}},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "运行中…") {
		t.Fatal("running command with no output should say 运行中…")
	}
}

func TestFileChangeDiffCard(t *testing.T) {
	diff := "@@ -1,2 +1,2 @@\n-old\n+new\n keep\n"
	one := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "fileChange", Status: "completed",
				Changes: []app.FileChange{{Path: "a.go", Kind: "update", Diff: diff}}},
		}},
	}}
	m, _, d := newChatModel(t, one)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasTextContaining(snap, "1 个文件改动") || !hasTextContaining(snap, "a.go") {
		t.Fatal("file change summary is missing")
	}
	if !hasHit(snap, "收起改动") {
		t.Fatal("a single change should start expanded")
	}

	many := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "fileChange", Status: "completed", Changes: []app.FileChange{
				{Path: "a.go", Kind: "update", Diff: diff},
				{Path: "b.go", Kind: "add", Diff: diff},
				{Path: "c.go", Kind: "delete", Diff: diff},
			}},
		}},
	}}
	m2, _, d2 := newChatModel(t, many)
	m2.S.Local.CollapseProcess = false
	if err := d2.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasHit(d2.Snapshot(), "展开改动") {
		t.Fatal("three changes should start folded")
	}
}

func TestProcessFold(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "userMessage", Text: "问题"},
			{ID: "i2", Type: "commandExecution", Status: "completed", Command: []string{"go", "test"}},
			{ID: "i3", Type: "agentMessage", Text: "回答"},
		}},
	}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasHit(snap, "展开过程") {
		t.Fatal("process group should start folded")
	}
	if !hasText(snap, "完成了工作") {
		t.Fatalf("process group summary missing: %v", labelValues(snap))
	}
	if hasTextContaining(snap, "运行测试") {
		t.Fatal("folded process command should be hidden")
	}
	if !hasTextContaining(snap, "回答") {
		t.Fatal("focus answer should stay visible")
	}
	clickHit(t, d, "展开过程")
	snap = d.Snapshot()
	if !hasTextContaining(snap, "运行测试") {
		t.Fatal("process group did not expand")
	}
	if !hasHit(snap, "收起过程") {
		t.Fatal("process group toggle did not flip")
	}
	clickHit(t, d, "收起过程")
	if hasTextContaining(d.Snapshot(), "运行测试") {
		t.Fatal("process group did not collapse again")
	}
}

// A running process group stays folded to its working time: the active step
// shows only after the reader opens it, and new steps neither open nor close it.
func TestRunningGroupStaysCollapsed(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Running: true, Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "userMessage", Text: "开始"},
			{ID: "i2", Type: "commandExecution", Status: "completed", Command: []string{"ls"}},
			{ID: "i3", Type: "commandExecution", Status: "inProgress", Command: []string{"go", "test"}, StartedAtMs: 12000},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Now = func() time.Time { return time.UnixMilli(24000) }
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasText(snap, "正在工作 12 秒") {
		t.Fatalf("running summary = %v", labelValues(snap))
	}
	if hasTextContaining(snap, "运行测试") || hasTextContaining(snap, "查看目录") {
		t.Fatal("a folded running group must not reveal its steps")
	}
	if !hasHit(snap, "展开过程") {
		t.Fatal("running group should still offer 展开过程")
	}
	clickHit(t, d, "展开过程")
	snap = d.Snapshot()
	if !hasTextContaining(snap, "查看目录") || !hasTextContaining(snap, "运行测试") || !hasHit(snap, "收起过程") {
		t.Fatal("explicit expand should reveal every step")
	}
	cur.Turns[0].Items = append(cur.Turns[0].Items, app.Item{
		ID: "i4", Type: "commandExecution", Status: "inProgress", Command: []string{"echo", "hi"}, StartedAtMs: 12000,
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "查看目录") {
		t.Fatal("a new step collapsed the opened group")
	}
	clickHit(t, d, "收起过程")
	cur.Turns[0].Items = append(cur.Turns[0].Items, app.Item{
		ID: "i5", Type: "commandExecution", Status: "inProgress", Command: []string{"echo", "bye"}, StartedAtMs: 12000,
	})
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if hasTextContaining(d.Snapshot(), "查看目录") {
		t.Fatal("a new step reopened the collapsed group")
	}
}

func TestLiveLineShowsWhenCollapseOff(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Running: true, Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "commandExecution", Status: "inProgress", Command: []string{"go", "test"}, StartedAtMs: 10000},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	m.S.Now = func() time.Time { return time.UnixMilli(15000) }
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "运行中：运行测试 · 0:05") {
		t.Fatal("the live line should sit under the list when process folding is off")
	}
}

func TestCollapseProcessOffFlattens(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "commandExecution", Status: "completed", Command: []string{"go", "test"}},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if hasHit(snap, "展开过程") {
		t.Fatal("collapse off must not build process groups")
	}
	if !hasTextContaining(snap, "运行测试") {
		t.Fatal("command should be rendered inline when collapse is off")
	}
}

func TestTurnRailAndJump(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "userMessage", Text: "第一问"}}},
		{ID: "turn2", Items: []app.Item{{ID: "i2", Type: "userMessage", Text: "第二问"}}},
	}}
	m, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	if !hasHit(snap, "跳到第 1 轮：第一问") || !hasHit(snap, "跳到第 2 轮：第二问") {
		t.Fatal("turn rail marks are missing")
	}
	clickHit(t, d, "跳到第 2 轮：第二问")
	if m.S.Search.Target == nil || m.S.Search.Target.TurnID != "turn2" {
		t.Fatalf("target = %+v", m.S.Search.Target)
	}
}

// TestTurnRailSitsInTheRightGutter: the rail is an overlay in the stream's
// right padding (Web's .turn-rail in the 20px + 54px gutter), never on top of
// the message column, and keeps 12px clear of the scrollbar.
func TestTurnRailSitsInTheRightGutter(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "userMessage", Text: "第一问"}}},
		{ID: "turn2", Items: []app.Item{{ID: "i2", Type: "userMessage", Text: "第二问"}}},
	}}
	m, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	layout := m.chatLayout()
	paneRight := float32(snap.Width)
	contentRight := paneRight - layout.padSide
	var rail *gfx.Hit
	for i := range snap.Hits {
		if snap.Hits[i].Label == "跳到第 1 轮：第一问" {
			rail = &snap.Hits[i]
			break
		}
	}
	if rail == nil {
		t.Fatal("turn rail mark is missing")
	}
	if rail.Bounds.X < contentRight {
		t.Fatalf("rail left = %.1f overlaps the message column (right edge %.1f)", rail.Bounds.X, contentRight)
	}
	if got := rail.Bounds.X + rail.Bounds.Width; got > paneRight-12+0.01 || got < paneRight-12-0.01 {
		t.Fatalf("rail right = %.1f, want pane right - 12 (%.1f)", got, paneRight-12)
	}
}

func TestLoadEarlier(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "i1", Type: "userMessage", Text: "现在的"}}},
	}, HasEarlier: true, Cursor: "c1"}
	m, f, d := newChatModel(t, cur)
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		if method == "thread/turns/list" {
			return json.RawMessage(`{"data":[],"nextCursor":null}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if !hasHit(d.Snapshot(), "加载更早") {
		t.Fatal("加载更早 is missing")
	}
	clickHit(t, d, "加载更早")
	if f.RPCCount("thread/turns/list") < 1 {
		t.Fatal("加载更早 did not ask the daemon")
	}
	if m.S.Current.HasEarlier {
		t.Fatal("HasEarlier should be false after the last page")
	}
}

func TestPathLineLink(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "agentMessage", Text: "请看 main.go:12 的实现"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	clicked := false
	for _, l := range snap.Labels {
		if l.Value == "main.go:12" {
			b := l.Bounds
			if err := d.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatalf("click link: %v", err)
			}
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatal("main.go:12 label not found")
	}
	// The file preview opens as a tab of the conversation column; the right
	// panel (the file tree) stays as it was.
	if m.S.Panel.Open {
		t.Fatal("path link must not open the right panel")
	}
	tab := m.S.Panel.ActiveTab()
	if tab == nil || tab.Kind != app.TabKindView || tab.Path != "main.go" {
		t.Fatalf("active tab = %+v, want the main.go view", tab)
	}
	if m.mainTab != tab.ID {
		t.Fatalf("mainTab = %q, want %q", m.mainTab, tab.ID)
	}
	if m.chat.openLine["main.go"] != 12 {
		t.Fatalf("openLine = %v", m.chat.openLine)
	}
}

func TestThemeSwitchMarkdown(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{
			{ID: "i1", Type: "agentMessage", Text: "# 标题\n\n```go\nfunc main() {}\n```\n"},
		}},
	}}
	m, _, d := newChatModel(t, cur)
	if !hasTextContaining(d.Snapshot(), "标题") {
		t.Fatal("markdown not rendered before theme switch")
	}
	m.ToggleTheme()
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasTextContaining(d.Snapshot(), "标题") {
		t.Fatal("markdown did not survive the theme switch")
	}
}

func TestSearchTargetScrollHighlight(t *testing.T) {
	// Enough turns to overflow the list viewport so the scroll is observable.
	turns := make([]app.Turn, 0, 30)
	for i := 1; i <= 30; i++ {
		turns = append(turns, app.Turn{
			ID: "turn" + itoa(i),
			Items: []app.Item{
				{ID: "q" + itoa(i), Type: "userMessage", Text: "第" + itoa(i) + "问：" + strings.Repeat("很长的前提说明 ", 8)},
				{ID: "a" + itoa(i), Type: "agentMessage", Text: "第" + itoa(i) + "答：" + strings.Repeat("详细的回答内容 ", 8)},
			},
		})
	}
	cur := &app.Conversation{ThreadID: "t1", Turns: turns}
	m, _, d := newChatModel(t, cur)
	if hasTextContaining(d.Snapshot(), "第30答") {
		t.Fatal("the last turn should start offscreen")
	}

	m.S.Search.Target = &app.JumpTarget{ThreadID: "t1", TurnID: "turn30", Highlight: true}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	if !hasHit(snap, highlightHitLabel) {
		t.Fatal("search target row is not highlighted")
	}
	if !hasTextContaining(snap, "第30答") {
		t.Fatal("search target was not scrolled into view")
	}
}

// The jump-to-latest button floats over the message list while the reader is
// scrolled away from the end, as the Web UI's #btn-latest does.
func TestJumpToLatestButton(t *testing.T) {
	cur := overflowConversation()
	m, _, d := newChatModel(t, cur)
	scroll := settleAtEnd(t, d, m)
	if hasHit(d.Snapshot(), "跳到最新") {
		t.Fatal("jump button should hide while the list is at its end")
	}

	scroll.ScrollTo(scroll.Max() - 400)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !hasHit(d.Snapshot(), "跳到最新") || !hasText(d.Snapshot(), "↓") {
		t.Fatalf("jump button missing after scrolling up: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "跳到最新")
	for i := 0; i < 8 && !m.chat.scroll.AtEnd(); i++ {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	if !m.chat.scroll.AtEnd() {
		t.Fatalf("click did not scroll to the end: offset=%.1f max=%.1f",
			m.chat.scroll.Offset, m.chat.scroll.Max())
	}
	if hasHit(d.Snapshot(), "跳到最新") {
		t.Fatal("jump button should hide again at the end")
	}
}

// A window whose newest turns were trimmed offers 回到最新, which pulls the
// latest page back before scrolling to the end.
func TestJumpToLatestRestoresTrimmedHistory(t *testing.T) {
	cur := overflowConversation()
	cur.HistoryTailTrimmed = true
	m, f, d := newChatModel(t, cur)
	f.RPCFn = func(_ context.Context, method string, _ any, _ int) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t1","status":{"type":"idle"}}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[{"id":"far","status":"completed","items":[{"id":"fu","type":"user_message","content":[{"type":"text","text":"最新的问题"}]}]}],"nextCursor":""}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	if !hasHit(d.Snapshot(), "回到最新") {
		t.Fatalf("a trimmed window should offer 回到最新: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "回到最新")
	for i := 0; i < 8 && !m.chat.scroll.AtEnd(); i++ {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	snap := d.Snapshot()
	if m.S.Current.HistoryTailTrimmed {
		t.Fatal("回到最新 did not pull the latest turns back")
	}
	if !hasTextContaining(snap, "最新的问题") {
		t.Fatalf("latest turn missing after 回到最新: %v", labelValues(snap))
	}
	if hasHit(snap, "回到最新") {
		t.Fatal("回到最新 should hide after the latest turns arrive")
	}
	if !m.chat.scroll.AtEnd() {
		t.Fatalf("回到最新 did not scroll to the end: offset=%.1f max=%.1f",
			m.chat.scroll.Offset, m.chat.scroll.Max())
	}
}

// overflowConversation is long enough to scroll the 1200x800 test window.
func overflowConversation() *app.Conversation {
	turns := make([]app.Turn, 0, 30)
	for i := 1; i <= 30; i++ {
		turns = append(turns, app.Turn{
			ID: "turn" + itoa(i),
			Items: []app.Item{
				{ID: "q" + itoa(i), Type: "userMessage", Text: "第" + itoa(i) + "问"},
				{ID: "a" + itoa(i), Type: "agentMessage", Text: "第" + itoa(i) + "答"},
			},
		})
	}
	return &app.Conversation{ThreadID: "t1", Turns: turns}
}

// settleAtEnd paints until the following list reaches its end and returns its
// scroll state.
func settleAtEnd(t *testing.T, d *vapp.Driver, m *Model) *vui.ScrollState {
	t.Helper()
	for i := 0; i < 8 && (m.chat.scroll == nil || !m.chat.scroll.AtEnd()); i++ {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	scroll := m.chat.scroll
	if scroll == nil || !scroll.AtEnd() {
		t.Fatalf("list did not settle at its end: %+v", scroll)
	}
	return scroll
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
