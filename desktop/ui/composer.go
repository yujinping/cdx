package ui

import (
	vui "github.com/vivaui/viva/ui"
)

// composerView declares the message box at the bottom of the conversation.
// Completions, queueing, the model and permission pickers, the branch row and
// attachments arrive with the composer task; this is the text binding and send.
func (m *Model) composerView() {
	t := vui.PageTheme()
	m.syncDraft()
	vui.Row().FillWidth().Pad(12).Gap(8).Background(t.Background).Children(func() {
		vui.TextArea(&m.draftField, "消息", "输入消息…").Height(76).Grow(1)
		col := vui.Column().Gap(6)
		col.Children(func() {
			if vui.Button("发送").Small().Primary().Clicked() {
				if err := m.S.Send(m.Context()); err != nil {
					m.toast(err.Error())
				}
			}
		})
	})
}

// composerState is the composer's widget state (popups, pickers).
type composerState struct{}
