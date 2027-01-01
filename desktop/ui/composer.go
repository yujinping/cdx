package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// composerState is the composer's widget state that must survive a frame:
// which pickers are open, the full-access confirmation, the file drop target
// and the branch load bookkeeping.
type composerState struct {
	permMenu      bool
	modelMenu     bool
	effortMenu    bool
	effortPicked  bool
	branchMenu    bool
	workspaceMenu bool
	usageMenu     bool

	// Full-access needs an explicit acknowledgement before it takes effect.
	riskOpen bool
	riskAck  bool

	// switchReq is the pending provider-switch confirmation both send entry
	// points share; autoSendDeclined is the auto-send message the user
	// cancelled, kept so the next frame does not ask again.
	switchReq        *app.ProviderSwitchRequired
	autoSendDeclined *app.QueuedMessage

	// The composer is the drop target for images dragged from the system.
	drop vui.FileDropState

	// branchesFor is the workspace whose branches were last requested.
	branchesFor string

	// completionList is the skill popup's list: it measures and scrolls the
	// rows while the popup stays open. completionShown and completionQuery are
	// the row scrolled into view last and the query those rows answer, and
	// completionOpen says the popup was drawn last paint.
	completionList  vui.ListState
	completionShown int
	completionQuery string
	completionOpen  bool

	// completionDismissed is the skill mention whose popup the user closed: it
	// stays closed until the mention changes (Esc, a press outside, losing the
	// keyboard focus).
	completionDismissed skillMention

	// inputID is the composer text area's identity, to tell whether it still
	// holds the keyboard focus.
	inputID gfx.ID
}

// skillMention names the / $ mention a skill popup belongs to: the same
// trigger, query and span keep a dismissed popup closed.
type skillMention struct {
	trigger string
	query   string
	start   int
	end     int
}

// effortLabels matches EFFORT_LABELS in the Web UI.
var effortLabels = map[string]string{
	"low": "低", "medium": "中", "high": "高",
	"xhigh": "极高", "max": "最大", "ultra": "超强",
}

func effortLabel(value string) string {
	if value == "" {
		return "默认"
	}
	if label, ok := effortLabels[value]; ok {
		return label
	}
	return value
}

// composerView declares the message box at the bottom of the conversation:
// the queue, the attachments, the picker row, the text area with send/stop,
// and the completion popup.
func (m *Model) composerView() {
	t := vui.PageTheme()
	m.syncDraft()
	m.runAutoSend()
	m.syncCompletion()
	m.ensureBranches()

	// #composer-wrap: padding 10px 20px 12px; the branch bar above the card
	// carries a -4px top margin, so the wrap starts 6px down while it shows.
	top := float32(10)
	if m.hasComposerMetaRow() {
		top = 6
	}
	vui.Column().FillWidth().PadSides(top, 20, 12, 20).Background(t.Background).Children(func() {
		vui.Column().FillWidth().MaxWidth(contentMax).Self(vui.Center).Children(func() {
			m.composerBranchBar()
			m.composerQueueView()
			card := m.composerCard()
			m.completionView(card)
			m.composerHintView()
		})
	})
	m.composerRiskModal()
	m.composerSwitchModal()
}

// composerHintView is the empty stats line under the card (#composer-wrap
// .hint: 8px above, 20px tall). The Web UI keeps it even when it has no pills,
// and the composer card sits on it.
func (m *Model) composerHintView() {
	vui.Column().FillWidth().PadTop(8).Children(func() {
		// The drop hint takes the hint line's fixed 20px, so hovering a file
		// over the composer does not move the card under the pointer.
		if m.composer.drop.Over() {
			vui.Text("松开以添加图片附件").Small().Muted().Height(20)
			return
		}
		vui.Row().FillWidth().Height(20)
	})
}

// composerBranchBar is the row above the input card: the workspace, the branch
// and the turn/usage pills (the Web UI's .branch-bar).
func (m *Model) composerBranchBar() {
	if m.S == nil {
		return
	}
	if !m.hasComposerMetaRow() {
		return
	}
	// .branch-bar: 28px of content, 2px below (its -4px top margin is the
	// wrap's padding above), 6px between its pills.
	vui.Row().FillWidth().Height(30).PadBottom(2).Items(vui.Center).Gap(6).Children(func() {
		m.workspacePicker()
		m.branchPicker()
		vui.Row().Grow(1)
		m.turnsView()
		m.usageCapsuleView()
	})
}

// composerWorkspaceVisible mirrors the Web UI's paintWorkspacePick: the
// workspace control is shown when there is a workspace, and either a new
// conversation can still pick one or the workspace is a git repository.
func (m *Model) composerWorkspaceVisible() bool {
	if m.S.CurrentCwd() == "" {
		return false
	}
	canPick := m.S.CurrentID == "" && !(m.S.Current != nil && m.S.Current.Running)
	repo := m.S.Git.Branches != nil && m.S.Git.Branches.Repo
	return canPick || repo
}

// hasComposerMetaRow mirrors the Web UI's updateMetaRow: the branch row exists
// when a workspace, a branch, a turn count or a usage snapshot has something
// to show.
func (m *Model) hasComposerMetaRow() bool {
	if m.composerWorkspaceVisible() {
		return true
	}
	if m.S.CurrentCwd() != "" && m.S.Git.Branches != nil && m.S.Git.Branches.Repo {
		return true
	}
	if cur := m.S.Current; cur != nil && len(cur.Turns) > 0 {
		return true
	}
	u := &m.S.Usage
	return usageChoiceIndex(u) >= 0
}

// composerCard is the rounded input box: the attachments, the text area and
// the toolbar row under it (#composer in the Web UI).
func (m *Model) composerCard() vui.Box {
	t := vui.PageTheme()
	return vui.Column().FillWidth().Border(1, t.Border).Radius(16).Background(t.CardElevated).
		PadSides(12, 12, 8, 12).Children(func() {
		m.composerAttachmentsView()
		m.composerInputView()
		m.composerFootView()
	})
}

// sendButtonIcon picks the composer's primary button: a solid square while a
// turn runs and the composer is empty (clicking stops it), the send arrow when
// there is input (running turns queue it) or the turn is idle.
func sendButtonIcon(running, hasInput bool) gfx.Icon {
	if running && !hasInput {
		return StopSquare
	}
	return ArrowUp
}

// composerFootView is the toolbar inside the composer card: permissions on the
// left, model, effort and send on the right (.composer-foot).
func (m *Model) composerFootView() {
	// .composer-foot is 2px 4px 2px 2px under an inline-level textarea, whose
	// baseline leaves the 6px the Web card shows between the field and the
	// toolbar; the padding stands in for it so the send button lanes line up.
	vui.Row().FillWidth().Items(vui.Center).Gap(8).PadSides(8, 4, 2, 2).Children(func() {
		m.permissionPicker()
		vui.Row().Grow(1)
		m.modelPicker()
		m.effortPicker()
		// refreshSendButton in the Web UI: a running turn with an empty
		// composer offers 停止; anything typed while it runs turns the button
		// back into 发送 and queues the message. Empty and idle is a disabled
		// send (opacity .36).
		hasInput := strings.TrimSpace(m.draftField.Text()) != "" || strings.TrimSpace(m.S.Draft()) != "" ||
			len(m.S.DraftImages()) > 0
		running := m.S.Current != nil && m.S.Current.Running
		if running && !hasInput {
			if vui.Button("").Icon(sendButtonIcon(running, hasInput)).IconOnly().Label("停止").Tooltip("停止本轮").
				Primary().Radius(999).Width(34).Height(34).Clicked() {
				if err := m.S.Stop(m.Context()); err != nil {
					m.toast(err.Error())
				}
			}
			return
		}
		tip := "发送（Enter）"
		if running {
			tip = "发送并排队（Enter）"
		}
		send := vui.Button("").Icon(sendButtonIcon(running, hasInput)).IconOnly().Label("发送").Tooltip(tip).
			Primary().Radius(999).Width(34).Height(34).Disabled(!hasInput)
		if send.Clicked() {
			m.submitComposer()
		}
	})
}

// runAutoSend sends the message a finished turn queued for automatic sending.
func (m *Model) runAutoSend() {
	if m.S == nil || m.S.AutoSend == nil {
		return
	}
	if m.composer.switchReq != nil || m.S.AutoSend == m.composer.autoSendDeclined {
		return
	}
	m.dispatchSend(m.S.SendAuto)
	m.resetDraft()
}

// resetDraft makes the text field mirror the state after Send/SendAuto
// cleared the draft.
func (m *Model) resetDraft() {
	m.draftField.SetText(m.S.Draft())
	m.draft = m.S.Draft()
}

// submitComposer sends what the text field holds. /cost is an affordance of
// the composer rather than a message: it opens 设置 → 优化.
func (m *Model) submitComposer() {
	if m.S == nil || m.composer.switchReq != nil {
		return
	}
	m.syncDraft()
	if strings.TrimSpace(m.S.Draft()) == "/cost" {
		m.S.SetDraft("")
		m.S.CloseCompletion()
		m.resetDraft()
		m.openSettingsTab(settingsTabOptimize)
		return
	}
	m.dispatchSend(m.S.Send)
	m.S.CloseCompletion()
	m.resetDraft()
}

// dispatchSend is the single pre-send fork for both entry points: a
// ProviderSwitchRequired opens the confirmation modal instead of sending or
// toasting; only the modal's 确认切换 calls SendConfirmed.
func (m *Model) dispatchSend(send func(context.Context) error) {
	err := send(m.Context())
	var req *app.ProviderSwitchRequired
	if errors.As(err, &req) {
		m.composer.switchReq = req
		return
	}
	if err != nil {
		m.toast(err.Error())
	}
}

// cancelProviderSwitch closes the confirmation without touching the thread,
// the selection or the draft; a pending auto-send stays queued but is not
// re-asked every frame.
func (m *Model) cancelProviderSwitch() {
	if m.S != nil && m.S.AutoSend != nil {
		m.composer.autoSendDeclined = m.S.AutoSend
	}
	m.composer.switchReq = nil
}

// composerSwitchModal confirms the provider switch: it names the current and
// target providers and spells out that the whole session context goes to the
// target. A running turn keeps the modal open to confirm again later.
func (m *Model) composerSwitchModal() {
	req := m.composer.switchReq
	if req == nil {
		return
	}
	open := true
	vui.Modal(&open, "切换 provider", vui.ModalSpec{Width: 460}, func() {
		vui.Column().FillWidth().Gap(8).Children(func() {
			current := firstNonEmpty(req.CurrentLabel, m.S.ProviderDisplayName(req.Current))
			target := firstNonEmpty(req.TargetLabel, m.S.ProviderDisplayName(req.Target))
			vui.Text("当前 provider：" + current).Small().Muted()
			vui.Text("目标 provider：" + target).Small().Muted()
			vui.Wrap("当前会话上下文将发送给 " + target + "，不能只发送新消息。")
		})
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.cancelProviderSwitch()
		}
		if vui.Button("确认切换").Small().Primary().Clicked() {
			err := m.S.SendConfirmed(m.Context())
			if errors.Is(err, app.ErrTurnRunning) {
				m.toast(err.Error())
				return
			}
			if err != nil {
				m.toast(err.Error())
			}
			m.composer.switchReq = nil
			m.composer.autoSendDeclined = nil
			m.resetDraft()
		}
	})
	if !open && m.composer.switchReq == req {
		m.cancelProviderSwitch()
	}
}

// composerKey handles the keys a completion popup takes, and Enter to send.
// Shift+Enter stays with the text area (a line break).
func (m *Model) composerKey(event gfx.KeyEvent) gfx.EventResult {
	c := &m.S.Completion
	switch event.Key {
	case gfx.KeyDown:
		if c.Open {
			m.S.MoveCompletion(1)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.KeyUp:
		if c.Open {
			m.S.MoveCompletion(-1)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.KeyTab:
		if c.Open && len(c.Items) > 0 {
			m.acceptCompletion()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.KeyEscape:
		if c.Open {
			m.dismissSkillCompletion()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		if m.handleEscape() {
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.KeyEnter:
		if event.Modifiers&gfx.ModifierShift != 0 {
			return gfx.EventResult{}
		}
		if c.Open && len(c.Items) > 0 {
			m.acceptCompletion()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		m.submitComposer()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

// acceptCompletion inserts the highlighted completion into the draft and puts
// the caret after it.
func (m *Model) acceptCompletion() {
	caret := m.S.AcceptCompletion()
	if caret < 0 {
		return
	}
	m.draftField.SetText(m.S.Draft())
	if ed := m.draftField.GetEditor(); ed != nil {
		at := ed.RuneIndex(caret)
		ed.SetSelection(text.Range{Start: at, End: at})
	}
	m.draft = m.S.Draft()
}

// caretBytes is the caret position as a byte offset, which is what the app
// model's token scanners count in.
func (m *Model) caretBytes() int {
	value := m.draftField.Text()
	ed := m.draftField.GetEditor()
	if ed == nil {
		return len(value)
	}
	return ed.ByteOffset(ed.Caret())
}

// syncCompletion opens, refilters or closes the @ file and /$ skill popup for
// what the composer holds now.
func (m *Model) syncCompletion() {
	if m.S == nil {
		return
	}
	value := m.draftField.Text()
	if m.S.Draft() != value {
		m.S.SetDraft(value)
	}
	caret := m.caretBytes()

	if query, _, _, ok := app.FileToken(value, caret); ok {
		c := m.S.Completion
		if c.Open && c.Kind == "file" && c.Query == query && c.End == caret {
			return
		}
		files, err := m.S.LoadFileCompletions(m.Context(), query)
		if err != nil {
			m.S.CloseCompletion()
			return
		}
		m.S.UpdateFileCompletion(caret, files)
		return
	}
	if trigger, query, start, end, _, ok := app.SkillToken(value, caret); ok {
		mention := skillMention{trigger: trigger, query: query, start: start, end: end}
		if m.composer.completionDismissed == mention {
			return
		}
		if m.S.Completion.Open && m.S.Completion.Kind == "skill" && !m.composerInputFocused() {
			m.dismissSkillCompletion()
			return
		}
		m.composer.completionDismissed = skillMention{}
		if _, err := m.S.EnsureSkills(m.Context()); err != nil {
			m.S.CloseCompletion()
			return
		}
		m.S.UpdateSkillCompletion(caret)
		return
	}
	m.composer.completionDismissed = skillMention{}
	if m.S.Completion.Open {
		m.S.CloseCompletion()
	}
}

// composerInputFocused reports whether the composer text area holds the
// keyboard, as last painted; before it is first declared it assumes it does.
func (m *Model) composerInputFocused() bool {
	if m.composer.inputID.IsZero() {
		return true
	}
	return vui.Canvas().Focused() == m.composer.inputID
}

// dismissSkillCompletion closes the popup and remembers the mention it
// belonged to, so the next paint does not open it again until the mention
// changes.
func (m *Model) dismissSkillCompletion() {
	c := m.S.Completion
	if c.Kind == "skill" {
		m.composer.completionDismissed = skillMention{trigger: c.Trigger, query: c.Query, start: c.Start, end: c.End}
	}
	m.S.CloseCompletion()
}

// ---------------------------------------------------------------- queue

// composerQueueView is the list of messages queued behind the running turn.
func (m *Model) composerQueueView() {
	if m.S == nil || m.S.Current == nil || len(m.S.Current.Queue) == 0 {
		return
	}
	ctx := m.Context()
	queue := m.S.Current.Queue
	vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
		vui.Text(fmt.Sprintf("排队 %d", len(queue))).Small().Muted()
		for i := range queue {
			vui.KeyInt(i)
			q := queue[i]
			vui.Row().Items(vui.Center).Gap(4).Grow(1).Children(func() {
				vui.Text(q.Text).Small().Ellipsis().Grow(1)
				if vui.Button("插队").Small().Ghost().Tooltip("插到当前回合").Clicked() {
					_ = m.S.SteerQueued(ctx, i)
				}
				if vui.Button("✕").Small().Ghost().Tooltip("移除排队消息").Clicked() {
					m.S.RemoveQueued(i)
				}
			})
		}
	})
}

// ---------------------------------------------------------------- attachments

// composerAttachmentsView shows the uploaded images attached to the draft.
func (m *Model) composerAttachmentsView() {
	imgs := m.S.DraftImages()
	if len(imgs) == 0 {
		return
	}
	vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
		for i := range imgs {
			vui.KeyInt(i)
			path := imgs[i]
			vui.Row().Items(vui.Center).Gap(4).Children(func() {
				vui.Text("图片 " + m.S.DraftImageName(path)).Small()
				if vui.Button("✕").Small().Ghost().Tooltip("移除附件").Clicked() {
					m.S.RemoveDraftImage(path)
				}
			})
		}
	})
}

// ---------------------------------------------------------------- controls

// workspacePicker switches the workspace a new conversation starts in. The
// options follow public/workspaces.js; management actions live only in the
// sidebar's workspace menu. Once a conversation starts it is read-only, and
// like the Web UI's paintWorkspacePick it only remains when the workspace is a
// git repository.
func (m *Model) workspacePicker() {
	if m.S == nil {
		return
	}
	cwd := m.S.CurrentCwd()
	if !m.composerWorkspaceVisible() {
		return
	}
	canPick := m.S.CurrentID == "" && !(m.S.Current != nil && m.S.Current.Running)
	t := vui.PageTheme()
	name := filepath.Base(cwd)
	if !canPick {
		vui.Row().Items(vui.Center).Gap(4).PadX(4).Children(func() {
			vui.Icon(Workspace).Width(14).Height(14).Color(t.MutedForeground)
			vui.Text(name).FontSize(12).Color(t.MutedForeground)
		})
		return
	}
	ctx := m.Context()
	btn := pickerButton(name, Workspace)
	if btn.Clicked() {
		m.composer.workspaceMenu = !m.composer.workspaceMenu
	}
	vui.Menu(btn, &m.composer.workspaceMenu, func(menu *vui.MenuItems) {
		for _, choice := range app.WorkspaceChoices(m.S.Workspaces, cwd, m.S.Hidden) {
			item := menu.Item(choice.Label).Checked(choice.Value == cwd)
			if choice.Desc != "" {
				item = item.Description(choice.Desc)
			}
			if item.Clicked() {
				m.S.SelectWorkspace(ctx, choice.Value)
				m.expandWorkspace(choice.Value)
			}
		}
	})
}

// ensureBranches loads the branch list for the workspace a new session would
// start in; a session that already started keeps its own branch.
func (m *Model) ensureBranches() {
	if m.S == nil || m.S.CurrentID != "" {
		return
	}
	cwd := m.S.CurrentCwd()
	if cwd == "" || m.composer.branchesFor == cwd {
		return
	}
	m.composer.branchesFor = cwd
	_ = m.S.LoadBranches(m.Context())
}

// branchPicker switches the local branch while the session has not started;
// afterwards the branch is shown read-only.
func (m *Model) branchPicker() {
	g := m.S.Git.Branches
	if g == nil || !g.Repo {
		return
	}
	name := g.Branch
	if name == "" {
		if g.Detached {
			name = "游离 HEAD"
		} else {
			name = "HEAD"
		}
	}
	t := vui.PageTheme()
	if m.S.CurrentID != "" {
		vui.Row().Items(vui.Center).Gap(4).PadX(4).Children(func() {
			vui.Icon(GitBranch)
			vui.Text(name).FontSize(12).Color(t.MutedForeground)
		})
		return
	}
	btn := pickerButton(name, GitBranch)
	if btn.Clicked() {
		m.composer.branchMenu = !m.composer.branchMenu
	}
	vui.Menu(btn, &m.composer.branchMenu, func(menu *vui.MenuItems) {
		for i := range g.Branches {
			b := g.Branches[i]
			if menu.Item(b.Name).Checked(b.Name == g.Branch).Clicked() {
				_ = m.S.CheckoutBranch(m.Context(), b.Name)
			}
		}
	})
}

// modelPicker picks the (source, provider, model) triple the next turn runs
// on. The first menu lists (source, provider) groups, with the source name
// when provider display names collide. Each submenu lists only that group's
// model names; its option metadata still carries the source, provider, and
// model so the same model under two sources stays two items, and only the
// current triple is checked.
// Disabled items show their reason and cannot be chosen. Clicking only changes
// the pending selection; no RPC is sent.
func (m *Model) modelPicker() {
	groups := m.S.ModelMenu()
	label := selectedModelLabel(groups)
	if label == "" {
		label = "(跟随 config)"
	}
	btn := pickerButton(label, gfx.Icon{})
	if btn.Clicked() {
		m.composer.modelMenu = !m.composer.modelMenu
	}
	vui.Menu(btn, &m.composer.modelMenu, func(menu *vui.MenuItems) {
		for gi, group := range groups {
			if gi > 0 {
				menu.Separator()
			}
			menu.Sub(group.Label, func(submenu *vui.MenuItems) {
				for _, opt := range group.Options {
					if opt.Model.Disabled {
						item := submenu.Item(firstNonEmpty(opt.Model.Label, opt.Model.Value)).Disabled(true)
						if desc := modelMenuDescription(opt.Model); desc != "" {
							item = item.Description(desc)
						}
						// An unavailable cdx-managed account offers its own
						// login action right under the disabled models.
						if opt.Model.LoginSupported && opt.Model.Instance != "" {
							name := firstNonEmpty(opt.Model.SourceLabel, opt.Model.Instance)
							if submenu.Item("登录 " + name + "…").Description("在浏览器中完成账号授权").Clicked() {
								m.startModelLogin(opt.Model.Instance)
							}
						}
						continue
					}
					item := submenu.Item(firstNonEmpty(opt.Model.Label, opt.Model.Value)).Checked(opt.Selected)
					if desc := modelMenuDescription(opt.Model); desc != "" {
						item = item.Description(desc)
					}
					if item.Clicked() {
						m.S.SetModelChoice(api.ModelSelection{
							Source:   opt.Model.Source,
							Provider: opt.Model.Provider,
							Model:    opt.Model.Value,
						})
					}
				}
			})
		}
	})
}

// selectedModelLabel is the picker trigger: the selected leaf's full label
// (including the source tag when the provider display name collides).
func selectedModelLabel(groups []app.ModelMenuGroup) string {
	for _, group := range groups {
		for _, opt := range group.Options {
			if opt.Selected {
				return opt.Label
			}
		}
	}
	return ""
}

// modelMenuDescription is a leaf's second line: a disabled item always shows
// why it cannot be picked, an enabled one carries its catalog description.
func modelMenuDescription(mo api.Model) string {
	base := mo.Description
	if mo.Disabled {
		base = firstNonEmpty(mo.DisabledReason, mo.Description)
	}
	parts := []string{}
	if base != "" {
		parts = append(parts, base)
	}
	// 菜单副行只提示真正有用的一条：模型能不能看图。工具能力是 cdx 托管模型的
	// 常态，逐项「支持/未知/不支持」会撑出一长串说明；未知也不当成支持。
	if mo.VisionInput == "supported" {
		parts = append(parts, "支持图片")
	}
	return strings.Join(parts, " · ")
}

// effortOptions is the model's allowed effort list, defaulting to the four
// presets the Web UI offers when a model does not name its own.
func (m *Model) effortOptions() []string {
	if mo := m.S.ModelOption(); mo != nil && len(mo.Efforts) > 0 {
		return mo.Efforts
	}
	return []string{"low", "medium", "high", "xhigh"}
}

// effectiveEffort mirrors the Web UI's effort dropdown (buildEffortOptions):
// until the user picks a value in this session, the model's defaultEffort is
// shown as the selection, so a fresh window reads 高 rather than 默认.
func (m *Model) effectiveEffort() string {
	if m.composer.effortPicked {
		return m.S.Effort
	}
	mo := m.S.ModelOption()
	if mo == nil || mo.DefaultEffort == "" {
		return ""
	}
	for _, e := range m.effortOptions() {
		if e == mo.DefaultEffort {
			return e
		}
	}
	return ""
}

// effortPicker picks the reasoning effort; 默认 follows the model's default.
func (m *Model) effortPicker() {
	cur := m.effectiveEffort()
	btn := pickerButton(effortLabel(cur), gfx.Icon{})
	if btn.Clicked() {
		m.composer.effortMenu = !m.composer.effortMenu
	}
	vui.Menu(btn, &m.composer.effortMenu, func(menu *vui.MenuItems) {
		if menu.Item("默认").Checked(cur == "").Clicked() {
			m.S.SetEffort("")
			m.composer.effortPicked = true
		}
		for _, value := range m.effortOptions() {
			if menu.Item(effortLabel(value)).Checked(cur == value).Clicked() {
				m.S.SetEffort(value)
				m.composer.effortPicked = true
			}
		}
	})
}

// permissionPicker picks one of the three permission presets. 完全权限 opens a
// confirmation first; it only takes effect after the acknowledgement is ticked.
// Every preset uses the same shield-with-check glyph; the colour tells them
// apart (见 permissionPresetColor), in the menu and on the trigger alike.
func permissionPresetIcon(string) gfx.Icon {
	return Shield
}

// permissionPresetColor is the shield tint per preset: green for 仅可查看,
// yellow for 工作区内修改 and the menu's destructive red for 完全权限. The
// yellow matches Web's --warn token (yellow-700 light, yellow-600 dark) so it
// never drifts toward the danger red next to it.
func permissionPresetColor(theme gfx.Theme, value string) gfx.Color {
	dark := themeIsDark(theme)
	switch value {
	case "read-only":
		if dark {
			return gfx.RGB24(0x3f9a61)
		}
		return gfx.RGB24(0x15803d)
	case "workspace-write":
		if dark {
			return gfx.RGB24(0xca8a04)
		}
		return gfx.RGB24(0xa16207)
	case "full-access":
		// Same red as the destructive menu row's text (Viva paints those rows
		// with theme.Danger), so icon and label read as one.
		return theme.Danger
	}
	return theme.MutedForeground
}

func themeIsDark(theme gfx.Theme) bool {
	return 0.2126*theme.Background.Red+0.7152*theme.Background.Green+0.0722*theme.Background.Blue < 0.5
}

func (m *Model) permissionPicker() {
	value := m.S.Permission
	if value == "" {
		value = app.DefaultPermission(m.S.Settings)
	}
	preset := app.PermissionPresetOf(value)
	fg := permissionPresetColor(*vui.PageTheme(), preset.Value)
	btn := m.pickerIconButton(preset.Label, permissionPresetIcon(preset.Value), fg).Tooltip("权限：" + preset.Label)
	if btn.Clicked() {
		m.composer.permMenu = !m.composer.permMenu
	}
	vui.Menu(btn, &m.composer.permMenu, func(menu *vui.MenuItems) {
		permissionMenuSurface(menu)
		for i := range app.PermissionPresets {
			p := app.PermissionPresets[i]
			item := menu.Item(p.Label).Icon(permissionPresetIcon(p.Value)).Checked(p.Value == preset.Value)
			if p.Danger {
				item = item.Destructive()
			}
			if p.Desc != "" {
				item = item.Description(p.Desc)
			}
			if item.Clicked() {
				if p.Danger {
					m.composer.riskAck = false
					m.composer.riskOpen = true
					continue
				}
				m.S.SetPermission(p.Value)
			}
		}
	})
}

// composerRiskModal is the full-access confirmation: the tick must be checked
// before 启用完全权限 unlocks.
func (m *Model) composerRiskModal() {
	if !m.composer.riskOpen {
		return
	}
	vui.Modal(&m.composer.riskOpen, "确认启用完全权限？", vui.ModalSpec{Width: 460}, func() {
		vui.Column().FillWidth().Gap(8).Children(func() {
			vui.Wrap("启用完全权限后，智能体将不受工作区限制：可以读写任意文件、访问网络，并在不再询问的情况下执行命令。仅建议在你信任当前任务时使用。")
			vui.Checkbox(&m.composer.riskAck, "我已了解风险，并愿意继续")
		})
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.composer.riskOpen = false
			m.composer.riskAck = false
		}
		if vui.Button("启用完全权限").Small().Danger().ButtonRecipe(fullAccessConfirmRecipe).Disabled(!m.composer.riskAck).Clicked() {
			m.S.SetPermission("full-access")
			m.composer.riskOpen = false
			m.composer.riskAck = false
		}
	})
}

// turnsView shows how many turns the conversation holds (n+ when older pages
// are not loaded).
func (m *Model) turnsView() {
	if m.S.Current == nil {
		return
	}
	n := len(m.S.Current.Turns)
	if n == 0 {
		return
	}
	label := fmt.Sprintf("%d 轮", n)
	if m.S.Current.HasEarlier {
		label = fmt.Sprintf("%d+ 轮", n)
	}
	t := vui.PageTheme()
	vui.Row().Items(vui.Center).Gap(4).PadX(4).Children(func() {
		vui.Icon(MessageSquare)
		vui.Text(label).FontSize(11).Color(t.MutedForeground)
	})
}

// usageCapsuleValue maps a pill choice back to the preference value saved.
func usageCapsuleValue(pick string) string {
	switch pick {
	case "tokens":
		return "tok"
	case "cache":
		return "cache"
	}
	return "context"
}

// usageCapsuleView is the usage pill: click to switch between 累计 tok,
// 缓存命中 and 上下文占比.
func (m *Model) usageCapsuleView() {
	u := &m.S.Usage
	if cur := usageChoiceIndex(u); cur >= 0 {
		choice := u.Choices[cur]
		t := vui.PageTheme()
		btn := pickerButton(choice.Label, usageChoiceIcon(choice, t.MutedForeground))
		if choice.Tip != "" {
			btn = btn.Tooltip(choice.Tip)
		}
		if btn.Clicked() {
			m.composer.usageMenu = !m.composer.usageMenu
		}
		vui.Menu(btn, &m.composer.usageMenu, func(menu *vui.MenuItems) {
			for i := range u.Choices {
				c := u.Choices[i]
				item := menu.Item(c.MenuLabel).Icon(usageChoiceIcon(c, t.PopoverForeground)).Checked(c.Value == u.Pick).Disabled(!c.Available)
				if c.Tip != "" {
					item = item.Description(c.Tip)
				}
				if item.Clicked() {
					_ = m.S.SetUsageCapsule(usageCapsuleValue(c.Value))
				}
			}
		})
	}
}

// usageChoiceIndex is the pill choice the current pick names, or -1 when there
// is no usage snapshot yet.
func usageChoiceIndex(u *app.UsageState) int {
	for i := range u.Choices {
		if u.Choices[i].Value == u.Pick {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------- input

const (
	composerInputLineHeight  = float32(23.2)
	composerInputPaddingY    = float32(14)
	composerInputDefaultRows = 2
	composerInputHeight      = composerInputDefaultRows*composerInputLineHeight + composerInputPaddingY
)

func (m *Model) composerInputView() {
	t := vui.PageTheme()
	// #input: two 23.2px rows plus the Web 4px top and 10px bottom padding. The
	// control's minimum height is its own, so it is not held at the theme's
	// 64px textarea.
	area := vui.TextArea(&m.draftField, "消息", "给 AI 派个活…（/ 或 $ 技能，@ 文件）").
		Height(composerInputHeight).MinHeight(composerInputHeight).FontSize(14.5).
		LineHeight(composerInputLineHeight).FillWidth().EnterRouting(true).
		Border(0, t.CardElevated).Background(t.CardElevated)
	m.composer.inputID = area.N().ID
	area.OnKey(m.composerKey)
	area.OnPaste(m.composerPaste)
	area.DropFiles(&m.composer.drop)
	if _, paths := m.composer.drop.Dropped(); len(paths) > 0 {
		m.attachDropped(paths)
	}
}

// completionView is the completion popup: the @ file list sits under the
// composer card as it always has, while the / and $ skill popup floats over
// the card the way the Web UI's #skill-pop hangs off #composer.
func (m *Model) completionView(card vui.Box) {
	c := m.S.Completion
	if !c.Open || c.Kind != "skill" {
		m.composer.completionOpen = false
	}
	if !c.Open {
		return
	}
	if c.Kind == "skill" {
		m.skillCompletionView(card)
		return
	}
	if len(c.Items) == 0 {
		return
	}
	vui.Column().FillWidth().Gap(2).Children(func() {
		for i := range c.Items {
			vui.KeyInt(i)
			item := c.Items[i]
			btn := vui.Button(item.Label).Ghost().Small().FillWidth()
			if i == c.Index {
				btn = btn.Secondary()
			}
			if item.Desc != "" {
				btn = btn.Tooltip(item.Desc)
			}
			if btn.Clicked() {
				m.S.Completion.Index = i
				m.acceptCompletion()
			}
		}
	})
}

// skillCompletionView hangs the skill popup on the composer card: Side Top,
// 8px in from the card's start, its bottom 2px into the card, as wide as
// min(600, card - 16). The panel's fill, border and shadow are the popover
// recipe's (t.Popover, t.Border); the keys stay with the text area.
func (m *Model) skillCompletionView(card vui.Box) {
	c := &m.S.Completion
	spec := vui.PopoverSpec{
		Side:        vui.PopoverTop,
		Align:       vui.Start,
		AlignOffset: 8,
		Offset:      -2,
		Width:       m.skillPopupWidth(),
		Padding:     skillPopupPadding,
		Radius:      skillPopupRadius,
		// The panel is the text area's suggestion list: the press on the card is
		// the user moving the caret, not a dismissal. It closes on Escape and
		// when the text area loses the keyboard (mentions does the same).
		NoDismiss:        true,
		KeepOpenOnAnchor: true,
		Instant:          true,
	}
	vui.Popover(card, &c.Open, spec, func() { m.skillPopupBody(c) })
}

// skillPopupWidth is the Web UI's #skill-pop width: min(600px, 100% - 16px)
// of the composer card, which fills the composer column less its 20px sides.
func (m *Model) skillPopupWidth() float32 {
	card := m.mainColumnWidth() - 40
	if card > contentMax {
		card = contentMax
	}
	width := card - 16
	if width > 600 {
		width = 600
	}
	if width < 1 {
		width = 1
	}
	return width
}

// skillPopupBody is the panel's content: the empty-state line, or the list.
func (m *Model) skillPopupBody(c *app.Completion) {
	if len(c.Items) == 0 {
		msg := "没有匹配的技能或命令"
		if c.Trigger == "$" {
			msg = "没有匹配的技能"
		}
		vui.Text(msg).FontSize(12).Mono().Color(m.muted2()).Pad(10)
		return
	}
	m.skillCompletionList(c)
}

// skillCompletionList lists the candidates in a panel that grows to its rows
// and stops at 280px, scrolling inside.
func (m *Model) skillCompletionList(c *app.Completion) {
	list := &m.composer.completionList
	list.NoTypeahead = true
	m.revealSkillCompletion(list, c)
	list.Select(c.Index)
	area := vui.List(list, len(c.Items), func(row vui.ListRow) {
		if row.Index < 0 || row.Index >= len(c.Items) {
			return
		}
		row.Element.Children(func() { m.skillCompletionRow(row, c, c.Items[row.Index]) })
	})
	// The Web UI's #skill-pop is 280px tall at the most, its 4px padding and
	// 1px border included.
	area.MaxHeight(skillPopupHeight - 2*skillPopupPadding - 2)
}

const (
	skillPopupHeight  = float32(280)
	skillPopupPadding = float32(4)
	skillPopupRadius  = float32(10)
)

// revealSkillCompletion scrolls as the Web UI's scrollIntoView({block:
// 'nearest'}) does: to the selected row when the index moved, and back to the
// top when the query changed or the popup just opened.
func (m *Model) revealSkillCompletion(list *vui.ListState, c *app.Completion) {
	s := &m.composer
	if !s.completionOpen || c.Query != s.completionQuery {
		s.completionOpen = true
		s.completionQuery = c.Query
		s.completionShown = c.Index
		list.ScrollTo(0, vui.ListStart)
		return
	}
	if c.Index != s.completionShown {
		s.completionShown = c.Index
		list.ScrollIntoView(c.Index)
	}
}

// skillCompletionRow is one candidate: the name over its description on the
// left, and the 命令/技能 badge on the right. The selected and hovered rows
// share the Web UI's faint t.Hover fill.
func (m *Model) skillCompletionRow(row vui.ListRow, c *app.Completion, item app.CompletionItem) {
	t := vui.PageTheme()
	rowBox := vui.Row().FillWidth().Items(vui.Center).Gap(10).PadSides(8, 10, 8, 10).Radius(8)
	if row.Index == c.Index {
		rowBox = rowBox.Background(t.Hover)
	}
	// A click on a row accepts it without taking the keyboard from the text
	// area, as the Web UI's option buttons do.
	rowBox = rowBox.HitWith(vui.ID(), item.Label, gfx.HitOptions{Role: gfx.RoleOption, SkipFocus: true})
	rowBox = rowBox.Hover(vui.Look{}.Background(t.Hover))
	if rowBox.Clicked() {
		m.S.Completion.Index = row.Index
		m.acceptCompletion()
	}
	rowBox.Children(func() {
		vui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			vui.Text(item.Label).FontSize(12).Mono().LineHeight(16).Color(t.Foreground)
			if item.Desc != "" {
				vui.Text(item.Desc).FontSize(11).Mono().LineHeight(15).Color(m.muted2()).Ellipsis()
			}
		})
		if item.Kind == "" {
			return
		}
		ink, edge := m.muted2(), t.Border
		if item.Kind == "技能" {
			ink, edge = t.Primary, t.Primary
			edge.Alpha *= 0.26
		}
		vui.Text(item.Kind).FontSize(10).Mono().Color(ink).Radius(999).
			PadSides(1, 6, 1, 6).Border(1, edge).Shrink(0)
	})
}

// ---------------------------------------------------------------- images

// composerPaste takes a clipboard picture as an attachment; anything else is
// left to the text field.
func (m *Model) composerPaste(value string) bool {
	if png, err := vapp.ClipboardImagePNG(); err == nil && len(png) > 0 {
		_, _ = m.S.UploadAndAttach(m.Context(), "clipboard.png", png)
		return true
	}
	return false
}

// attachDropped uploads the image files dropped on the composer.
func (m *Model) attachDropped(paths []string) {
	for _, path := range paths {
		if !isImagePath(path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			m.toast("读取图片失败：" + err.Error())
			continue
		}
		_, _ = m.S.UploadAndAttach(m.Context(), filepath.Base(path), data)
	}
}
