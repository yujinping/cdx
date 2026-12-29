package e2e

import (
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// TestSEARCH01 e2e/parity.md SEARCH-01: in-conversation search and jump.
func TestSEARCH01(t *testing.T) {
	t.Run("SEARCH-01 会话内搜索跳转", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "alpha 搜索词 beta")
		waitIdle(t, a, 15*time.Second)

		// 焦点不在输入框时 Cmd+F 打开搜索条。
		if err := a.Session.LoseFocus(); err != nil {
			t.Fatalf("LoseFocus：%v", err)
		}
		press(t, a, "cmd+f")
		waitFor(t, a, 5*time.Second, "搜索条打开", func(s vapp.Snapshot) bool {
			return hasHitLabel(s, "会话内搜索") || painted(s, "搜索当前会话")
		})

		clickLabel(t, a, "会话内搜索")
		typeText(t, a, "搜索词")
		waitFor(t, a, 10*time.Second, "搜索结果", func(s vapp.Snapshot) bool {
			return len(a.State.Search.Hits) > 0 && painted(s, "条") &&
				!painted(s, "没有匹配")
		})
		snap := a.Session.Snapshot()
		count := screenTextsMatch(snap, "条")
		if !strings.HasPrefix(strings.TrimSpace(count), "1") {
			t.Fatalf("搜索结果计数 = %q，想要「1 条」：%s", count, screenTexts(a))
		}
		hits := a.State.Search.Hits
		if len(hits) == 0 || !strings.Contains(hits[0].Snippet, "搜索词") {
			t.Fatalf("命中片段 = %+v", hits)
		}
		hitBtn, ok := hitContaining(snap, "搜索词")
		if !ok {
			t.Fatalf("搜索结果里找不到命中片段按钮：%s", screenTexts(a))
		}

		// 点击命中行 → 跳转并高亮对应消息。
		clickAt(t, a, hitBtn)
		waitFor(t, a, 5*time.Second, "跳转高亮", func(s vapp.Snapshot) bool {
			return a.State.Search.Target != nil && a.State.Search.Target.Highlight &&
				hasHitLabel(s, "定位高亮")
		})

		// 命中行显示角色（你）与命中片段。
		if !painted(snap, "你") {
			t.Errorf("搜索结果未显示角色「你」：%s", screenTexts(a))
		}

		// Esc 关闭搜索条并清空结果。
		press(t, a, "escape")
		waitFor(t, a, 5*time.Second, "Esc 关闭搜索条", func(s vapp.Snapshot) bool {
			return !hasHitLabel(s, "会话内搜索") && len(a.State.Search.Hits) == 0 &&
				a.State.Search.Query == "" && a.State.Search.Target == nil
		})
	})
}

// TestSWITCH01 e2e/parity.md SWITCH-01: Cmd+K quick switch.
func TestSWITCH01(t *testing.T) {
	t.Run("SWITCH-01 Cmd+K 快速切换会话", func(t *testing.T) {
		a := StartApp(t)

		// Cmd+K 打开浮层，列出侧栏里的会话（假 codex 内置 t1/t2）。
		press(t, a, "cmd+k")
		waitFor(t, a, 10*time.Second, "切换会话浮层", func(s vapp.Snapshot) bool {
			return painted(s, "切换会话") &&
				len(buttonsByLabel(s, "测试会话")) > 0 &&
				len(buttonsByLabel(s, "第二个会话")) > 0
		})

		// 输入过滤：只剩「第二个会话」。
		clickLabel(t, a, "Command")
		typeText(t, a, "第二个")
		waitFor(t, a, 5*time.Second, "过滤只剩第二个会话", func(s vapp.Snapshot) bool {
			return len(buttonsByLabel(s, "第二个会话")) > 0 &&
				len(buttonsByLabel(s, "测试会话")) == 0
		})

		// Enter 在输入框内生效 → 切换会话并关闭浮层。
		press(t, a, "enter")
		waitFor(t, a, 10*time.Second, "切换到第二个会话", func(s vapp.Snapshot) bool {
			return !painted(s, "切换会话") && a.State.CurrentID == "t2"
		})
		// 顶栏标题跟随目标会话。
		waitFor(t, a, 5*time.Second, "顶栏标题", func(s vapp.Snapshot) bool {
			return painted(s, "第二个会话")
		})
	})
}

// screenTextsMatch returns the first painted text containing sub.
func screenTextsMatch(s vapp.Snapshot, sub string) string {
	for _, t := range s.Texts {
		if strings.Contains(t.Value, sub) {
			return t.Value
		}
	}
	return ""
}

func hasHitLabel(s vapp.Snapshot, label string) bool {
	for _, h := range s.Hits {
		if h.Label == label && h.Role != gfx.RoleButton {
			return true
		}
	}
	return false
}
