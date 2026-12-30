package ui

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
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
	// costUnchecked backs the disabled checkbox of a row without a draft.
	costUnchecked bool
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
		// The Web UI's optimize pane has no 完成: its footer is the cost action bar.
		if m.settingsTab == settingsTabOptimize {
			m.settingsOptimizeActions()
			return
		}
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
			if m.settingsToggleRow(&m.settings.changesTab, "会话区显示「变更」",
				"默认关闭，整个工作区生效：开启后在会话区标签栏出现「变更」标签并读取工作区 Git 状态；关闭时标签和已打开的改动页一并收起") {
				if err := m.S.SetChangesTab(ctx, m.settings.changesTab); err != nil {
					m.settings.syncServerFrom(m.S)
				}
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
	}).PadRight(scrollbarGutter).AlwaysScrollbars()
}

// costStatusText mirrors the Web UI's costStatusText: the pill a row carries
// instead of the raw status code.
func costStatusText(status string) string {
	switch status {
	case "ok":
		return "已符合"
	case "unset":
		return "未设置"
	case "different":
		return "与建议不同"
	case "info":
		return "只读"
	}
	if status == "" {
		return "只读"
	}
	return status
}

// costRecommended reports whether a row has a recommendation to show.
func costRecommended(item api.CostConfigItem) bool {
	rec := strings.TrimSpace(string(item.Recommended))
	return rec != "" && rec != "null"
}

// settingsOptimizeTab is the Web UI's #pane-cost: a fixed subtitle above the
// scrolling .cost-body; the action bar lives in the modal footer.
func (m *Model) settingsOptimizeTab() {
	if m.S == nil || m.S.Cost == nil {
		vui.Text("正在加载配置体检…").Muted()
		return
	}
	cost := m.S.Cost
	bits := make([]string, 0, 3)
	if cost.Provider != "" {
		bits = append(bits, cost.Provider)
	}
	if cost.Model != "" {
		bits = append(bits, cost.Model)
	}
	if cost.ConfigPath != "" {
		bits = append(bits, shortPath(cost.ConfigPath))
	}
	subtitle := strings.Join(bits, " · ")
	if subtitle == "" {
		subtitle = "读取当前会话与 Codex 配置"
	}
	// #cost-sub: 12px --muted-2, fixed above the scroll area, 16px under the tabs.
	vui.Text(subtitle).FontSize(12).Color(m.muted2()).PadTop(8).Ellipsis()
	vui.Scroll().FillWidth().Grow(1).Children(func() {
		vui.Column().FillWidth().Gap(18).Children(m.settingsOptimizeBody)
	}).PadRight(scrollbarGutter).AlwaysScrollbars()
}

// settingsOptimizeBody is the Web UI's .cost-body: two sections 18px apart.
func (m *Model) settingsOptimizeBody() {
	cost := m.S.Cost
	vui.Column().FillWidth().Children(func() {
		m.costSectionTitle("配置体检")
		if len(cost.Items) == 0 {
			vui.Text("没有需要检查的配置项").FontSize(12).Color(m.muted2())
			return
		}
		for i := range cost.Items {
			vui.KeyInt(i)
			m.costRow(cost.Items[i], i == 0)
		}
	})
	vui.Column().FillWidth().Children(func() {
		m.costSectionTitle("价格与写入")
		m.costPricingNote(cost)
	})
}

// costSectionTitle is .cost-sec h3: 11.5px semibold muted, 8px above its body.
func (m *Model) costSectionTitle(title string) {
	vui.Text(title).FontSize(11.5).Weight(gfx.WeightSemibold).Color(vui.PageTheme().MutedForeground).PadBottom(8)
}

// costRow is one .cost-row: an 18px checkbox column, the title/key/badge and
// why column, and the value column; a hairline separates rows.
func (m *Model) costRow(item api.CostConfigItem, first bool) {
	t := vui.PageTheme()
	if !first {
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
	}
	row := vui.Row().FillWidth().Gap(8).PadBottom(10)
	if !first {
		row = row.PadTop(10)
	}
	row.Children(func() {
		// .cost-row input: 18px column, 5px down, disabled (35%) when read-only.
		vui.Row().Width(18).Shrink(0).PadTop(4).Children(func() {
			checked := m.settings.costChecks[item.Key]
			if checked == nil {
				checked = &m.settings.costUnchecked
			}
			vui.Checkbox(checked, "").Disabled(!item.Editable)
		})
		vui.Column().Grow(1).Shrink(1).Children(func() {
			vui.Row().FillWidth().Items(vui.Center).Gap(7).Children(func() {
				vui.Text(item.Label).FontSize(14)
				vui.Text(item.Key).Mono().FontSize(11.5).Color(t.MutedForeground)
				m.costBadge(item.Status)
			})
			if item.Why != "" {
				vui.Row().FillWidth().PadTop(3).Children(func() {
					vui.Wrap(item.Why).FontSize(12).LineHeight(18.6).Color(m.muted2()).Grow(1)
				})
			}
		})
		// .cost-val: the current value, and the accent recommendation when editable.
		vui.Row().Shrink(0).Items(vui.Center).Gap(6).Children(func() {
			vui.Text(formatConfigValue(item.Current, item.Unit)).Mono().FontSize(12).Color(m.textDim())
			if item.Editable && costRecommended(item) {
				vui.Text("→ " + formatConfigValue(item.Recommended, item.Unit)).Mono().FontSize(12).Color(t.Primary)
			}
		})
	})
}

// costBadge is the Web UI's .cost-badge pill: ok is green, different/unset
// warn, everything else muted.
func (m *Model) costBadge(status string) {
	t := vui.PageTheme()
	text := costStatusText(status)
	badge := vui.Badge(text).Ghost().FontSize(11).Radius(999).PadSides(1, 7, 1, 7)
	switch status {
	case "ok":
		c := gfx.RGB24(0x4ade80)
		badge.Color(c).Background(tint(c, 0.07)).Border(1, tint(c, 0.32))
	case "different", "unset":
		c := t.Warning
		badge.Color(c).Background(tint(c, 0.07)).Border(1, tint(c, 0.34))
	default:
		badge.Color(m.muted2()).Border(1, t.Border)
	}
}

// costPricingNote is the .cost-note under 价格与写入: the price line, the
// pricing/config/backup paths and the cache warning.
func (m *Model) costPricingNote(cost *api.CostResponse) {
	p := cost.Pricing
	const lineH = float32(19.8) // 12px × 1.65
	present := p.Source != "" || p.Currency != "" || p.Timezone != "" || p.PeakStart != 0 || p.PeakEnd != 0 || p.File != "" || p.Note != ""
	price := "未找到价格表"
	if present {
		source := "内置"
		if p.Source == "override" {
			source = "本地覆盖"
		}
		price = fmt.Sprintf("价格：%s · %s/百万 tokens · 忙时 %d:00–%d:00 · %s", source, p.Currency, p.PeakStart, p.PeakEnd, p.Timezone)
		if p.Note != "" {
			price += " · " + p.Note
		}
	}
	vui.Column().FillWidth().Children(func() {
		vui.Text(price).FontSize(12).LineHeight(lineH).Color(m.muted2())
		vui.Row().FillWidth().Items(vui.Center).Children(func() {
			vui.Text("覆盖文件：").FontSize(12).LineHeight(lineH).Color(m.muted2())
			vui.Text(shortPath(p.File)).Mono().FontSize(11.5).Color(m.textDim())
		})
		vui.Row().FillWidth().Items(vui.Center).Children(func() {
			vui.Text("写入目标：").FontSize(12).LineHeight(lineH).Color(m.muted2())
			vui.Text(shortPath(cost.ConfigPath)).Mono().FontSize(11.5).Color(m.textDim())
			vui.Text("，写前备份到 ").FontSize(12).LineHeight(lineH).Color(m.muted2())
			vui.Text(shortPath(cost.BackupsDir)).Mono().FontSize(11.5).Color(m.textDim())
			vui.Text("。").FontSize(12).LineHeight(lineH).Color(m.muted2())
		})
		vui.Text("为避免当前会话缓存失效，应用后不热加载，新会话生效。").FontSize(12).LineHeight(lineH).Weight(gfx.WeightSemibold).Color(m.textDim())
	})
}

// settingsOptimizeActions is the fixed action bar of the optimize tab: the
// cache-break guard on the left, 重新检查 and 应用选中项 on the right.
func (m *Model) settingsOptimizeActions() {
	if m.S == nil || m.S.Cost == nil {
		return
	}
	t := vui.PageTheme()
	vui.Row().FillWidth().Items(vui.Center).Gap(8).Children(func() {
		if vui.Checkbox(&m.settings.cacheBreakWarn, "缓存破坏提醒").FontSize(12).Color(t.MutedForeground).Changed() {
			_ = m.S.SetCacheBreakWarn(m.settings.cacheBreakWarn)
			m.settings.syncLocalFrom(m.Local)
		}
		vui.Row().Grow(1)
		if vui.Button("重新检查").Ghost().Clicked() {
			m.refreshCostReview()
		}
		selected := m.selectedCostKeys()
		label := "应用选中项"
		if len(selected) > 0 {
			label = fmt.Sprintf("应用选中项（%d）", len(selected))
		}
		if vui.Button(label).Primary().Disabled(len(selected) == 0).Clicked() {
			if err := m.S.CostApply(m.Context(), selected); err == nil {
				m.syncCostChecks()
			}
		}
	})
}
