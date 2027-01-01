package platform

import (
	"errors"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	vui "github.com/vivaui/viva/ui"
)

// Actions are the page-level commands the native menu bar offers. Every
// callback runs on the window thread, where menu selections arrive.
type Actions struct {
	NewThread        func()
	ToggleSearch     func()
	TogglePalette    func()
	ToggleSidebar    func()
	ToggleRightPanel func()
	ToggleTheme      func()
	OpenSettings     func()
	OpenDiag         func()
	CloseWindow      func()
	Quit             func()
	About            func()
	OpenDocs         func()
	InstallCLI       func()
	UninstallCLI     func()

	// Edit runs one standard edit command ("undo", "redo", "cut", "copy",
	// "paste", "select-all") on the page's focused text editor.
	Edit func(command string)
}

// MenuHost is the part of the application that installs the menu bar.
type MenuHost interface {
	SetMenuBar([]vapp.Menu) error
}

// Menus builds the macOS menu bar the app installs between the system's
// application menu and Window menu: 文件 / 编辑 / 视图 / 帮助. Shortcuts are
// the same chords the page declares with ui.Shortcut, so the menu shows them
// and a click runs the same command as the keyboard.
func Menus(a Actions) []vapp.Menu {
	return []vapp.Menu{
		{Title: "文件", Items: []vapp.MenuBarItem{
			action("新对话", chord(vui.Primary, "n"), a.NewThread),
			action("会话内搜索", chord(vui.Primary, "f"), a.ToggleSearch),
			action("快速切换会话", chord(vui.Primary, "k"), a.TogglePalette),
			{Separator: true},
			action("设置…", chord(vui.Primary, ","), a.OpenSettings),
			{Separator: true},
			action("安装命令行工具", keymap.Chord{}, a.InstallCLI),
			action("卸载命令行工具", keymap.Chord{}, a.UninstallCLI),
			{Separator: true},
			action("关闭窗口", chord(vui.Primary, "w"), a.CloseWindow),
			action("退出 CDX", chord(vui.Primary, "q"), a.Quit),
		}},
		{Title: "编辑", Items: []vapp.MenuBarItem{
			edit(a, "撤销", chord(vui.Primary, "z"), "undo"),
			edit(a, "重做", chord(vui.Primary|gfx.ModifierShift, "z"), "redo"),
			{Separator: true},
			edit(a, "剪切", chord(vui.Primary, "x"), "cut"),
			edit(a, "复制", chord(vui.Primary, "c"), "copy"),
			edit(a, "粘贴", chord(vui.Primary, "v"), "paste"),
			edit(a, "全选", chord(vui.Primary, "a"), "select-all"),
		}},
		{Title: "视图", Items: []vapp.MenuBarItem{
			action("切换深色/浅色", keymap.Chord{}, a.ToggleTheme),
			action("显示/隐藏侧栏", keymap.Chord{}, a.ToggleSidebar),
			action("显示/隐藏右侧栏", keymap.Chord{}, a.ToggleRightPanel),
			{Separator: true},
			action("诊断", keymap.Chord{}, a.OpenDiag),
		}},
		{Title: "帮助", Items: []vapp.MenuBarItem{
			action("快捷键与用法", keymap.Chord{}, a.OpenDocs),
			action("关于 CDX", keymap.Chord{}, a.About),
		}},
	}
}

// InstallMenu installs the menu bar. Platforms without a native menu bar
// (Windows, Linux) report ErrUnsupported, which is not an error for the app:
// the same commands stay reachable from the page's own shortcuts and buttons.
func InstallMenu(host MenuHost, a Actions) error {
	return installMenu(host, a, localizeInstalledSystemMenus)
}

func installMenu(host MenuHost, a Actions, localize func()) error {
	if host == nil {
		return nil
	}
	err := host.SetMenuBar(Menus(a))
	if err != nil && errors.Is(err, vapp.ErrUnsupported) {
		return nil
	}
	if err == nil {
		localize()
	}
	return err
}

func chord(modifiers gfx.Modifiers, key string) keymap.Chord {
	c, _ := keymap.Parse(modifiers, key)
	return c
}

// action builds a menu entry. A nil callback leaves the entry disabled so the
// menu still lists the command instead of silently doing nothing.
func action(title string, shortcut keymap.Chord, fn func()) vapp.MenuBarItem {
	item := vapp.MenuBarItem{Title: title, Shortcut: shortcut}
	if fn == nil {
		item.Disabled = true
		return item
	}
	item.OnSelect = func() gfx.EventResult {
		fn()
		return gfx.EventResult{Repaint: true}
	}
	return item
}

func edit(a Actions, title string, shortcut keymap.Chord, command string) vapp.MenuBarItem {
	if a.Edit == nil {
		return action(title, shortcut, nil)
	}
	return action(title, shortcut, func() { a.Edit(command) })
}
