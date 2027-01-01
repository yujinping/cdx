package ui

import (
	"math"
	"testing"

	mdparse "github.com/vivaui/viva/markdown"

	"github.com/yujinping/cdx/desktop/app"
)

func TestConversationMarkdownHeadingSizes(t *testing.T) {
	text := "# 一级标题\n\n## 二级标题\n\n### 三级标题\n\n#### 四级标题\n\n正文段落"
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID:    "turn1",
		Items: []app.Item{{ID: "a1", Type: "agentMessage", Text: text}},
	}}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	for _, tc := range []struct {
		text string
		size float32
		line float32
	}{
		{"一级标题", 28, 38},
		{"二级标题", 17, 23},
		{"三级标题", 15.5, 21},
		{"四级标题", 14, 19},
		{"正文段落", 14, 23},
	} {
		label, ok := paintedLabelContaining(snap, tc.text)
		if !ok {
			t.Fatalf("找不到 %q 的绘制文字", tc.text)
		}
		if !nearSize(label.FontSize, tc.size) {
			t.Fatalf("%q 字号 = %.2f, want %.2f", tc.text, label.FontSize, tc.size)
		}
		if !nearSize(label.Bounds.Height, tc.line) {
			t.Fatalf("%q 行高 = %.2f, want Web 行高 %.2f", tc.text, label.Bounds.Height, tc.line)
		}
	}
}

func TestConversationMarkdownBlockGaps(t *testing.T) {
	text := "# 一级标题\n\n正文一\n\n## 二级标题\n\n### 三级标题\n\n正文二\n\n- 项一\n- 项二\n\n尾段\n"
	cur := &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{
		ID:    "turn1",
		Items: []app.Item{{ID: "a1", Type: "agentMessage", Text: text}},
	}}}
	_, _, d := newChatModel(t, cur)
	snap := d.Snapshot()
	label := func(want string) struct{ top, bottom float32 } {
		l, ok := paintedLabelContaining(snap, want)
		if !ok {
			t.Fatalf("找不到 %q 的绘制文字", want)
		}
		return struct{ top, bottom float32 }{l.Bounds.Y, l.Bounds.Y + l.Bounds.Height}
	}
	first := label("一级标题")
	body := label("正文一")
	second := label("二级标题")
	third := label("三级标题")
	bodyTwo := label("正文二")
	item := label("项一")
	itemTwo := label("项二")
	tail := label("尾段")
	for _, tc := range []struct {
		name string
		gap  float32
		want float32
	}{
		{"标题到段落", body.top - first.bottom, 6},
		{"段落到标题", second.top - body.bottom, 14},
		{"标题到标题", third.top - second.bottom, 14},
		{"段落到列表", item.top - bodyTwo.bottom, 8},
		{"列表项之间", itemTwo.top - item.bottom, 2},
		{"列表到段落", tail.top - itemTwo.bottom, 9},
	} {
		if math.Abs(float64(tc.gap-tc.want)) > 1.5 {
			t.Fatalf("%s 间距 = %.2f, want %.2f", tc.name, tc.gap, tc.want)
		}
	}
}

func TestConversationMarkdownGapCollapsesCSSMargins(t *testing.T) {
	paragraph := mdBlock{kind: mdparse.Paragraph}
	heading := mdBlock{kind: mdparse.Heading, level: 2}
	item := mdBlock{kind: mdparse.Item}
	code := mdBlock{kind: mdparse.Code}
	for _, tc := range []struct {
		name string
		prev mdBlock
		cur  mdBlock
		gap  float32
	}{
		{"段落到段落", paragraph, paragraph, 8},
		{"段落到标题", paragraph, heading, 14},
		{"标题到段落", heading, paragraph, 6},
		{"标题到标题", heading, heading, 14},
		{"段落到代码", paragraph, code, 8},
		{"代码到段落", code, paragraph, 10},
		{"列表项到列表项", item, item, 2},
		{"列表到段落", item, paragraph, 9},
	} {
		if got := conversationMarkdownGap(tc.prev, tc.cur); got != tc.gap {
			t.Fatalf("%s = %.0f, want %.0f", tc.name, got, tc.gap)
		}
	}
}
