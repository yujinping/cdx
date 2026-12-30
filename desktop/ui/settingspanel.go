package ui

import (
	"fmt"
	"strings"

	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
)

const (
	settingsTabGeneral  = "general"
	settingsTabOptimize = "optimize"
)

// settingsState is the editable draft behind the settings modal. Server-side
// settings are deliberately copied out of app.State: SaveSettings performs
// optimistic writes and needs the old value to roll back on failure, so a
// widget must not mutate app.State before the save starts. Local preferences
// use the same draft so every control has one stable address.
type settingsState struct {
	gitIgnoreFilter         bool
	keepTitleOnShortCommand bool
	changesTab              bool
	defaultPermission       string
	pinnedMax               int
	attentionReadLimit      int

	collapseProcess bool
	notify          bool
	showCost        bool
	cacheBreakWarn  bool

	// costChecks is rebuilt after every /api/cost response. Pointers are
	// stable between frames, which is what a Viva Checkbox binds to.
	costChecks map[string]*bool
}

func (st *settingsState) syncFrom(s *app.State, local *platform.LocalConfig) {
	if s != nil {
		st.gitIgnoreFilter = s.Settings.GitIgnoreFilter
		st.keepTitleOnShortCommand = s.Settings.KeepTitleOnShortCommand
		st.changesTab = s.Settings.ChangesTab
		st.defaultPermission = s.Settings.DefaultPermission
		st.pinnedMax = s.Settings.PinnedMax
		st.attentionReadLimit = s.Settings.AttentionReadLimit
		if local == nil {
			local = s.Local
		}
	}
	if local != nil {
		st.collapseProcess = local.CollapseProcess
		st.notify = local.Notify
		st.showCost = local.ShowCost
		st.cacheBreakWarn = local.CacheBreakWarn
	}
}

func (st *settingsState) syncServerFrom(s *app.State) {
	if s == nil {
		return
	}
	st.gitIgnoreFilter = s.Settings.GitIgnoreFilter
	st.keepTitleOnShortCommand = s.Settings.KeepTitleOnShortCommand
	st.changesTab = s.Settings.ChangesTab
	st.defaultPermission = s.Settings.DefaultPermission
	st.pinnedMax = s.Settings.PinnedMax
	st.attentionReadLimit = s.Settings.AttentionReadLimit
}

func (st *settingsState) syncLocalFrom(local *platform.LocalConfig) {
	if local == nil {
		return
	}
	st.collapseProcess = local.CollapseProcess
	st.notify = local.Notify
	st.showCost = local.ShowCost
	st.cacheBreakWarn = local.CacheBreakWarn
}

// openSettings opens the regular tab.
func (m *Model) openSettings() { m.openSettingsTab(settingsTabGeneral) }

// openSettingsTab opens the modal on a specific tab and refreshes the data it
// needs. The composer's optimize affordance calls this with "optimize".
func (m *Model) openSettingsTab(tab string) {
	if tab != settingsTabOptimize {
		tab = settingsTabGeneral
	}
	m.settingsTab = tab
	m.settingsOpen = true
	if m.S != nil {
		_ = m.S.LoadSettings(m.Context())
	}
	m.settings.syncFrom(m.S, m.Local)
	if tab == settingsTabOptimize {
		m.refreshCostReview()
	}
}

// refreshCostReview reloads /api/cost and reconciles the apply checkboxes.
func (m *Model) refreshCostReview() {
	if m.S == nil {
		return
	}
	_ = m.S.RefreshCost(m.Context())
	m.syncCostChecks()
}

func (m *Model) syncCostChecks() {
	m.settings.costChecks = map[string]*bool{}
	if m.S == nil || m.S.Cost == nil {
		return
	}
	for i := range m.S.Cost.Items {
		item := &m.S.Cost.Items[i]
		checked := item.Apply && item.Editable
		m.settings.costChecks[item.Key] = &checked
	}
}

func (m *Model) selectedCostKeys() []string {
	if m.S == nil || m.S.Cost == nil {
		return nil
	}
	keys := make([]string, 0, len(m.settings.costChecks))
	for i := range m.S.Cost.Items {
		key := m.S.Cost.Items[i].Key
		if checked := m.settings.costChecks[key]; checked != nil && *checked {
			keys = append(keys, key)
		}
	}
	return keys
}

func (m *Model) settingsModal() {
	t := vui.PageTheme()
	prevTab := m.settingsTab
	// .settings-dialog: 700×600 (min(700px, 100vw-32px) / min(600px, 100vh-48px)).
	vui.Modal(&m.settingsOpen, "设置", vui.ModalSpec{Width: 700, Height: 600}, func() {
		vui.Text("界面偏好保存在本机，同一端口的所有标签页生效").FontSize(12).Color(m.muted2())
		// .settings-tabs: margin-top 16, gap 4, a hairline under the tabs only.
		vui.Row().FillWidth().Height(38).PadTop(16).Gap(4).Children(func() {
			underlineTab(&m.settingsTab, settingsTabGeneral, "常规")
			underlineTab(&m.settingsTab, settingsTabOptimize, "优化")
		})
		vui.Row().FillWidth().Height(1).Background(t.Border)
		if m.settingsTab != prevTab && m.settingsTab == settingsTabOptimize {
			m.refreshCostReview()
		}
		vui.Column().FillWidth().Grow(1).Gap(10).PadTop(8).Children(func() {
			if m.settingsTab == settingsTabOptimize {
				m.settingsOptimizeTab()
				return
			}
			m.settingsGeneralTab()
		})
	}, func() {
		if vui.Button("完成").Primary().Clicked() {
			m.settingsOpen = false
		}
	})
}

// settingsToggleRow is one checkbox with its explanation under it
// (.settings-row in the Web UI) and reports whether the box was clicked.
func (m *Model) settingsToggleRow(v *bool, label, desc string) bool {
	changed := false
	vui.Column().FillWidth().Gap(2).Children(func() {
		box := vui.Checkbox(v, label)
		changed = box.Changed()
		if desc != "" {
			// The Web UI's .settings-row is a two-column grid: the explanation
			// starts under the label, past the checkbox and its gap, and wraps
			// at the row's right edge (.settings-desc, --muted-2, 12px).
			vui.Row().FillWidth().PadLeft(24).Children(func() {
				vui.Wrap(desc).FontSize(12).Color(m.muted2()).Grow(1)
			})
		}
	})
	return changed
}

func (m *Model) settingsGeneralTab() {
	ctx := m.Context()
	vui.Scroll().FillWidth().Grow(1).Children(func() {
		vui.Column().FillWidth().Gap(14).Children(func() {
			if m.settingsToggleRow(&m.settings.collapseProcess, "会话区收起过程",
				"默认开启：思考、命令、文件改动、工具调用合并成一行「过程」，只完整显示你的消息与最终答复；运行中跟随当前步骤") {
				_ = m.S.SetCollapseProcess(m.settings.collapseProcess)
				m.settings.syncLocalFrom(m.Local)
			}
			if m.settingsToggleRow(&m.settings.keepTitleOnShortCommand, "短指令不更改会话标题",
				"默认开启：整条消息只是“批准”“继续”“好的”等短指令时保留当前标题；标题由本地生成，不会请求模型或额外消耗 token") {
				if err := m.S.SetKeepTitleOnShortCommand(ctx, m.settings.keepTitleOnShortCommand); err != nil {
					m.settings.syncServerFrom(m.S)
				}
			}
			if m.settingsToggleRow(&m.settings.notify, "回合完成后弹出桌面通知",
				"默认关闭；仅在窗口处于后台时提醒，点击通知回到该会话") {
				_ = m.S.SetNotify(m.settings.notify)
				m.settings.syncLocalFrom(m.Local)
			}
			if m.settingsToggleRow(&m.settings.gitIgnoreFilter, "隐藏 .gitignore 忽略的文件",
				"默认开启，整个工作区生效：右栏文件树里不再出现被忽略的文件和文件夹；目录选择器不受影响") {
				if err := m.S.SetGitIgnoreFilter(ctx, m.settings.gitIgnoreFilter); err != nil {
					m.settings.syncServerFrom(m.S)
				}
			}
			if m.settingsToggleRow(&m.settings.changesTab, "右侧栏显示「变更」",
				"默认关闭，整个工作区生效：开启后右栏出现「变更」标签并读取工作区 Git 状态；关闭时标签和已打开的改动页一并收起") {
				if err := m.S.SetChangesTab(ctx, m.settings.changesTab); err != nil {
					m.settings.syncServerFrom(m.S)
				}
			}
			if m.settingsToggleRow(&m.settings.showCost, "显示花费",
				"默认关闭：在本轮与累计花费可用时显示在输入框下方") {
				_ = m.S.SetShowCost(m.settings.showCost)
				m.settings.syncLocalFrom(m.Local)
			}

			permissionChoices := []string{"read-only", "workspace-write", "full-access"}
			permissionNames := map[string]string{
				"read-only":       "仅可查看",
				"workspace-write": "工作区内修改",
				"full-access":     "完全权限",
			}
			vui.Column().FillWidth().Gap(3).Children(func() {
				vui.Row().Items(vui.Center).Gap(12).Children(func() {
					vui.Text("新会话默认权限").Width(180).Shrink(0)
					combo := vui.Combobox(&m.settings.defaultPermission, permissionChoices,
						func(v string) string { return permissionNames[v] }, "新会话默认权限").Width(240)
					if combo.Changed() {
						if err := m.S.SetDefaultPermission(ctx, m.settings.defaultPermission); err != nil {
							m.settings.syncServerFrom(m.S)
						}
					}
				})
				vui.Text("仅影响新会话初始权限；会话开始后仍可在输入框上方调整").FontSize(12).Color(vui.PageTheme().MutedForeground)
			})

			vui.Column().FillWidth().Gap(3).Children(func() {
				vui.Row().Items(vui.Center).Gap(12).Children(func() {
					vui.Text("工作区置顶上限").Width(180).Shrink(0)
					combo := vui.Combobox(&m.settings.pinnedMax, []int{1, 3, 5, 10},
						func(v int) string { return fmt.Sprintf("%d", v) }, "工作区置顶上限").Width(240)
					if combo.Changed() {
						if err := m.S.SetPinnedMax(ctx, m.settings.pinnedMax); err != nil {
							m.settings.syncServerFrom(m.S)
						}
					}
				})
				vui.Text("默认 3，范围 1–9；满员时自动取消最早的置顶，调低上限会取消较旧的置顶").FontSize(12).Color(vui.PageTheme().MutedForeground)
			})

			vui.Column().FillWidth().Gap(3).Children(func() {
				vui.Row().Items(vui.Center).Gap(12).Children(func() {
					vui.Text("已读条数").Width(180).Shrink(0)
					combo := vui.Combobox(&m.settings.attentionReadLimit, []int{0, 1, 3, 5, 10},
						func(v int) string { return fmt.Sprintf("%d", v) }, "已读条数").Width(240)
					if combo.Changed() {
						if err := m.S.SetAttentionReadLimit(ctx, m.settings.attentionReadLimit); err != nil {
							m.settings.syncServerFrom(m.S)
						}
					}
				})
				vui.Text("「关注」视图里保留最近已读的会话条数；0 不显示已读分组").FontSize(12).Color(vui.PageTheme().MutedForeground)
			})
		})
	})
}

func (m *Model) settingsOptimizeTab() {
	if m.S == nil || m.S.Cost == nil {
		vui.Text("正在加载配置体检…").Muted()
		return
	}
	cost := m.S.Cost
	vui.Text("配置体检").Bold()
	if len(cost.Items) == 0 {
		vui.Text("没有需要检查的配置项").Muted()
	} else {
		for i := range cost.Items {
			vui.KeyInt(i)
			item := cost.Items[i]
			vui.Column().FillWidth().Pad(10).Gap(4).Background(vui.PageTheme().Card).Children(func() {
				vui.Row().FillWidth().Gap(8).Children(func() {
					checked := m.settings.costChecks[item.Key]
					if item.Editable && checked != nil {
						vui.Checkbox(checked, "应用此项")
					}
					vui.Text(item.Label).Bold().Grow(1)
					if item.Status != "" {
						vui.Text(item.Status).Muted()
					}
				})
				vui.Text("当前：" + formatConfigValue(item.Current, item.Unit)).Muted()
				if len(item.Recommended) > 0 && string(item.Recommended) != "null" {
					vui.Text("建议：" + formatConfigValue(item.Recommended, item.Unit))
				}
				if item.Why != "" {
					vui.Text(item.Why)
				}
			})
		}
	}

	selected := m.selectedCostKeys()
	if vui.Button(fmt.Sprintf("应用选中项（%d）", len(selected))).Primary().Disabled(len(selected) == 0).Clicked() {
		if err := m.S.CostApply(m.Context(), selected); err == nil {
			m.syncCostChecks()
		}
	}
	if vui.Button("重新检查").Small().Clicked() {
		m.refreshCostReview()
	}

	vui.Text("价格与写入").Bold()
	modelLine := strings.TrimSpace(cost.Model)
	if modelLine == "" {
		modelLine = "未设置"
	}
	vui.Text("模型：" + modelLine)
	if cost.Provider != "" {
		vui.Text("提供方：" + cost.Provider).Muted()
	}
	if cost.Pricing.Source != "" {
		price := "价格来源：" + cost.Pricing.Source
		if cost.Pricing.Currency != "" {
			price += " · " + cost.Pricing.Currency
		}
		vui.Text(price).Muted()
	}
	if cost.ConfigPath != "" {
		vui.Text("配置文件：" + cost.ConfigPath).Muted().Ellipsis()
	}

	if vui.Switch(&m.settings.cacheBreakWarn, "缓存破坏提醒").Changed() {
		_ = m.S.SetCacheBreakWarn(m.settings.cacheBreakWarn)
		m.settings.syncLocalFrom(m.Local)
	}
}
