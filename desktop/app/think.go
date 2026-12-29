package app

import (
	"regexp"
	"strings"
)

// ThinkParts is the result of splitting a leaked  thinking… block out of a
// model's text: the thinking that was moved aside and the answer that is left.
type ThinkParts struct {
	Thinking string
	Answer   string
	HasThink bool
	Open     bool
}

var (
	reThinkOpen  = regexp.MustCompile(`(?i)<think\b[^>]*>`)
	reThinkClose = regexp.MustCompile(`(?i)</think\b[^>]*>|</thin[^>]*>`)
)

// HasThinkMarkup reports whether text carries  thinking… markup at all.
func HasThinkMarkup(text string) bool {
	return reThinkOpen.MatchString(text) || reThinkClose.MatchString(text)
}

// SplitThink mirrors public/think.js: it moves every  thinking… block out of
// the answer, keeping unclosed blocks (streaming) and dropping stray closers.
func SplitThink(text string) ThinkParts {
	if !HasThinkMarkup(text) {
		return ThinkParts{Answer: text}
	}
	rest := text
	var blocks []string
	open := false
	for guard := 0; guard < 50; guard++ {
		loc := reThinkOpen.FindStringIndex(rest)
		if loc == nil {
			break
		}
		after := rest[loc[1]:]
		cl := reThinkClose.FindStringIndex(after)
		if cl == nil {
			blocks = append(blocks, after)
			rest = rest[:loc[0]]
			open = true
			break
		}
		blocks = append(blocks, after[:cl[0]])
		rest = rest[:loc[0]] + after[cl[1]:]
	}
	answer := strings.TrimSpace(reThinkClose.ReplaceAllString(rest, ""))
	thinking := strings.TrimSpace(strings.Join(blocks, "\n\n"))
	return ThinkParts{Thinking: thinking, Answer: answer, HasThink: thinking != "" || open, Open: open}
}
