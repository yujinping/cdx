package app

import (
	"encoding/json"
	"strings"
)

// CompletionNotice describes a finished turn for the OS notification sink: the
// thread it belongs to, the label shown as the notification title, and a
// one-line preview of the answer.
type CompletionNotice struct {
	ThreadID string
	Title    string
	Preview  string
}

// FinalAnswerPreview returns the last agent answer of a finished turn as one
// line (whitespace collapsed, 120 runes at most), or "回合已完成" when the turn
// produced no visible answer. It mirrors public/app.js completionPreview().
func FinalAnswerPreview(items []Item) string {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Type != "agentMessage" {
			continue
		}
		text := firstNonEmpty(it.Text, it.Message)
		if answer := strings.TrimSpace(SplitThink(text).Answer); answer != "" {
			return collapseSpace(answer, 120)
		}
	}
	return "回合已完成"
}

// completionNotice builds the notification payload for a finished turn. The
// title falls back to the first 8 characters of the id and then to "CDX", as
// the Web UI's threadLabelById() does.
func (s *State) completionNotice(id string, raw []json.RawMessage) CompletionNotice {
	title := "CDX"
	if row := s.ThreadByID(id); row != nil {
		title = ThreadLabel(*row)
	} else if r := []rune(id); len(r) > 0 {
		if len(r) > 8 {
			r = r[:8]
		}
		title = string(r)
	}
	items := make([]Item, 0, len(raw))
	for _, r := range raw {
		if it := decodeItem(r); it.Type != "" {
			items = append(items, it)
		}
	}
	if len(items) == 0 && s.Current != nil && id != "" && id == s.CurrentID {
		for _, turn := range s.Current.Turns {
			items = append(items, turn.Items...)
		}
	}
	return CompletionNotice{ThreadID: id, Title: title, Preview: FinalAnswerPreview(items)}
}

// collapseSpace turns every run of whitespace into one space and keeps at most
// max runes, so a whole answer fits one notification body line.
func collapseSpace(s string, max int) string {
	out := strings.Join(strings.Fields(s), " ")
	if max <= 0 {
		return out
	}
	r := []rune(out)
	if len(r) <= max {
		return out
	}
	return string(r[:max])
}
