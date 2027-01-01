// Package brandicon 光栅化 CDX 的应用图标：PWA 使用深色渐变底 + 蒜绿渐变粗
// `>_` 提示符；macOS 应用图标使用白底圆角方块 + 居中黑色圆章（下划线是命令
// 提示符光标）。
//
// 图标是纯静态产物，唯一真源就是本文件的几何与配色常量。改完常量后重新出图：
//
//	go run ./internal/brandicon/gen -out public
//
// 设计稿见 docs/superpowers/specs/2026-12-14-pwa-app-icon.md。
package brandicon

import (
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
)

// 各平台要求：iOS 会自己加圆角遮罩，Android maskable 只保证直径 80% 的圆内可见。
const (
	FillAny      = 0.60 // any / apple-touch：图形最长边占画布比例
	FillMaskable = 0.48 // maskable：留出 80% 安全圆
)

// macOS 应用图标（Big Sur 及以后）：1024 画布，内容方块 824 居中（四周留 100px），
// 圆角半径 185.4，圆角外透明。
const (
	macOSContent = 824.0 / 1024.0
	macOSRadius  = 185.4 / 1024.0
	macOSBorder  = 8.0 / 1024.0
	macOSCircle  = 286.0 / 1024.0
	macOSRing    = 262.0 / 1024.0
	macOSRingW   = 5.0 / 1024.0
)

var (
	bgTop = rgb{0x0e, 0x10, 0x13}
	bgBot = rgb{0x07, 0x08, 0x0a}
	fgTop = rgb{0xd2, 0xfc, 0x7c}
	fgBot = rgb{0x98, 0xe0, 0x34}

	macOSTile    = rgb{0xff, 0xff, 0xff}
	macOSOutline = rgb{0xd9, 0xdb, 0xde}
	macOSInk     = rgb{0x11, 0x13, 0x16}
	macOSRingInk = rgb{0x27, 0x30, 0x2a}
	macOSLime    = rgb{0xb8, 0xf3, 0x4b}
)

type rgb struct{ r, g, b float64 }

func (c rgb) lerp(o rgb, t float64) rgb {
	return rgb{
		c.r + (o.r-c.r)*t,
		c.g + (o.g-c.g)*t,
		c.b + (o.b-c.b)*t,
	}
}

// segment 是带圆头的线段，坐标归一化到 0..1 画布。
// 两条线段在尖括号顶点共享端点，并集自然形成圆角连接。
type segment struct{ x0, y0, x1, y1, halfW float64 }

var glyph = []segment{
	{0.205, 0.205, 0.595, 0.420, 0.061},  // `>` 上臂
	{0.595, 0.420, 0.205, 0.635, 0.061},  // `>` 下臂
	{0.410, 0.745, 0.700, 0.745, 0.0575}, // 光标 `_`
}

// macOSGlyph 是白底圆形图标的中心提示符，坐标按 1024 画布归一化。
var macOSGlyph = []segment{
	{390.0 / 1024, 356.0 / 1024, 572.0 / 1024, 486.0 / 1024, 46.0 / 1024},
	{572.0 / 1024, 486.0 / 1024, 390.0 / 1024, 616.0 / 1024, 46.0 / 1024},
	{598.0 / 1024, 616.0 / 1024, 724.0 / 1024, 616.0 / 1024, 46.0 / 1024},
}

// Render 画出 size×size 的图标：满幅不透明的底色 + 按 fill 缩放的图形 + 轻微辉光。
func Render(size int, fill float64) *image.RGBA {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, s := range glyph {
		for _, p := range [][2]float64{{s.x0, s.y0}, {s.x1, s.y1}} {
			minX, minY = math.Min(minX, p[0]-s.halfW), math.Min(minY, p[1]-s.halfW)
			maxX, maxY = math.Max(maxX, p[0]+s.halfW), math.Max(maxY, p[1]+s.halfW)
		}
	}
	scale := fill * float64(size) / math.Max(maxX-minX, maxY-minY)
	offX := float64(size)/2 - (minX+maxX)/2*scale
	offY := float64(size)/2 - (minY+maxY)/2*scale

	dev := make([]segment, len(glyph))
	for i, s := range glyph {
		dev[i] = segment{
			s.x0*scale + offX, s.y0*scale + offY,
			s.x1*scale + offX, s.y1*scale + offY,
			s.halfW * scale,
		}
	}

	// 覆盖率：用线段并集的符号距离场做 1px 平滑抗锯齿。
	cov := make([]float32, size*size)
	for y := 0; y < size; y++ {
		py := float64(y) + 0.5
		for x := 0; x < size; x++ {
			px := float64(x) + 0.5
			d := math.Inf(1)
			for _, s := range dev {
				d = math.Min(d, segDist(px, py, s)-s.halfW)
			}
			cov[y*size+x] = float32(clamp(0.5-d, 0, 1))
		}
	}
	glow := gaussianBlur(cov, size, size, 0.028*float64(size))

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	last := math.Max(1, float64(size-1))
	for y := 0; y < size; y++ {
		bc := bgTop.lerp(bgBot, float64(y)/last)
		fc := fgTop.lerp(fgBot, float64(y)/last)
		for x := 0; x < size; x++ {
			i := y*size + x
			// 辉光强度取覆盖率的平方：越贴着笔画越亮，外缘迅速衰减，
			// 避免在 512 尺寸下出现一圈明显的光晕。
			g := 0.30 * float64(glow[i]) * float64(glow[i])
			c := float64(cov[i])
			// 先叠辉光，再叠图形（都是画在底色上，alpha 恒为 255）。
			r := bc.r*(1-g) + fc.r*g
			gg := bc.g*(1-g) + fc.g*g
			b := bc.b*(1-g) + fc.b*g
			r = r*(1-c) + fc.r*c
			gg = gg*(1-c) + fc.g*c
			b = b*(1-c) + fc.b*c
			img.SetRGBA(x, y, color.RGBA{uint8(r + 0.5), uint8(gg + 0.5), uint8(b + 0.5), 0xff})
		}
	}
	return img
}

// Encode 直接把 Render 的结果写成 PNG（满幅不透明，不带透明圆角）。
func Encode(w io.Writer, size int, fill float64) error {
	return png.Encode(w, Render(size, fill))
}

// RenderMacOS 画 macOS 应用图标：size 画布上居中放一块 824/1024 的白色圆角
// 内容方块，圆角 185.4/1024，圆角外 alpha=0；中心是黑色圆章与青柠 `>_`。
func RenderMacOS(size int) *image.RGBA {
	content := int(math.Round(float64(size) * macOSContent))
	if content < 1 {
		content = 1
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	half := float64(content) / 2
	r := macOSRadius * float64(size)
	border := macOSBorder * float64(size)
	circleR := macOSCircle * float64(size)
	ringR := macOSRing * float64(size)
	ringW := macOSRingW * float64(size)
	glyphDev := make([]segment, len(macOSGlyph))
	for i, s := range macOSGlyph {
		glyphDev[i] = segment{
			s.x0 * float64(size), s.y0 * float64(size),
			s.x1 * float64(size), s.y1 * float64(size),
			s.halfW * float64(size),
		}
	}
	for y := 0; y < size; y++ {
		fy := float64(y) + 0.5
		py := fy - float64(size)/2
		for x := 0; x < size; x++ {
			fx := float64(x) + 0.5
			px := fx - float64(size)/2
			// 圆角方块的有符号距离场做 1px 抗锯齿；外部直接透明。
			tileDist := sdRoundRect(px, py, half, r)
			tileCov := clamp(0.5-tileDist, 0, 1)
			if tileCov <= 0 {
				continue
			}

			c := macOSTile
			borderCov := clamp(0.5+tileDist+border, 0, 1)
			c = c.lerp(macOSOutline, borderCov)

			dist := math.Hypot(px, py)
			circleCov := clamp(0.5-(dist-circleR), 0, 1)
			c = c.lerp(macOSInk, circleCov)

			ringCov := clamp(0.5-(math.Abs(dist-ringR)-ringW), 0, 1)
			c = c.lerp(macOSRingInk, ringCov)

			glyphDist := math.Inf(1)
			for _, s := range glyphDev {
				glyphDist = math.Min(glyphDist, segDist(fx, fy, s)-s.halfW)
			}
			glyphCov := clamp(0.5-glyphDist, 0, 1)
			c = c.lerp(macOSLime, glyphCov)

			// image.RGBA 是预乘 alpha：边缘像素的 RGB 也要按覆盖率预乘。
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(c.r*tileCov + 0.5),
				G: uint8(c.g*tileCov + 0.5),
				B: uint8(c.b*tileCov + 0.5),
				A: uint8(tileCov*255 + 0.5),
			})
		}
	}
	return img
}

// EncodeMacOS 把 RenderMacOS 的结果写成带透明圆角的 PNG。
func EncodeMacOS(w io.Writer, size int) error {
	return png.Encode(w, RenderMacOS(size))
}

// sdRoundRect 是圆角正方形的有符号距离场（内部为负），以方块中心为原点。
func sdRoundRect(px, py, half, r float64) float64 {
	qx := math.Abs(px) - half + r
	qy := math.Abs(py) - half + r
	ax := math.Max(qx, 0)
	ay := math.Max(qy, 0)
	return math.Hypot(ax, ay) + math.Min(math.Max(qx, qy), 0) - r
}

func segDist(px, py float64, s segment) float64 {
	dx, dy := s.x1-s.x0, s.y1-s.y0
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = clamp(((px-s.x0)*dx+(py-s.y0)*dy)/l2, 0, 1)
	}
	ex, ey := s.x0+t*dx-px, s.y0+t*dy-py
	return math.Hypot(ex, ey)
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(hi, math.Max(lo, v))
}

// gaussianBlur 用三次盒式模糊近似高斯（二项式近似），sigma 为高斯标准差。
func gaussianBlur(src []float32, w, h int, sigma float64) []float32 {
	if sigma <= 0 {
		return src
	}
	boxes := boxSizes(sigma, 3)
	a := append([]float32(nil), src...)
	b := make([]float32, len(src))
	for _, size := range boxes {
		r := size / 2
		boxH(a, b, w, h, r)
		boxV(b, a, w, h, r)
	}
	return a
}

// boxSizes 给出 n 个盒式模糊的宽度，使其三次叠加的标准差接近 sigma。
func boxSizes(sigma float64, n int) []int {
	ideal := math.Sqrt(12*sigma*sigma/float64(n) + 1)
	wl := int(math.Floor(ideal))
	if wl%2 == 0 {
		wl--
	}
	if wl < 1 {
		wl = 1
	}
	wu := wl + 2
	m := int(math.Round((12*sigma*sigma - float64(n*wl*wl) - float64(4*n*wl) - float64(3*n)) / float64(-4*wl-4)))
	sizes := make([]int, n)
	for i := range sizes {
		if i < m {
			sizes[i] = wl
		} else {
			sizes[i] = wu
		}
	}
	return sizes
}

func boxH(src, dst []float32, w, h, r int) {
	if r < 1 {
		copy(dst, src)
		return
	}
	inv := 1 / float32(2*r+1)
	for y := 0; y < h; y++ {
		row := y * w
		var sum float32
		for i := -r; i <= r; i++ {
			sum += src[row+edge(i, w)]
		}
		for x := 0; x < w; x++ {
			dst[row+x] = sum * inv
			sum += src[row+edge(x+r+1, w)] - src[row+edge(x-r, w)]
		}
	}
}

func boxV(src, dst []float32, w, h, r int) {
	if r < 1 {
		copy(dst, src)
		return
	}
	inv := 1 / float32(2*r+1)
	for x := 0; x < w; x++ {
		var sum float32
		for i := -r; i <= r; i++ {
			sum += src[edge(i, h)*w+x]
		}
		for y := 0; y < h; y++ {
			dst[y*w+x] = sum * inv
			sum += src[edge(y+r+1, h)*w+x] - src[edge(y-r, h)*w+x]
		}
	}
}

func edge(i, n int) int {
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}
