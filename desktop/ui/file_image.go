package ui

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
	"github.com/vivaui/viva/gfx"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/yujinping/cdx/desktop/app"
)

const (
	maxMarkdownImageBytes  = 20 << 20
	maxMarkdownImageSide   = 8192
	maxMarkdownImagePixels = 16_000_000
)

type markdownImageSource struct {
	Key       string
	LocalPath string
	Remote    bool
}

// resolveMarkdownImagePath turns an image reference in a Markdown file into a
// canonical absolute path inside one of the registered workspace roots. URLs,
// queries, fragments and non-image files are rejected before any backend call.
func resolveMarkdownImagePath(markdownPath string, roots []string, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || hasControlCharacter(raw) || strings.ContainsAny(raw, "?#") {
		return "", false
	}
	decoded, err := url.PathUnescape(raw)
	if err != nil || decoded == "" || hasControlCharacter(decoded) || strings.ContainsAny(decoded, "?#") {
		return "", false
	}
	if strings.HasPrefix(decoded, "//") {
		return "", false
	}
	parsed, err := url.Parse(decoded)
	if err != nil || parsed.Scheme != "" || parsed.Host != "" {
		return "", false
	}
	if !isMarkdownImageExtension(decoded) || markdownPath == "" {
		return "", false
	}

	target := decoded
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(markdownPath), target)
	}
	target = filepath.Clean(target)
	if !filepath.IsAbs(target) {
		return "", false
	}
	for _, root := range roots {
		if pathWithinRoot(target, root) {
			return target, true
		}
	}
	return "", false
}

func resolveMarkdownImageSource(markdownPath string, roots []string, raw string) (markdownImageSource, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || hasControlCharacter(raw) {
		return markdownImageSource{}, false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return markdownImageSource{}, false
	}
	if parsed.Scheme != "" {
		normalized, ok := normalizeRemoteMarkdownImageURL(trimmed)
		if !ok {
			return markdownImageSource{}, false
		}
		return markdownImageSource{Key: normalized, Remote: true}, true
	}
	if parsed.Host != "" {
		return markdownImageSource{}, false
	}
	path, ok := resolveMarkdownImagePath(markdownPath, roots, trimmed)
	if !ok {
		return markdownImageSource{}, false
	}
	return markdownImageSource{Key: path, LocalPath: path}, true
}

func normalizeRemoteMarkdownImageURL(raw string) (string, bool) {
	if raw == "" || raw != strings.TrimSpace(raw) || hasControlCharacter(raw) {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.Opaque != "" {
		return "", false
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	parsed.Fragment = ""
	return parsed.String(), true
}

func hasControlCharacter(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isMarkdownImageExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".ico", ".bmp", ".avif":
		return true
	default:
		return false
	}
}

func pathWithinRoot(path, root string) bool {
	if root == "" {
		return false
	}
	root = filepath.Clean(root)
	if !filepath.IsAbs(root) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// decodeMarkdownImage decodes the image formats used by README previews. The
// dimensions are checked before raster allocation so malformed files cannot
// make the desktop process allocate an unbounded bitmap.
func decodeMarkdownImage(data []byte, ext string) (gfx.Bitmap, error) {
	if len(data) == 0 {
		return gfx.Bitmap{}, fmt.Errorf("decode image: empty file")
	}
	if len(data) > maxMarkdownImageBytes {
		return gfx.Bitmap{}, fmt.Errorf("decode image: file exceeds %d bytes", maxMarkdownImageBytes)
	}
	ext = strings.ToLower(ext)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if !isMarkdownImageExtension("image" + ext) {
		return gfx.Bitmap{}, fmt.Errorf("decode image: unsupported extension %q", ext)
	}

	var img image.Image
	switch ext {
	case ".svg":
		decoded, err := decodeMarkdownSVG(data)
		if err != nil {
			return gfx.Bitmap{}, err
		}
		img = decoded
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		config, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return gfx.Bitmap{}, fmt.Errorf("decode image: %w", err)
		}
		if err := checkMarkdownImageDimensions(config.Width, config.Height); err != nil {
			return gfx.Bitmap{}, err
		}
		decoded, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			return gfx.Bitmap{}, fmt.Errorf("decode image: %w", err)
		}
		bounds := decoded.Bounds()
		if err := checkMarkdownImageDimensions(bounds.Dx(), bounds.Dy()); err != nil {
			return gfx.Bitmap{}, err
		}
		img = decoded
	default:
		return gfx.Bitmap{}, fmt.Errorf("decode image: unsupported extension %q", ext)
	}
	return bitmapFromImage(img), nil
}

func checkMarkdownImageDimensions(width, height int) error {
	if width <= 0 || height <= 0 {
		return fmt.Errorf("decode image: invalid dimensions %dx%d", width, height)
	}
	if width > maxMarkdownImageSide || height > maxMarkdownImageSide || int64(width)*int64(height) > maxMarkdownImagePixels {
		return fmt.Errorf("decode image: dimensions %dx%d exceed limits", width, height)
	}
	return nil
}

func decodeMarkdownSVG(data []byte) (img image.Image, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			img = nil
			err = fmt.Errorf("decode image: invalid SVG: %v", recovered)
		}
	}()
	if err := validateMarkdownSVG(data); err != nil {
		return nil, fmt.Errorf("decode image: unsafe SVG: %w", err)
	}
	icon, err := oksvg.ReadIconStream(bytes.NewReader(data), oksvg.IgnoreErrorMode)
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	width := int(math.Ceil(icon.ViewBox.W))
	height := int(math.Ceil(icon.ViewBox.H))
	if err := checkMarkdownImageDimensions(width, height); err != nil {
		return nil, err
	}
	raster := image.NewRGBA(image.Rect(0, 0, width, height))
	scanner := rasterx.NewScannerGV(width, height, raster, raster.Bounds())
	drawer := rasterx.NewDasher(width, height, scanner)
	icon.SetTarget(0, 0, float64(width), float64(height))
	icon.Draw(drawer, 1)
	return raster, nil
}

func validateMarkdownSVG(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	inStyle := false
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		switch value := token.(type) {
		case xml.Directive:
			return fmt.Errorf("XML directives are not allowed")
		case xml.ProcInst:
			if !strings.EqualFold(value.Target, "xml") {
				return fmt.Errorf("processing instruction %q is not allowed", value.Target)
			}
		case xml.StartElement:
			tag := strings.ToLower(value.Name.Local)
			switch tag {
			case "script", "foreignobject", "iframe", "object", "embed", "image", "feimage", "animate", "animatemotion", "animatetransform", "set":
				return fmt.Errorf("element <%s> is not allowed", tag)
			case "style":
				inStyle = true
			}
			for _, attribute := range value.Attr {
				name := strings.ToLower(attribute.Name.Local)
				if strings.HasPrefix(name, "on") || name == "src" || name == "base" {
					return fmt.Errorf("attribute %q is not allowed", attribute.Name.Local)
				}
				valueText := strings.TrimSpace(attribute.Value)
				if name == "href" && !strings.HasPrefix(valueText, "#") {
					return fmt.Errorf("external href is not allowed")
				}
				if strings.Contains(strings.ToLower(valueText), "url(") || name == "style" {
					if err := validateMarkdownSVGStyle(valueText); err != nil {
						return err
					}
				}
			}
		case xml.EndElement:
			if strings.EqualFold(value.Name.Local, "style") {
				inStyle = false
			}
		case xml.CharData:
			if inStyle {
				if err := validateMarkdownSVGStyle(string(value)); err != nil {
					return err
				}
			}
		}
	}
}

func validateMarkdownSVGStyle(style string) error {
	lower := strings.ToLower(style)
	if strings.Contains(style, `\`) || strings.Contains(lower, "@import") || strings.Contains(lower, "javascript:") ||
		strings.Contains(lower, "expression(") || strings.Contains(lower, "image-set(") {
		return fmt.Errorf("active SVG style is not allowed")
	}
	for offset := 0; offset < len(lower); {
		index := strings.Index(lower[offset:], "url")
		if index < 0 {
			return nil
		}
		position := offset + index + len("url")
		for position < len(style) && strings.ContainsRune(" \t\r\n", rune(style[position])) {
			position++
		}
		if position >= len(style) || style[position] != '(' {
			offset = offset + index + len("url")
			continue
		}
		position++
		for position < len(style) && strings.ContainsRune(" \t\r\n", rune(style[position])) {
			position++
		}
		rest := style[position:]
		value := ""
		if len(rest) > 0 && (rest[0] == '"' || rest[0] == '\'') {
			quote := rest[0]
			rest = rest[1:]
			end := strings.IndexByte(rest, quote)
			if end < 0 {
				return fmt.Errorf("malformed SVG url is not allowed")
			}
			value = strings.TrimSpace(rest[:end])
		} else if end := strings.IndexByte(rest, ')'); end >= 0 {
			value = strings.TrimSpace(rest[:end])
		} else {
			return fmt.Errorf("malformed SVG url is not allowed")
		}
		if !strings.HasPrefix(value, "#") {
			return fmt.Errorf("external SVG url is not allowed")
		}
		offset = position
	}
	return nil
}

// markdownImageCache owns decoded file-preview images. All access happens on
// the UI thread; backend goroutines report back through Model.post.
type markdownImageCache struct {
	bitmaps map[string]gfx.Bitmap
	failed  map[string]bool
	pending map[string]bool
}

func (c *markdownImageCache) get(path string) (gfx.Bitmap, bool) {
	bitmap, ok := c.bitmaps[path]
	return bitmap, ok
}

func (c *markdownImageCache) isPending(path string) bool {
	return c.pending[path]
}

func (c *markdownImageCache) isFailed(path string) bool {
	return c.failed[path]
}

func (c *markdownImageCache) start(path string) {
	if c.pending == nil {
		c.pending = map[string]bool{}
	}
	c.pending[path] = true
}

func (c *markdownImageCache) store(path string, bitmap gfx.Bitmap) {
	if c.bitmaps == nil {
		c.bitmaps = map[string]gfx.Bitmap{}
	}
	delete(c.pending, path)
	c.bitmaps[path] = bitmap
}

func (c *markdownImageCache) fail(path string) {
	if c.failed == nil {
		c.failed = map[string]bool{}
	}
	delete(c.pending, path)
	c.failed[path] = true
}

func (m *Model) resetMarkdownImages() {
	m.panel.mdImageGen++
	m.panel.mdImages = markdownImageCache{}
}

func (m *Model) markdownImageRoots() []string {
	if m.S == nil {
		return nil
	}
	roots := make([]string, 0, len(m.S.Workspaces)+3)
	if m.S.WorkDir != "" {
		roots = append(roots, m.S.WorkDir)
	}
	if m.S.Boot != nil && m.S.Boot.CWD != "" {
		roots = append(roots, m.S.Boot.CWD)
	}
	for _, workspace := range m.S.Workspaces {
		if workspace.Path != "" {
			roots = append(roots, workspace.Path)
		}
	}
	return roots
}

func (m *Model) markdownImage(destination string) (gfx.Bitmap, bool) {
	source, ok := resolveMarkdownImageSource(m.panel.mdPath, m.markdownImageRoots(), destination)
	if !ok {
		return gfx.Bitmap{}, false
	}
	cache := &m.panel.mdImages
	if bitmap, ok := cache.get(source.Key); ok {
		return bitmap, true
	}
	if cache.isPending(source.Key) || cache.isFailed(source.Key) {
		return gfx.Bitmap{}, false
	}
	cache.start(source.Key)
	if m.B == nil {
		cache.fail(source.Key)
		return gfx.Bitmap{}, false
	}
	filePath := m.panel.mdPath
	generation := m.panel.mdImageGen
	ctx := m.Context()
	go func() {
		data, ext, err := []byte(nil), "", error(nil)
		if source.Remote {
			var remote app.RemoteImage
			remote, err = m.B.RemoteImage(ctx, source.Key)
			data, ext = remote.Data, remote.Ext
		} else {
			data, err = m.B.Image(ctx, source.LocalPath)
			ext = filepath.Ext(source.LocalPath)
		}
		var bitmap gfx.Bitmap
		if err == nil {
			bitmap, err = decodeMarkdownImage(data, ext)
		}
		m.post(ctx, func() {
			if m.panel.mdImageGen != generation || m.panel.mdPath != filePath {
				return
			}
			if err != nil {
				m.panel.mdImages.fail(source.Key)
				return
			}
			m.panel.mdImages.store(source.Key, bitmap)
			m.panel.md.Relayout()
		})
	}()
	return gfx.Bitmap{}, false
}
