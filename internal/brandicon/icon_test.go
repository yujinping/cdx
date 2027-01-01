package brandicon

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"testing"
)

// ink 统计与背景不同的像素占比和重心（背景取左上角像素）。
func ink(img *image.RGBA) (coverage, cx, cy float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	br, bg, bb, _ := img.At(0, 0).RGBA()
	var n, sx, sy int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			if abs(int(r>>8)-int(br>>8))+abs(int(g>>8)-int(bg>>8))+abs(int(bl>>8)-int(bb>>8)) > 30 {
				n++
				sx += x
				sy += y
			}
		}
	}
	if n == 0 {
		return 0, 0, 0
	}
	return float64(n) / float64(w*h), float64(sx) / float64(n), float64(sy) / float64(n)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func TestRenderIsOpaqueAndCentered(t *testing.T) {
	for _, size := range []int{180, 192, 512} {
		img := Render(size, FillAny)
		if img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Fatalf("size %d: bounds %v", size, img.Bounds())
		}
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
					t.Fatalf("size %d: pixel (%d,%d) alpha %d, want opaque", size, x, y, a)
				}
			}
		}
		cov, cx, cy := ink(img)
		if cov < 0.04 || cov > 0.40 {
			t.Fatalf("size %d: coverage %.3f", size, cov)
		}
		center := float64(size) / 2
		if d := math.Hypot(cx-center, cy-center); d > 0.06*float64(size) {
			t.Fatalf("size %d: centroid (%.1f,%.1f) off center by %.1f", size, cx, cy, d)
		}
	}
}

func TestMaskableStaysInSafeCircle(t *testing.T) {
	const size = 512
	img := Render(size, FillMaskable)
	c := float64(size) / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			l := 0.2126*float64(r>>8) + 0.7152*float64(g>>8) + 0.0722*float64(b>>8)
			if l < 100 {
				continue
			}
			if d := math.Hypot(float64(x)-c, float64(y)-c); d > 0.40*size {
				t.Fatalf("bright pixel (%d,%d) outside safe circle: d=%.1f", x, y, d)
			}
		}
	}
}

// TestFillScalesGlyph 保证 maskable 的图形确实比 any 小，否则安全区断言会失去意义。
func TestFillScalesGlyph(t *testing.T) {
	extent := func(fill float64) float64 {
		img := Render(256, fill)
		_, _, _ = ink(img)
		minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		br, bg, bb, _ := img.At(0, 0).RGBA()
		for y := 0; y < 256; y++ {
			for x := 0; x < 256; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if abs(int(r>>8)-int(br>>8))+abs(int(g>>8)-int(bg>>8))+abs(int(b>>8)-int(bb>>8)) > 30 {
					minX, maxX = math.Min(minX, float64(x)), math.Max(maxX, float64(x))
					minY, maxY = math.Min(minY, float64(y)), math.Max(maxY, float64(y))
				}
			}
		}
		return math.Max(maxX-minX, maxY-minY)
	}
	ratio := extent(FillMaskable) / extent(FillAny)
	if math.Abs(ratio-FillMaskable/FillAny) > 0.05 {
		t.Fatalf("maskable/any glyph extent ratio = %.3f, want %.3f", ratio, FillMaskable/FillAny)
	}
}

func TestEncodePNG(t *testing.T) {
	var buf bytes.Buffer
	if err := Encode(&buf, 192, FillAny); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 192 || b.Dy() != 192 {
		t.Fatalf("decoded %v", b)
	}
}

// TestRenderMacOS 保证 macOS 应用图标符合 Big Sur+ 规范：1024 画布、内容
// 824×824 居中、圆角外透明。
func TestRenderMacOS(t *testing.T) {
	const size = 1024
	img := RenderMacOS(size)
	if b := img.Bounds(); b.Dx() != size || b.Dy() != size {
		t.Fatalf("bounds %v", b)
	}
	// 圆角外透明：画布四角 + 内容方块四角（被圆角切掉）。
	for _, p := range [][2]int{
		{0, 0}, {size - 1, 0}, {0, size - 1}, {size - 1, size - 1},
		{100, 100}, {size - 101, 100}, {100, size - 101}, {size - 101, size - 101},
	} {
		if _, _, _, a := img.At(p[0], p[1]).RGBA(); a != 0 {
			t.Fatalf("pixel (%d,%d) alpha = %d, want transparent", p[0], p[1], a)
		}
	}
	// 中心与四条边中点不透明。
	for _, p := range [][2]int{
		{size / 2, size / 2}, {size / 2, 101}, {size / 2, size - 102},
		{101, size / 2}, {size - 102, size / 2},
	} {
		if _, _, _, a := img.At(p[0], p[1]).RGBA(); a != 0xffff {
			t.Fatalf("pixel (%d,%d) alpha = %d, want opaque", p[0], p[1], a)
		}
	}
	// 不透明区域包围盒 = 824×824（±2px）且居中。
	minX, minY, maxX, maxY := size, size, -1, -1
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if a >= 0x8000 {
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
				if y < minY {
					minY = y
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	w, h := maxX-minX+1, maxY-minY+1
	if w < 822 || w > 826 || h < 822 || h > 826 {
		t.Fatalf("content box %dx%d, want 824±2", w, h)
	}
	if abs(minX-(size-w)/2) > 1 || abs(minY-(size-h)/2) > 1 {
		t.Fatalf("content box (%d,%d)-(%d,%d) not centered", minX, minY, maxX, maxY)
	}
}

func TestRenderMacOSUsesSelectedWhiteCircleIcon(t *testing.T) {
	img := RenderMacOS(1024)
	for _, tc := range []struct {
		name string
		x, y int
		want color.RGBA
	}{
		{"white tile", 512, 150, color.RGBA{0xff, 0xff, 0xff, 0xff}},
		{"tile border", 512, 104, color.RGBA{0xd9, 0xdb, 0xde, 0xff}},
		{"ink circle", 512, 300, color.RGBA{0x11, 0x13, 0x16, 0xff}},
		{"inner ring", 250, 512, color.RGBA{0x27, 0x30, 0x2a, 0xff}},
		{"lime prompt", 661, 616, color.RGBA{0xb8, 0xf3, 0x4b, 0xff}},
	} {
		if got := img.RGBAAt(tc.x, tc.y); got != tc.want {
			t.Errorf("%s pixel (%d,%d) = %v, want %v", tc.name, tc.x, tc.y, got, tc.want)
		}
	}
}
