package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveMarkdownImagePath(t *testing.T) {
	roots := []string{"/work"}
	tests := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{"relative", "docs/image.webp", "/work/docs/docs/image.webp", true},
		{"relative from dir", "assets/image.webp", "/work/docs/assets/image.webp", true},
		{"parent inside root", "../image.png", "/work/image.png", true},
		{"absolute inside", "/work/docs/icon.svg", "/work/docs/icon.svg", true},
		{"absolute outside", "/etc/icon.svg", "", false},
		{"https", "https://example.com/a.png", "", false},
		{"protocol relative", "//example.com/a.png", "", false},
		{"data", "data:image/png;base64,AAAA", "", false},
		{"javascript", "javascript:alert(1)", "", false},
		{"query", "assets/image.png?x=1", "", false},
		{"fragment", "assets/image.png#x", "", false},
		{"non image", "assets/image.txt", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := resolveMarkdownImagePath("/work/docs/README.md", roots, tc.raw)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("resolve(%q) = %q, %v; want %q, %v", tc.raw, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestResolveMarkdownImageSource(t *testing.T) {
	roots := []string{"/work"}
	tests := []struct {
		name   string
		raw    string
		key    string
		remote bool
		ok     bool
	}{
		{"local", "assets/image.png", "/work/docs/assets/image.png", false, true},
		{"https with query", "https://cdn.example.com/a.png?token=abc#preview", "https://cdn.example.com/a.png?token=abc", true, true},
		{"http", "http://cdn.example.com/a.png", "http://cdn.example.com/a.png", true, true},
		{"protocol relative", "//cdn.example.com/a.png", "", false, false},
		{"userinfo", "https://user:pass@cdn.example.com/a.png", "", false, false},
		{"file", "file:///tmp/a.png", "", false, false},
		{"data", "data:image/png;base64,AAAA", "", false, false},
		{"javascript", "javascript:alert(1)", "", false, false},
		{"empty host", "https:///a.png", "", false, false},
		{"control", "https://cdn.example.com/a\n.png", "", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := resolveMarkdownImageSource("/work/docs/README.md", roots, tc.raw)
			if ok != tc.ok || got.Key != tc.key || got.Remote != tc.remote {
				t.Fatalf("resolve source %q = %+v, %v; want key=%q remote=%v ok=%v", tc.raw, got, ok, tc.key, tc.remote, tc.ok)
			}
		})
	}
}

func TestDecodeMarkdownImages(t *testing.T) {
	png, svg := tinyPNG(t), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="2" height="2"><rect width="2" height="2" fill="#ff0000"/></svg>`)
	for _, tc := range []struct {
		name string
		ext  string
		data []byte
	}{
		{"png", ".png", png},
		{"svg", ".svg", svg},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bitmap, err := decodeMarkdownImage(tc.data, tc.ext)
			if err != nil {
				t.Fatal(err)
			}
			if bitmap.Width <= 0 || bitmap.Height <= 0 || len(bitmap.Pix) == 0 || bitmap.ID == 0 {
				t.Fatalf("bitmap = %+v", bitmap)
			}
		})
	}
	if _, err := decodeMarkdownImage([]byte("not an image"), ".png"); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("bad image error = %v", err)
	}
}

func TestDecodeMarkdownReadmeAssets(t *testing.T) {
	for _, path := range []string{
		"../../docs/assets/readme/hero-workbench.webp",
		"../../docs/assets/readme/icons/chat.svg",
		"../../docs/assets/readme/architecture.svg",
	} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			bitmap, err := decodeMarkdownImage(data, filepath.Ext(path))
			if err != nil {
				t.Fatal(err)
			}
			if bitmap.Width <= 0 || bitmap.Height <= 0 || len(bitmap.Pix) == 0 {
				t.Fatalf("bitmap = %+v", bitmap)
			}
			painted := false
			for offset := 3; offset < len(bitmap.Pix); offset += 4 {
				if bitmap.Pix[offset] != 0 {
					painted = true
					break
				}
			}
			if !painted {
				t.Fatalf("asset decoded to an empty bitmap: %s", path)
			}
		})
	}
}

func TestDecodeMarkdownSVGRejectsActiveContent(t *testing.T) {
	for _, source := range []string{
		`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><foreignObject><body>bad</body></foreignObject></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><image href="https://example.com/a.png"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg"><rect fill="url(https://example.com/a.png)"/></svg>`,
	} {
		if _, err := decodeMarkdownImage([]byte(source), ".svg"); err == nil {
			t.Fatalf("active SVG decoded: %s", source)
		}
	}
}
