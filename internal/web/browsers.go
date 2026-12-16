package web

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
	"time"
)

type browserEntry struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Default     bool   `json:"defaultBrowser,omitempty"`
	BundleID    string `json:"-"`
	DesktopFile string `json:"-"`
	IconSource  string `json:"-"`
	Fallback    bool   `json:"-"`
}

type browserProbe struct {
	Goos   string
	Run    func(context.Context, string, ...string) ([]byte, error)
	Exists func(string) bool
	Home   string
}

var browserProbeFor = systemBrowserProbe
var browserLaunch = launchBrowserEntry

func browserID(key string) string {
	sum := sha256.Sum256([]byte("cdx-browser:" + key))
	return "browser-" + hex.EncodeToString(sum[:6])
}

func systemBrowserProbe() browserProbe {
	home, _ := os.UserHomeDir()
	return browserProbe{
		Goos: runtime.GOOS,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			return cmd.Output()
		},
		Exists: func(path string) bool { _, err := os.Stat(path); return err == nil },
		Home:   home,
	}
}

func discoverBrowsers() []browserEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	probe := browserProbeFor()
	var entries []browserEntry
	switch probe.Goos {
	case "darwin":
		entries = discoverMacBrowsers(ctx, probe)
	case "linux":
		entries = discoverLinuxBrowsers(ctx, probe)
	}
	return normalizeBrowsers(entries)
}

func normalizeBrowsers(entries []browserEntry) []browserEntry {
	seen := map[string]bool{}
	out := make([]browserEntry, 0, len(entries))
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
		out = []browserEntry{{ID: "browser-default", Label: "默认浏览器", Default: true, Fallback: true}}
	}
	return out
}

func discoverMacBrowsers(ctx context.Context, probe browserProbe) []browserEntry {
	defaultID := macDefaultBrowserID(ctx, probe)
	raw, _ := probe.Run(ctx, "mdfind", "kMDItemContentTypeTree == 'com.apple.application-bundle'")
	paths := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if defaultID != "" {
		if found, err := probe.Run(ctx, "mdfind", "kMDItemCFBundleIdentifier == '"+defaultID+"'"); err == nil {
			paths = append(strings.Fields(strings.TrimSpace(string(found))), paths...)
		}
	}
	if len(paths) > 120 {
		paths = paths[:120]
	}
	var out []browserEntry
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if !strings.HasSuffix(path, ".app") || !probe.Exists(filepath.Join(path, "Contents", "Info.plist")) {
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
		isDefault := bundle == defaultID
		category := strings.ToLower(strings.TrimSpace(str(info["LSApplicationCategoryType"])))
		if !isDefault && category != "public.app-category.browsers" {
			continue
		}
		label := strings.TrimSpace(str(info["CFBundleDisplayName"]))
		if label == "" {
			label = strings.TrimSpace(str(info["CFBundleName"]))
		}
		if label == "" {
			label = strings.TrimSuffix(filepath.Base(path), ".app")
		}
		iconName := strings.TrimSpace(str(info["CFBundleIconFile"]))
		if iconName != "" && !strings.HasSuffix(iconName, ".icns") {
			iconName += ".icns"
		}
		icon := ""
		if iconName != "" {
			icon = filepath.Join(path, "Contents", "Resources", iconName)
		}
		out = append(out, browserEntry{ID: browserID(bundle), Label: label, Default: isDefault, BundleID: bundle, IconSource: icon})
	}
	return out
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
	}
	return false
}

func macDefaultBrowserID(ctx context.Context, probe browserProbe) string {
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

func desktopNames(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, "\n") {
		for _, field := range strings.Fields(strings.ReplaceAll(line, ":", " ")) {
			if strings.HasSuffix(field, ".desktop") && !seen[field] {
				seen[field] = true
				out = append(out, field)
			}
		}
	}
	return out
}

func findDesktopFile(name string, home string) string {
	dirs := []string{filepath.Join(home, ".local", "share", "applications"), "/usr/local/share/applications", "/usr/share/applications"}
	for _, dir := range strings.Split(os.Getenv("XDG_DATA_DIRS"), ":") {
		if dir != "" {
			dirs = append(dirs, filepath.Join(dir, "applications"))
		}
	}
	for _, dir := range dirs {
		path := filepath.Join(dir, name)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			return path
		}
	}
	return ""
}

func desktopLabel(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "Name=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Name="))
		}
	}
	return strings.TrimSuffix(filepath.Base(path), ".desktop")
}

func discoverLinuxBrowsers(ctx context.Context, probe browserProbe) []browserEntry {
	defaultRaw, _ := probe.Run(ctx, "xdg-mime", "query", "default", "text/html")
	defaultName := strings.TrimSpace(string(defaultRaw))
	raw, _ := probe.Run(ctx, "gio", "mime", "text/html")
	names := desktopNames(string(raw))
	if defaultName != "" {
		names = append([]string{defaultName}, names...)
	}
	var out []browserEntry
	for _, name := range names {
		path := findDesktopFile(name, probe.Home)
		if path == "" {
			continue
		}
		out = append(out, browserEntry{ID: browserID(path), Label: desktopLabel(path), Default: name == defaultName, DesktopFile: path})
	}
	return out
}

func browserCatalogEntries() []OpenerInfo {
	browsers := discoverBrowsers()
	out := make([]OpenerInfo, 0, len(browsers))
	for _, b := range browsers {
		out = append(out, OpenerInfo{ID: b.ID, Label: b.Label, Available: true, Kind: "browser", DefaultBrowser: b.Default})
	}
	return out
}

func findBrowser(id string) (browserEntry, bool) {
	for _, b := range discoverBrowsers() {
		if b.ID == id {
			return b, true
		}
	}
	return browserEntry{}, false
}

func launchBrowserEntry(entry browserEntry, file string) (string, []string, error) {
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
