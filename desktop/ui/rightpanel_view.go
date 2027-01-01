package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/ui/markdown"
	"github.com/vivaui/viva/ui/textview"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/ui/mdfile"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

const (
	// Web .fp-row has an 8px inset. Viva reserves 24px before branch content
	// for its disclosure control, so leaf rows reserve the same column before
	// their icon instead of starting at the row edge.
	fileTreeRowInset       float32 = 8
	fileTreeDisclosureSlot float32 = 24
)

func fileTreeLeafSpacerWidth(gap float32) float32 {
	if gap < 0 || gap >= fileTreeDisclosureSlot {
		return fileTreeDisclosureSlot
	}
	return fileTreeDisclosureSlot - gap
}

// shortPath abbreviates the user's home directory to ~, mirroring Web.
func shortPath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

// panelTreeRow is one visible row of the file tree. The tree is flattened on
// every paint from the lazily loaded directory cache, so expanding a folder or
// switching workspaces never leaves stale rows behind.
type panelTreeRow struct {
	Path     string
	Name     string
	Depth    int
	Dir      bool
	Root     bool
	Expanded bool
	Loading  bool
}

func isImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".ico", ".tif", ".tiff", ".avif":
		return true
	}
	return false
}

func (m *Model) syncPanelCaches() {
	theme := "light"
	if m.Dark() {
		theme = "dark"
	}
	if m.panel.themeKey != theme || m.panel.hlEditor == nil {
		m.panel.themeKey = theme
		m.panel.hlEditor = syntax.New(syntax.PaletteFor(m.Dark()))
	}
}

func (m *Model) rebuildTreeRows() {
	files := m.S.Panel.Files
	root := files.Root
	if root == "" {
		root = m.S.CurrentCwd()
	}
	m.panel.rows = m.panel.rows[:0]
	if root == "" {
		return
	}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, ok := files.Nodes[dir]
		if !ok {
			return
		}
		for _, e := range entries {
			isDir := e.Type == "dir"
			expanded := isDir && files.Expanded[e.Path]
			m.panel.rows = append(m.panel.rows, panelTreeRow{
				Path:     e.Path,
				Name:     e.Name,
				Depth:    depth,
				Dir:      isDir,
				Expanded: expanded,
				Loading:  isDir && files.Loading[e.Path],
			})
			if expanded {
				walk(e.Path, depth+1)
			}
		}
	}
	walk(root, 0)
}

func (m *Model) insertAtRef(path string) {
	m.S.InsertAtRef(path)
	m.draftField.SetText(m.S.Draft())
	m.draft = m.S.Draft()
	m.toast("已添加 @" + m.relativePath(path))
}

func (m *Model) relativePath(path string) string {
	root := m.S.CurrentCwd()
	if root != "" {
		if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(path)
}

func (m *Model) copyPanelText(text, done string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	m.copyText(text, done)
}

// rowMenu declares the file/folder context menu shared by tree rows and the
// workspace root. The menu is attached to the row box so a secondary click
// anywhere on the row opens it.
func (m *Model) rowMenu(r panelTreeRow) func(*vui.MenuItems) {
	return func(menu *vui.MenuItems) {
		if menu.Item("添加到会话").Clicked() {
			m.insertAtRef(r.Path)
		}
		if !r.Root {
			if menu.Item("复制相对路径").Clicked() {
				m.copyPanelText(m.relativePath(r.Path), "已复制相对路径")
			}
		}
		if menu.Item("复制绝对路径").Clicked() {
			m.copyPanelText(r.Path, "已复制绝对路径")
		}
		if !r.Dir {
			m.fileOpenerMenu(menu, r.Path)
		}
		if menu.Item("在文件管理器显示").Clicked() {
			if err := m.B.Reveal(m.Context(), r.Path); err != nil {
				m.toast("显示文件失败：" + err.Error())
			}
		}
		if r.Root {
			if menu.Item("刷新").Clicked() {
				_ = m.S.RefreshFileTree(m.Context())
			}
		}
	}
}

func (m *Model) fileTreeView() {
	t := vui.PageTheme()
	files := &m.S.Panel.Files
	m.rebuildTreeRows()
	if m.panel.focusTreePath != "" {
		for i, r := range m.panel.rows {
			if r.Path == m.panel.focusTreePath {
				m.panel.tree.ScrollIntoView(i)
				break
			}
		}
		m.panel.focusTreePath = ""
	}

	vui.Column().FillWidth().FillHeight().Children(func() {
		head := vui.Row().FillWidth().PadSides(10, 12, 10, 12).Items(vui.Center).Gap(8).Hit(vui.ID(), "复制工作区路径")
		head.Tooltip("点击复制工作区完整路径").Children(func() {
			vui.Icon(Folder).Color(t.MutedForeground)
			vui.Text(shortPath(files.Root)).FontSize(12).Color(t.MutedForeground).Grow(1).Ellipsis()
			vui.Text("当前工作区").FontSize(10.5).Color(m.muted2()).Shrink(0)
		})
		if head.Clicked() && files.Root != "" {
			m.copyPanelText(files.Root, "已复制工作区路径："+files.Root)
		}
		vui.Row().FillWidth().Height(1).Background(m.borderSoft())

		if files.Error != "" {
			vui.Row().Pad(12).Gap(6).Children(func() {
				vui.Text(files.Error).Small().Color(t.Danger)
				if vui.Button("重试").Small().Clicked() {
					_ = m.S.RefreshFileTree(m.Context())
				}
			})
			return
		}
		if len(m.panel.rows) == 0 {
			vui.Row().Pad(12).Children(func() { vui.Text("暂无文件").Small().Muted() })
			return
		}

		rows := m.panel.rows
		tree := &m.panel.tree
		// .fp-row: 27px tall, 13px label.
		tree.RowHeight = 27
		tree.Key = func(i int) int { return m.treeKey(rows[i].Path) }
		tree.Label = func(i int) string { return rows[i].Name }
		tree.Selection = &m.panel.treeSel
		tree.Node = func(i int) vui.TreeNode {
			r := rows[i]
			return vui.TreeNode{
				Depth:    r.Depth,
				Branch:   r.Dir && !r.Root,
				Expanded: r.Expanded,
				Loading:  r.Loading,
			}
		}
		vui.Tree(tree, len(rows), tree.Label, func(i int) {
			r := rows[i]
			ink := m.muted2() // .fp-row[data-type="file"]
			if r.Dir {
				ink = m.textDim() // .fp-row[data-type="dir"]
				vui.Icon(FolderIconForName(r.Name, r.Expanded)).Color(ink)
			} else {
				vui.Spacer().Width(fileTreeLeafSpacerWidth(t.Metrics.GapItem)).Grow(0).Shrink(0)
				vui.Icon(FileIconFor(r.Name)).Color(ink)
			}
			name := vui.Text(r.Name).FontSize(13).Color(ink).Ellipsis().Grow(1).LabelFor(tree.RowID(i))
			vui.ContextMenu(name, m.rowMenu(r))
			if r.Loading {
				vui.Text("加载中…").Small().Muted()
			}
		}).Label("文件树").Grow(1).PadLeft(fileTreeRowInset).PadRight(scrollbarGutter).AlwaysScrollbars()

		if idx, ok := tree.Toggled(); ok && idx >= 0 && idx < len(rows) {
			r := rows[idx]
			if r.Dir && !r.Root {
				if err := m.S.ToggleDir(m.Context(), r.Path); err != nil {
					m.toast("加载目录失败：" + err.Error())
				}
			}
		}
		if idx, ok := tree.Chosen(); ok && idx >= 0 && idx < len(rows) {
			r := rows[idx]
			// Shift+click on a file inserts its @ reference (as the Web UI does)
			// instead of opening it.
			if info, ok := vui.Canvas().ClickInfo(); ok && info.Modifiers&vui.Shift != 0 && !r.Dir {
				m.panel.treeSel.Clear()
				m.insertAtRef(r.Path)
				return
			}
			if r.Dir {
				if r.Root {
					m.copyPanelText(r.Path, "已复制工作区路径："+r.Path)
					return
				}
				if err := m.S.ToggleDir(m.Context(), r.Path); err != nil {
					m.toast("加载目录失败：" + err.Error())
				}
				return
			}
			m.openPanelPath(r.Path)
		}

		vui.Row().FillWidth().Height(1).Background(m.borderSoft())
		vui.Row().FillWidth().PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("单击文件在会话区查看；右键添加到会话或外部打开").FontSize(11).Color(m.muted2()).Ellipsis()
		})
	})
}

func (m *Model) changesView() {
	t := vui.PageTheme()
	c := &m.S.Panel.Changes
	vui.Column().FillWidth().FillHeight().Children(func() {
		if c.Error != "" {
			vui.Row().Pad(12).Gap(6).Children(func() {
				vui.Text(c.Error).Small().Color(t.Danger)
				if vui.Button("重试").Small().Clicked() {
					_ = m.S.RefreshChanges(m.Context())
				}
			})
			return
		}
		if c.Fallback {
			if len(c.ThreadChanges) == 0 {
				vui.Row().Pad(12).Children(func() {
					vui.Text("当前工作区不是 Git 仓库，且本会话还没有文件改动").Small().Muted()
				})
				return
			}
			vui.Row().PadSides(10, 12, 8, 12).Children(func() { vui.Text("本会话写入的文件").Small().Muted() })
			for i := range c.ThreadChanges {
				ch := c.ThreadChanges[i]
				vui.KeyInt(i)
				if vui.Button(ch.Path).Ghost().Small().FillWidth().Clicked() {
					m.openPanelPath(ch.Path)
				}
			}
			return
		}
		if c.Data == nil {
			vui.Row().Pad(12).Children(func() { vui.Text("加载变更…").Small().Muted() })
			return
		}
		d := c.Data
		vui.Row().FillWidth().PadSides(10, 12, 8, 12).Items(vui.Center).Gap(6).Children(func() {
			vui.Icon(GitBranch)
			if d.Detached {
				vui.Badge("detached")
			} else if d.Branch != "" {
				vui.Text(d.Branch).FontSize(12).Color(t.Foreground).Ellipsis()
			}
			if d.Ahead > 0 {
				vui.Text(fmt.Sprintf("↑%d", d.Ahead)).Small().Muted()
			}
			if d.Behind > 0 {
				vui.Text(fmt.Sprintf("↓%d", d.Behind)).Small().Muted()
			}
			vui.Row().Grow(1)
			vui.Text(fmt.Sprintf("%d 个文件", d.Counts.Total)).Small().Muted()
		})
		if len(c.Groups) == 0 {
			vui.Row().Pad(12).Children(func() { vui.Text("没有未提交的更改").Small().Muted() })
			return
		}
		vui.Scroll().FillWidth().Grow(1).Children(func() {
			for gi := range c.Groups {
				g := c.Groups[gi]
				vui.KeyInt(gi)
				vui.Column().FillWidth().Gap(1).PadSides(2, 6, 6, 6).Children(func() {
					vui.Row().FillWidth().PadSides(4, 6, 4, 8).Gap(6).Children(func() {
						vui.Text(g.Title).FontSize(11).Color(t.MutedForeground).Grow(1)
						vui.Text(strconv.Itoa(len(g.Files))).FontSize(11).Color(t.MutedForeground)
					})
					for fi := range g.Files {
						f := g.Files[fi]
						vui.KeyInt(gi*10000 + fi)
						side := "worktree"
						if g.Kind == "staged" {
							side = "staged"
						}
						add, del := f.Additions, f.Deletions
						if side == "staged" && (f.StagedAdditions > 0 || f.StagedDeletions > 0) {
							add, del = f.StagedAdditions, f.StagedDeletions
						} else if side == "worktree" && (f.WorktreeAdditions > 0 || f.WorktreeDeletions > 0) {
							add, del = f.WorktreeAdditions, f.WorktreeDeletions
						}
						label := f.Path
						if f.OldPath != "" && f.OldPath != f.Path {
							label = f.OldPath + " → " + f.Path
						}
						row := vui.Button(label).Ghost().Small().FillWidth().Height(27).Gap(6).PadSides(8, 7, 8, 7)
						row.Children(func() {
							vui.Icon(FileIconFor(f.Path)).Color(t.MutedForeground)
							vui.Text(label).FontSize(12.5).Grow(1).Ellipsis()
							if f.Binary {
								vui.Text("二进制").FontSize(11).Color(t.MutedForeground)
							} else {
								if add > 0 {
									vui.Text("+" + strconv.Itoa(add)).FontSize(11).Color(t.Success)
								}
								if del > 0 {
									vui.Text("-" + strconv.Itoa(del)).FontSize(11).Color(t.Danger)
								}
							}
						})
						if row.Clicked() {
							m.openDiff(f.Path, side)
						}
					}
				})
			}
		}).PadRight(scrollbarGutter).AlwaysScrollbars()
		vui.Row().FillWidth().Height(1).Background(t.Border)
		vui.Row().FillWidth().PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("点击文件查看改动").FontSize(11).Color(t.MutedForeground)
		})
	})
}

func (m *Model) openPanelPath(path string) {
	if path == m.S.Panel.View.Path && m.sourceBufferDirty() {
		return // already showing this file: do not reload over a draft
	}
	if path != m.S.Panel.View.Path && m.sourceBufferDirty() {
		m.askFilePrompt(filePromptOpen, path, "", "")
		return
	}
	m.openPanelPathNow(path)
}

func (m *Model) openPanelPathNow(path string) {
	if isImagePath(path) {
		m.S.Panel.OpenFile(path)
		m.S.Panel.View = app.FileViewState{Path: path}
		m.mainTab = app.TabKindView + ":" + path
		m.loadPanelImage(path)
		return
	}
	m.openFile(path)
}

// openFile opens (or reuses) a file preview tab and shows it in the
// conversation column.
func (m *Model) openFile(path string) {
	if path == m.S.Panel.View.Path && m.sourceBufferDirty() {
		return // already showing this file: do not reload over a draft
	}
	if path != m.S.Panel.View.Path && m.sourceBufferDirty() {
		m.askFilePrompt(filePromptOpen, path, "", "")
		return
	}
	m.openFileNow(path)
}

func (m *Model) openFileNow(path string) {
	if isImagePath(path) {
		m.openPanelPathNow(path)
		return
	}
	// The tab is opened before its preview loads, so the conversation column
	// switches to it even when the read fails: the error belongs in the tab.
	m.mainTab = app.TabKindView + ":" + path
	if err := m.S.OpenFileTab(m.Context(), path); err != nil {
		m.toast("打开文件失败：" + err.Error())
	}
}

// openDiff opens (or reuses) a diff tab and shows it in the conversation
// column.
func (m *Model) openDiff(path, side string) {
	m.mainTab = app.TabKindDiff + ":" + path
	if err := m.S.OpenDiffTab(m.Context(), path, side); err != nil {
		m.toast("打开改动失败：" + err.Error())
	}
}

func (m *Model) loadPanelImage(path string) {
	if m.B == nil {
		return
	}
	m.panel.imageFor = path
	m.panel.imageErr = ""
	m.panel.imageLoading = true
	ctx := m.Context()
	go func() {
		data, err := m.B.Image(ctx, path)
		m.post(ctx, func() {
			if m.panel.imageFor != path {
				return
			}
			m.panel.imageLoading = false
			if err != nil {
				m.panel.imageErr = err.Error()
				return
			}
			if err := m.openImagePreview(filepath.Base(path), data); err != nil {
				m.panel.imageErr = err.Error()
			}
		})
	}()
}

func (m *Model) filePreviewView() {
	t := vui.PageTheme()
	colors := m.filePreviewColors()
	tab := m.S.Panel.TabByID(m.mainTab)
	if tab == nil {
		tab = m.S.Panel.ActiveTab()
	}
	if tab == nil {
		return
	}
	v := &m.S.Panel.View
	if m.panel.mdPath != "" && m.panel.mdPath != v.Path {
		m.resetMarkdownImages()
	}
	isMd := isMarkdownFilePath(v.Path)
	if m.fileViewIsSource(v) {
		m.prepareSourceEditor(v)
	}
	vui.Column().FillWidth().FillHeight().Background(colors.panel).Children(func() {
		// .diff-head: 13px 16px, gap 10, .diff-title 13px semibold mono, .diff-sub
		// 11.5px --muted-2 that wraps under it.
		vui.Row().FillWidth().PadSides(13, 16, 13, 16).Items(vui.Center).Gap(10).Children(func() {
			vui.Column().Grow(1).Gap(2).Children(func() {
				vui.Text(filepath.Base(v.Path)).Mono().Weight(gfx.WeightSemibold).FontSize(13).Ellipsis()
				vui.Wrap(v.Path).FontSize(11.5).Color(m.muted2()).Grow(1)
			})
			if isImagePath(v.Path) {
				label := "加载图片"
				if m.panel.imageLoading {
					label = "加载中…"
				} else if m.panel.imageErr != "" && m.panel.imageFor == v.Path {
					label = "重试"
				}
				if vui.Button(label).Small().Ghost().Clicked() {
					m.loadPanelImage(v.Path)
				}
			} else if isMd {
				mode := v.Mode
				if mode == "" {
					mode = "preview"
				}
				label := "源码"
				if mode == "source" {
					label = "预览"
				}
				if vui.Button(label).Ghost().Small().FontSize(13).Color(m.muted2()).Tooltip("切换预览/源码").Clicked() {
					if mode == "preview" {
						m.requestFileViewMode("source")
					} else {
						m.requestFileViewMode("preview")
					}
				}
			}
			// .fp-file-actions: the preview's 文件操作 menu — the same items
			// the tree rows carry (添加到会话, 复制路径, 打开, 在文件管理器显示).
			treeRow := panelTreeRow{Path: v.Path}
			actions := iconButton("文件操作", FileActions)
			if actions.Clicked() {
				m.panel.fileMenu = !m.panel.fileMenu
			}
			vui.Menu(actions, &m.panel.fileMenu, m.rowMenu(treeRow))
		})
		vui.Row().FillWidth().Height(1).Background(t.Border)

		if m.fileViewIsSource(v) && m.sourceFileEditable(v) {
			vui.Row().FillWidth().PadSides(13, 16, 6, 16).Items(vui.Center).Gap(6).Children(func() {
				if v.Dirty {
					vui.Text("未保存").Small().Color(t.Warning).Grow(1)
				} else {
					vui.Row().Grow(1)
				}
				label := "保存"
				if v.Saving {
					label = "保存中…"
				}
				if vui.Button(label).Small().Ghost().Disabled(!v.Dirty || v.Saving).Clicked() {
					_, _ = m.saveSourceEditor()
				}
				if v.Dirty {
					if vui.Button("放弃…").Small().Ghost().Color(m.muted2()).Clicked() {
						m.askFilePrompt(filePromptDiscard, "", "", "")
					}
				}
			})
		}
		if m.fileViewIsSource(v) && v.Degraded {
			vui.Row().FillWidth().PadSides(13, 16, 6, 16).Children(func() {
				vui.Text("文件过大，只读").Small().Color(m.muted2())
			})
		}
		if v.SaveError != "" {
			vui.Row().FillWidth().PadSides(13, 16, 6, 16).Items(vui.Center).Gap(8).Children(func() {
				vui.Text(v.SaveError).Small().Color(t.Danger).Grow(1)
				if v.Conflict {
					if vui.Button("重新载入…").Small().Ghost().Clicked() {
						m.fileReloadConfirm = true
					}
				}
			})
		}

		if v.Error != "" {
			vui.Column().FillWidth().Grow(1).Pad(14).Gap(6).Children(func() {
				vui.Text(v.Error).Small().Color(t.Danger)
				if vui.Button("重试").Small().Clicked() {
					_ = m.S.LoadFileView(m.Context(), v.Path)
				}
			})
			return
		}
		if v.Loading {
			vui.Column().FillWidth().Grow(1).Pad(14).Children(func() {
				vui.Text("加载中…").Small().Muted()
			})
			return
		}
		if isImagePath(v.Path) {
			vui.Column().FillWidth().Grow(1).Pad(14).Gap(6).Children(func() {
				if m.panel.imageErr != "" && m.panel.imageFor == v.Path {
					vui.Text("图片预览失败：" + m.panel.imageErr).Small().Color(t.Danger)
					return
				}
				vui.Text("图片文件").Small().Muted()
				vui.Text("点击「加载图片」放大预览，支持缩放与平移。").Small().Muted()
			})
			return
		}
		if isMd && (v.Mode == "" || v.Mode == "preview") {
			// The md2x document owns its padding and reading column; the
			// WebView boundary equals the Web UI's .fp-view-body.
			m.markdownPreviewView(v)
			return
		}
		vui.Column().FillWidth().Grow(1).PadSides(14, 16, 20, 16).Children(func() {
			if !m.sourceEditorView(v) {
				m.sourceFileView(v)
			}
		})
	})
}

// markdownFallbackView is the Viva Markdown preview used when the system
// WebView or md2x is unavailable; it must never be mistaken for the md2x
// success path.
func (m *Model) markdownFallbackView(v *app.FileViewState) {
	st := &m.panel.md
	width := m.mainColumnWidth() - 40
	if width < 240 {
		width = 240
	}
	if m.panel.mdPath != v.Path || m.panel.mdText != v.Text || m.panel.mdDark != m.Dark() || m.panel.mdWidth != width {
		m.panel.mdPath = v.Path
		m.panel.mdText = v.Text
		m.panel.mdDark = m.Dark()
		m.panel.mdWidth = width
		p := syntax.PaletteFor(m.Dark())
		st.Style = markdown.Style{Size: 14, LineHeight: 20, Highlight: mdHighlight(p), Image: m.markdownImage}
		st.Look = mdLookFor(m.theme, p)
		roots := m.markdownImageRoots()
		st.Source = mdfile.Convert(v.Text, func(source string) (string, bool) {
			image, ok := resolveMarkdownImageSource(v.Path, roots, source)
			if !ok {
				return "", false
			}
			if image.Remote {
				return image.Key, true
			}
			return image.LocalPath, true
		})
		st.Relayout()
	}
	h := st.Measure(vui.Canvas(), width)
	if h < 20 {
		h = 20
	}
	vui.Scroll().FillWidth().Grow(1).Children(func() {
		box := markdown.View("文件预览", st).FillWidth().Height(h)
		vui.ContextMenu(box, func(menu *vui.MenuItems) {
			sel := st.SelectedText()
			if menu.Item("复制").Disabled(sel == "").Clicked() {
				m.copyPanelText(sel, "已复制")
			}
			if menu.Item("添加到对话").Disabled(sel == "").Clicked() {
				line := 1
				plain := st.PlainText()
				start, _ := st.Selection.Range([]byte(plain))
				if start > 0 && start <= len(plain) {
					line = strings.Count(plain[:start], "\n") + 1
				}
				m.S.InsertSelectionRef(v.Path, line, line)
				m.draftField.SetText(m.S.Draft())
				m.draft = m.S.Draft()
			}
		})
	}).PadRight(scrollbarGutter).AlwaysScrollbars()
}

// sourceFileView renders a text file with line numbers, lightweight syntax
// highlighting, text selection and a context menu. Large files degrade to a
// scrollable plain text view without building a line-number column.
func (m *Model) sourceFileView(v *app.FileViewState) {
	colors := m.filePreviewColors()
	m.syncPanelCaches()
	if m.panel.tvPath != v.Path || m.panel.tvText != v.Text || m.panel.tvDegraded != v.Degraded {
		m.panel.tvPath = v.Path
		m.panel.tvText = v.Text
		m.panel.tvDegraded = v.Degraded
		m.panel.tvRev++
		raw := strings.Split(strings.ReplaceAll(v.Text, "\r\n", "\n"), "\n")
		width := len(strconv.Itoa(len(raw)))
		m.panel.tvPrefix = width + 2
		lines := make([]string, len(raw))
		for i, line := range raw {
			lines[i] = fmt.Sprintf("%*d  %s", width, i+1, line)
		}
		m.panel.tvLines = lines
	}
	lines := m.panel.tvLines
	font := gfx.TextStyle{Size: 12, Mono: true, Color: colors.text}
	if v.Degraded {
		m.panel.tv.Declare(textview.Spec{
			Label:      "文件预览",
			Source:     textview.Strings(lines),
			Font:       font,
			Selection:  colors.selection,
			LineHeight: 18,
			PadX:       8,
			PadY:       6,
			Scroll:     true,
			Wrap:       true,
			Revision:   m.panel.tvRev,
			Menu: func(menu *vui.MenuItems) {
				sel := stripLineNumbers(m.panel.tv.Text(), m.panel.tvPrefix)
				if menu.Item("复制").Disabled(sel == "").Clicked() {
					m.copyPanelText(sel, "已复制")
				}
				if menu.Item("添加到对话").Disabled(sel == "").Clicked() {
					from, to, ok := m.panel.tv.Selection.Range(textview.Strings(lines))
					if ok {
						m.S.InsertSelectionRef(v.Path, from.Line+1, to.Line+1)
						m.draftField.SetText(m.S.Draft())
						m.draft = m.S.Draft()
					}
				}
			},
		}).FillWidth().Grow(1)
		return
	}

	prefix := m.panel.tvPrefix
	lang := syntax.LanguageForPath(v.Path)
	hl := m.panel.hlEditor
	spec := textview.Spec{
		Label:      "文件预览",
		Source:     textview.Strings(lines),
		Font:       font,
		Selection:  colors.selection,
		LineHeight: 18,
		PadX:       8,
		PadY:       6,
		Wrap:       false,
		Revision:   m.panel.tvRev,
		Spans: func(n int, line string, dst []textview.Span) []textview.Span {
			dst = dst[:0]
			if prefix > 0 && len(line) >= prefix {
				dst = append(dst, textview.Span{From: 0, To: prefix, Color: colors.lineNumber})
			}
			if len(line) <= prefix || hl == nil {
				return dst
			}
			runs := hl(lang, line[prefix:], nil)
			for _, r := range runs {
				if r.End <= r.Start {
					continue
				}
				dst = append(dst, textview.Span{From: r.Start + prefix, To: r.End + prefix, Color: r.Color, Italic: r.Italic})
			}
			return dst
		},
		Menu: func(menu *vui.MenuItems) {
			sel := stripLineNumbers(m.panel.tv.Text(), prefix)
			if menu.Item("复制").Disabled(sel == "").Clicked() {
				m.copyPanelText(sel, "已复制")
			}
			if menu.Item("添加到对话").Disabled(sel == "").Clicked() {
				from, to, ok := m.panel.tv.Selection.Range(textview.Strings(lines))
				if ok {
					m.S.InsertSelectionRef(v.Path, from.Line+1, to.Line+1)
					m.draftField.SetText(m.S.Draft())
					m.draft = m.S.Draft()
				}
			}
		},
	}
	// A scroll area with the line-numbered source inside keeps the gutter
	// aligned and lets textview own selection across the whole file.
	vui.Scroll().FillWidth().Grow(1).Children(func() {
		m.panel.tv.Declare(spec).FillWidth()
	}).Background(colors.code).PadRight(scrollbarGutter).AlwaysScrollbars()
}

func stripLineNumbers(text string, prefix int) string {
	if prefix <= 0 || text == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if len(l) >= prefix {
			lines[i] = l[prefix:]
		}
	}
	return strings.Join(lines, "\n")
}

func (m *Model) panelDiffView() {
	t := vui.PageTheme()
	m.syncPanelCaches()
	d := &m.S.Panel.Diff
	vui.Column().FillWidth().FillHeight().Background(t.Card).Children(func() {
		vui.Row().FillWidth().PadSides(9, 12, 9, 12).Items(vui.Center).Gap(8).Children(func() {
			vui.Column().Grow(1).Gap(1).Children(func() {
				vui.Text(filepath.Base(d.Path)).Bold().FontSize(12).Ellipsis()
				vui.Text(d.Path).FontSize(11).Color(t.MutedForeground).Ellipsis()
			})
			// Version switch: both buttons stay visible so the available sides
			// are obvious; a side that does not exist for this file is disabled.
			staged, worktree := m.diffSides(d.Path)
			if vui.Button("工作区").Small().Ghost().Disabled(d.Side == "worktree" || !worktree).
				Clicked() {
				_ = m.S.SetDiffSide(m.Context(), "worktree")
			}
			if vui.Button("已暂存").Small().Ghost().Disabled(d.Side == "staged" || !staged).
				Clicked() {
				_ = m.S.SetDiffSide(m.Context(), "staged")
			}
		})
		vui.Row().FillWidth().Height(1).Background(t.Border)

		if d.Error != "" {
			vui.Column().FillWidth().Grow(1).Pad(14).Gap(6).Children(func() {
				vui.Text(d.Error).Small().Color(t.Danger)
				if vui.Button("重试").Small().Clicked() {
					_ = m.S.LoadDiff(m.Context(), d.Path, d.Side)
				}
			})
			return
		}
		if d.Loading || d.Data == nil {
			vui.Column().FillWidth().Grow(1).Pad(14).Children(func() {
				vui.Text("加载改动…").Small().Muted()
			})
			return
		}
		if d.Data.Binary || d.Data.Truncated {
			msg := "二进制文件，无法显示文本差异"
			if d.Data.Truncated {
				msg = "改动过大，已截断显示"
			}
			vui.Row().PadX(14).PadY(6).Children(func() { vui.Text(msg).Small().Muted() })
			if d.Data.Diff == "" {
				return
			}
		}

		if m.panel.diffData != d.Data || m.panel.diffPath != d.Path || m.panel.diffSide != d.Side || m.panel.diffDark != m.Dark() {
			m.panel.diffData = d.Data
			m.panel.diffPath = d.Path
			m.panel.diffSide = d.Side
			m.panel.diffDark = m.Dark()
			m.panel.diffRaw = d.Data.Diff
			m.panel.diffResult = syntax.DiffRowsFor(d.Path, d.Data.Diff, "", "")
			m.panel.diffParsed = syntax.ParseGitDiff(d.Data.Diff)
		}
		if m.panel.diff == nil {
			m.panel.diff = &codeeditor.Diff{}
		}
		vui.Row().PadSides(4, 14, 4, 14).Gap(8).Children(func() {
			if m.panel.diffParsed.RenamedFrom != "" {
				vui.Text("重命名自 " + m.panel.diffParsed.RenamedFrom).Small().Muted()
			}
			vui.Text(fmt.Sprintf("+%d  -%d", m.panel.diffParsed.Added, m.panel.diffParsed.Removed)).Small().Muted()
		})
		m.panel.diff.Snapshot = components.CodeDiffSnapshot{
			Result:    m.panel.diffResult,
			Layout:    components.CodeDiffUnified,
			Language:  syntax.LanguageForPath(d.Path),
			Highlight: m.panel.hlEditor,
			ReadOnly:  true,
		}
		codeeditor.DiffView("改动:"+d.Path, m.panel.diff).FillWidth().Grow(1)
	})
}

func (m *Model) diffSides(path string) (staged, worktree bool) {
	c := m.S.Panel.Changes
	if c.Data == nil {
		return false, true
	}
	for i := range c.Data.Files {
		f := &c.Data.Files[i]
		if f.Path != path {
			continue
		}
		if f.Untracked {
			return false, true
		}
		return f.Index != " " && f.Index != "?" && f.Index != "", f.Worktree != " " && f.Worktree != "?"
	}
	return false, true
}
