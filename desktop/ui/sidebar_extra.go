package ui

import (
	"errors"
	"math"
	"os"
	"strings"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
)

// sidebarOverlays declares the sidebar's dialogs: the add-workspace picker,
// the rename dialog and the delete confirmation.
func (m *Model) sidebarOverlays() {
	m.addWorkspaceModal()
	m.renameThreadModal()
	m.deleteThreadModal()
}

// openAddWorkspace opens the add-workspace dialog on the current directory.
func (m *Model) openAddWorkspace() {
	dir := ""
	if m.S != nil {
		if dir = m.S.WorkDir; dir == "" {
			dir = m.S.CurrentCwd()
		}
		if dir == "" && m.S.Boot != nil {
			dir = m.S.Boot.CWD
		}
	}
	if dir == "" {
		dir = "/"
	}
	m.sidebar.addOpen = true
	m.sidebar.addIndex = -1
	m.loadSidebarDirs(dir)
}

// loadSidebarDirs browses one directory for the add-workspace picker through
// /api/fs (directories only).
func (m *Model) loadSidebarDirs(dir string) {
	resp, err := m.B.FS(m.Context(), dir, false)
	if err != nil {
		m.toast("读取目录失败：" + err.Error())
		return
	}
	if resp.Path != "" {
		dir = resp.Path
	}
	m.sidebar.addDir = dir
	if m.sidebar.addField.Text() != dir {
		m.sidebar.addField.SetText(dir)
	}
	m.sidebar.addParent = resp.Parent
	m.sidebar.addDirs = resp.Dirs
	if resp.Home != "" {
		m.sidebar.addHome = resp.Home
	}
	m.sidebar.addIndex = -1
	m.sidebar.addList.ScrollTo(0, 0)
}

// addWorkspaceFrom adds the browsed directory, switches to it, starts a new
// conversation and closes the dialog on success (the Web UI's picker-choose).
func (m *Model) addWorkspaceFrom(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	ctx := m.Context()
	if err := m.S.AddWorkspace(ctx, path); err != nil {
		return
	}
	m.sidebar.addOpen = false
	m.S.SelectWorkspace(ctx, path)
	m.S.NewThread()
	m.syncDraft()
	m.expandWorkspace(path)
	m.toast("已添加工作区")
}

// dirPickerRow is one line in the directory picker's list: the parent entry,
// one child directory, or the empty message.
type dirPickerRow struct {
	label  string
	path   string
	up     bool
	hidden bool
	empty  bool
	index  int
}

func (m *Model) dirPickerRows() []dirPickerRow {
	rows := make([]dirPickerRow, 0, len(m.sidebar.addDirs)+2)
	if m.sidebar.addParent != "" && m.sidebar.addParent != m.sidebar.addDir {
		rows = append(rows, dirPickerRow{label: ".. 上一级", path: m.sidebar.addParent, up: true, index: -1})
	}
	for _, d := range m.sidebar.addDirs {
		name := d.Name
		if name == "" {
			name = d.Path
		}
		rows = append(rows, dirPickerRow{label: name, path: d.Path, hidden: d.Hidden, index: len(rows)})
	}
	if len(m.sidebar.addDirs) == 0 {
		rows = append(rows, dirPickerRow{label: "这个目录下没有子目录", empty: true, index: -1})
	}
	return rows
}

// addWorkspaceModal is the Web UI's #picker: a 660px dialog with a path jump,
// quick shortcuts, a bounded scrolling list and a footer showing the browsed
// directory with 取消 / 确认.
func (m *Model) addWorkspaceModal() {
	if !m.sidebar.addOpen {
		return
	}
	width := float32(660)
	height := float32(680)
	if bounds := vui.PageBounds(); bounds.Width > 0 && bounds.Height > 0 {
		width = float32(math.Min(float64(width), float64(bounds.Width-32)))
		height = float32(math.Min(float64(height), float64(bounds.Height-32)))
	}
	vui.Modal(&m.sidebar.addOpen, "选择工作目录", vui.ModalSpec{Width: width, Height: height}, func() {
		vui.Column().FillWidth().FillHeight().Gap(8).Children(func() {
			vui.Row().FillWidth().Gap(6).Children(func() {
				field := vui.TextField(&m.sidebar.addField, "工作目录路径", "/path/to/project",
					vui.SelectAllOnFocus()).AutoFocus().Mono().Grow(1)
				field.OnKey(func(ev gfx.KeyEvent) gfx.EventResult {
					switch ev.Key {
					case gfx.KeyDown:
						m.moveDirPicker(1)
						return gfx.EventResult{Handled: true, Repaint: true}
					case gfx.KeyUp:
						m.moveDirPicker(-1)
						return gfx.EventResult{Handled: true, Repaint: true}
					}
					return gfx.EventResult{}
				})
				if field.Changed() {
					m.sidebar.addIndex = -1
				}
				if field.Clicked() {
					if ed := m.sidebar.addField.GetEditor(); ed != nil {
						ed.SetSelection(text.Range{Start: 0, End: ed.RuneCount()})
					}
				}
				if field.Submitted() {
					m.jumpDirPicker()
				}
				if vui.Button("跳转").Small().Ghost().Clicked() {
					m.jumpDirPicker()
				}
			})
			m.dirPickerQuickRow()
			m.dirPickerListView()
		})
	}, func() {
		vui.Row().FillWidth().Items(vui.Center).Gap(8).Children(func() {
			here := m.sidebar.addDir
			if runes := []rune(here); len(runes) > 64 {
				here = "…" + string(runes[len(runes)-63:])
			}
			vui.Text(here).Mono().FontSize(11.5).Color(m.muted2()).Ellipsis().Grow(1)
			if vui.Button("取消").Small().Ghost().Clicked() {
				m.sidebar.addOpen = false
			}
			if vui.Button("确认").Small().Primary().Clicked() {
				m.addWorkspaceFrom(m.sidebar.addDir)
			}
		})
	})
}

// jumpDirPicker browses the path typed into the picker's field, or the row
// the arrow keys highlighted.
func (m *Model) jumpDirPicker() {
	if m.sidebar.addIndex >= 0 {
		rows := m.dirPickerRows()
		if m.sidebar.addIndex < len(rows) && !rows[m.sidebar.addIndex].empty {
			m.loadSidebarDirs(rows[m.sidebar.addIndex].path)
			return
		}
	}
	path := strings.TrimSpace(m.sidebar.addField.Text())
	if path == "" {
		return
	}
	m.loadSidebarDirs(path)
}

// moveDirPicker moves the arrow-key highlight through the directory rows.
func (m *Model) moveDirPicker(delta int) {
	rows := m.dirPickerRows()
	dirs := make([]int, 0, len(rows))
	for i := range rows {
		if !rows[i].empty && !rows[i].up {
			dirs = append(dirs, i)
		}
	}
	if len(dirs) == 0 {
		return
	}
	next := 0
	for pos, row := range dirs {
		if row == m.sidebar.addIndex {
			next = (pos + delta + len(dirs)) % len(dirs)
			m.sidebar.addIndex = dirs[next]
			m.sidebar.addList.ScrollIntoView(m.sidebar.addIndex)
			return
		}
	}
	if delta > 0 {
		m.sidebar.addIndex = dirs[0]
	} else {
		m.sidebar.addIndex = dirs[len(dirs)-1]
	}
	m.sidebar.addList.ScrollIntoView(m.sidebar.addIndex)
}

// dirPickerQuickRow is the .quick row of shortcut directories; home comes
// from /api/fs (or bootstrap) rather than a hard-coded user path.
func (m *Model) dirPickerQuickRow() {
	home := m.sidebar.addHome
	if home == "" && m.S != nil && m.S.Boot != nil {
		home = m.S.Boot.Home
	}
	quick := []struct{ label, path string }{
		{"主目录", home},
		{"桌面", home + "/Desktop"},
		{"文档", home + "/Documents"},
		{"下载", home + "/Downloads"},
		{"根目录", "/"},
	}
	vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
		for _, q := range quick {
			if q.path == "" {
				continue
			}
			path := q.path
			if vui.Button(q.label).Ghost().Small().Radius(999).Clicked() {
				m.loadSidebarDirs(path)
			}
		}
	})
}

// dirPickerListView is the .picker-list: a fixed, bounded scroll region that
// fills the dialog's remaining height.
func (m *Model) dirPickerListView() {
	rows := m.dirPickerRows()
	m.sidebar.addList.Key = func(i int) int {
		if i < 0 || i >= len(rows) {
			return i + 1
		}
		if rows[i].empty {
			return m.sidebarKey("dirpicker:empty")
		}
		return m.sidebarKey("dirpicker:" + rows[i].path)
	}
	m.sidebar.addList.Label = func(i int) string {
		if i < 0 || i >= len(rows) {
			return ""
		}
		return rows[i].label
	}
	m.sidebar.addList.NoTypeahead = true
	vui.List(&m.sidebar.addList, len(rows), func(row vui.ListRow) {
		if row.Index < 0 || row.Index >= len(rows) {
			return
		}
		r := rows[row.Index]
		row.Element.FillWidth().PadX(0).PadY(0).Children(func() {
			m.dirPickerRowView(r)
		})
	}).Grow(1).MinHeight(120).PadRight(scrollbarGutter).Hit(vui.ID(), "工作目录列表").AlwaysScrollbars()
}

func (m *Model) dirPickerRowView(r dirPickerRow) {
	t := vui.PageTheme()
	if r.empty {
		vui.Row().FillWidth().Grow(1).Items(vui.Center).Justify(vui.Center).Children(func() {
			vui.Text(r.label).FontSize(12.5).Color(m.muted2())
		})
		return
	}
	elem := vui.Button("").Ghost().Small().FillWidth().Height(32).TextStart().PadSides(8, 10, 8, 10).
		Radius(8).Hit(vui.ID(), r.label)
	if r.index >= 0 && r.index == m.sidebar.addIndex {
		elem = elem.Background(m.panel2())
	}
	if elem.Clicked() {
		m.loadSidebarDirs(r.path)
	}
	elem.Children(func() {
		vui.Row().FillWidth().Items(vui.Center).Gap(9).Children(func() {
			ico := "▸"
			if r.up {
				ico = "↩"
			}
			vui.Text(ico).FontSize(12).Color(m.muted2())
			ink := t.MutedForeground
			if r.up || r.hidden {
				ink = m.muted2()
			}
			vui.Text(r.label).FontSize(13).Color(ink).Ellipsis().Grow(1)
		})
	})
}

// renameThreadModal renames the conversation whose menu asked for it,
// prefilled with its current title.
func (m *Model) renameThreadModal() {
	if !m.sidebar.renameOpen {
		return
	}
	vui.Modal(&m.sidebar.renameOpen, "重命名会话", vui.ModalSpec{Width: 420}, func() {
		field := vui.TextField(&m.sidebar.renameText, "会话名称", "输入新的会话名称")
		if field.Submitted() {
			m.commitRename()
		}
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.sidebar.renameOpen = false
		}
		if vui.Button("保存").Small().Primary().Clicked() {
			m.commitRename()
		}
	})
}

func (m *Model) commitRename() {
	id := m.sidebar.renameID
	name := strings.TrimSpace(m.sidebar.renameText)
	if id == "" || name == "" {
		m.sidebar.renameOpen = false
		return
	}
	if err := m.S.RenameThread(m.Context(), id, name); err != nil {
		return
	}
	m.sidebar.renameOpen = false
}

// deleteThreadModal asks before permanently deleting a conversation.
func (m *Model) deleteThreadModal() {
	if !m.sidebar.deleteOpen {
		return
	}
	label := "这个会话"
	if th := m.S.ThreadByID(m.sidebar.deleteID); th != nil {
		label = app.ThreadLabel(*th)
	}
	vui.Modal(&m.sidebar.deleteOpen, "删除这个会话？", vui.ModalSpec{Width: 420}, func() {
		vui.Wrap("「" + label + "」会从本地永久删除，记录和上下文都无法恢复。")
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.sidebar.deleteOpen = false
		}
		if vui.Button("删除").Small().Danger().Clicked() {
			id := m.sidebar.deleteID
			m.sidebar.deleteOpen = false
			_ = m.S.DeleteThread(m.Context(), id)
		}
	})
}

// shortID is the first 8 characters of a thread id, as the Web UI names the
// downloaded file.
func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// saveExport writes the exported bytes through the native save dialog. A
// dismissed dialog is not an error.
func (m *Model) saveExport(title, suggested, ext, filter string, data []byte, done string) {
	path, err := vapp.SaveFile(vapp.SaveFileOptions{
		Title:            title,
		SuggestedName:    suggested,
		DefaultExtension: ext,
		Filters:          []vapp.FileFilter{{Name: filter, Pattern: "*." + ext}},
	})
	if err != nil {
		if errors.Is(err, vapp.ErrCanceled) {
			return
		}
		m.toast("导出失败：" + err.Error())
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		m.toast("写入文件失败：" + err.Error())
		return
	}
	m.toast(done)
}

// exportThreadMarkdown saves the conversation as Markdown (the conversation
// menu's 导出 Markdown and the /export command).
func (m *Model) exportThreadMarkdown(id string) {
	if id == "" {
		return
	}
	md, err := m.S.ExportThread(m.Context(), id)
	if err != nil {
		m.toast("导出失败：" + err.Error())
		return
	}
	m.saveExport("导出 Markdown", "codex-"+shortID(id)+".md", "md", "Markdown", []byte(md), "已导出 Markdown")
}

// exportThreadJSON saves the conversation as JSON, matching the Web UI's
// 「导出 JSON」.
func (m *Model) exportThreadJSON(id string) {
	if id == "" {
		return
	}
	data, err := m.S.ExportThreadJSON(m.Context(), id)
	if err != nil {
		m.toast("导出失败：" + err.Error())
		return
	}
	m.saveExport("导出 JSON", "codex-"+shortID(id)+".json", "json", "JSON", data, "已导出 JSON")
}
