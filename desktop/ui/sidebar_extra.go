package ui

import (
	"errors"
	"os"
	"strings"

	vapp "github.com/vivaui/viva/app"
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
	m.sidebar.addPath = ""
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
	m.sidebar.addParent = resp.Parent
	m.sidebar.addDirs = resp.Dirs
}

// addWorkspaceFrom adds the chosen directory and closes the dialog on
// success.
func (m *Model) addWorkspaceFrom(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	if err := m.S.AddWorkspace(m.Context(), path); err != nil {
		return
	}
	m.sidebar.addOpen = false
	m.sidebar.addPath = ""
	m.expandWorkspace(path)
}

// addWorkspaceModal picks a directory from /api/fs or accepts a typed path.
func (m *Model) addWorkspaceModal() {
	if !m.sidebar.addOpen {
		return
	}
	vui.Modal(&m.sidebar.addOpen, "添加工作区", vui.ModalSpec{Width: 480}, func() {
		vui.Column().FillWidth().Gap(8).Children(func() {
			vui.Text(m.sidebar.addDir).Small().Muted().Ellipsis()
			vui.Row().FillWidth().Gap(6).Children(func() {
				if m.sidebar.addParent != "" {
					parent := m.sidebar.addParent
					if vui.Button("上级目录").Small().Clicked() {
						m.loadSidebarDirs(parent)
					}
				}
				if vui.Button("添加当前目录").Small().Primary().Clicked() {
					m.addWorkspaceFrom(m.sidebar.addDir)
				}
			})
			vui.Column().FillWidth().Height(240).Gap(2).Children(func() {
				if len(m.sidebar.addDirs) == 0 {
					vui.Text("没有子目录").Small().Muted()
				}
				for _, d := range m.sidebar.addDirs {
					dir := d
					name := dir.Name
					if name == "" {
						name = dir.Path
					}
					vui.Key("dir:" + dir.Path)
					if vui.Button(name).Ghost().Small().FillWidth().Clicked() {
						m.loadSidebarDirs(dir.Path)
					}
				}
			})
			field := vui.TextField(&m.sidebar.addPath, "工作区路径", "输入绝对路径…")
			if field.Submitted() {
				m.addWorkspaceFrom(m.sidebar.addPath)
			}
		})
	}, func() {
		if vui.Button("取消").Small().Clicked() {
			m.sidebar.addOpen = false
		}
		if vui.Button("添加").Small().Primary().Clicked() {
			m.addWorkspaceFrom(m.sidebar.addPath)
		}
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
