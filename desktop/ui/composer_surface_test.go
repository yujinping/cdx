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
