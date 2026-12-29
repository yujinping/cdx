package kernel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type BrowserEntry struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Default     bool   `json:"defaultBrowser,omitempty"`
	BundleID    string `json:"-"`
	DesktopFile string `json:"-"`
	IconSource  string `json:"-"`
	Brand       string `json:"-"`
	Fallback    bool   `json:"-"`
}

var knownMacBrowserBrands = map[string]string{
	"com.apple.safari":                    "safari",
	"com.google.chrome":                   "chrome",
	"com.google.chrome.beta":              "chrome",
	"com.google.chrome.dev":               "chrome",
	"com.google.chrome.canary":            "chrome",
	"org.chromium.chromium":               "chromium",
	"com.microsoft.edgemac":               "edge",
	"com.microsoft.edgemac.beta":          "edge",
	"com.microsoft.edgemac.dev":           "edge",
	"com.microsoft.edgemac.canary":        "edge",
	"org.mozilla.firefox":                 "firefox",
	"org.mozilla.firefoxdeveloperedition": "firefox",
	"company.thebrowser.browser":          "arc",
	"com.brave.browser":                   "brave",
	"com.operasoftware.opera":             "opera",
	"com.vivaldi.vivaldi":                 "vivaldi",
}

type BrowserProbe struct {
	Goos   string
	Run    func(context.Context, string, ...string) ([]byte, error)
	Exists func(string) bool
	Home   string
}

var BrowserProbeFor = systemBrowserProbe
var BrowserLaunch = launchBrowserEntry

var (
	browserCatalogMu     sync.Mutex
	browserCatalogLoaded bool
	browserCatalog       []BrowserEntry
)

func browserID(key string) string {
	sum := sha256.Sum256([]byte("cdx-browser:" + key))
	return "browser-" + hex.EncodeToString(sum[:6])
}

func systemBrowserProbe() BrowserProbe {
	home, _ := os.UserHomeDir()
	return BrowserProbe{
		Goos: runtime.GOOS,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			return cmd.Output()
		},
		Exists: func(path string) bool { _, err := os.Stat(path); return err == nil },
		Home:   home,
	}
}

func DiscoverBrowsers() []BrowserEntry {
	browserCatalogMu.Lock()
	defer browserCatalogMu.Unlock()
	if !browserCatalogLoaded {
		browserCatalog = discoverBrowsersUncached()
		browserCatalogLoaded = true
	}
	return append([]BrowserEntry(nil), browserCatalog...)
}

func discoverBrowsersUncached() []BrowserEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	probe := BrowserProbeFor()
	var entries []BrowserEntry
	switch probe.Goos {
	case "darwin":
		entries = discoverMacBrowsers(ctx, probe, macDefaultBrowserID(ctx, probe))
	case "linux":
		entries = discoverLinuxBrowsers(ctx, probe)
	}
	return NormalizeBrowsers(entries)
}

func WarmBrowserCatalog() {
	DiscoverBrowsers()
}

func ResetBrowserCatalogCacheForTest() {
	browserCatalogMu.Lock()
	browserCatalogLoaded = false
	browserCatalog = nil
	browserCatalogMu.Unlock()
}

func NormalizeBrowsers(entries []BrowserEntry) []BrowserEntry {
	seen := map[string]bool{}
	out := make([]BrowserEntry, 0, len(entries))
	for _, e := range entries {
		if e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Default != out[j].Default {
			return out[i].Default
		}
		return strings.ToLower(out[i].Label) < strings.ToLower(out[j].Label)
	})
	if len(out) == 0 {
		out = []BrowserEntry{{ID: "browser-default", Label: "默认浏览器", Default: true, Fallback: true}}
	}
	return out
}

func discoverMacBrowsers(ctx context.Context, probe BrowserProbe, defaultID string) []BrowserEntry {
	if defaultID == "" {
		return nil
	}
	var paths []string
	seenPath := map[string]bool{}
	addPaths := func(raw []byte) {
		for _, line := range strings.Split(string(raw), "\n") {
			p := strings.TrimSpace(line)
			if p == "" || !strings.HasSuffix(p, ".app") || seenPath[p] {
				continue
			}
			seenPath[p] = true
			paths = append(paths, p)
		}
	}
	if found, err := probe.Run(ctx, "mdfind", "kMDItemCFBundleIdentifier == '"+defaultID+"'c"); err == nil {
		addPaths(found)
	}
	var out []BrowserEntry
	for _, path := range paths {
		if !probe.Exists(filepath.Join(path, "Contents", "Info.plist")) {
			continue
		}
		infoRaw, err := probe.Run(ctx, "plutil", "-convert", "json", "-o", "-", filepath.Join(path, "Contents", "Info.plist"))
		if err != nil {
			continue
		}
		var info map[string]any
		if json.Unmarshal(infoRaw, &info) != nil || !plistHandlesHTML(info) {
			continue
		}
		bundle := strings.TrimSpace(str(info["CFBundleIdentifier"]))
		if bundle == "" {
			continue
		}
		isDefault := defaultID != "" && strings.EqualFold(bundle, defaultID)
		brand := knownMacBrowserBrands[strings.ToLower(bundle)]
		if !isDefault {
			continue
		}
		label := strings.TrimSpace(str(info["CFBundleDisplayName"]))
		if label == "" {
			label = strings.TrimSpace(str(info["CFBundleName"]))
		}
		if label == "" {
			label = strings.TrimSuffix(filepath.Base(path), ".app")
		}
		if brand == "" {
			brand = browserBrandFor(bundle, "", label)
		}
		iconName := strings.TrimSpace(str(info["CFBundleIconFile"]))
		if iconName != "" && !strings.HasSuffix(iconName, ".icns") {
			iconName += ".icns"
		}
		icon := ""
		if iconName != "" {
			icon = filepath.Join(path, "Contents", "Resources", iconName)
		}
		out = append(out, BrowserEntry{ID: browserID(bundle), Label: label, Default: isDefault, BundleID: bundle, IconSource: icon, Brand: brand})
	}
	return out
}

func browserBrandFor(bundleID, desktopFile, label string) string {
	if brand, ok := knownMacBrowserBrands[strings.ToLower(strings.TrimSpace(bundleID))]; ok {
		return brand
	}
	if desktopFile != "" {
		name := strings.ToLower(strings.TrimSuffix(filepath.Base(desktopFile), ".desktop"))
		switch {
		case strings.Contains(name, "chromium"):
			return "chromium"
		case strings.Contains(name, "chrome"):
			return "chrome"
		case strings.Contains(name, "safari"):
			return "safari"
		case strings.Contains(name, "edge"):
			return "edge"
		case strings.Contains(name, "firefox"):
			return "firefox"
		case strings.Contains(name, "brave"):
			return "brave"
		case strings.Contains(name, "vivaldi"):
			return "vivaldi"
		case strings.Contains(name, "opera"):
			return "opera"
		case name == "arc":
			return "arc"
		}
	}
	lower := strings.ToLower(label)
	switch {
	case strings.Contains(lower, "chromium"):
		return "chromium"
	case strings.Contains(lower, "chrome"):
		return "chrome"
	case strings.Contains(lower, "safari"):
		return "safari"
	case strings.Contains(lower, "edge"):
		return "edge"
	case strings.Contains(lower, "firefox"):
		return "firefox"
	case strings.Contains(lower, "brave"):
		return "brave"
	case strings.Contains(lower, "vivaldi"):
		return "vivaldi"
	case strings.Contains(lower, "opera"):
		return "opera"
	case strings.HasPrefix(lower, "arc"):
		return "arc"
	}
	return ""
}

func plistHandlesHTML(info map[string]any) bool {
	types, _ := info["CFBundleDocumentTypes"].([]any)
	for _, raw := range types {
		entry, _ := raw.(map[string]any)
		items, _ := entry["LSItemContentTypes"].([]any)
		for _, item := range items {
			value := strings.ToLower(str(item))
			if value == "public.html" || value == "public.xhtml" || value == "com.apple.html" {
				return true
			}
		}
		exts, _ := entry["CFBundleTypeExtensions"].([]any)
		for _, item := range exts {
			value := strings.ToLower(strings.TrimPrefix(str(item), "."))
			if value == "html" || value == "htm" || value == "xhtml" {
				return true
			}
		}
	}
	return false
}

func macDefaultBrowserID(ctx context.Context, probe BrowserProbe) string {
	plist, err := probe.Run(ctx, "defaults", "export", "com.apple.LaunchServices/com.apple.launchservices.secure", "-")
	if err != nil || len(plist) == 0 {
		return ""
	}
	cmd := exec.CommandContext(ctx, "plutil", "-convert", "json", "-o", "-", "--", "-")
	cmd.Stdin = bytes.NewReader(plist)
	raw, err := cmd.Output()
	if err != nil {
		return ""
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return ""
	}
	handlers, _ := root["LSHandlers"].([]any)
	for _, item := range handlers {
		h, _ := item.(map[string]any)
		if strings.EqualFold(str(h["LSHandlerContentType"]), "public.html") || strings.EqualFold(str(h["LSHandlerURLScheme"]), "http") {
			if id := strings.TrimSpace(str(h["LSHandlerRoleAll"])); id != "" {
				return id
			}
		}
	}
	return ""
}

func findDesktopFile(name, home string, exists func(string) bool) string {
	dirs := []string{filepath.Join(home, ".local", "share", "applications"), "/usr/local/share/applications", "/usr/share/applications"}
	for _, dir := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if dir != "" {
			dirs = append(dirs, filepath.Join(dir, "applications"))
		}
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		if exists(path) {
			return path
		}
	}
	return ""
}

func desktopEntry(path string) (label, icon string) {
	data, err := os.ReadFile(path)
	if err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if label == "" && strings.HasPrefix(line, "Name=") {
				label = strings.TrimSpace(strings.TrimPrefix(line, "Name="))
			}
			if icon == "" && strings.HasPrefix(line, "Icon=") {
				icon = strings.TrimSpace(strings.TrimPrefix(line, "Icon="))
			}
		}
	}
	if label == "" {
		label = strings.TrimSuffix(filepath.Base(path), ".desktop")
	}
	return label, icon
}

func findLinuxIconFile(icon, home string, exists func(string) bool) string {
	icon = strings.TrimSpace(icon)
	if icon == "" {
		return ""
	}
	if filepath.IsAbs(icon) {
		if exists(icon) {
			return icon
		}
		return ""
	}
	name := filepath.Base(icon)
	ext := strings.ToLower(filepath.Ext(name))
	stem := strings.TrimSuffix(name, ext)
	exts := []string{".png", ".svg", ".webp"}
	if ext == ".png" || ext == ".svg" || ext == ".webp" {
		exts = []string{ext, ".png", ".svg", ".webp"}
	}
	roots := []string{
		filepath.Join(home, ".local", "share", "icons"),
		filepath.Join(home, ".icons"),
		"/usr/local/share/icons",
		"/usr/share/icons",
	}
	for _, dir := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if dir != "" {
			roots = append(roots, filepath.Join(dir, "icons"))
		}
	}
	var dirs []string
	for _, root := range roots {
		for _, size := range []string{"48x48", "64x64", "128x128", "256x256", "scalable"} {
			dirs = append(dirs, filepath.Join(root, "hicolor", size, "apps"))
		}
	}
	dirs = append(dirs,
		filepath.Join(home, ".local", "share", "pixmaps"),
		"/usr/local/share/pixmaps",
		"/usr/share/pixmaps",
	)
	for _, dir := range dirs {
		for _, e := range exts {
			p := filepath.Join(dir, stem+e)
			if exists(p) {
				return p
			}
		}
	}
	return ""
}

func discoverLinuxBrowsers(ctx context.Context, probe BrowserProbe) []BrowserEntry {
	defaultRaw, _ := probe.Run(ctx, "xdg-mime", "query", "default", "text/html")
	defaultName := strings.TrimSpace(string(defaultRaw))
	if defaultName == "" {
		return nil
	}
	path := findDesktopFile(defaultName, probe.Home, probe.Exists)
	if path == "" {
		return nil
	}
	label, icon := desktopEntry(path)
	iconSource := ""
	if icon != "" {
		iconSource = findLinuxIconFile(icon, probe.Home, probe.Exists)
	}
	brand := browserBrandFor("", path, label)
	return []BrowserEntry{{ID: browserID(path), Label: label, Default: true, DesktopFile: path, IconSource: iconSource, Brand: brand}}
}

func browserCatalogEntries() []OpenerInfo {
	browsers := DiscoverBrowsers()
	out := make([]OpenerInfo, 0, len(browsers))
	for _, b := range browsers {
		out = append(out, OpenerInfo{ID: b.ID, Label: b.Label, Available: true, Kind: "browser", DefaultBrowser: b.Default})
	}
	return out
}

func FindBrowser(id string) (BrowserEntry, bool) {
	for _, b := range DiscoverBrowsers() {
		if b.ID == id {
			return b, true
		}
	}
	return BrowserEntry{}, false
}

func launchBrowserEntry(entry BrowserEntry, file string) (string, []string, error) {
	if entry.Fallback {
		if runtime.GOOS == "linux" {
			return "xdg-open", []string{file}, nil
		}
		return "open", []string{file}, nil
	}
	if entry.BundleID != "" {
		return "open", []string{"-b", entry.BundleID, file}, nil
	}
	if entry.DesktopFile != "" {
		return "gio", []string{"launch", entry.DesktopFile, file}, nil
	}
	return "", nil, errors.New("浏览器没有可用启动方式")
}
