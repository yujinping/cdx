package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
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
	vui.Column().FillWidth().MaxWidth(1040).Self(vui.Center).Gap(8).PadSides(8, 20, 8, 20).Children(func() {
		for i := range cards {
			vui.KeyInt(i)
			m.approvalCardView(cards[i])
		}
	})
}

func (m *Model) approvalCardView(card app.ApprovalCard) {
	t := vui.PageTheme()
	// .approval: 11px 13px, 11px radius, the warn-tinted hairline and the
	// raised shadow the Web keeps on the card.
	// The border keeps the dark --warn yellow at 32% in both themes, as the
	// stylesheet's `rgba(234, 179, 8, 0.32)` does.
	box := vui.Column().FillWidth().PadSides(11, 13, 11, 13).Gap(6).Background(t.Card).
		Border(1, gfx.RGBA(234, 179, 8, 0.32)).Radius(11).Shadow(gfx.ShadowLG)
	box.Children(func() {
		// .approval-head: the h4's 20px line and its 6px bottom margin, so the
		// command block that follows sits 12px below the title as it does in CSS.
		vui.Row().FillWidth().Gap(8).PadBottom(6).Children(func() {
			vui.Text(card.Title).Bold().FontSize(13).LineHeight(20).Color(t.Warning).Grow(1)
			if !card.IsCurrent && card.ThreadLabel != "" {
				vui.Badge("其它会话 · " + card.ThreadLabel)
			}
		})

		if len(card.RiskTags) > 0 {
			vui.Text("高风险 · " + strings.Join(card.RiskTags, " · ")).Color(t.Danger).Bold()
		}
		if card.Command != "" {
			// .cmd-line: 12.5px mono, 9px 12px, its own fill, the "$ " prefix in
			// the muted colour (.cmd-line::before).
			vui.Column().FillWidth().PadSides(9, 12, 9, 12).Background(m.cmdBg()).Radius(8).Children(func() {
				vui.Row().FillWidth().Gap(6).Children(func() {
					vui.Text("$").Mono().FontSize(12.5).LineHeight(19).Color(m.muted2())
					vui.Text(card.Command).Mono().FontSize(12.5).LineHeight(19).Grow(1)
				})
			})
		}
		if card.Cwd != "" {
			// .cmd-meta: 11px mono, 5px 12px, a hairline under the directory.
			vui.Column().FillWidth().Children(func() {
				vui.Row().FillWidth().PadSides(5, 12, 5, 12).Children(func() {
					vui.Text(card.Cwd).Mono().FontSize(11).LineHeight(13).Color(m.muted2()).Ellipsis()
				})
				vui.Row().FillWidth().Height(1).Background(m.borderSoft())
			})
		}
		if card.Reason != "" {
			vui.Text(card.Reason).FontSize(12.5).Color(t.MutedForeground)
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
			vui.Row().Gap(8).PadTop(4).Children(func() {
				if approvalButton("拒绝").Clicked() {
					_ = m.S.RespondElicitation(m.Context(), card.Request.ID, "decline")
				}
				if approvalButton("取消").Clicked() {
					_ = m.S.RespondElicitation(m.Context(), card.Request.ID, "cancel")
				}
			})
		default:
			if approvalButton("拒绝").Clicked() {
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

// approvalButton is the Web UI's .approval-actions .btn: 12.5px, 6px 11px,
// 33px tall, 9px radius.
func approvalButton(label string) vui.Box {
	return vui.Button(label).Small().FontSize(12.5).Height(33).Radius(9).PadSides(6, 11, 6, 11)
}

// approvalDangerButton is .btn.danger: a red-ink button on a pale red fill in
// the light theme, a translucent red on the dark one.
func (m *Model) approvalDangerButton(label string) vui.Box {
	btn := approvalButton(label).DangerOutline()
	if m.Dark() {
		return btn.Color(gfx.RGB24(0xfca5a5)).Border(1, gfx.RGBA(248, 113, 113, 0.45)).
			Background(gfx.RGBA(248, 113, 113, 0.13))
	}
	return btn.Color(gfx.RGB24(0xb91c1c)).Border(1, gfx.RGB24(0xfca5a5)).Background(gfx.RGB24(0xfef2f2))
}

func (m *Model) approvalDecisionButtons(card app.ApprovalCard) {
	// .approval-actions: gap 8, 10px above the row (6 of card gap + 4 pad).
	vui.Row().Gap(8).PadTop(4).Children(func() {
		if approvalButton("允许一次").Primary().Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "accept")
		}
		if approvalButton("本会话都允许").Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "session")
		}
		if card.HasAmendment {
			if approvalButton("始终允许此命令").Clicked() {
				_ = m.S.Approve(m.Context(), card.Request.ID, "amend")
			}
		}
		if m.approvalDangerButton("拒绝").Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "decline")
		}
		if approvalButton("取消本回合").Clicked() {
			_ = m.S.Approve(m.Context(), card.Request.ID, "cancel")
		}
	})
}

func (m *Model) permissionButtons(card app.ApprovalCard) {
	vui.Row().Gap(8).PadTop(4).Children(func() {
		if approvalButton("仅本回合允许").Primary().Clicked() {
			_ = m.S.RespondPermission(m.Context(), card.Request.ID, "turn")
		}
		if approvalButton("本会话允许").Clicked() {
			_ = m.S.RespondPermission(m.Context(), card.Request.ID, "session")
		}
		if m.approvalDangerButton("拒绝").Clicked() {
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
	vui.Row().Gap(8).PadTop(4).Children(func() {
		if approvalButton("提交").Primary().Clicked() {
			_ = m.S.SubmitUserInput(m.Context(), card.Request.ID, answers)
		}
		if approvalButton("跳过").Clicked() {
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
