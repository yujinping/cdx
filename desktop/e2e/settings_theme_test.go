package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// checkboxHit returns the checkbox hit the label names, scrolling the settings
// content when the row sits below the fold.
func checkboxHit(t *testing.T, a *App, label string) gfx.Hit {
	t.Helper()
	for tries := 0; tries < 12; tries++ {
		for _, h := range a.Session.Snapshot().Hits {
			if h.Role == gfx.RoleCheckbox && h.Label == label && !h.Offscreen {
				return h
			}
		}
		if err := a.Session.Scroll(gfx.ScrollEvent{X: 600, Y: 400, DeltaY: 120}); err != nil {
			t.Fatalf("滚动设置内容：%v", err)
		}
		if err := a.Session.Frame(); err != nil {
			t.Fatalf("Frame：%v", err)
		}
	}
	t.Fatalf("找不到勾选框 %q：%s", label, screenTexts(a))
	return gfx.Hit{}
}

// checkChecked returns the Checked state of the checkbox hit with label.
func checkChecked(snap vapp.Snapshot, label string) (bool, bool) {
	for _, h := range snap.Hits {
		if h.Role == gfx.RoleCheckbox && h.Label == label {
			return h.Checked, true
		}
	}
	return false, false
}

// clickCheck flips the named checkbox inside the settings modal.
func clickCheck(t *testing.T, a *App, label string) {
	t.Helper()
	clickAt(t, a, checkboxHit(t, a, label))
}

// TestSETTINGS01 e2e/parity.md SETTINGS-01: setting checkboxes persist to
// the server-side settings.json.
func TestSETTINGS01(t *testing.T) {
	t.Run("SETTINGS-01 设置开关持久化（服务端 settings.json）", func(t *testing.T) {
		a := StartApp(t)

		clickLabel(t, a, "设置")
		waitFor(t, a, 8*time.Second, "设置弹层", func(s vapp.Snapshot) bool {
			return painted(s, "设置") && painted(s, "界面偏好保存在本机，同一端口的所有标签页生效") &&
				painted(s, "隐藏 .gitignore 忽略的文件")
		})

		// 默认值：隐藏 .gitignore 忽略的文件 = 开；会话区显示「变更」= 关。
		snap := a.Session.Snapshot()
		if on, ok := checkChecked(snap, "隐藏 .gitignore 忽略的文件"); !ok || !on {
			t.Fatalf("默认「隐藏 .gitignore 忽略的文件」应开启：%v %v", ok, on)
		}
		if on, ok := checkChecked(snap, "会话区显示「变更」"); !ok || on {
			t.Fatalf("默认「会话区显示「变更」」应关闭：%v %v", ok, on)
		}
		if on, ok := checkChecked(snap, "会话区收起过程"); !ok || !on {
			t.Fatalf("默认「会话区收起过程」应开启：%v %v", ok, on)
		}

		// 打开「会话区显示变更」→ 落盘到 settings.json。
		clickCheck(t, a, "会话区显示「变更」")
		waitSettings(t, a, "changesTab", true)
		waitFor(t, a, 5*time.Second, "变更标签出现", func(s vapp.Snapshot) bool {
			return a.State.Panel.TabByID("changes") != nil
		})
		clickLabel(t, a, "完成")
		waitFor(t, a, 5*time.Second, "关闭设置弹层", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "完成")) == 0
		})

		// 重新加载设置（等价于刷新后重新引导）→ 会话区有「变更」标签、右栏有「文件」标签。
		if err := a.State.LoadSettings(a.Model.Context()); err != nil {
			t.Fatalf("LoadSettings：%v", err)
		}
		if err := a.Session.Frame(); err != nil {
			t.Fatalf("Frame：%v", err)
		}
		if a.State.Panel.TabByID("changes") == nil || a.State.Panel.TabByID("files") == nil {
			t.Fatalf("重新加载后固定标签 = %+v", a.State.Panel.Tabs)
		}
		if !a.State.Panel.Open {
			clickLabel(t, a, "右栏开关")
		}
		waitFor(t, a, 10*time.Second, "右栏标签栏", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "变更")) == 1 && len(buttonsByLabel(s, "文件")) == 1 &&
				a.State.Panel.ActiveTab() != nil
		})

		// 关掉「隐藏 .gitignore 忽略的文件」→ 落盘；文件树恢复 ignored.log。
		clickLabel(t, a, "设置")
		waitFor(t, a, 8*time.Second, "设置弹层（gitignore）", func(s vapp.Snapshot) bool {
			return painted(s, "隐藏 .gitignore 忽略的文件")
		})
		if on, ok := checkChecked(a.Session.Snapshot(), "隐藏 .gitignore 忽略的文件"); !ok || !on {
			t.Fatalf("重新打开设置后「隐藏 .gitignore 忽略的文件」应仍开启：%v %v", ok, on)
		}
		clickCheck(t, a, "隐藏 .gitignore 忽略的文件")
		waitSettings(t, a, "gitIgnoreFilter", false)
		clickLabel(t, a, "完成")
		waitFor(t, a, 8*time.Second, "文件树恢复 ignored.log", func(s vapp.Snapshot) bool {
			return painted(s, "ignored.log")
		})
	})
}

// TestTHEME01 e2e/parity.md THEME-01: light/dark switch and persistence.
func TestTHEME01(t *testing.T) {
	t.Run("THEME-01 深浅切换并持久化", func(t *testing.T) {
		a := StartApp(t)
		cfgPath := filepath.Join(a.StateDir, "desktop-config.json")

		readTheme := func() string {
			raw, err := os.ReadFile(cfgPath)
			if err != nil {
				return ""
			}
			var cfg map[string]any
			if json.Unmarshal(raw, &cfg) != nil {
				return ""
			}
			s, _ := cfg["theme"].(string)
			return s
		}

		initial := a.Model.Dark()
		clickLabel(t, a, "切换深浅色")
		waitFor(t, a, 5*time.Second, "切换到相反主题", func(vapp.Snapshot) bool {
			return a.Model.Dark() != initial
		})
		want := "dark"
		if initial {
			want = "light"
		}
		if got := readTheme(); got != want {
			t.Fatalf("desktop-config.json theme = %q，想要 %q", got, want)
		}

		// 再点一次切回去，仍持久化。
		clickLabel(t, a, "切换深浅色")
		waitFor(t, a, 5*time.Second, "切回原主题", func(vapp.Snapshot) bool {
			return a.Model.Dark() == initial
		})
		back := "light"
		if initial {
			back = "dark"
		}
		if got := readTheme(); got != back {
			t.Fatalf("desktop-config.json theme = %q，想要 %q", got, back)
		}
	})
}
