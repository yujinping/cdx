package ui

import (
	"math"
	"strings"
	"time"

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

// rightPanelView declares the resizable right column: the 文件 tab strip with
// its refresh / search actions, then the file tree. The 变更 tab and the
// file/diff preview tabs live in the conversation column's tab strip (2026-12-30
// spec), so the right panel only ever shows the tree.
func (m *Model) rightPanelView() {
	if m.S == nil || !m.S.Panel.Open {
		return
	}

	t := vui.PageTheme()
	// The right hairline is --border, as .filepanel's border-left is; the
	// context menu keeps the reset the Splitter offered (R-59, R-60).
	divider := m.paneDivider(&m.rightDiv, dividerSpec{
		label: "调整右栏宽度",
		line:  t.Border,
		sign:  -1,
		lo:    platform.MinRightPanelWidth,
		width: m.rightDisplayWidth,
		max:   m.rightMaxWidth,
		set:   func(w float32) { _ = m.S.SetRightPanelWidth(w) },
		reset: func() { _ = m.S.ResetRightPanelWidth() },
	})
	vui.ContextMenu(divider, func(menu *vui.MenuItems) {
		if menu.Item("恢复默认宽度 300").Clicked() {
			_ = m.S.ResetRightPanelWidth()
		}
	})

	vui.Column().Width(m.rightDisplayWidth()).FillHeight().Background(t.Card).Children(func() {
		m.panelContents()
	})
}

// panelContents is the panel inside both its docked column and its full modal.
func (m *Model) panelContents() {
	m.ensurePanelLoaded()
	m.panelHeader()
	m.panelBody()
}

// activeRightTab is the tab the right panel shows: always 文件. The 变更 tab
// moved to the conversation column's tab strip, and file/diff previews open
// there too.
func (m *Model) activeRightTab() *app.Tab {
	if m.S == nil {
		return nil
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

// panelHeader is the panel's 文件 tab plus its refresh / search actions on one
// row (.fp-tabs in public/style.css). The 关闭侧栏 button was removed (the
// topbar's 右栏开关 still toggles the panel) and 铺满 was replaced by 搜索文件.
func (m *Model) panelHeader() {
	vui.Column().FillWidth().Shrink(0).Children(func() {
		// Side by side the panel starts under the topbar's title row, so its tab
		// row is the same 42px as the conversation tabs: a hairline, the row
		// (.fp-tabs height 42 with its inset top line), and the bottom hairline.
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
		vui.Row().FillWidth().Height(40).PadLeft(6).PadRight(11).Items(vui.Center).Gap(2).Children(func() {
			for i := range m.S.Panel.Tabs {
				tab := m.S.Panel.Tabs[i]
				if tab.Kind != app.TabKindFiles {
					continue
				}
				vui.KeyInt(i)
				m.rightTabButton(tab)
			}
			vui.Row().Grow(1)
			refresh := m.refreshIconButton()
			if refresh.Clicked() {
				m.refreshActivePanel()
			}
			if iconButton("搜索文件", Search).Clicked() {
				m.openFileSearch()
			}
		})
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
	})
}

// refreshSpinWindow is how long the 刷新 icon turns after a click so even a
// fast local refresh shows a reaction (the Web UI keeps #fp-refresh.spinning
// for at least 500ms, fpSpin 0.7s per turn). One full turn ends at 0° so the
// icon lands back exactly where it started.
const refreshSpinWindow = 600 * time.Millisecond

// refreshSpinAngle is the icon rotation for the feedback window, in radians;
// spinning is false once the window is over.
func refreshSpinAngle(elapsed time.Duration) (angle float32, spinning bool) {
	if elapsed < 0 || elapsed >= refreshSpinWindow {
		return 0, false
	}
	return float32(elapsed) / float32(refreshSpinWindow) * 2 * math.Pi, true
}

// refreshIconButton is the header's 刷新 button: it turns a full circle over
// refreshSpinWindow after a click, asking for the next frame while it runs.
func (m *Model) refreshIconButton() vui.Box {
	btn := iconButton("刷新", RefreshCw)
	if !m.panel.refreshSpin {
		return btn
	}
	angle, spinning := refreshSpinAngle(vui.Canvas().Now() - m.panel.refreshStart)
	if !spinning {
		m.panel.refreshSpin = false
		return btn
	}
	vui.Canvas().RequestFrame()
	return btn.IconTransform(gfx.IconTransform{Rotate: angle})
}

// refreshActivePanel is the panel header's 刷新: the 变更 view when the
// conversation column shows it (its tab lives there now), the file tree
// otherwise. A click inside the spin window is ignored, like the Web UI's
// .spinning guard; a failure surfaces a toast.
func (m *Model) refreshActivePanel() {
	now := vui.Canvas().Now()
	if m.panel.refreshSpin && now-m.panel.refreshStart < refreshSpinWindow {
		return
	}
	m.panel.refreshSpin = true
	m.panel.refreshStart = now
	var err error
	if m.mainTab == app.TabChanges {
		err = m.S.RefreshChanges(m.Context())
	} else {
		err = m.S.RefreshFileTree(m.Context())
	}
	if err != nil {
		m.toast("刷新失败：" + err.Error())
	}
}

// rightTabButton is the 文件 tab: a 26px tab with the accent indicator.
func (m *Model) rightTabButton(tab app.Tab) {
	t := vui.PageTheme()
	col := vui.Column().Height(26).Shrink(0).Hit(vui.ID(), tab.Title).Children(func() {
		vui.Row().Height(23).Items(vui.Center).PadX(9).Children(func() {
			vui.Text(tab.Title).FontSize(12.5).Weight(gfx.WeightMedium).Color(t.Foreground)
		})
		vui.Row().Height(3).FillWidth().PadX(6).Children(func() {
			vui.Row().FillWidth().Height(3).Background(t.Primary)
		})
	})
	if col.Clicked() {
		m.S.Panel.Activate(tab.ID)
	}
}

// panelBody declares the fixed 文件 tab's view (fileTreeView).
func (m *Model) panelBody() {
	if m.activeRightTab() == nil {
		return
	}
	m.fileTreeView()
}

// panelState is the right panel's widget state (tree, preview, diff).
type panelState struct {
	tree     vui.TreeState
	treeSel  vui.Selection
	treeKeys map[string]int
	rows     []panelTreeRow

	// The source editor and the diff are rebuilt when what they show changes
	// (content, file, side, theme); the highlight palette follows the theme.
	source      *codeeditor.Editor
	srcPath     string
	srcRevision string
	srcEOL      string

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
	mdImages   markdownImageCache
	mdImageGen uint64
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

	// focusTreePath is a tree row (absolute path) the next paint scrolls into
	// view — set when a folder is chosen in the file search dialog.
	focusTreePath string

	loadingTree   bool
	loadingChange bool

	// The 刷新 button's feedback: refreshStart is the canvas clock of the
	// click and refreshSpin is true while the icon is turning.
	refreshStart time.Duration
	refreshSpin  bool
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
