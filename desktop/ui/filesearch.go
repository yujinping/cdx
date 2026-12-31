package ui

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// fileSearchState is the workspace file search dialog opened by the right
// panel's 搜索文件 button (2026-12-30 spec).
type fileSearchState struct {
	open     bool
	query    string
	entries  []api.FileSearchEntry
	total    int
	scanned  int
	selected int
	err      string
}

// openFileSearch opens the search dialog on the empty query, which lists the
// workspace root entries (folders first).
func (m *Model) openFileSearch() {
	if m.S == nil {
		return
	}
	m.fileSearch.open = true
	m.fileSearch.query = ""
	m.fileSearch.selected = 0
	m.fileSearch.err = ""
	m.runFileSearch("")
}

func (m *Model) closeFileSearch() {
	m.fileSearch.open = false
}

// runFileSearch asks the kernel's file index for matches. It runs on every
// query edit (like the @ completion), never on paint.
func (m *Model) runFileSearch(query string) {
	if m.S == nil {
		return
	}
	res, err := m.S.SearchWorkspaceFiles(m.Context(), query)
	if err != nil {
		m.fileSearch.entries = nil
		m.fileSearch.total = 0
		m.fileSearch.err = err.Error()
		return
	}
	m.fileSearch.err = ""
	m.fileSearch.entries = res.Entries
	m.fileSearch.total = res.Total
	m.fileSearch.scanned = res.Scanned
	if m.fileSearch.selected >= len(res.Entries) || m.fileSearch.selected < 0 {
		m.fileSearch.selected = 0
	}
}

func (m *Model) moveFileSearchSelection(delta int) {
	n := len(m.fileSearch.entries)
	if n == 0 {
		return
	}
	m.fileSearch.selected = (m.fileSearch.selected + delta + n) % n
}

func (m *Model) chooseFileSearchSelected() {
	m.chooseFileSearch(m.fileSearch.selected)
}

// chooseFileSearch opens a file in the conversation column's preview tab, or
// reveals a folder in the right panel's tree.
func (m *Model) chooseFileSearch(index int) {
	if index < 0 || index >= len(m.fileSearch.entries) {
		return
	}
	entry := m.fileSearch.entries[index]
	abs := m.absSearchPath(entry.Path)
	m.closeFileSearch()
	if abs == "" {
		return
	}
	if entry.Dir {
		m.revealFileTreeDir(abs)
		return
	}
	m.openFile(abs)
}

// absSearchPath turns a workspace-relative search hit into an absolute path.
func (m *Model) absSearchPath(rel string) string {
	if rel == "" {
		return ""
	}
	root := ""
	if m.S != nil {
		root = m.S.Panel.Files.Root
		if root == "" {
			root = m.S.CurrentCwd()
		}
	}
	if root == "" {
		return rel
	}
	return joinPath(root, strings.TrimPrefix(rel, "/"))
}

// revealFileTreeDir opens the right panel if needed, loads the tree and
// expands the folders leading to abs, then asks the next paint to scroll that
// row into view.
func (m *Model) revealFileTreeDir(abs string) {
	if m.S == nil {
		return
	}
	ctx := m.Context()
	if !m.S.Panel.Open {
		_ = m.S.ToggleRightPanel()
	}
	root := m.S.Panel.Files.Root
	if root == "" || root != m.S.CurrentCwd() {
		if err := m.S.RefreshFileTree(ctx); err != nil {
			m.toast("展开目录失败：" + err.Error())
			return
		}
	}
	_ = m.S.Panel.Activate(app.TabFiles)
	if err := m.S.RevealInFileTree(ctx, abs); err != nil {
		m.toast("展开目录失败：" + err.Error())
		return
	}
	m.panel.focusTreePath = abs
}

// fileSearchModal is the file search overlay: a bare panel over a dimmed
// window like Cmd+K (no titled vui.Modal), with a 42px autofocused field and
// the fuzzy matches below it.
func (m *Model) fileSearchModal() {
	if !m.fileSearch.open {
		return
	}
	t := vui.PageTheme()
	bounds := vui.PageBounds()
	top := bounds.Height * 0.12
	side := (bounds.Width - 620) / 2
	if side < 20 {
		side = 20
	}
	maxList := bounds.Height * 0.52
	if maxList > 420 {
		maxList = 420
	}

	vui.Overlay(vui.OverlaySpec{Band: vui.LayerPaneChrome, Bounds: bounds}).Children(func() {
		backdrop := vui.Row().Fill().Background(gfx.RGBA(0, 0, 0, 0.32)).Hit(vui.ID(), "文件搜索遮罩")
		if backdrop.Clicked() {
			m.closeFileSearch()
		}
		vui.Column().Absolute().Top(top).Left(side).Right(side).Gap(8).Pad(10).
			Background(t.Card).Border(1, t.Border).Radius(14).Shadow(gfx.ShadowLG).Children(func() {
			field := vui.TextField(&m.fileSearch.query, "搜索文件输入", "搜索文件名或文件夹名…").
				Height(42).FontSize(14).AutoFocus().
				OnKey(func(event gfx.KeyEvent) gfx.EventResult {
					switch event.Key {
					case gfx.KeyDown:
						m.moveFileSearchSelection(1)
						return gfx.EventResult{Handled: true, Repaint: true}
					case gfx.KeyUp:
						m.moveFileSearchSelection(-1)
						return gfx.EventResult{Handled: true, Repaint: true}
					case gfx.KeyEnter:
						m.chooseFileSearchSelected()
						return gfx.EventResult{Handled: true, Repaint: true}
					case gfx.KeyEscape:
						m.closeFileSearch()
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
			if field.Changed() {
				m.fileSearch.selected = 0
				m.runFileSearch(m.fileSearch.query)
			}

			switch {
			case m.fileSearch.err != "":
				vui.Row().FillWidth().PadSides(18, 10, 18, 10).Justify(vui.Center).Children(func() {
					vui.Text("搜索失败：" + m.fileSearch.err).FontSize(12).Color(t.Danger)
				})
			case len(m.fileSearch.entries) == 0:
				vui.Row().FillWidth().PadSides(18, 10, 18, 10).Justify(vui.Center).Children(func() {
					vui.Text("没有匹配的文件或文件夹").FontSize(12).Color(t.MutedForeground)
				})
			default:
				vui.Scroll().FillWidth().MaxHeight(maxList).Children(func() {
					vui.Column().FillWidth().Gap(2).Children(func() {
						for i := range m.fileSearch.entries {
							vui.KeyInt(i)
							entry := m.fileSearch.entries[i]
							name := lastSlashSegment(entry.Path)
							dir := parentOfPath(entry.Path)
							row := vui.Button("打开 "+entry.Path).Ghost().FillWidth().Gap(8).PadSides(8, 8, 8, 8)
							if i == m.fileSearch.selected {
								row = row.Secondary()
							}
							row.Children(func() {
								if entry.Dir {
									vui.Icon(FolderIconForName(name, false)).Color(t.MutedForeground)
								} else {
									vui.Icon(FileIconFor(name)).Color(t.MutedForeground)
								}
								vui.Text(name).FontSize(13).Grow(1).Ellipsis()
								if dir != "" {
									vui.Text(dir).FontSize(11).Color(t.MutedForeground).MaxWidth(260).Ellipsis()
								}
							})
							if row.Clicked() {
								m.chooseFileSearch(i)
							}
						}
					})
				}).PadRight(scrollbarGutter).AlwaysScrollbars()
			}

			vui.Row().FillWidth().Items(vui.Center).Gap(6).PadSides(2, 4, 2, 4).Children(func() {
				vui.Text("↑↓ 选择 · Enter 打开 · Esc 关闭").FontSize(11).Color(t.MutedForeground).Grow(1)
				if m.fileSearch.total > 0 {
					count := fmt.Sprintf("%d 个结果", m.fileSearch.total)
					if m.fileSearch.total > len(m.fileSearch.entries) {
						count = fmt.Sprintf("仅显示前 %d 个", len(m.fileSearch.entries))
					}
					vui.Text(count).FontSize(11).Color(t.MutedForeground)
				}
			})
		})
	})
}

// lastSlashSegment is the basename of a slash-separated relative path.
func lastSlashSegment(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// parentOfPath is everything before the last slash ("" for root-level paths).
func parentOfPath(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}
