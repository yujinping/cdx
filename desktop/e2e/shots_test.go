package e2e

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
)

// TestShots writes PNG screenshots of the main states so the desktop UI can be
// compared against the Web UI by eye. It is opt-in: set CDX_SHOTS_DIR and build
// with -tags vivahead (the macOS headless renderer lives behind that tag).
func TestShots(t *testing.T) {
	dir := os.Getenv("CDX_SHOTS_DIR")
	if dir == "" {
		t.Skip("CDX_SHOTS_DIR 未设置")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("shots dir: %v", err)
	}

	a := StartApp(t)
	shot := func(name string) {
		t.Helper()
		// Park the pointer in the sidebar's empty bottom-left corner: the Web
		// reference shots are taken without a hover, and a control the test
		// just clicked would otherwise paint its hover look.
		if err := a.Session.Move(2, 798); err != nil {
			t.Fatalf("Move: %v", err)
		}
		// Rest plays any enter transition to its end: a dialog that has just
		// opened is in, not still fading at opacity zero.
		if err := a.Session.Rest(); err != nil {
			t.Fatalf("Rest: %v", err)
		}
		if err := a.Session.Frame(); err != nil {
			t.Fatalf("Frame: %v", err)
		}
		p := filepath.Join(dir, name+".png")
		if err := a.Session.Screenshot(p); err != nil {
			t.Fatalf("screenshot %s: %v", name, err)
		}
		t.Logf("shot %s", p)
	}

	// 空会话：让 AI 动手 + 三个 starter chip。
	clickLabel(t, a, "新对话")
	shot("01-empty")

	// 一段普通对话（fake codex plain 场景，无审批）。
	a.SetScenario(t, "plain", 0.05)
	sendMessage(t, a, "你好，帮我看看 README")
	waitIdle(t, a, 15*time.Second)
	waitFor(t, a, 15*time.Second, "回答渲染", func(s vapp.Snapshot) bool {
		return painted(s, "收到")
	})
	shot("02-chat")

	// 审批卡片（fake codex default 场景）。
	a.SetScenario(t, "default", 0.05)
	sendMessage(t, a, "跑一下命令")
	waitFor(t, a, 15*time.Second, "审批卡片", func(s vapp.Snapshot) bool {
		return painted(s, "需要批准")
	})
	shot("03-approval")
	clickLabel(t, a, "拒绝")
	waitIdle(t, a, 15*time.Second)

	// 右栏：文件树 → 点文件在会话区打开预览标签。
	if !a.State.Panel.Open {
		clickLabel(t, a, "右栏开关")
	}
	clickLabel(t, a, "文件")
	waitFor(t, a, 10*time.Second, "文件树", func(s vapp.Snapshot) bool {
		return painted(s, "README.md")
	})
	shot("04-files")
	clickAt(t, a, treeRowHit(t, a, "README.md"))
	waitFor(t, a, 10*time.Second, "README 预览标签", func(s vapp.Snapshot) bool {
		return a.State.Panel.View.Path == a.WorkDir+"/README.md" && painted(s, "E2E 样例工作区")
	})
	shot("05-preview")

	// 设置浮层。
	clickLabel(t, a, "设置")
	waitFor(t, a, 8*time.Second, "设置弹层", func(s vapp.Snapshot) bool {
		return painted(s, "隐藏 .gitignore 忽略的文件")
	})
	shot("06-settings")
	press(t, a, "escape")
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame: %v", err)
	}

	// 命令面板。
	press(t, a, "cmd+k")
	shot("07-palette")
	press(t, a, "escape")

	// 文件搜索浮层（右栏头部 搜索文件）。
	clickLabel(t, a, "搜索文件")
	waitFor(t, a, 8*time.Second, "搜索浮层", func(s vapp.Snapshot) bool {
		return painted(s, "搜索文件名或文件夹名")
	})
	clickLabel(t, a, "搜索文件输入")
	typeText(t, a, "app")
	waitFor(t, a, 8*time.Second, "搜索命中 app.js", func(s vapp.Snapshot) bool {
		return len(buttonsByLabel(s, "打开 src/app.js")) == 1
	})
	shot("08-file-search")
	press(t, a, "escape")

	// 会话区「变更」标签（设置开启后）。
	a.post(t, "/api/settings", map[string]any{"changesTab": true})
	if err := a.State.LoadSettings(a.Model.Context()); err != nil {
		t.Fatalf("LoadSettings：%v", err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
	clickLabel(t, a, "变更")
	waitFor(t, a, 10*time.Second, "变更视图", func(s vapp.Snapshot) bool {
		return painted(s, "已暂存的更改") && painted(s, "未跟踪")
	})
	shot("09-changes")
	clickLabel(t, a, "会话")
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}

	// 侧栏收起胶囊。
	if !a.State.Local.SidebarCollapsed {
		clickLabel(t, a, "收起侧栏")
	}
	shot("10-collapsed")
}
