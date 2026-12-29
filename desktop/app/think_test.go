package app

import "testing"

func TestSplitThink(t *testing.T) {
	cases := []struct {
		in, thinking, answer string
		has                  bool
	}{
		{"hello", "", "hello", false},
		{"<think>想</think>答", "想", "答", true},
		{"答<think>还在想", "还在想", "答", true},
		{"答</think>", "", "答", false},
		{"<think>一</think>中<think>二</think>尾", "一\n\n二", "中尾", true},
	}
	for _, tc := range cases {
		got := SplitThink(tc.in)
		if got.Thinking != tc.thinking || got.Answer != tc.answer || got.HasThink != tc.has {
			t.Fatalf("SplitThink(%q) = %+v", tc.in, got)
		}
	}
}
