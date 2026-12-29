package ui

import (
	"fmt"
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
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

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
		m.panel.hlEditor = syntax.New(syntax.PaletteFor(m.theme))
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
	m.panel.rows = append(m.panel.rows, panelTreeRow{
		Path: root, Name: filepath.Base(root), Dir: true, Root: true, Expanded: true,
	})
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
	walk(root, 1)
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
			if menu.Item("打开文件").Clicked() {
				if err := m.B.Open(m.Context(), app.OpenRequest{Path: r.Path}); err != nil {
					m.toast("打开文件失败：" + err.Error())
				}
			}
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

	vui.Row().FillWidth().Gap(6).Children(func() {
		vui.Text(filepath.Base(files.Root)).Bold().Grow(1).Ellipsis()
		if vui.Button("刷新").Small().Ghost().Clicked() {
			_ = m.S.RefreshFileTree(m.Context())
		}
	})
	if files.Error != "" {
		vui.Row().Gap(6).Children(func() {
			vui.Text(files.Error).Small().Color(t.Danger)
			if vui.Button("重试").Small().Clicked() {
				_ = m.S.RefreshFileTree(m.Context())
			}
		})
		return
	}
	if len(m.panel.rows) == 0 {
		vui.Text("暂无文件").Small().Muted()
		return
	}

	rows := m.panel.rows
	tree := &m.panel.tree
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
		if r.Dir {
			vui.Icon(FolderIconFor(r.Expanded))
		} else {
			vui.Icon(FileIconFor(r.Name))
		}
		name := vui.Text(r.Name).Small().Ellipsis().Grow(1).LabelFor(tree.RowID(i))
		vui.ContextMenu(name, m.rowMenu(r))
		if r.Loading {
			vui.Text("加载中…").Small().Muted()
		}
	}).Label("文件树").Grow(1)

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
}

func (m *Model) changesView() {
	t := vui.PageTheme()
	c := &m.S.Panel.Changes
	if c.Error != "" {
		vui.Row().Gap(6).Children(func() {
			vui.Text(c.Error).Small().Color(t.Danger)
			if vui.Button("重试").Small().Clicked() {
				_ = m.S.RefreshChanges(m.Context())
			}
		})
		return
	}
	if c.Fallback {
		if len(c.ThreadChanges) == 0 {
			vui.Text("当前工作区不是 Git 仓库，且本会话还没有文件改动").Small().Muted()
			return
		}
		vui.Text("本会话写入的文件").Small().Muted()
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
		vui.Text("加载变更…").Small().Muted()
		return
	}
	d := c.Data
	vui.Row().Gap(6).Children(func() {
		if d.Detached {
			vui.Badge("detached")
		} else {
			vui.Badge(d.Branch)
		}
		if d.Ahead > 0 {
			vui.Text(fmt.Sprintf("↑%d", d.Ahead)).Small().Muted()
		}
		if d.Behind > 0 {
			vui.Text(fmt.Sprintf("↓%d", d.Behind)).Small().Muted()
		}
		vui.Text(fmt.Sprintf("共 %d 个文件", d.Counts.Total)).Small().Muted().Grow(1)
	})
	if len(c.Groups) == 0 {
		vui.Text("没有未提交的更改").Small().Muted()
		return
	}
	vui.Scroll().FillWidth().Grow(1).Children(func() {
		for gi := range c.Groups {
			g := c.Groups[gi]
			vui.Column().FillWidth().Gap(3).Children(func() {
				vui.Row().FillWidth().Gap(6).Children(func() {
					vui.Text(g.Title).Small().Bold()
					vui.Text(strconv.Itoa(len(g.Files))).Small().Muted()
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
					vui.Row().FillWidth().Gap(4).Children(func() {
						vui.Icon(FileIconFor(f.Path))
						if vui.Button(label).Ghost().Small().Grow(1).Clicked() {
							_ = m.S.OpenDiffTab(m.Context(), f.Path, side)
						}
						if f.Binary {
							vui.Text("二进制").Small().Muted()
						} else {
							if add > 0 {
								vui.Text("+" + strconv.Itoa(add)).Small().Color(t.Success)
							}
							if del > 0 {
								vui.Text("-" + strconv.Itoa(del)).Small().Color(t.Danger)
							}
						}
					})
				}
			})
		}
	})
}

func (m *Model) openPanelPath(path string) {
	m.S.Panel.Open = true
	if m.Local != nil {
		m.Local.RightPanelOpen = true
		_ = m.Local.Save()
	}
	if isImagePath(path) {
		m.S.Panel.OpenFile(path)
		m.S.Panel.View = app.FileViewState{Path: path}
		m.loadPanelImage(path)
		return
	}
	if err := m.S.OpenFileTab(m.Context(), path); err != nil {
		m.toast("打开文件失败：" + err.Error())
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
	tab := m.S.Panel.ActiveTab()
	if tab == nil {
		return
	}
	v := &m.S.Panel.View
	vui.Row().FillWidth().Gap(6).Children(func() {
		vui.Text(v.Path).Small().Bold().Grow(1).Ellipsis()
		if isImagePath(v.Path) {
			label := "加载图片"
			if m.panel.imageLoading {
				label = "加载中…"
			} else if m.panel.imageErr != "" && m.panel.imageFor == v.Path {
				label = "重试"
			}
			if vui.Button(label).Small().Clicked() {
				m.loadPanelImage(v.Path)
			}
		} else if strings.EqualFold(filepath.Ext(v.Path), ".md") || strings.EqualFold(filepath.Ext(v.Path), ".markdown") {
			mode := v.Mode
			if mode == "" {
				mode = "preview"
			}
			if vui.Button("预览").Small().Primary().Disabled(mode == "preview").Clicked() {
				m.S.SetFileViewMode("preview")
			}
			if vui.Button("源码").Small().Primary().Disabled(mode == "source").Clicked() {
				m.S.SetFileViewMode("source")
			}
		}
		if vui.Button("刷新").Small().Clicked() {
			_ = m.S.LoadFileView(m.Context(), v.Path)
		}
	})

	if v.Error != "" {
		vui.Row().Gap(6).Children(func() {
			vui.Text(v.Error).Small().Color(t.Danger)
			if vui.Button("重试").Small().Clicked() {
				_ = m.S.LoadFileView(m.Context(), v.Path)
			}
		})
		return
	}
	if v.Loading {
		vui.Text("加载中…").Small().Muted()
		return
	}
	if isImagePath(v.Path) {
		if m.panel.imageErr != "" && m.panel.imageFor == v.Path {
			vui.Text("图片预览失败：" + m.panel.imageErr).Small().Color(t.Danger)
			return
		}
		vui.Text("图片文件").Small().Muted()
		vui.Text("点击「加载图片」放大预览，支持缩放与平移。").Small().Muted()
		return
	}
	if strings.EqualFold(filepath.Ext(v.Path), ".md") || strings.EqualFold(filepath.Ext(v.Path), ".markdown") {
		if v.Mode == "" || v.Mode == "preview" {
			m.markdownFileView(v)
			return
		}
	}
	m.sourceFileView(v)
}

func (m *Model) markdownFileView(v *app.FileViewState) {
	st := &m.panel.md
	width := m.rightWidth() - 40
	if width < 240 {
		width = 240
	}
	if m.panel.mdPath != v.Path || m.panel.mdText != v.Text || m.panel.mdDark != m.Dark() || m.panel.mdWidth != width {
		m.panel.mdPath = v.Path
		m.panel.mdText = v.Text
		m.panel.mdDark = m.Dark()
		m.panel.mdWidth = width
		st.Style = markdown.Style{Size: 14, LineHeight: 20, Highlight: mdHighlight(syntax.PaletteFor(m.theme))}
		st.Look = mdLookFor(m.theme, syntax.PaletteFor(m.theme))
		st.Source = v.Text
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
	})
}

// sourceFileView renders a text file with line numbers, lightweight syntax
// highlighting, text selection and a context menu. Large files degrade to a
// scrollable plain text view without building a line-number column.
func (m *Model) sourceFileView(v *app.FileViewState) {
	t := vui.PageTheme()
	m.syncPanelCaches()
	if m.panel.tvPath != v.Path || m.panel.tvText != v.Text || m.panel.tvDegraded != v.Degraded {
		m.panel.tvPath = v.Path
		m.panel.tvText = v.Text
		m.panel.tvDegraded = v.Degraded
		m.panel.tvRev++
		raw := strings.Split(strings.ReplaceAll(v.Text, "\r\n", "\n"), "\n")
		if v.Degraded {
			m.panel.tvPrefix = 0
			m.panel.tvLines = raw
		} else {
			width := len(strconv.Itoa(len(raw)))
			m.panel.tvPrefix = width + 2
			lines := make([]string, len(raw))
			for i, line := range raw {
				lines[i] = fmt.Sprintf("%*d  %s", width, i+1, line)
			}
			m.panel.tvLines = lines
		}
	}
	lines := m.panel.tvLines
	font := gfx.TextStyle{Size: 12, Mono: true, Color: t.Foreground}
	if v.Degraded {
		m.panel.tv.Declare(textview.Spec{
			Label:      "文件预览",
			Source:     textview.Strings(lines),
			Font:       font,
			LineHeight: 18,
			PadX:       8,
			PadY:       6,
			Scroll:     true,
			Wrap:       true,
			Revision:   m.panel.tvRev,
			Menu: func(menu *vui.MenuItems) {
				sel := m.panel.tv.Text()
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
		Selection:  t.Primary,
		LineHeight: 18,
		PadX:       8,
		PadY:       6,
		Wrap:       false,
		Revision:   m.panel.tvRev,
		Spans: func(n int, line string, dst []textview.Span) []textview.Span {
			dst = dst[:0]
			if prefix > 0 && len(line) >= prefix {
				dst = append(dst, textview.Span{From: 0, To: prefix, Color: t.MutedForeground})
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
	})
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
	vui.Row().FillWidth().Gap(6).Children(func() {
		vui.Text(d.Path).Small().Bold().Grow(1).Ellipsis()
		if d.Side == "staged" {
			vui.Badge("已暂存")
		} else {
			vui.Badge("工作区")
		}
	})
	if d.Error != "" {
		vui.Row().Gap(6).Children(func() {
			vui.Text(d.Error).Small().Color(t.Danger)
			if vui.Button("重试").Small().Clicked() {
				_ = m.S.LoadDiff(m.Context(), d.Path, d.Side)
			}
		})
		return
	}
	if d.Loading || d.Data == nil {
		vui.Text("加载改动…").Small().Muted()
		return
	}

	// Version switch: both buttons stay visible so the available sides are
	// obvious; a side that does not exist for this file is disabled.
	staged, worktree := m.diffSides(d.Path)
	vui.Row().Gap(6).Children(func() {
		if vui.Button("工作区").Small().Primary().Disabled(d.Side == "worktree" || !worktree).Clicked() {
			_ = m.S.SetDiffSide(m.Context(), "worktree")
		}
		if vui.Button("已暂存").Small().Primary().Disabled(d.Side == "staged" || !staged).Clicked() {
			_ = m.S.SetDiffSide(m.Context(), "staged")
		}
	})
	if d.Data.Binary || d.Data.Truncated {
		msg := "二进制文件，无法显示文本差异"
		if d.Data.Truncated {
			msg = "改动过大，已截断显示"
		}
		vui.Text(msg).Small().Muted()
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
	if m.panel.diffParsed.RenamedFrom != "" {
		vui.Text("重命名自 " + m.panel.diffParsed.RenamedFrom).Small().Muted()
	}
	vui.Text(fmt.Sprintf("+%d  -%d", m.panel.diffParsed.Added, m.panel.diffParsed.Removed)).Small().Muted()
	m.panel.diff.Snapshot = components.CodeDiffSnapshot{
		Result:    m.panel.diffResult,
		Layout:    components.CodeDiffUnified,
		Language:  syntax.LanguageForPath(d.Path),
		Highlight: m.panel.hlEditor,
		ReadOnly:  true,
	}
	codeeditor.DiffView("改动:"+d.Path, m.panel.diff).FillWidth().Grow(1)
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
