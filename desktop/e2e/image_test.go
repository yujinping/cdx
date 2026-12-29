package e2e

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// 1x1 PNG：内容不同 → 服务端按内容哈希落盘为不同文件（与 Web IMG-01 同一对图）。
const (
	pngA = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAusB9Wl2Z5sAAAAASUVORK5CYII="
	pngB = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
)

func decodePNG(t *testing.T, b64 string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatalf("decode png: %v", err)
	}
	return data
}

// dropFiles delivers a file drop over the composer's text area.
func dropFiles(t *testing.T, a *App, paths []string) {
	t.Helper()
	snap := a.Session.Snapshot()
	var target gfx.Hit
	found := false
	for _, h := range snap.Hits {
		if h.Role == gfx.RoleTextField && h.Label == "消息" {
			target, found = h, true
		}
	}
	if !found {
		t.Fatalf("找不到输入框「消息」：%s", screenTexts(a))
	}
	x, y := target.Bounds.X+target.Bounds.Width/2, target.Bounds.Y+target.Bounds.Height/2
	if _, err := a.Session.Drop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: x, Y: y}); err != nil {
		t.Fatalf("Drop over：%v", err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
	if _, ok := paintContains(a.Session.Snapshot(), "松开以添加图片附件"); !ok {
		t.Fatalf("拖入悬停没有提示：%s", screenTexts(a))
	}
	if _, err := a.Session.Drop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: paths}); err != nil {
		t.Fatalf("Drop：%v", err)
	}
	if err := a.Session.Frame(); err != nil {
		t.Fatalf("Frame：%v", err)
	}
}

func paintContains(s vapp.Snapshot, sub string) (string, bool) {
	for _, t := range s.Texts {
		if strings.Contains(t.Value, sub) {
			return t.Value, true
		}
	}
	return "", false
}

// chipText returns the painted attachment chip text ("图片 ...").
func chipText(s vapp.Snapshot) string {
	for _, t := range s.Texts {
		if strings.HasPrefix(t.Value, "图片 ") {
			return t.Value
		}
	}
	return ""
}

// TestIMG01 e2e/parity.md IMG-01: paste / drop image attachments, dedupe,
// localImage in turn/start input.
func TestIMG01(t *testing.T) {
	t.Run("IMG-01 粘贴/拖入图片附件", func(t *testing.T) {
		a := StartApp(t)
		a.SetScenario(t, "plain", 0.05)
		clickLabel(t, a, "新对话")

		// 粘贴 PNG → 上传 → 附件区出现一枚图片 chip。
		clickLabel(t, a, "消息")
		if err := a.Session.Driver().SetClipboardImage(decodePNG(t, pngA)); err != nil {
			t.Fatalf("SetClipboardImage：%v", err)
		}
		press(t, a, "cmd+v")
		waitFor(t, a, 10*time.Second, "粘贴上传图片", func(s vapp.Snapshot) bool {
			return len(a.State.DraftImages()) == 1 && chipText(s) != ""
		})
		first := a.State.DraftImages()[0]
		firstName := filepath.Base(first)
		if ok := strings.HasSuffix(firstName, ".png"); !ok {
			t.Fatalf("上传文件名 = %q，想要 .png", firstName)
		}

		// 桌面剪贴板只有图片字节、没有源文件名，按粘贴命名约定显示 clipboard.png；
		// chip 应显示这个名字，而不是服务端按内容哈希落盘的文件名。
		if chip := chipText(a.Session.Snapshot()); !strings.Contains(chip, "clipboard.png") {
			t.Errorf("图片 chip = %q，想要包含 clipboard.png", chip)
		}

		// 再粘同一张：内容哈希相同 → 不重复加，只提示一次。
		if err := a.Session.Driver().SetClipboardImage(decodePNG(t, pngA)); err != nil {
			t.Fatalf("SetClipboardImage：%v", err)
		}
		press(t, a, "cmd+v")
		waitToast(t, a, "相同图片已在附件中")
		if n := len(a.State.DraftImages()); n != 1 {
			t.Fatalf("重复粘贴后附件数 = %d，想要 1：%v", n, a.State.DraftImages())
		}

		// 拖入另一张图片 → 第 2 枚 chip（不同内容 → 不同哈希文件）。
		dropDir := t.TempDir()
		other := filepath.Join(dropDir, "other.png")
		if err := os.WriteFile(other, decodePNG(t, pngB), 0o644); err != nil {
			t.Fatalf("写 other.png：%v", err)
		}
		dropFiles(t, a, []string{other})
		waitFor(t, a, 10*time.Second, "拖入第二张图片", func(s vapp.Snapshot) bool {
			return len(a.State.DraftImages()) == 2 && painted(s, "other.png")
		})
		imgs := a.State.DraftImages()
		secondName := filepath.Base(imgs[1])
		if secondName == firstName {
			t.Fatalf("两张不同内容的图片落盘成了同一个文件 %q", secondName)
		}

		// 附上文字一起发送：附件区清空，app-server 收到的 input 带文本和两个 localImage。
		clickLabel(t, a, "消息")
		typeText(t, a, "看看这两张图")
		clickLabel(t, a, "发送")
		waitIdle(t, a, 15*time.Second)
		waitFor(t, a, 5*time.Second, "发送后清空附件", func(s vapp.Snapshot) bool {
			return len(a.State.DraftImages()) == 0 && chipText(s) == ""
		})

		last := readLastTurn(t, a)
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
			Path string `json:"path"`
		}
		if err := json.Unmarshal(last.Input, &parts); err != nil {
			t.Fatalf("解析 fake-last-turn input：%v（%s）", err, last.Input)
		}
		hasText := false
		var images []string
		for _, p := range parts {
			if p.Type == "text" && p.Text == "看看这两张图" {
				hasText = true
			}
			if p.Type == "localImage" {
				images = append(images, p.Path)
			}
		}
		if !hasText {
			t.Fatalf("turn/start input 缺少文本：%s", last.Input)
		}
		if len(images) != 2 {
			t.Fatalf("localImage 数量 = %d，想要 2：%s", len(images), last.Input)
		}
		joined := strings.Join(images, "\n")
		if !strings.Contains(joined, firstName) || !strings.Contains(joined, secondName) {
			t.Fatalf("localImage 路径 %v 应包含 %q 与 %q", images, firstName, secondName)
		}
	})
}
