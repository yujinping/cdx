package app

import (
	"strings"
	"testing"
)

func TestFinalAnswerPreview(t *testing.T) {
	cases := []struct {
		name  string
		items []Item
		want  string
	}{
		{"empty", nil, "回合已完成"},
		{"last agent wins", []Item{
			{Type: "agentMessage", Text: "first"},
			{Type: "userMessage", Text: "question"},
			{Type: "agentMessage", Text: "second"},
		}, "second"},
		{"think stripped", []Item{
			{Type: "agentMessage", Text: "<think>想很多</think>最终答案"},
		}, "最终答案"},
		{"think only falls back", []Item{
			{Type: "agentMessage", Text: "<think>只想不答</think>"},
		}, "回合已完成"},
		{"whitespace collapsed", []Item{
			{Type: "agentMessage", Text: "第一行\n\n  第二行\t尾"},
		}, "第一行 第二行 尾"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FinalAnswerPreview(tc.items); got != tc.want {
				t.Fatalf("FinalAnswerPreview = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFinalAnswerPreviewTruncatesTo120Runes(t *testing.T) {
	got := FinalAnswerPreview([]Item{{Type: "agentMessage", Text: strings.Repeat("答", 200)}})
	if r := []rune(got); len(r) != 120 {
		t.Fatalf("preview length = %d, want 120", len(r))
	}
}

func TestTurnCompletedReportsCompletionNotice(t *testing.T) {
	s, _ := testState()
	s.Threads = append(s.Threads, ThreadRow{ID: "t2", Name: "另一个会话"})
	var got []CompletionNotice
	s.OnTurnCompleted = func(n CompletionNotice) { got = append(got, n) }
	s.ApplyEvent(notification("turn/completed", "t2", map[string]any{
		"threadId": "t2",
		"turn": map[string]any{
			"id": "turn2", "status": "completed",
			"items": []any{map[string]any{"id": "i1", "type": "agentMessage", "text": "做完了"}},
		},
	}))
	if len(got) != 1 {
		t.Fatalf("notices = %d, want 1", len(got))
	}
	n := got[0]
	if n.ThreadID != "t2" || n.Title != "另一个会话" || n.Preview != "做完了" {
		t.Fatalf("notice = %+v", n)
	}
}

func TestCompletionNoticeTitleFallsBackToIDThenCDX(t *testing.T) {
	s, _ := testState()
	if n := s.completionNotice("abcdefghijklmnop", nil); n.Title != "abcdefgh" {
		t.Fatalf("unknown thread title = %q", n.Title)
	}
	if n := s.completionNotice("", nil); n.Title != "CDX" {
		t.Fatalf("empty thread title = %q", n.Title)
	}
}
