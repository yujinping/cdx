package web

import (
	"encoding/json"
	"image"
	"image/png"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// appIcons 是 manifest 与 index.html 引用的全部图标资源，任何一张出问题都会
// 直接暴露给用户（iOS 主屏、Chrome 安装对话框、浏览器标签页）。
var appIcons = []struct {
	path string
	size int
	fill float64 // 图形最长边 / 边长，用于覆盖率与安全区断言
}{
	{"icon-192.png", 192, 0.60},
	{"icon-512.png", 512, 0.60},
	{"apple-touch-icon-180.png", 180, 0.60},
	{"icon-maskable-512.png", 512, 0.48},
}

func fetchIcon(t *testing.T, tsURL, name string) (image.Image, *http.Response) {
	t.Helper()
	res, err := http.Get(tsURL + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	img, err := png.Decode(res.Body)
	if err != nil {
		t.Fatalf("%s: png decode: %v", name, err)
	}
	return img, res
}

// iconInk 统计"与左上角背景色不同"的像素占画布的比例，以及这些像素的重心。
// 背景色、覆盖率与重心三条一起，能同时挡住"整张空白"和"内容画歪"（2026-12-14
// 的 icon-192.png 就是后者：覆盖率正常但重心横偏 40%）。
func iconInk(img image.Image) (coverage, cx, cy float64) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	r0, g0, b0, _ := img.At(b.Min.X, b.Min.Y).RGBA()
	br, bg, bb := int(r0>>8), int(g0>>8), int(b0>>8)
	var n, sx, sy int
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if absInt(int(r>>8)-br)+absInt(int(g>>8)-bg)+absInt(int(bl>>8)-bb) > 30 {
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

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func luma(r, g, b uint32) float64 {
	return 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(b)
}

func TestAppIcons(t *testing.T) {
	_, ts, _ := newServer(t)
	for _, ic := range appIcons {
		img, res := fetchIcon(t, ts.URL, ic.path)
		if res.StatusCode != 200 {
			t.Fatalf("%s: status %d", ic.path, res.StatusCode)
		}
		if ct := res.Header.Get("Content-Type"); ct != "image/png" {
			t.Fatalf("%s: content-type %q", ic.path, ct)
		}
		if b := img.Bounds(); b.Dx() != ic.size || b.Dy() != ic.size {
			t.Fatalf("%s: %dx%d, want %dx%d", ic.path, b.Dx(), b.Dy(), ic.size, ic.size)
		}
		// 满幅不透明：iOS 会把透明像素渲染成黑块，apple-touch-icon 尤其如此。
		for y := 0; y < ic.size; y++ {
			for x := 0; x < ic.size; x++ {
				if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
					t.Fatalf("%s: pixel (%d,%d) alpha = %d, want opaque", ic.path, x, y, a)
				}
			}
		}
		cov, cx, cy := iconInk(img)
		if cov < 0.04 || cov > 0.40 {
			t.Fatalf("%s: ink coverage %.3f out of [0.04, 0.40]", ic.path, cov)
		}
		center := float64(ic.size) / 2
		if d := math.Hypot(cx-center, cy-center); d > 0.06*float64(ic.size) {
			t.Fatalf("%s: ink centroid (%.1f,%.1f) off canvas center (%.1f,%.1f) by %.1fpx", ic.path, cx, cy, center, center, d)
		}
	}
}

func TestMaskableSafeZone(t *testing.T) {
	_, ts, _ := newServer(t)
	img, _ := fetchIcon(t, ts.URL, "icon-maskable-512.png")
	const size = 512
	cx, cy := float64(size)/2, float64(size)/2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if luma(r>>8, g>>8, b>>8) < 100 {
				continue
			}
			if d := math.Hypot(float64(x)-cx, float64(y)-cy); d > 0.40*size {
				t.Fatalf("bright pixel (%d,%d) outside maskable safe circle (d=%.1f > %.1f)", x, y, d, 0.40*size)
			}
		}
	}
	for _, p := range [][2]int{{2, 2}, {size - 3, 2}, {2, size - 3}, {size - 3, size - 3}} {
		r, g, b, _ := img.At(p[0], p[1]).RGBA()
		if luma(r>>8, g>>8, b>>8) > 60 {
			t.Fatalf("maskable corner (%d,%d) not background: luma %.0f", p[0], p[1], luma(r>>8, g>>8, b>>8))
		}
	}
}

// TestIndexIconLinks 保证 HTML / manifest 里写的图标引用都能真的取到，
// 且 PNG 尺寸与 manifest 声明一致 —— 引用写错正是这次"图标难看"的成因之一。
func TestIndexIconLinks(t *testing.T) {
	s, ts, _ := newServer(t)
	publicDir := filepath.Join("..", "..", "public")
	html, err := os.ReadFile(filepath.Join(publicDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	// favicon 是 SVG，只要取得到；apple-touch-icon 必须是 180x180 的 PNG。
	for _, rel := range []string{"icon", "apple-touch-icon"} {
		re := regexp.MustCompile(`rel="` + rel + `"\s+href="([^"]+)"`)
		m := re.FindSubmatch(html)
		if m == nil {
			t.Fatalf("index.html has no rel=%q link", rel)
		}
		href := strings.TrimPrefix(string(m[1]), "./")
		if rel == "icon" {
			res, err := http.Get(ts.URL + "/" + href)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				t.Fatalf("favicon %s: status %d", href, res.StatusCode)
			}
			continue
		}
		img, _ := fetchIcon(t, ts.URL, href)
		if b := img.Bounds(); b.Dx() != 180 || b.Dy() != 180 {
			t.Fatalf("apple-touch-icon %s is %dx%d, want 180x180", href, b.Dx(), b.Dy())
		}
	}

	res, err := http.Get(ts.URL + "/manifest.webmanifest")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var manifest struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	if err := json.NewDecoder(res.Body).Decode(&manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Icons) == 0 {
		t.Fatal("manifest has no icons")
	}
	_ = s
	for _, ic := range manifest.Icons {
		if ic.Type != "image/png" {
			t.Fatalf("%s: type %q", ic.Src, ic.Type)
		}
		name := strings.TrimPrefix(ic.Src, "./")
		f, err := os.Open(filepath.Join(publicDir, name))
		if err != nil {
			t.Fatalf("manifest icon %s: %v", ic.Src, err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("manifest icon %s: %v", ic.Src, err)
		}
		want, _, _ := strings.Cut(ic.Sizes, "x")
		n, err := strconv.Atoi(want)
		if err != nil {
			t.Fatalf("manifest icon %s: bad sizes %q", ic.Src, ic.Sizes)
		}
		if b := img.Bounds(); b.Dx() != n || b.Dy() != n {
			t.Fatalf("manifest icon %s declares %d but file is %dx%d", ic.Src, n, b.Dx(), b.Dy())
		}
	}
}
