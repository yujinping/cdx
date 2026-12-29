package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"github.com/yujinping/cdx/desktop/app"
)

// waitFor pumps the page until cond holds for the painted frame or timeout.
func waitFor(t testing.TB, a *App, timeout time.Duration, what string, cond func(vapp.Snapshot) bool) {
	t.Helper()
	if err := a.Session.WaitFor(cond, timeout); err != nil {
		t.Fatalf("等待 %s 超时（%v）：%v\n当前屏幕文本：%s", what, timeout, err, screenTexts(a))
	}
}

// screenTexts joins the painted texts for failure messages.
func screenTexts(a *App) string {
	texts := a.Session.Texts()
	if len(texts) > 60 {
		texts = texts[len(texts)-60:]
	}
	return strings.Join(texts, " | ")
}

// painted reports whether the frame paints a text containing sub.
func painted(snap vapp.Snapshot, sub string) bool {
	for _, t := range snap.Texts {
		if strings.Contains(t.Value, sub) {
			return true
		}
	}
	return false
}

// clickLabel clicks the control the label names.
func clickLabel(t testing.TB, a *App, label string) {
	t.Helper()
	if err := a.Session.ClickLabel(label); err != nil {
		t.Fatalf("点击 %q 失败：%v\n屏幕文本：%s", label, err, screenTexts(a))
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// clickAt clicks the center of a hit from a snapshot.
func clickAt(t testing.TB, a *App, h gfx.Hit) {
	t.Helper()
	if err := a.Session.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
		t.Fatalf("点击 (%s) 失败：%v", h.Label, err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// rightClickAt right-clicks the center of a hit from a snapshot.
func rightClickAt(t testing.TB, a *App, h gfx.Hit) {
	t.Helper()
	if err := a.Session.RightClick(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
		t.Fatalf("右键 (%s) 失败：%v", h.Label, err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// typeText inserts text into the focused field.
func typeText(t testing.TB, a *App, text string) {
	t.Helper()
	if err := a.Session.Type(text); err != nil {
		t.Fatalf("输入 %q 失败：%v", text, err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// press delivers a key chord such as "cmd+k" or "escape".
func press(t testing.TB, a *App, spec string) {
	t.Helper()
	if err := a.Session.Keys(spec); err != nil {
		t.Fatalf("按键 %q 失败：%v", spec, err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

// hitsByLabel returns every hit whose label is exactly label, back to front.
func hitsByLabel(snap vapp.Snapshot, label string) []gfx.Hit {
	var out []gfx.Hit
	for _, h := range snap.Hits {
		if h.Label == label {
			out = append(out, h)
		}
	}
	return out
}

// buttonsByLabel returns every button hit whose label is exactly label.
func buttonsByLabel(snap vapp.Snapshot, label string) []gfx.Hit {
	var out []gfx.Hit
	for _, h := range snap.Hits {
		if h.Role == gfx.RoleButton && h.Label == label {
			out = append(out, h)
		}
	}
	return out
}

// hitContaining returns the front-most non-container hit whose label contains sub.
func hitContaining(snap vapp.Snapshot, sub string) (gfx.Hit, bool) {
	for i := len(snap.Hits) - 1; i >= 0; i-- {
		h := snap.Hits[i]
		if h.Container || h.Disabled {
			continue
		}
		if strings.Contains(h.Label, sub) {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

// lastToast returns the newest toast the state model recorded.
func lastToast(a *App) string {
	if len(a.State.Toasts) == 0 {
		return ""
	}
	return a.State.Toasts[len(a.State.Toasts)-1].Message
}

// waitToast waits until the newest toast equals want.
func waitToast(t testing.TB, a *App, want string) {
	t.Helper()
	waitFor(t, a, 5*time.Second, "toast "+want, func(vapp.Snapshot) bool {
		return lastToast(a) == want
	})
}

// waitToastPrefix waits until the newest toast starts with prefix.
func waitToastPrefix(t testing.TB, a *App, prefix string) {
	t.Helper()
	waitFor(t, a, 5*time.Second, "toast "+prefix, func(vapp.Snapshot) bool {
		return strings.HasPrefix(lastToast(a), prefix)
	})
}

// waitIdle waits until the current conversation stops running.
func waitIdle(t testing.TB, a *App, timeout time.Duration) {
	t.Helper()
	waitFor(t, a, timeout, "回合结束", func(vapp.Snapshot) bool {
		return a.State.Current == nil || !a.State.Current.Running
	})
}

// sendMessage types text into the composer and submits it with the 发送 button.
func sendMessage(t testing.TB, a *App, text string) {
	t.Helper()
	clickLabel(t, a, "消息")
	typeText(t, a, text)
	clickLabel(t, a, "发送")
}

// readLastTurn reads fake-last-turn.json written by the fake codex per turn.
func readLastTurn(t testing.TB, a *App) struct {
	ThreadID string          `json:"threadId"`
	TurnID   string          `json:"turnId"`
	Input    json.RawMessage `json:"input"`
} {
	t.Helper()
	var out struct {
		ThreadID string          `json:"threadId"`
		TurnID   string          `json:"turnId"`
		Input    json.RawMessage `json:"input"`
	}
	raw, err := os.ReadFile(filepath.Join(a.StateDir, "fake-last-turn.json"))
	if err != nil {
		t.Fatalf("读取 fake-last-turn.json：%v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("解析 fake-last-turn.json：%v", err)
	}
	return out
}

// apiSettings reads the server-side settings.json.
func apiSettings(t testing.TB, a *App) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(a.StateDir, "settings.json"))
	if err != nil {
		t.Fatalf("读取 settings.json：%v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("解析 settings.json：%v", err)
	}
	return out
}

// waitSettings polls settings.json until key equals want.
func waitSettings(t testing.TB, a *App, key string, want any) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var got any
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(filepath.Join(a.StateDir, "settings.json"))
		if err == nil {
			var out map[string]any
			if json.Unmarshal(raw, &out) == nil {
				got = out[key]
				if fmt.Sprint(got) == fmt.Sprint(want) {
					return
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("settings.json[%s] = %v, 想要 %v", key, got, want)
}

// userTexts returns the user messages in a conversation.
func userTexts(cur *app.Conversation) []string {
	var out []string
	if cur == nil {
		return out
	}
	for _, turn := range cur.Turns {
		for _, it := range turn.Items {
			if it.Type == "userMessage" {
				out = append(out, firstNonEmpty(it.Text, it.UserText))
			}
		}
	}
	return out
}

// agentTexts returns the assistant messages in a conversation.
func agentTexts(cur *app.Conversation) []string {
	var out []string
	if cur == nil {
		return out
	}
	for _, turn := range cur.Turns {
		for _, it := range turn.Items {
			if it.Type == "agentMessage" {
				out = append(out, it.Text)
			}
		}
	}
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// itemsOfType returns every item of the given type in a conversation.
func itemsOfType(cur *app.Conversation, typ string) []app.Item {
	var out []app.Item
	if cur == nil {
		return out
	}
	for _, turn := range cur.Turns {
		for _, it := range turn.Items {
			if it.Type == typ {
				out = append(out, it)
			}
		}
	}
	return out
}

// bottomButton returns the lowest button (largest Y) with the given label.
func bottomButton(snap vapp.Snapshot, label string) gfx.Hit {
	var best gfx.Hit
	found := false
	for _, h := range snap.Hits {
		if h.Role != gfx.RoleButton || h.Label != label {
			continue
		}
		if !found || h.Bounds.Y > best.Bounds.Y {
			best = h
			found = true
		}
	}
	return best
}
