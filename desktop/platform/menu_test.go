package platform

import (
	"errors"
	"fmt"
	"testing"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
)

func menuTitles(menus []vapp.Menu) []string {
	out := make([]string, 0, len(menus))
	for _, m := range menus {
		out = append(out, m.Title)
	}
	return out
}

func findItem(menus []vapp.Menu, menu, title string) (vapp.MenuBarItem, bool) {
	for _, m := range menus {
		if m.Title != menu {
			continue
		}
		for _, it := range m.Items {
			if it.Title == title {
				return it, true
			}
		}
	}
	return vapp.MenuBarItem{}, false
}

func TestMenusCoverTheFourSpecGroups(t *testing.T) {
	got := menuTitles(Menus(Actions{}))
	want := []string{"文件", "编辑", "视图", "帮助"}
	if len(got) != len(want) {
		t.Fatalf("menus = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("menus = %q, want %q", got, want)
		}
	}
}

func TestMenuActionsRunAndAskForRepaint(t *testing.T) {
	ran := ""
	a := Actions{
		NewThread:        func() { ran = "new" },
		ToggleSearch:     func() { ran = "search" },
		TogglePalette:    func() { ran = "palette" },
		ToggleSidebar:    func() { ran = "sidebar" },
		ToggleRightPanel: func() { ran = "right" },
		ToggleTheme:      func() { ran = "theme" },
		OpenSettings:     func() { ran = "settings" },
		OpenDiag:         func() { ran = "diag" },
		CloseWindow:      func() { ran = "close" },
		Quit:             func() { ran = "quit" },
		About:            func() { ran = "about" },
		OpenDocs:         func() { ran = "docs" },
		InstallCLI:       func() { ran = "install-cli" },
		UninstallCLI:     func() { ran = "uninstall-cli" },
	}
	menus := Menus(a)
	for _, tc := range []struct{ menu, title, want string }{
		{"文件", "新对话", "new"},
		{"文件", "会话内搜索", "search"},
		{"文件", "快速切换会话", "palette"},
		{"文件", "设置…", "settings"},
		{"文件", "安装命令行工具", "install-cli"},
		{"文件", "卸载命令行工具", "uninstall-cli"},
		{"文件", "关闭窗口", "close"},
		{"文件", "退出 CDX", "quit"},
		{"视图", "切换深色/浅色", "theme"},
		{"视图", "显示/隐藏侧栏", "sidebar"},
		{"视图", "显示/隐藏右侧栏", "right"},
		{"视图", "诊断", "diag"},
		{"帮助", "快捷键与用法", "docs"},
		{"帮助", "关于 CDX", "about"},
	} {
		item, ok := findItem(menus, tc.menu, tc.title)
		if !ok {
			t.Fatalf("menu item %s/%s missing", tc.menu, tc.title)
		}
		if item.OnSelect == nil {
			t.Fatalf("menu item %s/%s has no action", tc.menu, tc.title)
		}
		ran = ""
		res := item.OnSelect()
		if ran != tc.want || !res.Repaint {
			t.Fatalf("%s/%s ran=%q repaint=%v", tc.menu, tc.title, ran, res.Repaint)
		}
	}
}

func TestEditMenuRunsStandardCommands(t *testing.T) {
	var commands []string
	menus := Menus(Actions{Edit: func(c string) { commands = append(commands, c) }})
	want := map[string]string{
		"撤销": "undo", "重做": "redo", "剪切": "cut", "复制": "copy", "粘贴": "paste", "全选": "select-all",
	}
	for title, command := range want {
		item, ok := findItem(menus, "编辑", title)
		if !ok {
			t.Fatalf("edit item %s missing", title)
		}
		item.OnSelect()
		if commands[len(commands)-1] != command {
			t.Fatalf("%s ran %q, want %q", title, commands[len(commands)-1], command)
		}
	}
}

func TestMenuShortcutsMatchThePageChords(t *testing.T) {
	menus := Menus(Actions{NewThread: func() {}})
	item, _ := findItem(menus, "文件", "新对话")
	if item.Shortcut.Modifiers != vui.Primary || item.Shortcut.Char != 'n' {
		t.Fatalf("新对话 shortcut = %+v", item.Shortcut)
	}
	editItem, _ := findItem(menus, "编辑", "全选")
	if editItem.Shortcut.Modifiers != vui.Primary || editItem.Shortcut.Char != 'a' {
		t.Fatalf("全选 shortcut = %+v", editItem.Shortcut)
	}
	redo, _ := findItem(menus, "编辑", "重做")
	if redo.Shortcut.Modifiers != vui.Primary|gfx.ModifierShift || redo.Shortcut.Char != 'z' {
		t.Fatalf("重做 shortcut = %+v", redo.Shortcut)
	}
}

func TestMenuItemsWithoutActionsAreDisabled(t *testing.T) {
	menus := Menus(Actions{})
	item, _ := findItem(menus, "文件", "新对话")
	if !item.Disabled || item.OnSelect != nil {
		t.Fatalf("disabled item = %+v", item)
	}
}

type fakeMenuHost struct {
	installed []vapp.Menu
	err       error
}

func (h *fakeMenuHost) SetMenuBar(menus []vapp.Menu) error {
	h.installed = menus
	return h.err
}

func TestInstallMenuInstallsAndToleratesUnsupported(t *testing.T) {
	host := &fakeMenuHost{}
	if err := InstallMenu(host, Actions{}); err != nil {
		t.Fatalf("InstallMenu: %v", err)
	}
	if len(host.installed) != 4 {
		t.Fatalf("installed %d menus", len(host.installed))
	}
	unsupported := &fakeMenuHost{err: fmt.Errorf("%w: menu bar", vapp.ErrUnsupported)}
	if err := InstallMenu(unsupported, Actions{}); err != nil {
		t.Fatalf("ErrUnsupported should be tolerated: %v", err)
	}
	other := &fakeMenuHost{err: errors.New("boom")}
	if err := InstallMenu(other, Actions{}); err == nil {
		t.Fatal("other errors should surface")
	}
	if err := InstallMenu(nil, Actions{}); err != nil {
		t.Fatalf("nil host: %v", err)
	}
}

func TestInstallMenuLocalizesOnlyAfterSuccessfulInstall(t *testing.T) {
	tests := []struct {
		name       string
		host       MenuHost
		wantErr    bool
		wantCalled bool
	}{
		{name: "installed", host: &fakeMenuHost{}, wantCalled: true},
		{name: "nil host", host: nil},
		{name: "unsupported", host: &fakeMenuHost{err: fmt.Errorf("%w: menu bar", vapp.ErrUnsupported)}},
		{name: "install error", host: &fakeMenuHost{err: errors.New("boom")}, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := 0
			err := installMenu(tc.host, Actions{}, func() { called++ })
			if (err != nil) != tc.wantErr {
				t.Fatalf("installMenu error = %v, wantErr %v", err, tc.wantErr)
			}
			if got := called == 1; got != tc.wantCalled {
				t.Fatalf("localizer called = %d, want called %v", called, tc.wantCalled)
			}
		})
	}
}
