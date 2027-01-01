package ui

import (
	"math"
	"strings"
	"testing"

	vapp "github.com/vivaui/viva/app"

	"github.com/yujinping/cdx/desktop/app"
)

func paintedLabelContaining(s vapp.Snapshot, want string) (vapp.Label, bool) {
	for _, label := range s.Labels {
		if strings.Contains(label.Value, want) {
			return label, true
		}
	}
	return vapp.Label{}, false
}

func nearSize(got, want float32) bool {
	return math.Abs(float64(got-want)) < 0.15
}

func TestConversationTextUsesWebMetrics(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID: "turn1",
		Items: []app.Item{
			{ID: "u1", Type: "userMessage", Text: "用户正文"},
			{ID: "a1", Type: "agentMessage", Text: "助手正文"},
		},
	}}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()

	user, ok := paintedLabelContaining(snap, "用户正文")
	if !ok {
		t.Fatal("用户正文没有绘制")
	}
	if !nearSize(user.FontSize, 14) {
		t.Fatalf("用户正文字号 = %.2f, want 14", user.FontSize)
	}
	if !nearSize(user.Bounds.Height, 22) {
		t.Fatalf("用户正文行高 = %.2f, want Web 21.7 rounded to Viva's 22px line box", user.Bounds.Height)
	}

	answer, ok := paintedLabelContaining(snap, "助手正文")
	if !ok {
		t.Fatal("助手正文没有绘制")
	}
	if !nearSize(answer.FontSize, 14) {
		t.Fatalf("Markdown 正文字号 = %.2f, want 14", answer.FontSize)
	}
	if !nearSize(answer.Bounds.Height, 23) {
		t.Fatalf("Markdown 段落行高 = %.2f, want Web 22.68 rounded to Viva's 23px line box", answer.Bounds.Height)
	}
}

func TestConversationLayoutBreakpoints(t *testing.T) {
	for _, tc := range []struct {
		width    float32
		pad      float32
		top      float32
		showRail bool
	}{
		{901, 74, 22, true},
		{900, 20, 22, false},
		{821, 20, 22, false},
		{820, 12, 16, false},
	} {
		got := conversationLayoutAt(tc.width)
		if got.padSide != tc.pad || got.padTop != tc.top || got.showRail != tc.showRail || got.padBottom != 8 {
			t.Fatalf("width %.0f: layout = %+v, want side %.0f top %.0f rail %v", tc.width, got, tc.pad, tc.top, tc.showRail)
		}
	}
}

func TestConversationUserMarginCollapses(t *testing.T) {
	item := chatRow{kind: rowItem, item: app.Item{Type: "agentMessage"}}
	user := chatRow{kind: rowItem, item: app.Item{Type: "userMessage"}}
	group := chatRow{kind: rowGroup}
	if got := conversationRowTopGap(&item, user, 1); got != 2 {
		t.Fatalf("18px bottom + 20px user top collapse to 20px, extra = %.0f, want 2", got)
	}
	if got := conversationRowTopGap(&group, user, 1); got != 10 {
		t.Fatalf("10px group bottom + 20px user top collapse to 20px, extra = %.0f, want 10", got)
	}
	if got := conversationRowTopGap(nil, user, 0); got != 20 {
		t.Fatalf("first user top = %.0f, want 20", got)
	}
}

func TestConversationRailFollowsPaneWidth(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{
		{ID: "turn1", Items: []app.Item{{ID: "u1", Type: "userMessage", Text: "第一问"}}},
		{ID: "turn2", Items: []app.Item{{ID: "u2", Type: "userMessage", Text: "第二问"}}},
	}}
	m, _, d := newChatModel(t, cur)
	if !hasHit(d.Snapshot(), "跳到第 1 轮：第一问") {
		t.Fatal("宽会话面板应显示步骤条")
	}

	// 1120 - 288 sidebar - 1 divider = 831px: the Web UI's 821–900 band.
	if err := d.Resize(1120, 800); err != nil {
		t.Fatal(err)
	}
	if hasHit(d.Snapshot(), "跳到第 1 轮：第一问") {
		t.Fatal("831px 会话面板应隐藏步骤条")
	}

	// 640px window keeps a 420px conversation panel; below 820px the stream uses 12px sides.
	if err := d.Resize(640, 800); err != nil {
		t.Fatal(err)
	}
	if m.mainColumnWidth() > 820 {
		t.Fatalf("test setup: conversation width = %.0f", m.mainColumnWidth())
	}
	role, ok := paintedLabelContaining(d.Snapshot(), "YOU")
	if !ok {
		t.Fatal("窄会话没有绘制 YOU")
	}
	left := float32(d.Snapshot().Width) - m.mainColumnWidth()
	if role.Bounds.X < left+11.5 || role.Bounds.X > left+20 {
		t.Fatalf("窄会话角色左缘 = %.2f, pane left = %.2f, want 12px inset", role.Bounds.X, left)
	}
}

func TestActivityRowUsesTenPixelBottomGap(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID: "turn1",
		Items: []app.Item{
			{ID: "c1", Type: "commandExecution", Status: "completed", Command: []string{"go", "test"}},
			{ID: "a1", Type: "agentMessage", Text: "完成"},
		},
	}}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = true
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := d.Snapshot()
	group, ok := hitByLabel(snap, "展开过程")
	if !ok {
		t.Fatal("找不到过程分组")
	}
	nextRow, ok := hitByLabel(snap, "复制")
	if !ok {
		t.Fatal("找不到最终答案")
	}
	gap := nextRow.Bounds.Y - (group.Bounds.Y + group.Bounds.Height)
	if math.Abs(float64(gap-10)) > 0.6 {
		t.Fatalf("过程分组到后续条目的间距 = %.2f, want 10", gap)
	}
}

func TestConversationCardsUseWebTypeMetrics(t *testing.T) {
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID: "turn1",
		Items: []app.Item{
			{ID: "c1", Type: "commandExecution", Status: "completed", Command: []string{"echo", "hello"}},
			{ID: "t1", Type: "mcpToolCall", Tool: "read_file", Status: "completed", Text: `{"path":"a.go"}`},
		},
	}}}
	m, _, d := newChatModel(t, cur)
	m.S.Local.CollapseProcess = false
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "展开输出")
	snap := d.Snapshot()
	command, ok := paintedLabelContaining(snap, "echo hello")
	if !ok {
		t.Fatal("找不到命令正文")
	}
	for _, label := range snap.Labels {
		if strings.Contains(label.Value, "echo hello") && label.FontSize > command.FontSize {
			command = label
		}
	}
	if !nearSize(command.FontSize, 12.5) {
		t.Fatalf("命令正文最大字号 = %.2f, want 12.5", command.FontSize)
	}
	tool, ok := paintedLabelContaining(snap, `{"path":"a.go"}`)
	if !ok {
		t.Fatal("找不到工具正文")
	}
	if !nearSize(tool.FontSize, 11.5) {
		t.Fatalf("工具正文字号 = %.2f, want 11.5", tool.FontSize)
	}
}
