package kernel

import (
	"net/url"
	"path/filepath"
	"strings"
)

// MaxPreviewImage is the upper bound for images the client may preview.
const MaxPreviewImage = 20 << 20 // 20 MB

// ImageContentTypes must stay in sync with IMAGE_EXTS in public/app.js: any
// extension the file tree treats as an image has to be servable here, or the
// right pane shows "图片无法预览" on a 415.
var ImageContentTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".svg":  "image/svg+xml",
	".ico":  "image/x-icon",
	".bmp":  "image/bmp",
	".avif": "image/avif",
}

// ImageContentType returns the content type for an image file name.
func ImageContentType(name string) (string, bool) {
	ct, ok := ImageContentTypes[strings.ToLower(filepath.Ext(name))]
	return ct, ok
}

// ImagePath turns a file:// URI emitted by the app-server into a local path.
func ImagePath(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if u, err := url.Parse(s); err == nil && u.Scheme == "file" {
			s = u.Path
			if u.Host != "" && u.Host != "localhost" {
				s = "//" + u.Host + s
			}
			// Windows file URLs look like file:///C:/... after parsing.
			if len(s) > 2 && s[0] == '/' && s[2] == ':' {
				s = s[1:]
			}
		}
	}
	return s
}
