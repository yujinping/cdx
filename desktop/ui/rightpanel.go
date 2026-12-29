package ui

import (
	"strings"

	"github.com/vivaui/viva/components"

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
// conversation and the panel (the Splitter default).
const rightDividerWidth = 8

// rightPanelView declares the resizable right column: the tab bar, the
// toolbar and the active tab's body (file tree, changes, file or diff).
func (m *Model) rightPanelView() {
	if !m.S.Panel.Open {
		return
	}
	t := vui.PageTheme()

	split := vui.Splitter(&m.rightSplit).Mins(420, platform.MinRightPanelWidth).Label("调整右栏宽度")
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

	col := vui.Column().FillHeight().Background(t.Muted).Pad(10).Gap(8)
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

// ensurePanelLoaded fetches what the active tab shows but does not have yet.
// It runs in the page, so it is guarded by a flag per tab and never retries a
// failed load: the toolbar's 刷新 is what retries.
func (m *Model) ensurePanelLoaded() {
	tab := m.S.Panel.ActiveTab()
	if tab == nil {
		return
	}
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

// panelHeader is the panel's title, tab bar and toolbar.
func (m *Model) panelHeader() {
	// The title/toolbar and the tab strip take separate rows: in a narrow dock
	// the toolbar would otherwise cover the right-hand tabs, swallowing the
	// middle click that closes them.
	vui.Column().FillWidth().Gap(4).Children(func() {
		vui.Row().FillWidth().Gap(6).Children(func() {
			vui.Text("右栏").Bold().Grow(1).Ellipsis()
			m.panelToolbar()
		})
		vui.Row().FillWidth().Gap(4).Children(func() {
			for i := range m.S.Panel.Tabs {
				tab := m.S.Panel.Tabs[i]
				vui.KeyInt(i)
				m.tabButton(tab)
			}
		})
	})
}

// tabButton is one tab: a left click activates it, a middle click closes it
// (closable tabs only) and a right click opens its menu.
func (m *Model) tabButton(tab app.Tab) {
	closable := tab.Kind != app.TabKindChanges && tab.Kind != app.TabKindFiles
	btn := vui.Button(tab.Title).Small()
	if tab.ID == m.S.Panel.Active {
		btn = btn.Primary()
	}
	clicked := btn.Clicked()
	middle := closable && btn.Shortcut(0, "mouse_middle")
	if clicked {
		m.activateTab(tab.ID)
	}
	if middle {
		vui.After(func() { m.closeTab(tab.ID) })
	}
	vui.ContextMenu(btn, func(menu *vui.MenuItems) {
		if menu.Item("关闭").Disabled(!closable).Clicked() {
			vui.After(func() { m.closeTab(tab.ID) })
		}
		if menu.Item("关闭其他").Clicked() {
			vui.After(func() { m.closeOtherTabs(tab.ID) })
		}
		if menu.Item("关闭全部").Clicked() {
			vui.After(func() { m.closeOtherTabs("") })
		}
	})
}

// panelToolbar holds 刷新 / 铺满 / 关闭侧栏.
func (m *Model) panelToolbar() {
	vui.Row().Gap(4).Children(func() {
		if vui.Button("刷新").Small().Clicked() {
			_ = m.S.RefreshCurrentTab(m.Context())
		}
		full := "铺满"
		if m.S.Panel.Full {
			full = "还原"
		}
		if vui.Button(full).Small().Clicked() {
			m.S.Panel.ToggleFull()
		}
		if vui.Button("关闭侧栏").Small().Clicked() {
			_ = m.S.ToggleRightPanel()
		}
	})
}

// panelBody declares the active tab's view.
func (m *Model) panelBody() {
	tab := m.S.Panel.ActiveTab()
	if tab == nil {
		return
	}
	switch tab.Kind {
	case app.TabKindFiles:
		m.fileTreeView()
	case app.TabKindChanges:
		m.changesView()
	case app.TabKindView:
		m.filePreviewView()
	case app.TabKindDiff:
		m.panelDiffView()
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
