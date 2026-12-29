package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
)

// approvalState remembers form values that must survive a frame: which option
// the user chose and any free-form answer for a requestUserInput question.
type approvalState struct {
	questions map[string]*questionDraft
}

type questionDraft struct {
	selected string
	other    string
}

func approvalRequestKey(id json.RawMessage) string {
	return strings.TrimSpace(string(bytes.TrimSpace(id)))
}

func (a *approvalState) question(requestID json.RawMessage, index int, q app.UserQuestion) *questionDraft {
	if a.questions == nil {
		a.questions = map[string]*questionDraft{}
	}
	key := fmt.Sprintf("%s\x00%d\x00%s", approvalRequestKey(requestID), index, q.ID)
	draft := a.questions[key]
	if draft == nil {
		draft = &questionDraft{}
		a.questions[key] = draft
	}
	return draft
}

// approvalCardsView declares all pending requests between the conversation
// and the composer. Requests are a stack rather than a modal so the user can
// see the context they are approving alongside the card.
func (m *Model) approvalCardsView() {
	cards := m.S.ApprovalCards()
	if len(cards) == 0 {
		return
	}
	vui.Column().FillWidth().Gap(8).PadX(16).PadY(8).Children(func() {
		for i := range cards {
			vui.KeyInt(i)
			m.approvalCardView(cards[i])
		}
	})
}

func (m *Model) approvalCardView(card app.ApprovalCard) {
	t := vui.PageTheme()
	box := vui.Column().FillWidth().Gap(7).Pad(12).Background(t.Card).Border(1, t.Border).Radius(8)
	box.Children(func() {
		vui.Row().FillWidth().Gap(8).Children(func() {
			vui.Text(card.Title).Bold().Grow(1)
			if !card.IsCurrent && card.ThreadLabel != "" {
				vui.Badge("其它会话 · " + card.ThreadLabel)
			}
		})

		if card.Command != "" {
			vui.Text(card.Command).Mono()
		}
		if card.Reason != "" {
			vui.Text(card.Reason).Muted()
		}
		if card.Cwd != "" {
			vui.Text("目录：" + card.Cwd).Muted().Ellipsis()
		}
		if len(card.RiskTags) > 0 {
			vui.Text("高风险 · " + strings.Join(card.RiskTags, " · ")).Color(t.Danger).Bold()
		}
		if card.GrantRoot != "" {
			vui.Text("授权范围：" + card.GrantRoot).Muted()
		}
		for i := range card.Changes {
			vui.KeyInt(i)
			change := card.Changes[i]
			label := change.Path
			if change.Kind != "" {
				label = change.Kind + " · " + label
			}
			vui.Text(label)
		}
		if len(card.Permissions) > 0 {
			vui.Text(prettyJSON(card.Permissions)).Mono()
		}
		if card.Message != "" {
			vui.Text(card.Message).Muted()
		}

		switch card.Kind {
		case app.ApprovalCommand, app.ApprovalFile:
			m.approvalDecisionButtons(card)
		case app.ApprovalPermissions:
			m.permissionButtons(card)
		case app.ApprovalUserInput:
			m.userInputForm(card)
		case app.ApprovalElicitation:
			vui.Row().Gap(6).Children(func() {
				if vui.Button("拒绝").Small().Clicked() {
					_ = m.S.RespondElicitation(m.Context(), card.Request.ID, "decline")
				}
				if vui.Button("取消").Small().Clicked() {
					_ = m.S.RespondElicitation(m.Context(), card.Request.ID, "cancel")
				}
			})
		default:
			if vui.Button("拒绝").Small().Clicked() {
				_ = m.S.RejectUnknown(m.Context(), card.Request.ID)
			}
		}
	})
	// The card owns Escape while the keyboard is inside it, matching the Web
	// shortcut: decline the first approvable request rather than closing the
	// surrounding window.
	if box.Shortcut(0, "escape") {
		_, _ = m.S.DenyFirstEsc(m.Context())
	}
}

func (m *Model) approvalDecisionButtons(card app.ApprovalCard) {
	vui.Row().Gap(6).Children(func() {
		if vui.Button("允许一次").Small().Primary().Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "accept")
		}
		if vui.Button("本会话都允许").Small().Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "session")
		}
		if card.HasAmendment {
			if vui.Button("始终允许此命令").Small().Clicked() {
				_ = m.S.Approve(m.Context(), card.Request.ID, "amend")
			}
		}
	})
	vui.Row().Gap(6).Children(func() {
		if vui.Button("拒绝").Small().Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "decline")
		}
		if vui.Button("取消本回合").Small().Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "cancel")
		}
	})
}

func (m *Model) permissionButtons(card app.ApprovalCard) {
	vui.Row().Gap(6).Children(func() {
		if vui.Button("仅本回合允许").Small().Primary().Clicked() {
			_ = m.S.RespondPermission(m.Context(), card.Request.ID, "turn")
		}
		if vui.Button("本会话允许").Small().Clicked() {
			_ = m.S.RespondPermission(m.Context(), card.Request.ID, "session")
		}
		if vui.Button("拒绝").Small().Clicked() {
			_ = m.S.RespondPermission(m.Context(), card.Request.ID, "deny")
		}
	})
}

func (m *Model) userInputForm(card app.ApprovalCard) {
	answers := map[string][]string{}
	for i := range card.Questions {
		q := card.Questions[i]
		vui.KeyInt(i)
		draft := m.approvals.question(card.Request.ID, i, q)
		vui.Column().FillWidth().Gap(4).Children(func() {
			if q.Header != "" {
				vui.Text(q.Header).Muted().Small()
			}
			vui.Text(q.Question)
			if len(q.Options) > 0 {
				vui.RadioGroup().Children(func() {
					for j := range q.Options {
						opt := q.Options[j]
						vui.KeyInt(j)
						vui.Row().Items(vui.Center).Gap(6).Children(func() {
							vui.Radio(&draft.selected, opt.Label, opt.Label)
							if opt.Description != "" {
								vui.Text(opt.Description).Muted().Small()
							}
						})
					}
				})
			}
			if q.IsOther || len(q.Options) == 0 {
				other := vui.TextField(&draft.other, "其他回答", "输入回答…")
				if q.IsSecret {
					other.Secure()
				}
			}
			answer := strings.TrimSpace(draft.selected)
			if strings.TrimSpace(draft.other) != "" {
				answer = strings.TrimSpace(draft.other)
			}
			if answer != "" {
				answers[q.ID] = []string{answer}
			}
		})
	}
	vui.Row().Gap(6).Children(func() {
		if vui.Button("提交").Small().Primary().Clicked() {
			_ = m.S.SubmitUserInput(m.Context(), card.Request.ID, answers)
		}
		if vui.Button("跳过").Small().Clicked() {
			_ = m.S.SkipUserInput(m.Context(), card.Request.ID)
		}
	})
}

func prettyJSON(raw json.RawMessage) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return strings.TrimSpace(string(raw))
	}
	formatted, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return string(formatted)
}
