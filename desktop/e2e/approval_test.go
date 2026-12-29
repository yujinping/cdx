package e2e

import (
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
)

// approvalCardReady waits for the fake codex approval card to be on screen
// with all four command buttons.
func approvalCardReady(t *testing.T, a *App) {
	t.Helper()
	waitFor(t, a, 10*time.Second, "审批卡片出现", func(s vapp.Snapshot) bool {
		return len(a.State.Pending) > 0 &&
			painted(s, "需要批准：执行命令") &&
			painted(s, "curl http://example.com") &&
			painted(s, "/tmp") &&
			painted(s, "network")
	})
	snap := a.Session.Snapshot()
	for _, name := range []string{"允许一次", "本会话都允许", "拒绝", "取消本回合"} {
		if len(buttonsByLabel(snap, name)) == 0 {
			t.Fatalf("审批卡片缺少按钮 %q：%s", name, screenTexts(a))
		}
	}
}

// TestAPPROVAL01 e2e/parity.md APPROVAL-01: approval card → 允许一次.
func TestAPPROVAL01(t *testing.T) {
	t.Run("APPROVAL-01 审批卡片 → 允许一次", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "default", 0.05)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "执行命令")
		approvalCardReady(t, a)

		clickLabel(t, a, "允许一次")
		waitFor(t, a, 10*time.Second, "允许后回合结束", func(s vapp.Snapshot) bool {
			cur := a.State.Current
			if cur == nil || cur.Running || len(a.State.Pending) != 0 {
				return false
			}
			cmds := itemsOfType(cur, "commandExecution")
			return len(cmds) == 1 && cmds[0].Status == "completed" &&
				painted(s, "过程 · 命令 1")
		})
		// 命令项默认折在「过程」组里：展开后看状态与命令行。
		clickLabel(t, a, "展开过程")
		waitFor(t, a, 5*time.Second, "展开命令过程", func(s vapp.Snapshot) bool {
			return painted(s, "完成") && painted(s, "curl http://example.com")
		})
	})
}

// TestAPPROVAL02 e2e/parity.md APPROVAL-02: 拒绝 / Esc 拒绝最靠前一条.
func TestAPPROVAL02(t *testing.T) {
	t.Run("APPROVAL-02 审批卡片 → 拒绝 / Esc 拒绝最靠前一条", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "default", 0.05)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "执行命令")
		approvalCardReady(t, a)

		// --- 第一轮：审批卡片出现 → 拒绝 ---
		clickLabel(t, a, "拒绝")
		waitFor(t, a, 10*time.Second, "拒绝后回合结束", func(s vapp.Snapshot) bool {
			cur := a.State.Current
			if cur == nil || cur.Running || len(a.State.Pending) != 0 {
				return false
			}
			cmds := itemsOfType(cur, "commandExecution")
			return len(cmds) == 1 && cmds[0].Status == "declined" &&
				painted(s, "过程 · 命令 1")
		})
		clickLabel(t, a, "展开过程")
		waitFor(t, a, 5*time.Second, "展开被拒绝的命令", func(s vapp.Snapshot) bool {
			return painted(s, "已拒绝")
		})

		// --- 第二轮：Esc 拒绝最靠前一条审批 ---
		sendMessage(t, a, "再执行一次")
		waitFor(t, a, 10*time.Second, "第二条审批出现", func(vapp.Snapshot) bool {
			return len(a.State.Pending) > 0
		})
		press(t, a, "escape")
		waitToast(t, a, "已拒绝 1 条审批（Esc）")
		waitFor(t, a, 10*time.Second, "Esc 拒绝后回合结束", func(s vapp.Snapshot) bool {
			cur := a.State.Current
			if cur == nil || cur.Running || len(a.State.Pending) != 0 {
				return false
			}
			cmds := itemsOfType(cur, "commandExecution")
			return len(cmds) == 2 && cmds[1].Status == "declined" &&
				strings.Contains(strings.Join(agentTexts(cur), " "), "收到")
		})
		clickLabel(t, a, "展开过程")
		waitFor(t, a, 5*time.Second, "展开第二条被拒绝的命令", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "收起过程")) >= 2 && painted(s, "已拒绝")
		})
	})
}
