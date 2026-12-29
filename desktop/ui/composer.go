package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
)

// composerState is the composer's widget state that must survive a frame:
// which pickers are open, the full-access confirmation, the workspace dialog,
// the file drop target and the branch load bookkeeping.
type composerState struct {
	permMenu      bool
	modelMenu     bool
	effortMenu    bool
	branchMenu    bool
	workspaceMenu bool
	usageMenu     bool

	// Full-access needs an explicit acknowledgement before it takes effect.
	riskOpen bool
	riskAck  bool

	// The "add workspace" dialog.
	wsAddOpen bool
	wsAddPath string

	// The composer is the drop target for images dragged from the system.
	drop vui.FileDropState

	// branchesFor is the workspace whose branches were last requested.
	branchesFor string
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
// the queue, the attachments, the full-access strip, the picker row, the text
// area with send/stop, and the completion popup.
func (m *Model) composerView() {
	t := vui.PageTheme()
	m.syncDraft()
	m.runAutoSend()
	m.syncCompletion()
	m.ensureBranches()

	vui.Column().FillWidth().Pad(12).Gap(8).Background(t.Background).Children(func() {
		m.composerQueueView()
		m.composerAttachmentsView()
		m.composerFullAccessStrip()
		m.composerControlsView()
		m.composerInputView()
		m.completionView()
	})
	m.composerRiskModal()
	m.composerWorkspaceModal()
}

// runAutoSend sends the message a finished turn queued for automatic sending.
func (m *Model) runAutoSend() {
	if m.S == nil || m.S.AutoSend == nil {
		return
	}
	if err := m.S.SendAuto(m.Context()); err != nil {
		m.toast(err.Error())
	}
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
	if m.S == nil {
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
	if err := m.S.Send(m.Context()); err != nil {
		m.toast(err.Error())
	}
	m.S.CloseCompletion()
	m.resetDraft()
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
			m.S.CloseCompletion()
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
	if _, _, _, _, _, ok := app.SkillToken(value, caret); ok {
		if _, err := m.S.EnsureSkills(m.Context()); err != nil {
			m.S.CloseCompletion()
			return
		}
		m.S.UpdateSkillCompletion(caret)
		return
	}
	if m.S.Completion.Open {
		m.S.CloseCompletion()
	}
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

// composerFullAccessStrip is the red head strip that says the unrestricted
// mode is on, with the way back to workspace-write.
func (m *Model) composerFullAccessStrip() {
	if !m.S.FullAccess() {
		return
	}
	t := vui.PageTheme()
	vui.Row().FillWidth().Items(vui.Center).Gap(8).PadX(10).PadY(4).Background(t.Danger).Children(func() {
		vui.Text("完全权限已开启：不受工作区限制，敏感操作不再询问").Color(t.DangerForeground).Grow(1)
		if vui.Button("退出完全权限").Small().Clicked() {
			m.S.SetPermission("workspace-write")
		}
	})
}

// ---------------------------------------------------------------- controls

func (m *Model) composerControlsView() {
	vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
		m.workspacePicker()
		m.branchPicker()
		m.modelPicker()
		m.effortPicker()
		m.permissionPicker()
		vui.Row().Grow(1)
		m.turnsView()
		m.usageCapsuleView()
	})
}

// workspacePicker switches the workspace a new conversation starts in, and
// carries the workspace operations (pin, copy path, reveal, remove, add).
func (m *Model) workspacePicker() {
	if m.S == nil || m.S.CurrentID != "" || m.S.WorkDir == "" {
		return
	}
	ctx := m.Context()
	label := "工作区：" + filepath.Base(m.S.WorkDir)
	btn := vui.Button(label).Small()
	if btn.Clicked() {
		m.composer.workspaceMenu = !m.composer.workspaceMenu
	}
	vui.Menu(btn, &m.composer.workspaceMenu, func(menu *vui.MenuItems) {
		for i := range m.S.Workspaces {
			w := m.S.Workspaces[i]
			if !w.Exists || m.hiddenWorkspace(w.Path) {
				continue
			}
			if menu.Item(filepath.Base(w.Path)).Checked(w.Path == m.S.WorkDir).Clicked() {
				m.S.SelectWorkspace(ctx, w.Path)
			}
		}
		menu.Separator()
		if menu.Item("置顶工作区").Clicked() {
			_ = m.S.PinWorkspace(ctx, m.S.WorkDir, true)
		}
		if menu.Item("取消置顶").Clicked() {
			_ = m.S.PinWorkspace(ctx, m.S.WorkDir, false)
		}
		if menu.Item("复制工作区路径").Clicked() {
			m.copyText(m.S.WorkDir, "已复制工作区路径")
		}
		if menu.Item("在文件管理器显示").Clicked() {
			if err := m.B.Reveal(ctx, m.S.WorkDir); err != nil {
				m.toast("显示工作区失败：" + err.Error())
			}
		}
		if menu.Item("移出工作区").Clicked() {
			if err := m.S.RemoveWorkspace(ctx, m.S.WorkDir); err != nil {
				m.toast("移出工作区失败：" + err.Error())
			}
		}
		menu.Separator()
		if menu.Item("添加工作区…").Clicked() {
			m.composer.wsAddOpen = true
			m.composer.wsAddPath = ""
		}
	})
}

// hiddenWorkspace reports whether a workspace is in the hidden list.
func (m *Model) hiddenWorkspace(path string) bool {
	for _, h := range m.S.Hidden {
		if h == path {
			return true
		}
	}
	return false
}

// composerWorkspaceModal asks for the path of a workspace to add.
func (m *Model) composerWorkspaceModal() {
	if !m.composer.wsAddOpen {
		return
	}
	ctx := m.Context()
	vui.Modal(&m.composer.wsAddOpen, "添加工作区", vui.ModalSpec{Width: 480}, func() {
		vui.Column().FillWidth().Gap(8).Children(func() {
			vui.Text("输入工作区的绝对路径")
			field := vui.TextField(&m.composer.wsAddPath, "工作区路径", "/path/to/project")
			if field.Submitted() {
				_ = m.S.AddWorkspace(ctx, strings.TrimSpace(m.composer.wsAddPath))
				m.composer.wsAddOpen = false
				return
			}
		})
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.composer.wsAddOpen = false
		}
		if vui.Button("添加").Small().Primary().Clicked() {
			if err := m.S.AddWorkspace(ctx, strings.TrimSpace(m.composer.wsAddPath)); err != nil {
				m.toast("添加工作区失败：" + err.Error())
				return
			}
			m.composer.wsAddOpen = false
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
	label := "分支：" + name
	if m.S.CurrentID != "" {
		vui.Text(label).Small().Muted()
		return
	}
	btn := vui.Button(label).Small()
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

// modelPicker picks the model the next turn runs on.
func (m *Model) modelPicker() {
	label := "(跟随 config)"
	if mo := m.S.ModelOption(); mo != nil && mo.Label != "" {
		label = mo.Label
	}
	btn := vui.Button("模型：" + label).Small()
	if btn.Clicked() {
		m.composer.modelMenu = !m.composer.modelMenu
	}
	vui.Menu(btn, &m.composer.modelMenu, func(menu *vui.MenuItems) {
		if m.S.Boot == nil {
			return
		}
		for i := range m.S.Boot.Models {
			mo := m.S.Boot.Models[i]
			name := mo.Label
			if name == "" {
				name = mo.Value
			}
			item := menu.Item(name).Checked(mo.Value == m.S.Model)
			if mo.Description != "" {
				item = item.Description(mo.Description)
			}
			if item.Clicked() {
				m.S.SetModel(mo.Value)
			}
		}
	})
}

// effortPicker picks the reasoning effort; 默认 follows the model's default.
func (m *Model) effortPicker() {
	btn := vui.Button("强度：" + effortLabel(m.S.Effort)).Small()
	if btn.Clicked() {
		m.composer.effortMenu = !m.composer.effortMenu
	}
	vui.Menu(btn, &m.composer.effortMenu, func(menu *vui.MenuItems) {
		if menu.Item("默认").Checked(m.S.Effort == "").Clicked() {
			m.S.SetEffort("")
		}
		efforts := []string{"low", "medium", "high", "xhigh"}
		if mo := m.S.ModelOption(); mo != nil && len(mo.Efforts) > 0 {
			efforts = mo.Efforts
		}
		for i := range efforts {
			value := efforts[i]
			if menu.Item(effortLabel(value)).Checked(m.S.Effort == value).Clicked() {
				m.S.SetEffort(value)
			}
		}
	})
}

// permissionPicker picks one of the three permission presets. 完全权限 opens a
// confirmation first; it only takes effect after the acknowledgement is ticked.
func (m *Model) permissionPicker() {
	value := m.S.Permission
	if value == "" {
		value = app.DefaultPermission(m.S.Settings)
	}
	preset := app.PermissionPresetOf(value)
	btn := vui.Button("权限：" + preset.Label).Small()
	if btn.Clicked() {
		m.composer.permMenu = !m.composer.permMenu
	}
	vui.Menu(btn, &m.composer.permMenu, func(menu *vui.MenuItems) {
		for i := range app.PermissionPresets {
			p := app.PermissionPresets[i]
			item := menu.Item(p.Label).Checked(p.Value == preset.Value)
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
	vui.Modal(&m.composer.riskOpen, "启用完全权限", vui.ModalSpec{Width: 460}, func() {
		vui.Column().FillWidth().Gap(8).Children(func() {
			vui.Text("确认启用完全权限？").Bold()
			vui.Text("启用后不受工作区限制，可读写任意文件、访问网络，且不再询问。")
			vui.Checkbox(&m.composer.riskAck, "我已了解风险，并愿意继续")
		})
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.composer.riskOpen = false
			m.composer.riskAck = false
		}
		if vui.Button("启用完全权限").Small().Primary().Disabled(!m.composer.riskAck).Clicked() {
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
	vui.Text(label).Small().Muted()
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
		btn := vui.Button(choice.Label).Small().Ghost()
		if choice.Tip != "" {
			btn = btn.Tooltip(choice.Tip)
		}
		if btn.Clicked() {
			m.composer.usageMenu = !m.composer.usageMenu
		}
		vui.Menu(btn, &m.composer.usageMenu, func(menu *vui.MenuItems) {
			for i := range u.Choices {
				c := u.Choices[i]
				item := menu.Item(c.MenuLabel).Checked(c.Value == u.Pick).Disabled(!c.Available)
				if c.Tip != "" {
					item = item.Description(c.Tip)
				}
				if item.Clicked() {
					_ = m.S.SetUsageCapsule(usageCapsuleValue(c.Value))
				}
			}
		})
	}
	// 花费行不依赖用量胶囊：没有用量数据时也能单独显示开关打开后的金额。
	if u.ShowCost && u.Cost != nil {
		vui.Text(fmt.Sprintf("本轮 %s · 累计 %s",
			app.FormatCost(u.Cost.Turn, u.Cost.Currency),
			app.FormatCost(u.Cost.Total, u.Cost.Currency))).Small().Muted()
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

func (m *Model) composerInputView() {
	t := vui.PageTheme()
	vui.Row().FillWidth().Items(vui.End).Gap(8).Pad(8).Background(t.Muted).Children(func() {
		area := vui.TextArea(&m.draftField, "消息", "输入消息…").Height(76).Grow(1).EnterRouting(true)
		area.OnKey(m.composerKey)
		area.OnPaste(m.composerPaste)
		area.DropFiles(&m.composer.drop)
		if _, paths := m.composer.drop.Dropped(); len(paths) > 0 {
			m.attachDropped(paths)
		}
		if m.composer.drop.Over() {
			vui.Text("松开以添加图片附件").Small().Muted()
		}
		running := m.S.Current != nil && m.S.Current.Running
		if running {
			if vui.Button("停止").Small().Clicked() {
				if err := m.S.Stop(m.Context()); err != nil {
					m.toast(err.Error())
				}
			}
			return
		}
		if vui.Button("发送").Small().Primary().Clicked() {
			m.submitComposer()
		}
	})
}

// completionView is the popup above the composer: @ files or /$ skills.
func (m *Model) completionView() {
	c := m.S.Completion
	if !c.Open || len(c.Items) == 0 {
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
