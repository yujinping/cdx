package ui

import (
	vui "github.com/vivaui/viva/ui"
)

// chatView declares the conversation column. The message stream, the turn
// rail and the process folding arrive with the chat task; this skeleton shows
// the pane and its empty state.
func (m *Model) chatView() {
	t := vui.PageTheme()
	vui.Column().Grow(1).FillHeight().Pad(16).Gap(8).Children(func() {
		vui.Text("会话").Bold()
		if m.S.Current == nil || len(m.S.Current.Turns) == 0 {
			vui.Text("开始新对话").Color(t.MutedForeground)
		}
	})
}

// chatState is the conversation pane's widget state (scroll, folding, rail).
type chatState struct{}
