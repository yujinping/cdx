package ui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/app/apptest"
)

// topFillAt is the colour of the topmost rectangle covering pt, which is what
// the eye sees there when the frame is drawn.
func topFillAt(s vapp.Snapshot, pt gfx.Point) (gfx.Color, bool) {
	var out gfx.Color
	layer := -1
	found := false
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive {
			continue
		}
		b := p.Bounds
		if pt.X < b.X || pt.X >= b.X+b.Width || pt.Y < b.Y || pt.Y >= b.Y+b.Height {
			continue
		}
		if int(p.Layer) < layer {
			continue
		}
		out, layer, found = p.Color, int(p.Layer), true
	}
	return out, found
}

// 输入区底色与下面的操作栏一致，浅色深色各自对齐 Web（#ffffff / #393942）。
func TestComposerInputAndFootShareBackground(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
		want gfx.Color
	}{
		{"light", false, gfx.RGB24(0xffffff)},
		{"dark", true, gfx.RGB24(0x393942)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if tc.dark {
				m.applyTheme("dark")
			}
			d := openDriver(t, m)
			snap := d.Snapshot()
			input, ok := hitByLabel(snap, "消息")
			if !ok {
				t.Fatalf("找不到输入框「消息」: %v", labelValues(snap))
			}
			send, ok := hitByLabel(snap, "发送")
			if !ok {
				t.Fatalf("找不到发送按钮: %v", labelValues(snap))
			}
			inputColor, ok := topFillAt(snap, gfx.Point{
				X: input.Bounds.X + input.Bounds.Width/2,
				Y: input.Bounds.Y + input.Bounds.Height/2,
			})
			if !ok {
				t.Fatal("输入框中心没有填充")
			}
			footColor, ok := topFillAt(snap, gfx.Point{
				X: input.Bounds.X + input.Bounds.Width/2,
				Y: send.Bounds.Y + send.Bounds.Height/2,
			})
			if !ok {
				t.Fatal("操作栏空白处没有填充")
			}
			if !sameFill(inputColor, tc.want) || !sameFill(footColor, tc.want) {
				t.Fatalf("输入区 %+v / 操作栏 %+v, want %+v", inputColor, footColor, tc.want)
			}
		})
	}
}

var composerThemeCases = []struct {
	name       string
	dark       bool
	muted      gfx.Color
	muted2     gfx.Color
	foreground gfx.Color
	danger     gfx.Color
}{
	{"light", false, gfx.RGB24(0x71717a), gfx.RGB24(0xa1a1aa), gfx.RGB24(0x18181b), gfx.RGB24(0xdc2626)},
	{"dark", true, gfx.RGB24(0x9b9ba4), gfx.RGB24(0x6b6b75), gfx.RGB24(0xededef), gfx.RGB24(0xf87171)},
}

func triangleInClip(p vapp.Primitive, clip gfx.Rect) bool {
	if p.Kind != vapp.TrianglePrimitive {
		return false
	}
	for _, pt := range p.Points {
		if pt.X < clip.X-0.5 || pt.X > clip.X+clip.Width+0.5 ||
			pt.Y < clip.Y-0.5 || pt.Y > clip.Y+clip.Height+0.5 {
			return false
		}
	}
	return true
}

// assertPaintedRGB checks that the visible triangles in clip all use the
// expected RGB token. Icon strokes and icon layers both paint as triangles.
func assertPaintedRGB(t *testing.T, snap vapp.Snapshot, clip gfx.Rect, want gfx.Color) {
	t.Helper()
	found := false
	for _, p := range snap.Primitives {
		if !triangleInClip(p, clip) {
			continue
		}
		found = true
		if !sameRGB(p.Color, want) {
			t.Fatalf("图标颜色 = %+v, want %+v in %+v", p.Color, want, clip)
		}
	}
	if !found {
		t.Fatalf("图标区域没有绘制三角形: %+v", clip)
	}
}

func triggerIconClip(h gfx.Hit) gfx.Rect {
	return gfx.Rect{X: h.Bounds.X + 7, Y: h.Bounds.Y, Width: 16, Height: h.Bounds.Height}
}

// triggerChevronClip 是触发器最右侧的 chevron：Web 用 .dd-chev 的 --muted-2，
// 不跟随危险态触发器的主色。
func triggerChevronClip(h gfx.Hit) gfx.Rect {
	return gfx.Rect{X: h.Bounds.X + h.Bounds.Width - 17, Y: h.Bounds.Y, Width: 14, Height: h.Bounds.Height}
}

func TestComposerPermissionDangerChevronStaysMuted(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.Permission = "full-access"
			d := openDriver(t, m)
			snap := d.Snapshot()
			hit, ok := hitByLabel(snap, "完全权限")
			if !ok {
				t.Fatalf("找不到完全权限触发器: %v", labelValues(snap))
			}
			assertPaintedRGB(t, snap, triggerChevronClip(hit), theme.muted2)
		})
	}
}

func menuIconClip(h gfx.Hit) gfx.Rect {
	return gfx.Rect{X: h.Bounds.X + 7, Y: h.Bounds.Y, Width: 18, Height: h.Bounds.Height}
}

// bottomLabel finds the lowest painted label with value, which is the composer
// row rather than a same-named item in the sidebar.
func bottomLabel(s vapp.Snapshot, value string) (vapp.Label, bool) {
	var out vapp.Label
	found := false
	for _, l := range s.Labels {
		if l.Value == value && (!found || l.Bounds.Y > out.Bounds.Y) {
			out, found = l, true
		}
	}
	return out, found
}

// normalizedPoints is the painted triangle geometry inside clip, shifted to
// the origin, so the same glyph rendered in two places lines up.
func normalizedPoints(s vapp.Snapshot, clip gfx.Rect) []gfx.Point {
	var pts []gfx.Point
	for _, p := range s.Primitives {
		if !triangleInClip(p, clip) {
			continue
		}
		pts = append(pts, p.Points[0], p.Points[1], p.Points[2])
	}
	if len(pts) == 0 {
		return nil
	}
	minX, minY := pts[0].X, pts[0].Y
	for _, pt := range pts[1:] {
		if pt.X < minX {
			minX = pt.X
		}
		if pt.Y < minY {
			minY = pt.Y
		}
	}
	out := make([]gfx.Point, len(pts))
	for i, pt := range pts {
		out[i] = gfx.Point{X: pt.X - minX, Y: pt.Y - minY}
	}
	return out
}

func pointsString(pts []gfx.Point) string {
	var b strings.Builder
	for _, pt := range pts {
		fmt.Fprintf(&b, "%.1f,%.1f;", pt.X, pt.Y)
	}
	return b.String()
}

// normalizedShape serialises the geometry for equality checks between icons.
func normalizedShape(s vapp.Snapshot, clip gfx.Rect) string {
	return pointsString(normalizedPoints(s, clip))
}

func sameShapePoints(got, want []gfx.Point, tolerance float32) bool {
	if len(got) != len(want) {
		return false
	}
	diff := func(a, b float32) float32 {
		if a > b {
			return a - b
		}
		return b - a
	}
	for i := range got {
		if diff(got[i].X, want[i].X) > tolerance || diff(got[i].Y, want[i].Y) > tolerance {
			return false
		}
	}
	return true
}

// referenceIconPoints paints icon alone in a scratch page and returns the same
// normalized geometry the composer snapshot is compared against.
func referenceIconPoints(t *testing.T, icon gfx.Icon) []gfx.Point {
	t.Helper()
	theme := webTheme(false)
	page := vui.NewPage(vui.PageConfig{
		Theme: &theme,
		View: func() {
			vui.Row().Width(24).Height(24).Children(func() {
				vui.Icon(icon).Width(14).Height(14)
			})
		},
	})
	cfg := desktop.Configure(page, vapp.Config{Title: "icon", Width: 64, Height: 64})
	d, err := vapp.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver: %v", err)
	}
	t.Cleanup(d.Close)
	return normalizedPoints(d.Snapshot(), gfx.Rect{X: 0, Y: 0, Width: 200, Height: 200})
}

// 工作区选择器用 Web 的盒子图标（WORKSPACE_SVG），不是侧栏的文件夹图标。
func TestComposerWorkspacePickerUsesWebBoxIcon(t *testing.T) {
	want := referenceIconPoints(t, Workspace)
	folder := referenceIconPoints(t, Folder)
	for _, theme := range composerThemeCases {
		for _, readOnly := range []bool{false, true} {
			name := "editable"
			if readOnly {
				name = "read-only"
			}
			t.Run(theme.name+"/"+name, func(t *testing.T) {
				m, f := newTestModel(t)
				if theme.dark {
					m.applyTheme("dark")
				}
				m.S.WorkDir = "/work/w1"
				m.S.Workspaces = []api.WorkspaceView{{Path: "/work/w1", Exists: true}}
				if readOnly {
					m.S.CurrentID = "t1"
					m.S.Current = &app.Conversation{ThreadID: "t1", Cwd: "/work/w1"}
					m.S.Git.Branches = &api.GitBranchesResponse{OK: true, Repo: true, CWD: "/work/w1", Branch: "main"}
				} else {
					f.GitBranchFn = func(_ context.Context, cwd string) (api.GitBranchesResponse, error) {
						return api.GitBranchesResponse{OK: true, Repo: false, CWD: cwd}, nil
					}
				}
				d := openDriver(t, m)
				snap := d.Snapshot()
				var clip gfx.Rect
				if readOnly {
					label, ok := bottomLabel(snap, "w1")
					if !ok {
						t.Fatalf("找不到只读工作区: %v", labelValues(snap))
					}
					clip = gfx.Rect{X: label.Bounds.X - 20, Y: label.Bounds.Y, Width: 18, Height: label.Bounds.Height}
				} else {
					hit, ok := hitByLabel(snap, "w1")
					if !ok {
						t.Fatalf("找不到工作区选择器: %v", labelValues(snap))
					}
					clip = triggerIconClip(hit)
				}
				got := normalizedPoints(snap, clip)
				if len(got) == 0 || !sameShapePoints(got, want, 0.25) {
					t.Fatalf("工作区图标不是 Web 的盒子图标:\n got %s\nwant %s", pointsString(got), pointsString(want))
				}
				if sameShapePoints(got, folder, 0.25) {
					t.Fatal("工作区选择器仍在使用 Folder 图标")
				}
				assertPaintedRGB(t, snap, clip, theme.muted)
			})
		}
	}
}

// 用量胶囊按当前项显示 Web 的三个图标；菜单三项也各带自己的图标。
func TestComposerUsageCapsuleShowsIcons(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.CurrentID = "t1"
			m.S.Current = &app.Conversation{ThreadID: "t1", Turns: []app.Turn{{ID: "a"}}}
			m.S.Usage.Snapshot = &api.UsageSnapshot{
				Total:              api.TokenCounts{InputTokens: 2000, CachedInputTokens: 1000, TotalTokens: 2500},
				Last:               api.TokenCounts{InputTokens: 1000, CachedInputTokens: 500, OutputTokens: 100},
				ModelContextWindow: 10000,
			}
			d := openDriver(t, m)
			sigs := map[string]string{}
			for _, tc := range []struct{ pick, value, label string }{
				{"tok", "tokens", "2.5k tok"},
				{"cache", "cache", "缓存命中 50%"},
				{"context", "ctx", "10.0%"},
			} {
				if err := m.S.SetUsageCapsule(tc.pick); err != nil {
					t.Fatal(err)
				}
				if err := d.Paint(); err != nil {
					t.Fatal(err)
				}
				snap := d.Snapshot()
				hit, ok := hitByLabel(snap, tc.label)
				if !ok {
					t.Fatalf("%s: 用量胶囊未显示: %v", tc.label, labelValues(snap))
				}
				clip := triggerIconClip(hit)
				got := normalizedShape(snap, clip)
				if got == "" {
					t.Fatalf("%s: 用量胶囊没有图标", tc.label)
				}
				assertPaintedRGB(t, snap, clip, theme.muted)
				sigs[tc.value] = got
			}
			if sigs["tokens"] == sigs["cache"] || sigs["cache"] == sigs["ctx"] || sigs["tokens"] == sigs["ctx"] {
				t.Fatal("三种用量图标应互不相同")
			}

			if err := m.S.SetUsageCapsule("tok"); err != nil {
				t.Fatal(err)
			}
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			clickHit(t, d, "2.5k tok")
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			snap := d.Snapshot()
			menuSigs := map[string]string{}
			for _, label := range []string{"累计 tok 2.5k", "缓存命中 50%", "上下文 10.0%"} {
				hit, ok := lastHitByLabel(snap, label)
				if !ok {
					t.Fatalf("用量菜单项 %q 缺失", label)
				}
				clip := menuIconClip(hit)
				got := normalizedShape(snap, clip)
				if got == "" {
					t.Fatalf("用量菜单项 %q 没有图标", label)
				}
				assertPaintedRGB(t, snap, clip, theme.foreground)
				menuSigs[label] = got
			}
			if menuSigs["累计 tok 2.5k"] == menuSigs["缓存命中 50%"] ||
				menuSigs["缓存命中 50%"] == menuSigs["上下文 10.0%"] ||
				menuSigs["累计 tok 2.5k"] == menuSigs["上下文 10.0%"] {
				t.Fatal("用量菜单三项的图标应互不相同")
			}
		})
	}
}

// lastHitByLabel prefers the menu row over the identical composer trigger.
func lastHitByLabel(s vapp.Snapshot, label string) (gfx.Hit, bool) {
	var out gfx.Hit
	found := false
	for _, h := range s.Hits {
		if h.Label == label && !h.Container {
			out, found = h, true
		}
	}
	return out, found
}

// 权限触发器只留图标；可访问名和 tooltip 保留档位说明。
func TestComposerPermissionTriggerIsIconOnly(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.Permission = "workspace-write"
			d := openDriver(t, m)
			snap := d.Snapshot()
			if hasText(snap, "工作区内修改") {
				t.Fatalf("权限触发器仍绘制档位文字: %v", labelValues(snap))
			}
			hit, ok := hitByLabel(snap, "工作区内修改")
			if !ok {
				t.Fatalf("权限触发器的可访问名丢失: %v", labelValues(snap))
			}
			clip := triggerIconClip(hit)
			if normalizedShape(snap, clip) == "" {
				t.Fatal("权限触发器没有图标")
			}
			// 工作区内修改：暗一档的琥珀色，按明/暗主题取色。
			amber := gfx.RGB24(0xa16207)
			if theme.dark {
				amber = gfx.RGB24(0xca8a04)
			}
			assertPaintedRGB(t, snap, clip, amber)
			b := hit.Bounds
			if err := d.Move(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			if !hasTextContaining(d.Snapshot(), "权限：工作区内修改") {
				t.Fatalf("权限触发器缺少 tooltip: %v", labelValues(d.Snapshot()))
			}
		})
	}
}

// 完全权限的盾牌触发器在浅 / 深主题下分别使用 Web 的危险色。
func TestComposerPermissionDangerIconFollowsTheme(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.Permission = "full-access"
			d := openDriver(t, m)
			snap := d.Snapshot()
			hit, ok := hitByLabel(snap, "完全权限")
			if !ok {
				t.Fatalf("找不到完全权限触发器: %v", labelValues(snap))
			}
			assertPaintedRGB(t, snap, triggerIconClip(hit), theme.danger)
		})
	}
}

// 权限菜单三档共用盾牌对勾图标，按档位着色：绿 / 暗黄 / 菜单同款危险红；
// 完全权限行的红色文字仍与图标同色。
func TestComposerPermissionMenuSharesShieldWithPresetColors(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.Permission = "workspace-write"
			d := openDriver(t, m)
			clickHit(t, d, "工作区内修改")
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			snap := d.Snapshot()
			green := gfx.RGB24(0x15803d)
			amber := gfx.RGB24(0xa16207)
			if theme.dark {
				green = gfx.RGB24(0x3f9a61)
				amber = gfx.RGB24(0xca8a04)
			}
			want := map[string]gfx.Color{"仅可查看": green, "工作区内修改": amber, "完全权限": theme.danger}
			sigs := map[string]string{}
			for label, color := range want {
				h, ok := lastHitByLabel(snap, label)
				if !ok {
					t.Fatalf("权限菜单项 %q 缺失", label)
				}
				clip := menuIconClip(h)
				got := normalizedShape(snap, clip)
				if got == "" {
					t.Fatalf("权限菜单项 %q 没有图标", label)
				}
				sigs[label] = got
				assertPaintedRGB(t, snap, clip, color)
			}
			if sigs["仅可查看"] != sigs["工作区内修改"] || sigs["工作区内修改"] != sigs["完全权限"] {
				t.Fatal("权限菜单三档应共用同一个盾牌对勾图标")
			}
			// 每一行菜单标题都跟自己的图标同色。
			for label, color := range want {
				text, ok := bottomLabel(snap, label)
				if !ok {
					t.Fatalf("找不到 %q 菜单项: %v", label, labelValues(snap))
				}
				if !sameRGB(text.Color, color) {
					t.Fatalf("%q 菜单标题 = %+v, want the icon colour %+v", label, text.Color, color)
				}
			}
		})
	}
}

func menuCheckClip(h gfx.Hit) gfx.Rect {
	// Viva 的右侧 check 位于行尾 32px 的预留区，避开发左侧图标和正文。
	return gfx.Rect{X: h.Bounds.X + h.Bounds.Width - 28, Y: h.Bounds.Y, Width: 20, Height: h.Bounds.Height}
}

func hasActiveMenuFill(s vapp.Snapshot, h gfx.Hit, color gfx.Color) bool {
	for _, p := range s.Primitives {
		if p.Kind != vapp.RectanglePrimitive || !sameRGB(p.Color, color) {
			continue
		}
		b := p.Bounds
		if b.X < h.Bounds.X+h.Bounds.Width && b.X+b.Width > h.Bounds.X && b.Y < h.Bounds.Y+h.Bounds.Height && b.Y+b.Height > h.Bounds.Y {
			return true
		}
	}
	return false
}

// 完全权限仍是危险菜单项，但当前项右侧的 check 必须跟随普通菜单前景色；
// 悬停和键盘焦点只改变行状态，不应把这个标记染红。
func TestComposerPermissionCurrentCheckUsesNeutralColor(t *testing.T) {
	for _, theme := range composerThemeCases {
		for _, state := range []string{"idle", "hover", "keyboard"} {
			t.Run(theme.name+"/"+state, func(t *testing.T) {
				m, _ := newTestModel(t)
				if theme.dark {
					m.applyTheme("dark")
				}
				m.S.Permission = "full-access"
				d := openDriver(t, m)
				clickHit(t, d, "完全权限")
				if err := d.Paint(); err != nil {
					t.Fatal(err)
				}

				switch state {
				case "hover":
					hit, ok := lastHitByLabel(d.Snapshot(), "完全权限")
					if !ok {
						t.Fatalf("找不到完全权限菜单项: %v", labelValues(d.Snapshot()))
					}
					if err := d.Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
						t.Fatal(err)
					}
					if err := d.Paint(); err != nil {
						t.Fatal(err)
					}
				case "keyboard":
					// 菜单打开后由键盘向下走到第三项「完全权限」，建立可见焦点。
					for range 3 {
						if err := d.Key(gfx.KeyDown, 0); err != nil {
							t.Fatal(err)
						}
					}
					if err := d.Paint(); err != nil {
						t.Fatal(err)
					}
				}

				snap := d.Snapshot()
				row, ok := lastHitByLabel(snap, "完全权限")
				if !ok {
					t.Fatalf("找不到完全权限菜单项: %v", labelValues(snap))
				}
				danger := m.theme.Danger
				if !row.Checked {
					t.Fatal("完全权限菜单项丢失 checked 语义")
				}
				if state != "idle" && !hasActiveMenuFill(snap, row, danger) {
					t.Fatalf("%s 状态没有进入完全权限项: %+v", state, row.Bounds)
				}
				assertPaintedRGB(t, snap, menuCheckClip(row), theme.foreground)
				assertPaintedRGB(t, snap, menuIconClip(row), danger)
				label, ok := bottomLabel(snap, "完全权限")
				if !ok || !sameRGB(label.Color, danger) {
					t.Fatalf("完全权限菜单文字 = %+v, want danger %+v", label.Color, danger)
				}
			})
		}
	}
}

// 完全权限确认弹窗的主按钮沿用「不限」那一档的红：底色就是档位红，
// 文字用 DangerForeground，警告色从菜单一路带到确认动作。
func TestComposerFullAccessConfirmButtonFillsWithPresetRed(t *testing.T) {
	for _, theme := range composerThemeCases {
		t.Run(theme.name, func(t *testing.T) {
			m, _ := newTestModel(t)
			if theme.dark {
				m.applyTheme("dark")
			}
			m.S.Permission = "workspace-write"
			d := openDriver(t, m)
			clickHit(t, d, "工作区内修改")
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			clickHit(t, d, "完全权限")
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			clickHit(t, d, "我已了解风险，并愿意继续")
			if err := d.Paint(); err != nil {
				t.Fatal(err)
			}
			// 让弹窗的淡入动画走完，颜色才是最终值。
			if err := d.Advance(400 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			snap := d.Snapshot()
			hit, ok := hitByLabel(snap, "启用完全权限")
			if !ok {
				t.Fatalf("找不到确认按钮: %v", labelValues(snap))
			}
			pt := gfx.Point{X: hit.Bounds.X + 10, Y: hit.Bounds.Y + hit.Bounds.Height/2}
			fill, ok := topFillAt(snap, pt)
			if !ok || !sameFill(fill, theme.danger) {
				t.Fatalf("确认按钮底色 = %+v (found=%v), want 不限红 %+v", fill, ok, theme.danger)
			}
			text, ok := bottomLabel(snap, "启用完全权限")
			if !ok {
				t.Fatal("确认按钮文字没画出来")
			}
			if !sameRGB(text.Color, gfx.RGB24(0xffffff)) {
				t.Fatalf("确认按钮文字颜色 = %+v, want white", text.Color)
			}
		})
	}
}

// 上下文环形进度：0% 只有底环，弧长随百分比增加，100% 整圈。
func TestContextRingIconFlowsWithPercentage(t *testing.T) {
	ink := gfx.RGB24(0x71717a)
	zero := contextRingIcon(0, ink)
	if len(zero.Commands) != 0 {
		t.Fatalf("0%% 不应有强调弧: %+v", zero.Commands)
	}
	if len(zero.Layers) == 0 {
		t.Fatal("上下文环形进度缺少底环")
	}
	arcLen := func(icon gfx.Icon) float32 {
		var total, x, y float32
		for i, c := range icon.Commands {
			if i > 0 {
				dx, dy := c.Point.X-x, c.Point.Y-y
				total += sqrt32(dx*dx + dy*dy)
			}
			x, y = c.Point.X, c.Point.Y
		}
		return total
	}
	ten, eighty, full := arcLen(contextRingIcon(10, ink)), arcLen(contextRingIcon(80, ink)), arcLen(contextRingIcon(100, ink))
	if !(ten > 0 && ten < eighty && eighty < full) {
		t.Fatalf("弧长应随百分比增长: 10%%=%.2f 80%%=%.2f 100%%=%.2f", ten, eighty, full)
	}
	if !sameIcon(usageChoiceIcon(app.UsageChoice{Value: "tokens"}, ink), Tokens) {
		t.Fatal("tokens 应使用圆柱图标")
	}
	if !sameIcon(usageChoiceIcon(app.UsageChoice{Value: "cache"}, ink), Cache) {
		t.Fatal("cache 应使用芯片图标")
	}
}

func sqrt32(v float32) float32 {
	if v <= 0 {
		return 0
	}
	x := v
	for i := 0; i < 24; i++ {
		x = 0.5 * (x + v/x)
	}
	return x
}

// ---------------------------------------------------------------- 技能补全弹层

// skillPopupModel builds a model whose workspace answers with the given skills.
func skillPopupModel(t *testing.T, skills ...api.Skill) (*Model, *apptest.Fake) {
	t.Helper()
	m, f := newTestModel(t)
	f.SkillsFn = func(_ context.Context, cwd string) (api.SkillsResponse, error) {
		return api.SkillsResponse{OK: true, CWD: cwd, Skills: skills}, nil
	}
	return m, f
}

func typeComposer(t *testing.T, d *vapp.Driver, text string) {
	t.Helper()
	if err := d.Type(text); err != nil {
		t.Fatal(err)
	}
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
}

func absDiff(a, b float32) float32 {
	if a > b {
		return a - b
	}
	return b - a
}

func rectHolds(pt gfx.Point, r gfx.Rect) bool {
	return pt.X >= r.X && pt.X < r.X+r.Width && pt.Y >= r.Y && pt.Y < r.Y+r.Height
}

// composerCardRect is the composer card's rounded outline: the 16px surface
// that holds the 消息 field.
func composerCardRect(t *testing.T, snap vapp.Snapshot) gfx.Rect {
	t.Helper()
	input, ok := hitByLabel(snap, "消息")
	if !ok {
		t.Fatalf("找不到输入框「消息」: %v", labelValues(snap))
	}
	pt := gfx.Point{X: input.Bounds.X + input.Bounds.Width/2, Y: input.Bounds.Y + input.Bounds.Height/2}
	for _, p := range snap.Primitives {
		if p.Kind == vapp.RectanglePrimitive && p.Radius == 16 && rectHolds(pt, p.Bounds) {
			return p.Bounds
		}
	}
	t.Fatal("找不到输入卡片")
	return gfx.Rect{}
}

// skillPopupRect is the skill popup's panel: the 10px rounded surface hanging
// just off the composer card's top edge.
func skillPopupRect(t *testing.T, snap vapp.Snapshot, card gfx.Rect) gfx.Rect {
	t.Helper()
	for _, p := range snap.Primitives {
		if p.Kind != vapp.RectanglePrimitive || p.Radius != 10 {
			continue
		}
		b := p.Bounds
		if b.X < card.X-2 || b.X > card.X+40 {
			continue
		}
		if b.Y+b.Height < card.Y-16 || b.Y+b.Height > card.Y+8 {
			continue
		}
		return b
	}
	t.Fatalf("输入卡片上方没有技能弹层（card=%+v）", card)
	return gfx.Rect{}
}

func labelNamed(t *testing.T, snap vapp.Snapshot, value string) vapp.Label {
	t.Helper()
	for _, l := range snap.Labels {
		if l.Value == value {
			return l
		}
	}
	t.Fatalf("没有文字 %q: %v", value, labelValues(snap))
	return vapp.Label{}
}

// 技能弹层浮在输入卡片上方：底边与卡片顶边重叠 2px、左缘 8px、宽 min(600, 卡片-16)，
// 不挤动卡片。
func TestComposerSkillPopupFloatsAboveCard(t *testing.T) {
	m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查", Path: "/skills/review/SKILL.md"})
	d := openDriver(t, m)
	before := composerCardRect(t, d.Snapshot())

	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")

	snap := d.Snapshot()
	if !m.S.Completion.Open {
		t.Fatalf("completion = %+v", m.S.Completion)
	}
	card := composerCardRect(t, snap)
	if card != before {
		t.Fatalf("弹层弹出时输入卡片从 %+v 移到 %+v", before, card)
	}
	panel := skillPopupRect(t, snap, card)
	if want := card.X + 8; absDiff(panel.X, want) > 0.5 {
		t.Fatalf("弹层左缘 = %v, want 卡片左缘 + 8 = %v", panel.X, want)
	}
	if want := min(float32(600), card.Width-16); absDiff(panel.Width, want) > 0.5 {
		t.Fatalf("弹层宽 = %v, want min(600, 卡片-16) = %v", panel.Width, want)
	}
	if want := card.Y + 2; absDiff(panel.Y+panel.Height, want) > 0.5 {
		t.Fatalf("弹层底边 = %v, want 卡片顶边 + 2 = %v", panel.Y+panel.Height, want)
	}
}

// 每条两行：名称 12px 等宽主文字色 + 说明 11px 等宽 muted-2；右侧 命令/技能 徽标。
func TestComposerSkillPopupRowsShowNameDescAndKind(t *testing.T) {
	m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查", Path: "/skills/review/SKILL.md"})
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	snap := d.Snapshot()
	theme := webTheme(false)

	name := labelNamed(t, snap, "/review")
	if name.FontSize != 12 || !name.Mono || !sameRGB(name.Color, theme.Foreground) {
		t.Fatalf("名称标签 = %+v, want 12px 等宽 foreground", name)
	}
	desc := labelNamed(t, snap, "代码审查")
	if desc.FontSize != 11 || !desc.Mono || !sameRGB(desc.Color, m.muted2()) {
		t.Fatalf("说明标签 = %+v, want 11px 等宽 muted-2", desc)
	}
	skillKind := labelNamed(t, snap, "技能")
	if skillKind.FontSize != 10 || !skillKind.Mono || !sameRGB(skillKind.Color, theme.Primary) {
		t.Fatalf("技能徽标 = %+v, want 10px 等宽 primary", skillKind)
	}
	if hit, ok := hitByLabel(snap, "/review"); !ok {
		t.Fatalf("整行不可点: %v", labelValues(snap))
	} else if hit.Bounds.Height < 30 {
		t.Fatalf("行高 = %v, 应容纳两行文字", hit.Bounds.Height)
	}

	m2, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	d2 := openDriver(t, m2)
	clickHit(t, d2, "消息")
	typeComposer(t, d2, "/ne")
	snap = d2.Snapshot()
	cmdKind := labelNamed(t, snap, "命令")
	if cmdKind.FontSize != 10 || !sameRGB(cmdKind.Color, m.muted2()) {
		t.Fatalf("命令徽标 = %+v, want 10px 等宽 muted-2", cmdKind)
	}
	if cmdName := labelNamed(t, snap, "/new"); cmdName.FontSize != 12 {
		t.Fatalf("命令名称标签 = %+v, want 12px", cmdName)
	}
}

// 长说明不能把右侧的 命令/技能 徽标压扁：各行的徽标宽度一样，容得下两个字。
func TestComposerSkillPopupKindBadgeKeepsItsWidth(t *testing.T) {
	m, _ := skillPopupModel(t,
		api.Skill{Name: "short", ShortDescription: "短", Path: "/a"},
		api.Skill{Name: "long", ShortDescription: strings.Repeat("很长的说明，", 20), Path: "/b"},
	)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "$")
	snap := d.Snapshot()
	width := float32(0)
	seen := 0
	for _, l := range snap.Labels {
		if l.Value != "技能" {
			continue
		}
		seen++
		if l.Bounds.Width < 30 {
			t.Fatalf("徽标被压扁: 宽 %v (%+v)", l.Bounds.Width, l.Bounds)
		}
		if width == 0 {
			width = l.Bounds.Width
		} else if absDiff(l.Bounds.Width, width) > 0.5 {
			t.Fatalf("徽标宽度随说明长度变化: %v vs %v", l.Bounds.Width, width)
		}
	}
	if seen != 2 {
		t.Fatalf("技能徽标数 = %d, want 2: %v", seen, labelValues(snap))
	}
}

// 选中行与 hover 行都是 t.Hover 的极浅底色，不是 Secondary 实心块。
func TestComposerSkillPopupSelectedAndHoverUseHoverFill(t *testing.T) {
	m, _ := skillPopupModel(t,
		api.Skill{Name: "review", ShortDescription: "代码审查", Path: "/a"},
		api.Skill{Name: "render", ShortDescription: "渲染页面", Path: "/b"},
	)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	snap := d.Snapshot()
	hover := webTheme(false).Hover
	rowSpot := func(h gfx.Hit) gfx.Point {
		return gfx.Point{X: h.Bounds.X + 3, Y: h.Bounds.Y + h.Bounds.Height/2}
	}
	first, ok := hitByLabel(snap, "/review")
	if !ok {
		t.Fatalf("缺少第一项: %v", labelValues(snap))
	}
	second, ok := hitByLabel(snap, "/render")
	if !ok {
		t.Fatalf("缺少第二项: %v", labelValues(snap))
	}
	if got, ok := topFillAt(snap, rowSpot(first)); !ok || !sameRGBA(got, hover) {
		t.Fatalf("选中行底色 = %+v, want t.Hover %+v", got, hover)
	}
	if got, ok := topFillAt(snap, rowSpot(second)); ok && sameRGBA(got, hover) {
		t.Fatalf("未选中的行不该有 hover 底色: %+v", got)
	}

	hoverHit(t, d, "/render")
	snap = d.Snapshot()
	if got, ok := topFillAt(snap, rowSpot(second)); !ok || !sameRGBA(got, hover) {
		t.Fatalf("hover 行底色 = %+v, want t.Hover %+v", got, hover)
	}
	if got, ok := topFillAt(snap, rowSpot(first)); !ok || !sameRGBA(got, hover) {
		t.Fatalf("hover 第二项后选中行底色 = %+v, want t.Hover %+v", got, hover)
	}
}

// 无匹配时：开头显示空态文案，句中直接收起并让 Enter 正常发送。
func TestComposerSkillPopupEmptyStateAndSentenceCollapse(t *testing.T) {
	t.Run("空态", func(t *testing.T) {
		m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
		d := openDriver(t, m)
		clickHit(t, d, "消息")
		typeComposer(t, d, "/zzz")
		snap := d.Snapshot()
		if !m.S.Completion.Open {
			t.Fatalf("开头的 /zzz 应保留空态弹层: %+v", m.S.Completion)
		}
		empty := labelNamed(t, snap, "没有匹配的技能或命令")
		if empty.FontSize != 12 || !empty.Mono || !sameRGB(empty.Color, m.muted2()) {
			t.Fatalf("空态文案 = %+v, want 12px 等宽 muted-2", empty)
		}

		m.draftField.SetText("")
		_ = d.Paint()
		typeComposer(t, d, "$zzz")
		snap = d.Snapshot()
		if !hasText(snap, "没有匹配的技能") {
			t.Fatalf("开头的 $zzz 应显示技能空态: %v", labelValues(snap))
		}
		if hasText(snap, "没有匹配的技能或命令") {
			t.Fatal("$ 空态不该出现命令文案")
		}
	})

	for _, text := range []string{"foo /zzz", "foo $zzz"} {
		t.Run("句中 "+text, func(t *testing.T) {
			m, f := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
			sendFake(f)
			d := openDriver(t, m)
			clickHit(t, d, "消息")
			typeComposer(t, d, text)
			if m.S.Completion.Open {
				t.Fatalf("句中的 %q 无匹配应直接收起: %+v", text, m.S.Completion)
			}
			if hasText(d.Snapshot(), "没有匹配的技能或命令") {
				t.Fatal("句中不该弹空态面板")
			}
			if err := d.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			_ = d.Paint()
			if got := f.RPCCount("turn/start"); got != 1 {
				t.Fatalf("句中无匹配后 Enter 应发送: turn/start calls = %d", got)
			}
		})
	}
}

// 候选多于一屏：面板最高 280px 并内部滚动，↑/↓ 选中项滚进视野，查询词变了回顶部。
func TestComposerSkillPopupScrollsSelectedIntoView(t *testing.T) {
	skills := make([]api.Skill, 0, 12)
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("skill%02d", i)
		skills = append(skills, api.Skill{Name: name, ShortDescription: fmt.Sprintf("说明 %d", i), Path: "/skills/" + name})
	}
	m, _ := skillPopupModel(t, skills...)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/sk")
	snap := d.Snapshot()
	card := composerCardRect(t, snap)
	panel := skillPopupRect(t, snap, card)
	if panel.Height > 280.5 {
		t.Fatalf("弹层高 = %v, want ≤ 280", panel.Height)
	}
	if hasHit(snap, "/skill11") {
		t.Fatal("最后一项一开始不该在视野里")
	}
	for i := 0; i < 10; i++ {
		if err := d.Key(gfx.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
	}
	snap = d.Snapshot()
	panel = skillPopupRect(t, snap, card)
	hit, ok := hitByLabel(snap, "/skill10")
	if !ok {
		t.Fatalf("选中项没有滚进视野: %v", labelValues(snap))
	}
	if hit.Bounds.Y < panel.Y-1 || hit.Bounds.Y+hit.Bounds.Height > panel.Y+panel.Height+1 {
		t.Fatalf("选中项 %+v 不在弹层 %+v 内", hit.Bounds, panel)
	}

	typeComposer(t, d, "i")
	snap = d.Snapshot()
	panel = skillPopupRect(t, snap, card)
	first, ok := hitByLabel(snap, "/skill00")
	if !ok {
		t.Fatalf("查询词变化后应回到第一项: %v", labelValues(snap))
	}
	if first.Bounds.Y > panel.Y+4+1 {
		t.Fatalf("查询词变化后列表没回顶部: first=%+v panel=%+v", first.Bounds, panel)
	}
}

// 弹层不抢焦点；点输入框不关闭；Esc/点弹层外关闭且不再自己弹回；关闭后 Enter 发送。
func TestComposerSkillPopupFocusAndDismiss(t *testing.T) {
	m, f := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	sendFake(f)
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	snap := d.Snapshot()
	input, _ := hitByLabel(snap, "消息")
	if snap.Focused != input.ID {
		t.Fatalf("弹层抢了焦点: focused=%v input=%v", snap.Focused, input.ID)
	}
	clickHit(t, d, "消息")
	_ = d.Paint()
	if !m.S.Completion.Open {
		t.Fatal("点击输入框内部关闭了弹层")
	}
	if err := d.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	_ = d.Paint()
	if m.S.Completion.Open {
		t.Fatalf("Esc 后弹层还在: %+v", m.S.Completion)
	}
	if hasHit(d.Snapshot(), "/review") {
		t.Fatal("Esc 后弹层画还在")
	}
	_ = d.Paint()
	if m.S.Completion.Open {
		t.Fatal("Esc 关闭后弹层自己弹回来了")
	}
	if err := d.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	_ = d.Paint()
	if got := f.RPCCount("turn/start"); got != 1 {
		t.Fatalf("关闭弹层后 Enter 应发送: turn/start calls = %d", got)
	}
}

func TestComposerSkillPopupClosesOnOutsidePress(t *testing.T) {
	m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	if err := d.Click(600, 200); err != nil {
		t.Fatal(err)
	}
	_ = d.Paint()
	if m.S.Completion.Open {
		t.Fatalf("点击弹层外应关闭: %+v", m.S.Completion)
	}
	_ = d.Paint()
	if m.S.Completion.Open {
		t.Fatal("点弹层外关闭后弹层自己弹回来了")
	}
	typeComposer(t, d, "v")
	if !m.S.Completion.Open {
		t.Fatal("继续打字应重新弹出补全")
	}
}

// 点击条目与 Tab 都能接受补全并插入带空格的文本。
func TestComposerSkillPopupAcceptByClickAndTab(t *testing.T) {
	m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	clickHit(t, d, "/review")
	_ = d.Paint()
	if got := m.draftField.Text(); got != "/review " {
		t.Fatalf("点击接受后 draft = %q, want %q", got, "/review ")
	}
	if m.S.Completion.Open {
		t.Fatalf("点击接受后补全未关闭: %+v", m.S.Completion)
	}

	m2, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	d2 := openDriver(t, m2)
	clickHit(t, d2, "消息")
	typeComposer(t, d2, "/re")
	if err := d2.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	_ = d2.Paint()
	if got := m2.draftField.Text(); got != "/review " {
		t.Fatalf("Tab 接受后 draft = %q, want %q", got, "/review ")
	}
}

// 深色下的面板/描边/说明/技能徽标/选中底色跟随主题。
func TestComposerSkillPopupFollowsTheme(t *testing.T) {
	m, _ := skillPopupModel(t, api.Skill{Name: "review", ShortDescription: "代码审查"})
	m.applyTheme("dark")
	d := openDriver(t, m)
	clickHit(t, d, "消息")
	typeComposer(t, d, "/re")
	snap := d.Snapshot()
	card := composerCardRect(t, snap)
	panel := skillPopupRect(t, snap, card)
	theme := webTheme(true)

	if got, ok := topFillAt(snap, gfx.Point{X: panel.X + panel.Width/2, Y: panel.Y + 1.5}); !ok || !sameRGB(got, theme.Popover) {
		t.Fatalf("弹层底色 = %+v, want t.Popover %+v", got, theme.Popover)
	}
	bordered := false
	for _, p := range snap.Primitives {
		if p.Kind != vapp.RectanglePrimitive || p.Radius != 10 {
			continue
		}
		if p.Bounds == panel && sameRGB(p.Color, theme.Border) {
			bordered = true
		}
	}
	if !bordered {
		t.Fatal("弹层没有 t.Border 描边")
	}
	if desc := labelNamed(t, snap, "代码审查"); !sameRGB(desc.Color, m.muted2()) {
		t.Fatalf("深色说明颜色 = %+v, want %+v", desc.Color, m.muted2())
	}
	if kind := labelNamed(t, snap, "技能"); !sameRGB(kind.Color, theme.Primary) {
		t.Fatalf("深色技能徽标颜色 = %+v, want %+v", kind.Color, theme.Primary)
	}
}
