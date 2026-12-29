package kernel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Real macOS app icons, extracted from the installed bundles. Hand-drawn
// look-alikes of product logos look cheap and mislead; these are the actual
// assets the system uses in Finder, Dock and Open With menus.
var appIconSources = map[string][]string{
	"finder": {
		"/System/Library/CoreServices/Finder.app/Contents/Resources/Finder.icns",
	},
	"zed": {
		"/Applications/Zed.app/Contents/Resources/Zed.icns",
	},
	"code": {
		"/Applications/Visual Studio Code.app/Contents/Resources/Code.icns",
	},
	"cursor": {
		"/Applications/Cursor.app/Contents/Resources/Cursor.icns",
	},
	"default": {
		"/System/Library/CoreServices/CoreTypes.bundle/Contents/Resources/GenericApplicationIcon.icns",
	},
}

type appIconResult struct {
	data        []byte
	contentType string
	err         error
}

var (
	appIconMu    sync.Mutex
	appIconCache = map[string]appIconResult{}
)

// AppIconFor returns the PNG bytes and content type of an app icon.
func AppIconFor(id string) ([]byte, string, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	appIconMu.Lock()
	defer appIconMu.Unlock()
	if hit, ok := appIconCache[id]; ok {
		return hit.data, hit.contentType, hit.err
	}
	data, contentType, err := loadAppIconFor(id)
	appIconCache[id] = appIconResult{data: data, contentType: contentType, err: err}
	return data, contentType, err
}

func loadAppIconFor(id string) ([]byte, string, error) {
	if sources, ok := appIconSources[id]; ok {
		data, err := loadAppIcon(sources)
		if err != nil {
			return nil, "", err
		}
		return data, "image/png", nil
	}
	if !strings.HasPrefix(id, "browser-") {
		return nil, "", os.ErrNotExist
	}
	if id == "browser-default" {
		return builtinBrowserIconResult("")
	}
	entry, found := FindBrowser(id)
	if found && entry.IconSource != "" {
		if strings.EqualFold(filepath.Ext(entry.IconSource), ".icns") {
			if data, err := loadAppIcon([]string{entry.IconSource}); err == nil {
				return data, "image/png", nil
			}
		} else if data, contentType, err := loadIconFile(entry.IconSource); err == nil {
			return data, contentType, nil
		}
	}
	brand := ""
	if found {
		brand = entry.Brand
	}
	return builtinBrowserIconResult(brand)
}

func builtinBrowserIconResult(brand string) ([]byte, string, error) {
	data, ok := BuiltinBrowserIcon(brand)
	if !ok {
		return nil, "", os.ErrNotExist
	}
	return data, "image/svg+xml", nil
}

func loadIconFile(source string) ([]byte, string, error) {
	data, err := os.ReadFile(source)
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > 1<<20 {
		return nil, "", errors.New("unexpected icon size")
	}
	switch strings.ToLower(filepath.Ext(source)) {
	case ".svg":
		return data, "image/svg+xml", nil
	case ".webp":
		return data, "image/webp", nil
	case ".png":
		return data, "image/png", nil
	}
	contentType := sniffImageType(data)
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", errors.New("unsupported icon type")
	}
	return data, contentType, nil
}

func loadAppIcon(sources []string) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("app icons are only available on macOS")
	}
	if _, err := exec.LookPath("sips"); err != nil {
		return nil, errors.New("sips is not available")
	}
	home, _ := os.UserHomeDir()
	candidates := append([]string{}, sources...)
	for _, src := range sources {
		if strings.HasPrefix(src, "/Applications/") && home != "" {
			candidates = append(candidates, filepath.Join(home, src))
		}
	}
	var src string
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			src = c
			break
		}
	}
	if src == "" {
		return nil, os.ErrNotExist
	}
	dir, err := os.MkdirTemp("", "cdx-appicon-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "icon.png")
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sips", "-s", "format", "png", "-Z", "64", "--out", out, src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sips: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if len(data) < 64 || len(data) > 1<<20 {
		return nil, errors.New("unexpected icon size")
	}
	return data, nil
}

// sniffImageType mirrors net/http.DetectContentType for the image signatures
// icons can have (the kernel package must not import net/http).
func sniffImageType(data []byte) string {
	switch {
	case len(data) >= 8 && bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "image/jpeg"
	case len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a"):
		return "image/gif"
	case len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return "image/webp"
	case len(data) >= 2 && data[0] == 'B' && data[1] == 'M':
		return "image/bmp"
	case len(data) >= 4 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0:
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}
