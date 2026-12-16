package web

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
	data []byte
	err  error
}

var (
	appIconMu    sync.Mutex
	appIconCache = map[string]appIconResult{}
)

func appIconFor(id string) ([]byte, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	sources, ok := appIconSources[id]
	if !ok {
		if strings.HasPrefix(id, "browser-") {
			entry, found := findBrowser(id)
			if !found || entry.IconSource == "" {
				return nil, os.ErrNotExist
			}
			sources = []string{entry.IconSource}
		} else {
			return nil, os.ErrNotExist
		}
	}
	appIconMu.Lock()
	defer appIconMu.Unlock()
	if hit, ok := appIconCache[id]; ok {
		return hit.data, hit.err
	}
	data, err := loadAppIcon(sources)
	appIconCache[id] = appIconResult{data: data, err: err}
	return data, err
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
