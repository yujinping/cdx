package e2e

import (
	"os/exec"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
)

// waitBranchPicker waits for the composer's branch picker to show branch.
func waitBranchPicker(t *testing.T, a *App, branch string) {
	t.Helper()
	waitFor(t, a, 10*time.Second, "分支 "+branch, func(s vapp.Snapshot) bool {
		g := a.State.Git.Branches
		return g != nil && g.Repo && g.Branch == branch &&
			len(buttonsByLabel(s, "分支："+branch)) > 0
	})
}

// TestGIT01 e2e/parity.md GIT-01: branch display (selectable before a session,
// read-only after the session starts).
func TestGIT01(t *testing.T) {
	t.Run("GIT-01 分支显示：新会话可选、会话开始后只读", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)

		// 新会话前：分支下拉显示当前分支 main，菜单里能选 feature。
		waitBranchPicker(t, a, "main")
		clickLabel(t, a, "分支：main")
		waitFor(t, a, 5*time.Second, "分支菜单", func(s vapp.Snapshot) bool {
			labels := menuLabels(s)
			return hasLabel(labels, "main") && hasLabel(labels, "feature")
		})
		press(t, a, "escape")
		waitFor(t, a, 5*time.Second, "Esc 关闭分支菜单", func(s vapp.Snapshot) bool {
			return len(menuLabels(s)) == 0
		})

		// 会话开始后分支只读：下拉消失，只读文本显示当前分支。
		clickLabel(t, a, "新对话")
		sendMessage(t, a, "通知")
		waitIdle(t, a, 15*time.Second)
		waitFor(t, a, 5*time.Second, "分支只读", func(s vapp.Snapshot) bool {
			return a.State.CurrentID != "" && painted(s, "分支：main") &&
				len(buttonsByLabel(s, "分支：main")) == 0
		})
	})
}

// TestGIT02 e2e/parity.md GIT-02: checkout a local branch from the picker.
func TestGIT02(t *testing.T) {
	t.Run("GIT-02 分支切换（下拉选 feature）", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)
		defer func() {
			cmd := exec.Command("git", "-C", a.WorkDir, "checkout", "-q", "main")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Logf("还原分支失败：%v\n%s", err, out)
			}
		}()

		waitBranchPicker(t, a, "main")
		clickLabel(t, a, "分支：main")
		waitFor(t, a, 5*time.Second, "分支菜单", func(s vapp.Snapshot) bool {
			return hasLabel(menuLabels(s), "feature")
		})
		clickLabel(t, a, "feature")
		waitToast(t, a, "已切换到分支 feature")
		waitBranchPicker(t, a, "feature")

		// 会话开始后只读显示切过去的分支。
		clickLabel(t, a, "新对话")
		sendMessage(t, a, "通知")
		waitIdle(t, a, 15*time.Second)
		waitFor(t, a, 5*time.Second, "分支只读 feature", func(s vapp.Snapshot) bool {
			return a.State.CurrentID != "" && painted(s, "分支：feature") &&
				len(buttonsByLabel(s, "分支：feature")) == 0
		})
	})
}
