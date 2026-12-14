package brandicon

import (
	"bytes"
	"image"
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
