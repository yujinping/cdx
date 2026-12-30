package e2e

import (
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
)

// TestCHAT01 e2e/parity.md CHAT-01: new conversation, streaming answer, done.
func TestCHAT01(t *testing.T) {
	t.Run("CHAT-01 新会话发送 → 流式回答 → 完成", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "slow", 0.15)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "你好")

		// 用户消息与流式首块进入会话区；回合运行中发送按钮是「停止」。
		waitFor(t, a, 8*time.Second, "流式回答开始", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && a.State.Current.Running &&
				painted(s, "你好") && painted(s, "收到")
		})
		snap := a.Session.Snapshot()
		if len(buttonsByLabel(snap, "停止")) == 0 {
			t.Fatalf("运行中没有「停止」按钮：%s", screenTexts(a))
		}
		if len(buttonsByLabel(snap, "发送")) > 0 {
			t.Fatalf("运行中仍显示「发送」按钮：%s", screenTexts(a))
		}

		// 流式结束后得到完整回答，按钮恢复「发送」。
		waitFor(t, a, 15*time.Second, "流式回答完成", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && !a.State.Current.Running &&
				painted(s, "收到，这是慢速流式回答")
		})
		snap = a.Session.Snapshot()
		if len(buttonsByLabel(snap, "发送")) == 0 {
			t.Fatalf("完成后没有恢复「发送」按钮：%s", screenTexts(a))
		}
		if len(buttonsByLabel(snap, "停止")) > 0 {
			t.Fatalf("完成后仍显示「停止」按钮：%s", screenTexts(a))
		}
	})
}

// TestCHAT02 e2e/parity.md CHAT-02: queue while running, remove queued, Cmd+. stops and clears.
func TestCHAT02(t *testing.T) {
	t.Run("CHAT-02 排队与停止（Cmd+.）", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "slow", 0.2)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "第一条")
		waitFor(t, a, 8*time.Second, "第一条开始运行", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && a.State.Current.Running &&
				len(buttonsByLabel(s, "停止")) > 0
		})

		// 回合运行中再按 Enter → 进入排队，不打断当前回合。
		clickLabel(t, a, "消息")
		typeText(t, a, "第二条")
		press(t, a, "enter")
		waitFor(t, a, 5*time.Second, "第二条进入排队", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && len(a.State.Current.Queue) == 1 &&
				painted(s, "排队 1") && painted(s, "第二条")
		})
		if got := lastToast(a); got != "已加入队列，本轮结束后自动发送" {
			t.Fatalf("排队 toast = %q", got)
		}
		if got := userTexts(a.State.Current); len(got) != 1 {
			t.Fatalf("排队时用户消息条数 = %d（%v），想要 1", len(got), got)
		}

		// 点队列上的 ✕ 移除排队消息。
		snap := a.Session.Snapshot()
		remove := buttonsByLabel(snap, "✕")
		if len(remove) == 0 {
			t.Fatalf("排队行没有 ✕ 按钮：%s", screenTexts(a))
		}
		clickAt(t, a, remove[len(remove)-1])
		waitFor(t, a, 5*time.Second, "队列清空", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && len(a.State.Current.Queue) == 0
		})

		// 再排一条，然后用 Cmd+. 停止：队列一并清空。
		clickLabel(t, a, "消息")
		typeText(t, a, "第三条")
		press(t, a, "enter")
		waitFor(t, a, 5*time.Second, "第三条进入排队", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && len(a.State.Current.Queue) == 1
		})
		press(t, a, "cmd+.")
		waitFor(t, a, 5*time.Second, "停止并清空队列", func(s vapp.Snapshot) bool {
			return a.State.Current != nil && len(a.State.Current.Queue) == 0
		})
		if got := lastToast(a); got != "已停止，排队的消息也一并清空" {
			t.Fatalf("停止 toast = %q", got)
		}

		// 假 codex 的 slow 回合中断后回到空闲态。
		waitIdle(t, a, 10*time.Second)
		if len(buttonsByLabel(a.Session.Snapshot(), "发送")) == 0 {
			t.Fatalf("停止后没有恢复「发送」按钮：%s", screenTexts(a))
		}
	})
}

// TestCHAT03 e2e/parity.md CHAT-03: @ file completion inserts @relpath.
func TestCHAT03(t *testing.T) {
	t.Run("CHAT-03 @ 文件补全插入", func(t *testing.T) {
		a := StartApp(t)
		clickLabel(t, a, "新对话")

		clickLabel(t, a, "消息")
		typeText(t, a, "@app")

		waitFor(t, a, 8*time.Second, "@ 文件补全浮层", func(s vapp.Snapshot) bool {
			c := a.State.Completion
			if !c.Open || c.Kind != "file" || len(c.Items) == 0 {
				return false
			}
			for _, it := range c.Items {
				if it.Label == "src/app.js" {
					return painted(s, "src/app.js")
				}
			}
			return false
		})

		press(t, a, "enter")
		waitFor(t, a, 5*time.Second, "补全插入草稿", func(vapp.Snapshot) bool {
			return a.State.Draft() == "@src/app.js " && !a.State.Completion.Open
		})
	})
}

// TestCHAT04 e2e/parity.md CHAT-04: editing the last user message forks and resends.
func TestCHAT04(t *testing.T) {
	t.Run("CHAT-04 编辑重发（分叉）", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "第一轮提问")
		waitIdle(t, a, 10*time.Second)
		sendMessage(t, a, "第二轮提问")
		waitIdle(t, a, 10*time.Second)
		waitFor(t, a, 5*time.Second, "两轮对话就绪", func(vapp.Snapshot) bool {
			return len(userTexts(a.State.Current)) == 2 && len(agentTexts(a.State.Current)) == 2
		})

		before := a.State.CurrentID
		if before == "" {
			t.Fatal("两轮对话后没有会话 ID")
		}

		// 编辑第二条用户消息：服务端 fork 到这条消息之前（保留第一轮），
		// 新会话里把原文填回输入框并重新发送；原会话保留。
		snap := a.Session.Snapshot()
		edits := buttonsByLabel(snap, "编辑")
		if len(edits) != 2 {
			t.Fatalf("用户消息「编辑」按钮数 = %d，想要 2：%s", len(edits), screenTexts(a))
		}
		clickAt(t, a, edits[len(edits)-1])

		waitFor(t, a, 10*time.Second, "编辑重发完成", func(vapp.Snapshot) bool {
			cur := a.State.Current
			if cur == nil || cur.Running {
				return false
			}
			users := userTexts(cur)
			agents := agentTexts(cur)
			return a.State.CurrentID != before && len(users) == 2 &&
				users[0] == "第一轮提问" && users[1] == "第二轮提问" &&
				len(agents) == 2 && strings.Contains(agents[1], "收到，已处理")
		})
		if got := lastToast(a); got != "已回到这条消息之前，正在重新发送" {
			t.Fatalf("编辑重发 toast = %q", got)
		}
		// 原会话仍在会话列表里（分叉不删除原会话）。
		if a.State.ThreadByID(before) == nil {
			t.Fatalf("分叉后原会话 %q 不在列表里", before)
		}
	})
}

// TestERR01 e2e/parity.md ERR-01: error banner + retry.
func TestERR01(t *testing.T) {
	t.Run("ERR-01 错误条 + 重试", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "error", 0)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "触发错误")

		waitFor(t, a, 8*time.Second, "错误条出现", func(s vapp.Snapshot) bool {
			return a.State.Banner != nil && strings.Contains(a.State.Banner.Message, "fake codex 出错") &&
				painted(s, "fake codex 出错") && len(buttonsByLabel(s, "重试")) > 0
		})
		// 失败后原文回到输入框，方便重试。
		waitFor(t, a, 5*time.Second, "原文回到输入框", func(vapp.Snapshot) bool {
			return a.State.Draft() == "触发错误"
		})

		// 换回正常场景后点「重试」：发送成功、错误条消失。
		a.SetScenario(t, "plain", 0.05)
		clickLabel(t, a, "重试")
		waitFor(t, a, 10*time.Second, "重试成功", func(s vapp.Snapshot) bool {
			cur := a.State.Current
			if cur == nil || cur.Running || a.State.Banner != nil {
				return false
			}
			agents := agentTexts(cur)
			return len(agents) == 1 && strings.Contains(agents[0], "收到，已处理")
		})
		if len(buttonsByLabel(a.Session.Snapshot(), "重试")) > 0 {
			t.Fatalf("重试成功后错误条仍在：%s", screenTexts(a))
		}
	})
}

// TestDIAG01 e2e/parity.md DIAG-01: diagnostics modal and GET /api/diag.
func TestDIAG01(t *testing.T) {
	t.Run("DIAG-01 诊断", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)

		clickLabel(t, a, "新对话")
		sendMessage(t, a, "你好")
		waitIdle(t, a, 10*time.Second)

		// 「诊断」不在顶栏，改由应用菜单「视图 → 诊断」打开：这里走菜单
		// 绑定的同一条命令。
		if len(buttonsByLabel(a.Session.Snapshot(), "诊断")) > 0 {
			t.Fatalf("顶栏不应再有「诊断」入口：%s", screenTexts(a))
		}
		a.Model.Commands().OpenDiag()
		if err := a.Session.Frame(); err != nil {
			t.Fatalf("Frame：%v", err)
		}
		waitFor(t, a, 8*time.Second, "诊断弹层", func(s vapp.Snapshot) bool {
			d := a.State.Diag
			return d != nil && d.CdxRssBytes > 0 && d.Goroutines > 0 && d.AppServer.PID > 0 &&
				painted(s, "CDX 内存（RSS）") && painted(s, "goroutines") && painted(s, "本地加载")
		})
		snap := a.Session.Snapshot()
		if len(buttonsByLabel(snap, "完成")) > 0 {
			t.Fatalf("诊断弹层不应有设置弹层的「完成」按钮")
		}
		if !painted(snap, "个待处理") {
			t.Fatalf("诊断弹层缺少本地加载计数：%s", screenTexts(a))
		}

		// 服务端：GET /api/diag 返回 cdx / app-server 进程诊断。
		srv := a.get(t, "/api/diag")
		if ok, _ := srv["ok"].(bool); !ok {
			t.Fatalf("/api/diag ok = %v", srv["ok"])
		}
		if rss, _ := srv["cdxRssBytes"].(float64); rss <= 0 {
			t.Fatalf("/api/diag cdxRssBytes = %v", srv["cdxRssBytes"])
		}
		if g, _ := srv["goroutines"].(float64); g <= 0 {
			t.Fatalf("/api/diag goroutines = %v", srv["goroutines"])
		}
		if srv["appServer"] == nil {
			t.Fatalf("/api/diag 缺少 appServer")
		}
	})
}
