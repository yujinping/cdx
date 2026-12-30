package e2e

import (
	"sort"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// openRightPanel clicks 右栏开关 and waits for the file tree of the fixture.
func openRightPanel(t *testing.T, a *App) {
	t.Helper()
	if !a.State.Panel.Open {
		clickLabel(t, a, "右栏开关")
	}
	waitFor(t, a, 10*time.Second, "右侧栏文件树", func(s vapp.Snapshot) bool {
		return a.State.Panel.Open && a.State.Panel.ActiveTab() != nil &&
			len(a.State.Panel.Files.Nodes) > 0 && painted(s, "src")
	})
}

// topmostButton returns the highest button (smallest Y) with the given label.
func topmostButton(snap vapp.Snapshot, label string) (gfx.Hit, bool) {
	hits := buttonsByLabel(snap, label)
	if len(hits) == 0 {
		return gfx.Hit{}, false
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Bounds.Y != hits[j].Bounds.Y {
			return hits[i].Bounds.Y < hits[j].Bounds.Y
		}
		return hits[i].Bounds.X < hits[j].Bounds.X
	})
	return hits[0], true
}

// middleClickAt delivers a middle-button press and release at the center.
func middleClickAt(t *testing.T, a *App, h gfx.Hit) {
	t.Helper()
	x, y := h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2
	if err := a.Session.Driver().ClickButton(x, y, gfx.PointerButtonMiddle); err != nil {
		t.Fatalf("中键 (%s) 失败：%v", h.Label, err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// TestTABS01 e2e/parity.md TABS-01: file tabs open/close, neighbour activation, middle click.
func TestTABS01(t *testing.T) {
	t.Run("TABS-01 文件标签打开/关闭（相邻切换、中键）", func(t *testing.T) {
		a := StartApp(t)
		openRightPanel(t, a)

		// 展开 src 懒加载。
		clickLabel(t, a, "src")
		waitFor(t, a, 8*time.Second, "展开 src", func(s vapp.Snapshot) bool {
			return painted(s, "app.js")
		})

		// 打开两个文件标签。
		clickLabel(t, a, "README.md")
		waitFor(t, a, 8*time.Second, "打开 README", func(vapp.Snapshot) bool {
			return a.State.Panel.ActiveTab() != nil && a.State.Panel.ActiveTab().ID == "view:"+a.WorkDir+"/README.md"
		})
		// 桌面端文件预览是右栏的一个标签：切回「文件」固定标签再点下一个文件。
		clickLabel(t, a, "文件")
		waitFor(t, a, 5*time.Second, "回到文件树", func(s vapp.Snapshot) bool {
			return painted(s, "app.js") && painted(s, "README.md")
		})
		clickLabel(t, a, "app.js")
		waitFor(t, a, 8*time.Second, "打开 app.js", func(vapp.Snapshot) bool {
			tab := a.State.Panel.ActiveTab()
			return tab != nil && tab.ID == "view:"+a.WorkDir+"/src/app.js"
		})

		// files + README + app.js 三个标签，app.js 激活。
		if n := len(a.State.Panel.Tabs); n != 3 {
			t.Fatalf("标签数 = %d，想要 3：%+v", n, a.State.Panel.Tabs)
		}

		// 中键关闭当前标签（app.js）→ 自动切到相邻的 README 标签。
		snap := a.Session.Snapshot()
		appTab, ok := topmostButton(snap, "app.js")
		if !ok {
			t.Fatalf("找不到 app.js 标签按钮：%s", screenTexts(a))
		}
		middleClickAt(t, a, appTab)
		waitFor(t, a, 5*time.Second, "中键关闭 app.js 标签", func(vapp.Snapshot) bool {
			tab := a.State.Panel.ActiveTab()
			return len(a.State.Panel.Tabs) == 2 && tab != nil &&
				tab.ID == "view:"+a.WorkDir+"/README.md" &&
				a.State.Panel.View.Path == a.WorkDir+"/README.md"
		})

		// 中键关闭最后一个标签 → 回到固定标签（文件）。
		snap = a.Session.Snapshot()
		readmeTab, ok := topmostButton(snap, "README.md")
		if !ok {
			t.Fatalf("找不到 README.md 标签按钮：%s", screenTexts(a))
		}
		middleClickAt(t, a, readmeTab)
		waitFor(t, a, 5*time.Second, "中键关闭 README 标签", func(vapp.Snapshot) bool {
			tab := a.State.Panel.ActiveTab()
			return len(a.State.Panel.Tabs) == 1 && tab != nil && tab.ID == "files"
		})

		// 固定标签不可关闭：中键点「文件」没有任何变化。
		snap = a.Session.Snapshot()
		filesTab, ok := topmostButton(snap, "文件")
		if !ok {
			t.Fatalf("找不到「文件」固定标签：%s", screenTexts(a))
		}
		middleClickAt(t, a, filesTab)
		if n := len(a.State.Panel.Tabs); n != 1 {
			t.Fatalf("中键点了固定标签后标签数 = %d，想要 1", n)
		}
		if tab := a.State.Panel.ActiveTab(); tab == nil || tab.ID != "files" {
			t.Fatalf("中键点了固定标签后激活标签 = %+v", tab)
		}
	})
}

// treeRowHit returns the file-tree row hit with the exact name label: the row's
// text hit the context menu is attached to, not its 20px disclosure arrow.
func treeRowHit(t *testing.T, a *App, label string) gfx.Hit {
	t.Helper()
	snap := a.Session.Snapshot()
	for i := len(snap.Hits) - 1; i >= 0; i-- {
		h := snap.Hits[i]
		if h.Label == label && !h.Container && !h.Disabled && h.Bounds.Width > 100 {
			return h
		}
	}
	t.Fatalf("找不到文件树行 %q：%s", label, screenTexts(a))
	return gfx.Hit{}
}

// clickTreeRow clicks a file-tree row (the bottom-most button with that label,
// since an open tab carries the same file name in the header).
func clickTreeRow(t *testing.T, a *App, label string) {
	t.Helper()
	h := bottomButton(a.Session.Snapshot(), label)
	if h.ID.IsZero() {
		t.Fatalf("找不到文件树行 %q：%s", label, screenTexts(a))
	}
	clickAt(t, a, h)
}

// shiftClickTreeRow shift-clicks a file-tree row.
func shiftClickTreeRow(t *testing.T, a *App, label string) {
	t.Helper()
	h := bottomButton(a.Session.Snapshot(), label)
	if h.ID.IsZero() {
		t.Fatalf("找不到文件树行 %q：%s", label, screenTexts(a))
	}
	if err := a.Session.KeyDown("shift"); err != nil {
		t.Fatalf("KeyDown shift：%v", err)
	}
	x, y := h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2
	if err := a.Session.Click(x, y); err != nil {
		t.Fatalf("Shift+单击 %q 失败：%v", label, err)
	}
	if err := a.Session.KeyUp("shift"); err != nil {
		t.Fatalf("KeyUp shift：%v", err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// menuLabels returns the labels of the open context menu items.
func menuLabels(snap vapp.Snapshot) []string {
	var out []string
	for _, h := range snap.Hits {
		if h.Role == gfx.RoleMenuItem {
			out = append(out, h.Label)
		}
	}
	return out
}

func hasLabel(labels []string, want string) bool {
	for _, l := range labels {
		if l == want {
			return true
		}
	}
	return false
}

// TestFILES01 e2e/parity.md FILES-01: file tree, preview, context menu, Shift+click.
func TestFILES01(t *testing.T) {
	t.Run("FILES-01 文件树展开 + 预览 + 右键菜单", func(t *testing.T) {
		a := StartApp(t)
		openRightPanel(t, a)

		// 文件树加载当前工作区：默认隐藏 .gitignore 忽略的文件。
		snap := a.Session.Snapshot()
		for _, want := range []string{"src", "README.md", "both.txt", "untracked.txt"} {
			if len(buttonsByLabel(snap, want)) == 0 {
				t.Fatalf("文件树缺少 %q：%s", want, screenTexts(a))
			}
		}
		if painted(snap, "ignored.log") {
			t.Fatalf("默认应按 .gitignore 隐藏 ignored.log：%s", screenTexts(a))
		}

		// 懒加载展开 src 目录。
		clickTreeRow(t, a, "src")
		waitFor(t, a, 8*time.Second, "展开 src", func(s vapp.Snapshot) bool {
			return painted(s, "app.js")
		})

		// 单击文件 → 打开预览标签并显示内容；非 Markdown 没有「预览/源码」切换。
		clickTreeRow(t, a, "app.js")
		waitFor(t, a, 8*time.Second, "打开 app.js 预览", func(s vapp.Snapshot) bool {
			return a.State.Panel.View.Path == a.WorkDir+"/src/app.js" &&
				a.State.Panel.ActiveTab() != nil && a.State.Panel.ActiveTab().ID == "view:"+a.WorkDir+"/src/app.js" &&
				painted(s, "hello")
		})
		snap = a.Session.Snapshot()
		if len(buttonsByLabel(snap, "预览")) > 0 || len(buttonsByLabel(snap, "源码")) > 0 {
			t.Fatalf("非 Markdown 文件不应有「预览/源码」切换：%s", screenTexts(a))
		}

		// Markdown：默认预览，源码/预览可来回切换。
		clickLabel(t, a, "文件")
		waitFor(t, a, 5*time.Second, "回到文件树", func(s vapp.Snapshot) bool { return painted(s, "README.md") })
		clickTreeRow(t, a, "README.md")
		waitFor(t, a, 8*time.Second, "打开 README 预览", func(s vapp.Snapshot) bool {
			return a.State.Panel.View.Path == a.WorkDir+"/README.md" &&
				a.State.Panel.View.Mode == "preview" && painted(s, "E2E 样例工作区")
		})
		clickLabel(t, a, "源码")
		waitFor(t, a, 5*time.Second, "切到源码", func(s vapp.Snapshot) bool {
			return a.State.Panel.View.Mode == "source" && painted(s, "# E2E 样例工作区")
		})
		clickLabel(t, a, "预览")
		waitFor(t, a, 5*time.Second, "切回预览", func(s vapp.Snapshot) bool {
			return a.State.Panel.View.Mode == "preview" && painted(s, "E2E 样例工作区")
		})

		// Shift+单击文件 → 把 @相对路径 插入输入框，并提示。
		clickLabel(t, a, "文件")
		waitFor(t, a, 5*time.Second, "回到文件树（Shift）", func(s vapp.Snapshot) bool { return painted(s, "app.js") })
		shiftClickTreeRow(t, a, "app.js")
		waitFor(t, a, 5*time.Second, "Shift+单击插入 @", func(vapp.Snapshot) bool {
			return a.State.Draft() == "@src/app.js "
		})
		waitToast(t, a, "已添加 @src/app.js")

		// 右键文件 → 文件菜单（添加到会话 / 打开文件 / 复制相对/绝对路径 / 在文件管理器显示）。
		rightClickAt(t, a, bottomButton(a.Session.Snapshot(), "app.js"))
		waitFor(t, a, 5*time.Second, "文件右键菜单", func(s vapp.Snapshot) bool {
			return len(menuLabels(s)) > 0
		})
		labels := menuLabels(a.Session.Snapshot())
		for _, want := range []string{"添加到会话", "打开文件", "复制相对路径", "复制绝对路径"} {
			if !hasLabel(labels, want) {
				t.Fatalf("文件右键菜单缺少 %q：%v", want, labels)
			}
		}
		foundManager := false
		for _, l := range labels {
			if strings.Contains(l, "在文件管理器") || strings.Contains(l, "在 Finder") {
				foundManager = true
			}
		}
		if !foundManager {
			t.Fatalf("文件右键菜单缺少「在文件管理器显示」：%v", labels)
		}

		clickLabel(t, a, "复制相对路径")
		waitToast(t, a, "已复制相对路径")
		if got := a.Session.Driver().Clipboard(); got != "src/app.js" {
			t.Fatalf("复制相对路径剪贴板 = %q，想要 src/app.js", got)
		}

		// 再右键 → 复制绝对路径。
		clickLabel(t, a, "文件")
		waitFor(t, a, 5*time.Second, "回到文件树（复制绝对）", func(s vapp.Snapshot) bool { return painted(s, "app.js") })
		rightClickAt(t, a, bottomButton(a.Session.Snapshot(), "app.js"))
		waitFor(t, a, 5*time.Second, "文件右键菜单（绝对）", func(s vapp.Snapshot) bool {
			return len(menuLabels(s)) > 0
		})
		clickLabel(t, a, "复制绝对路径")
		waitToast(t, a, "已复制绝对路径")
		if got := a.Session.Driver().Clipboard(); got != a.WorkDir+"/src/app.js" {
			t.Fatalf("复制绝对路径剪贴板 = %q，想要 %q", got, a.WorkDir+"/src/app.js")
		}

		// 工作区根行就是文件树的头部行（hit「复制工作区路径」）：左键复制完整路径。
		clickLabel(t, a, "复制工作区路径")
		waitToast(t, a, "已复制工作区路径："+a.WorkDir)
		if got := a.Session.Driver().Clipboard(); got != a.WorkDir {
			t.Fatalf("根行左键剪贴板 = %q，想要 %q", got, a.WorkDir)
		}

		// 目录行右键 → 文件夹菜单（添加到会话 / 复制绝对路径，没有「打开文件」）。
		rightClickAt(t, a, treeRowHit(t, a, "src"))
		waitFor(t, a, 5*time.Second, "目录行右键菜单", func(s vapp.Snapshot) bool {
			return len(menuLabels(s)) > 0
		})
		dirLabels := menuLabels(a.Session.Snapshot())
		for _, want := range []string{"添加到会话", "复制绝对路径"} {
			if !hasLabel(dirLabels, want) {
				t.Fatalf("目录行右键菜单缺少 %q：%v", want, dirLabels)
			}
		}
		if hasLabel(dirLabels, "打开文件") {
			t.Fatalf("目录行右键菜单不应有「打开文件」：%v", dirLabels)
		}
		press(t, a, "escape")
		waitFor(t, a, 5*time.Second, "Esc 关闭右键菜单", func(s vapp.Snapshot) bool {
			return len(menuLabels(s)) == 0
		})
	})
}

// TestCHANGES01 e2e/parity.md CHANGES-01: changes groups, diff tab, side switch.
func TestCHANGES01(t *testing.T) {
	t.Run("CHANGES-01 变更分组 + diff 标签 + 版本切换", func(t *testing.T) {
		a := StartApp(t)
		// 打开「会话区显示变更」并重新加载设置，让会话区的「变更」标签出现。
		a.post(t, "/api/settings", map[string]any{"changesTab": true})
		if err := a.State.LoadSettings(a.Model.Context()); err != nil {
			t.Fatalf("LoadSettings：%v", err)
		}
		if err := a.Session.Frame(); err != nil {
			t.Fatalf("Frame：%v", err)
		}
		openRightPanel(t, a)

		snap := a.Session.Snapshot()
		changesTabs := buttonsByLabel(snap, "变更")
		if len(changesTabs) != 1 {
			t.Fatalf("会话区应有 1 个「变更」标签（右栏不再有）：%s", screenTexts(a))
		}
		// 「变更」排在「会话」右边。
		sessions := buttonsByLabel(snap, "会话")
		if len(sessions) == 0 || changesTabs[0].Bounds.X <= sessions[0].Bounds.X {
			t.Fatalf("「变更」标签应排在「会话」右边：变更=%+v 会话=%+v", changesTabs, sessions)
		}

		clickLabel(t, a, "变更")
		waitFor(t, a, 10*time.Second, "变更页加载", func(s vapp.Snapshot) bool {
			c := a.State.Panel.Changes
			return c.Data != nil && len(c.Groups) == 3 &&
				painted(s, "已暂存的更改") && painted(s, "更改") && painted(s, "未跟踪")
		})

		snap = a.Session.Snapshot()
		for _, want := range []string{"docs/staged.md", "src/app.js", "untracked.txt"} {
			if len(buttonsByLabel(snap, want)) == 0 {
				t.Fatalf("变更分组缺少 %q：%s", want, screenTexts(a))
			}
		}
		// 变更视图在会话列；右栏文件树里也有一个 both.txt，按列过滤掉。
		convoRight := float32(1 << 30)
		if filesTabs := buttonsByLabel(snap, "文件"); len(filesTabs) > 0 {
			convoRight = filesTabs[0].Bounds.X
		}
		both := make([]gfx.Hit, 0, 2)
		for _, h := range buttonsByLabel(snap, "both.txt") {
			if h.Bounds.X+h.Bounds.Width <= convoRight {
				both = append(both, h)
			}
		}
		if len(both) != 2 {
			t.Fatalf("both.txt 在会话列应有 2 行（已暂存 + 工作区），实际 %d：%s", len(both), screenTexts(a))
		}
		sort.SliceStable(both, func(i, j int) bool { return both[i].Bounds.Y < both[j].Bounds.Y })
		stagedRow, worktreeRow := both[0], both[1]

		// 点击 both.txt 的工作区行 → 新开改动标签。
		clickAt(t, a, worktreeRow)
		waitFor(t, a, 10*time.Second, "打开 both.txt 改动标签", func(s vapp.Snapshot) bool {
			tab := a.State.Panel.ActiveTab()
			d := a.State.Panel.Diff
			return tab != nil && tab.ID == "diff:both.txt" && d.Side == "worktree" &&
				d.Data != nil && strings.Contains(d.Data.Diff, "worktree 改动")
		})

		// 再点已暂存行 → 同一标签复用（不重复开），切到已暂存版本。
		clickLabel(t, a, "变更")
		waitFor(t, a, 5*time.Second, "回到变更页", func(s vapp.Snapshot) bool {
			return painted(s, "已暂存的更改")
		})
		clickAt(t, a, stagedRow)
		waitFor(t, a, 10*time.Second, "切到已暂存版本", func(s vapp.Snapshot) bool {
			d := a.State.Panel.Diff
			return d.Side == "staged" && d.Data != nil &&
				strings.Contains(d.Data.Diff, "staged 改动") &&
				!strings.Contains(d.Data.Diff, "worktree 改动")
		})
		diffTabs := 0
		for _, tb := range a.State.Panel.Tabs {
			if tb.ID == "diff:both.txt" {
				diffTabs++
			}
		}
		if diffTabs != 1 {
			t.Fatalf("both.txt 改动标签数 = %d，想要 1：%+v", diffTabs, a.State.Panel.Tabs)
		}

		// 在标签内点「工作区」切回工作区版本。
		clickLabel(t, a, "工作区")
		waitFor(t, a, 10*time.Second, "切回工作区版本", func(s vapp.Snapshot) bool {
			d := a.State.Panel.Diff
			return d.Side == "worktree" && d.Data != nil &&
				strings.Contains(d.Data.Diff, "worktree 改动")
		})

		// 单侧文件（只有工作区改动）：没有可用的「已暂存」版本。
		clickLabel(t, a, "变更")
		waitFor(t, a, 5*time.Second, "回到变更页（单侧）", func(s vapp.Snapshot) bool {
			return painted(s, "已暂存的更改")
		})
		clickAt(t, a, buttonsByLabel(a.Session.Snapshot(), "src/app.js")[0])
		waitFor(t, a, 10*time.Second, "打开 src/app.js 改动标签", func(s vapp.Snapshot) bool {
			tab := a.State.Panel.ActiveTab()
			d := a.State.Panel.Diff
			return tab != nil && tab.ID == "diff:src/app.js" && d.Side == "worktree" &&
				d.Data != nil && strings.Contains(d.Data.Diff, "!")
		})
		snap = a.Session.Snapshot()
		stagedBtns := buttonsByLabel(snap, "已暂存")
		if len(stagedBtns) == 0 || !stagedBtns[0].Disabled {
			t.Fatalf("单侧改动文件的「已暂存」按钮应禁用：%+v", stagedBtns)
		}
	})
}

// TestFILESEARCH01: the right panel's 搜索文件 button opens the file search
// overlay over the kernel file index: root entries on an empty query, fuzzy
// filtering, Enter to preview, a folder result expanding the right tree.
func TestFILESEARCH01(t *testing.T) {
	t.Run("FILESEARCH-01 搜索文件浮层（模糊搜索 + 打开 + 展开文件夹）", func(t *testing.T) {
		a := StartApp(t)
		openRightPanel(t, a)

		clickLabel(t, a, "搜索文件")
		waitFor(t, a, 8*time.Second, "搜索浮层", func(s vapp.Snapshot) bool {
			return painted(s, "搜索文件名或文件夹名") && painted(s, "↑↓ 选择 · Enter 打开 · Esc 关闭")
		})
		// Empty query lists the workspace root: folders first, then files.
		waitFor(t, a, 8*time.Second, "根层条目", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "打开 src")) == 1 &&
				len(buttonsByLabel(s, "打开 README.md")) == 1
		})

		// Fuzzy filter narrows to src/app.js.
		clickLabel(t, a, "搜索文件输入")
		typeText(t, a, "app")
		waitFor(t, a, 8*time.Second, "过滤到 app.js", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "打开 src/app.js")) == 1 &&
				len(buttonsByLabel(s, "打开 README.md")) == 0
		})

		// Enter opens the file preview in the conversation column and closes.
		press(t, a, "enter")
		waitFor(t, a, 10*time.Second, "打开 app.js 预览", func(s vapp.Snapshot) bool {
			return !painted(s, "搜索文件名或文件夹名") &&
				a.State.Panel.View.Path == a.WorkDir+"/src/app.js" &&
				painted(s, "export function hello")
		})

		// A folder result expands the right tree and closes the overlay.
		clickLabel(t, a, "搜索文件")
		waitFor(t, a, 5*time.Second, "再次打开搜索浮层", func(s vapp.Snapshot) bool {
			return painted(s, "搜索文件名或文件夹名")
		})
		clickLabel(t, a, "搜索文件输入")
		typeText(t, a, "src")
		waitFor(t, a, 5*time.Second, "过滤到 src 文件夹", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "打开 src")) == 1
		})
		clickLabel(t, a, "打开 src")
		waitFor(t, a, 8*time.Second, "右栏展开 src", func(s vapp.Snapshot) bool {
			return !painted(s, "搜索文件名或文件夹名") &&
				a.State.Panel.Files.Expanded[a.WorkDir+"/src"] &&
				painted(s, "app.js")
		})

		// Esc closes the overlay without opening anything.
		clickLabel(t, a, "搜索文件")
		waitFor(t, a, 5*time.Second, "第三次打开搜索浮层", func(s vapp.Snapshot) bool {
			return painted(s, "搜索文件名或文件夹名")
		})
		press(t, a, "escape")
		waitFor(t, a, 5*time.Second, "Esc 关闭搜索浮层", func(s vapp.Snapshot) bool {
			return !painted(s, "搜索文件名或文件夹名")
		})
	})
}
