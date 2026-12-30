package ui

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/ui/markdown"
	"github.com/vivaui/viva/ui/textview"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

// syncRightSplit keeps the right splitter's Pos in step with the width the
// user chose for the panel. SplitterState.Pos sizes the pane before the
// divider (the conversation), and the panel column grows into the rest, so
// the conversion happens here, before the row is declared.
//
// The splitter owns Pos while the room stays the same: a change there is the
// user's drag (or the arrow keys), and the panel width it leaves is what is
// saved. When the room changes (a resize, the sidebar toggling) the pane is
// put back where the saved width needs it. The splitter clamps Pos when the
// window is too narrow; the frame after such a change is skipped so the clamp
// is not saved as the user's choice.
func (m *Model) syncRightSplit() {
	if !m.S.Panel.Open || m.rightSplit.Span <= 0 {
		m.rightSpan = 0
		m.rightSettle = false
		return
	}
	span := m.rightSplit.Span
	if span != m.rightSpan {
		m.rightSpan = span
		m.rightSplit.Pos = span - rightDividerWidth - m.rightWidth()
		m.rightSettle = true
		return
	}
	if m.rightSettle {
		m.rightSettle = false
		return
	}
	if w := span - m.rightSplit.Pos - rightDividerWidth; w >= platform.MinRightPanelWidth && w != m.rightWidth() {
		_ = m.S.SetRightPanelWidth(w)
	}
}

// rightDividerWidth is the room the right splitter's bar takes between the
// conversation and the panel. It is the hairline itself, as in the Web UI; the
// splitter's pointer strip still reaches 8px across the line.
const rightDividerWidth = 1

// rightPanelView declares the resizable right column: the tab strip (文件 /
// 变更) with its refresh / fullscreen / close actions, then the active fixed
// tab's body. File and diff previews open in the conversation column's tab
// strip instead (as in the Web UI), so the panel keeps showing the tree.
func (m *Model) rightPanelView() {
	if !m.S.Panel.Open {
		return
	}
	t := vui.PageTheme()

	split := vui.Splitter(&m.rightSplit).Mins(420, platform.MinRightPanelWidth).Label("调整右栏宽度").SplitterThickness(1)
	vui.ContextMenu(split, func(menu *vui.MenuItems) {
		if menu.Item("恢复默认宽度 300").Clicked() {
			_ = m.S.ResetRightPanelWidth()
		}
	})

	// "铺满" floats the same contents in a modal over the window; the modal
	// clears Full on Escape, docking the panel again.
	if m.S.Panel.Full {
		vui.Modal(&m.S.Panel.Full, "右栏", vui.ModalSpec{Width: 1100, Height: 700}, func() {
			m.panelContents()
		}, nil)
		return
	}

	col := vui.Column().FillHeight().Background(t.Card)
	if m.rightSplit.Pos > 0 {
		col = col.Grow(1)
	} else {
		col = col.Width(m.rightWidth())
	}
	col.Children(func() {
		m.panelContents()
	})
}

// panelContents is the panel inside both its docked column and its full modal.
func (m *Model) panelContents() {
	m.ensurePanelLoaded()
	m.panelHeader()
	m.panelBody()
}

// activeRightTab is the fixed tab the right panel shows: the active tab when it
// is files or changes, else the last fixed tab the reader picked.
func (m *Model) activeRightTab() *app.Tab {
	if m.S == nil {
		return nil
	}
	if tab := m.S.Panel.ActiveTab(); tab != nil && !isFileTab(*tab) {
		return tab
	}
	id := m.rightTab
	if id == "" {
		id = app.TabFiles
	}
	if tab := m.S.Panel.TabByID(id); tab != nil && !isFileTab(*tab) {
		return tab
	}
	return m.S.Panel.TabByID(app.TabFiles)
}

// ensurePanelLoaded fetches what the right panel's fixed tab shows but does not
// have yet.
func (m *Model) ensurePanelLoaded() {
	tab := m.activeRightTab()
	if tab == nil {
		return
	}
	m.ensureTabLoaded(tab)
}

// ensureTabLoaded fetches what a tab shows but does not have yet. It runs in
// the page, so it is guarded by a flag per tab and never retries a failed
// load: the toolbar's 刷新 is what retries.
func (m *Model) ensureTabLoaded(tab *app.Tab) {
	switch tab.Kind {
	case app.TabKindFiles:
		cwd := m.S.CurrentCwd()
		files := &m.S.Panel.Files
		if _, ok := files.Nodes[cwd]; ok || files.Error != "" || m.panel.loadingTree {
			return
		}
		m.panel.loadingTree = true
		_ = m.S.RefreshFileTree(m.Context())
		m.panel.loadingTree = false
	case app.TabKindChanges:
		c := &m.S.Panel.Changes
		if c.Data != nil || c.Error != "" || m.panel.loadingChange {
			return
		}
		m.panel.loadingChange = true
		_ = m.S.EnsureChangesLoaded(m.Context())
		m.panel.loadingChange = false
	case app.TabKindView:
		if isImagePath(tab.Path) {
			return // the image preview is fetched on demand by its button
		}
		v := &m.S.Panel.View
		if v.Path == tab.Path || v.Error != "" {
			return
		}
		_ = m.S.LoadFileView(m.Context(), tab.Path)
	case app.TabKindDiff:
		d := &m.S.Panel.Diff
		if d.TabID == tab.ID && d.Side == tab.Side || d.Error != "" {
			return
		}
		_ = m.S.LoadDiff(m.Context(), tab.Path, tab.Side)
	}
}

// panelHeader is the panel's tab strip plus its refresh / fullscreen / close
// actions on one row (.fp-tabs in public/style.css).
func (m *Model) panelHeader() {
	vui.Column().FillWidth().Shrink(0).Children(func() {
		// Side by side the panel starts under the topbar's title row, so its tab
		// row is the same 42px as the conversation tabs: a hairline, the row
		// (.fp-tabs height 42 with its inset top line), and the bottom hairline.
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
		vui.Row().FillWidth().Height(40).PadLeft(6).PadRight(11).Items(vui.Center).Gap(2).Children(func() {
			for i := range m.S.Panel.Tabs {
				tab := m.S.Panel.Tabs[i]
				if isFileTab(tab) {
					continue
				}
				vui.KeyInt(i)
				m.rightTabButton(tab)
			}
			vui.Row().Grow(1)
			if iconButton("刷新", RefreshCw).Clicked() {
				_ = m.S.RefreshCurrentTab(m.Context())
			}
			fullIcon := Maximize2
			fullLabel := "铺满"
			if m.S.Panel.Full {
				fullIcon, fullLabel = Minimize2, "还原"
			}
			if iconButton(fullLabel, fullIcon).Clicked() {
				m.S.Panel.ToggleFull()
			}
			if iconButton("关闭侧栏", X).Clicked() {
				_ = m.S.ToggleRightPanel()
			}
		})
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
	})
}

// rightTabButton is one fixed tab (文件 / 变更): a 26px tab with the accent
// indicator when active.
func (m *Model) rightTabButton(tab app.Tab) {
	t := vui.PageTheme()
	active := false
	if cur := m.activeRightTab(); cur != nil {
		active = cur.ID == tab.ID
	}
	fg := t.MutedForeground
	line := gfx.Color{}
	if active {
		fg = t.Foreground
		line = t.Primary
	}
	col := vui.Column().Height(26).Shrink(0).Hit(vui.ID(), tab.Title).Children(func() {
		vui.Row().Height(23).Items(vui.Center).PadX(9).Children(func() {
			vui.Text(tab.Title).FontSize(12.5).Weight(gfx.WeightMedium).Color(fg)
		})
		vui.Row().Height(3).FillWidth().PadX(6).Children(func() {
			vui.Row().FillWidth().Height(3).Background(line)
		})
	})
	if col.Clicked() {
		m.switchRightTab(tab.ID)
	}
}

// switchRightTab selects a fixed tab in the right panel.
func (m *Model) switchRightTab(id string) {
	m.rightTab = id
	m.S.Panel.Activate(id)
	m.activateTab(id)
}

// panelBody declares the fixed tab's view. File and diff previews render in
// the conversation column instead.
func (m *Model) panelBody() {
	tab := m.activeRightTab()
	if tab == nil {
		return
	}
	switch tab.Kind {
	case app.TabKindFiles:
		m.fileTreeView()
	case app.TabKindChanges:
		m.changesView()
	}
}

// activateTab switches to a tab and loads its body when the state holds
// another tab's data.
func (m *Model) activateTab(id string) {
	if !m.S.Panel.Activate(id) {
		return
	}
	tab := m.S.Panel.ActiveTab()
	if tab == nil {
		return
	}
	if isFileTab(*tab) {
		m.mainTab = tab.ID
	}
	switch tab.Kind {
	case app.TabKindView:
		if isImagePath(tab.Path) {
			return
		}
		if m.S.Panel.View.Path != tab.Path {
			_ = m.S.LoadFileView(m.Context(), tab.Path)
		}
	case app.TabKindDiff:
		if m.S.Panel.Diff.TabID != tab.ID {
			_ = m.S.LoadDiff(m.Context(), tab.Path, tab.Side)
		}
	case app.TabKindChanges:
		_ = m.S.EnsureChangesLoaded(m.Context())
	}
}

// closeTab closes one tab and activates its neighbour (the state's CloseTab
// picks previous-first).
func (m *Model) closeTab(id string) {
	if !m.S.Panel.CloseTab(id) {
		return
	}
	tab := m.S.Panel.ActiveTab()
	if tab == nil {
		return
	}
	m.activateTab(tab.ID)
}

// closeOtherTabs closes every closable tab except keep (all of them when keep
// is empty).
func (m *Model) closeOtherTabs(keep string) {
	ids := make([]string, 0, len(m.S.Panel.Tabs))
	for _, t := range m.S.Panel.Tabs {
		if t.ID == keep {
			continue
		}
		if t.Kind == app.TabKindChanges || t.Kind == app.TabKindFiles {
			continue
		}
		ids = append(ids, t.ID)
	}
	for _, id := range ids {
		m.S.Panel.CloseTab(id)
	}
}

// panelState is the right panel's widget state (tree, preview, diff).
type panelState struct {
	tree     vui.TreeState
	treeSel  vui.Selection
	treeKeys map[string]int
	rows     []panelTreeRow

	// The source editor and the diff are rebuilt when what they show changes
	// (content, file, side, theme); the highlight palette follows the theme.
	source  *codeeditor.Editor
	srcPath string
	srcText string
	srcDark bool

	diff       *codeeditor.Diff
	diffData   *api.GitDiffResponse
	diffPath   string
	diffSide   string
	diffDark   bool
	diffRaw    string
	diffResult components.CodeDiffResult
	diffParsed syntax.Diff

	md         markdown.State
	mdPath     string
	mdText     string
	mdDark     bool
	mdWidth    float32
	tv         textview.View
	tvPath     string
	tvText     string
	tvLines    []string
	tvPrefix   int
	tvDegraded bool
	tvRev      uint64
	hlEditor   func(language, line string, dst []components.CodeEditorRun) []components.CodeEditorRun
	themeKey   string

	// The image preview loads bytes through the backend seam; imageFor is the
	// path the bytes (or the error) belong to. imagePreviewTitle is only read
	// by the temporary preview stub; delete it with panel_preview_stub.go.
	imageFor          string
	imageErr          string
	imagePreviewTitle string
	imageLoading      bool

	ignoreFilter bool
	shiftClick   bool

	// fileMenu is the preview header's 文件操作 menu.
	fileMenu bool

	loadingTree   bool
	loadingChange bool
}

// treeKey is the stable row identity of a tree path (ListState.Key wants a
// non-negative int below 2^31).
func (m *Model) treeKey(path string) int {
	if m.panel.treeKeys == nil {
		m.panel.treeKeys = map[string]int{}
	}
	if k, ok := m.panel.treeKeys[path]; ok {
		return k
	}
	k := len(m.panel.treeKeys) % 2147483647
	m.panel.treeKeys[path] = k
	return k
}

// joinPath is filepath.Join without importing it in every file.
func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + "/" + name
}
