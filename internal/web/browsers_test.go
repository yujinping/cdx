package web

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscoverMacBrowsersFindsOnlyDefaultBrowser(t *testing.T) {
	plists := map[string]string{
		"/Applications/Google Chrome.app": `{"CFBundleIdentifier":"com.google.Chrome","CFBundleDisplayName":"Google Chrome","CFBundleIconFile":"app","CFBundleDocumentTypes":[{"LSItemContentTypes":["public.html"]}]}`,
		"/Applications/Safari.app":        `{"CFBundleIdentifier":"com.apple.Safari","CFBundleDisplayName":"Safari","CFBundleIconFile":"AppIcon","LSApplicationCategoryType":"public.app-category.productivity","CFBundleDocumentTypes":[{"CFBundleTypeExtensions":["html","htm"]}]}`,
	}
	mdfindCalls := 0
	var mdfindQuery string
	probe := browserProbe{
		Goos: "darwin",
		Home: t.TempDir(),
		Exists: func(path string) bool {
			for app := range plists {
				if path == filepath.Join(app, "Contents", "Info.plist") {
					return true
				}
			}
			return false
		},
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			joined := strings.Join(args, " ")
			switch name {
			case "mdfind":
				mdfindCalls++
				mdfindQuery = joined
				if strings.Contains(strings.ToLower(joined), "'com.google.chrome'") {
					return []byte("/Applications/Google Chrome.app\n"), nil
				}
				return nil, errors.New("unexpected mdfind query: " + joined)
			case "plutil":
				for app, raw := range plists {
					if strings.Contains(joined, filepath.Join(app, "Contents", "Info.plist")) {
						return []byte(raw), nil
					}
				}
			}
			return nil, errors.New("unexpected command " + name + " " + joined)
		},
	}

	entries := discoverMacBrowsers(context.Background(), probe, "com.google.chrome")
	if len(entries) != 1 {
		t.Fatalf("browsers = %#v, want only the default browser", entries)
	}
	chrome := entries[0]
	if chrome.Brand != "chrome" || !chrome.Default || !strings.HasSuffix(chrome.IconSource, "app.icns") {
		t.Fatalf("chrome entry = %#v", chrome)
	}
	if mdfindCalls != 1 {
		t.Fatalf("mdfind calls = %d, want 1", mdfindCalls)
	}
	lowerQuery := strings.ToLower(mdfindQuery)
	if strings.Contains(lowerQuery, "safari") || strings.Contains(lowerQuery, "||") || strings.Contains(lowerQuery, "kmditemcontenttypetree") {
		t.Fatalf("discovery must not enumerate other browsers: %q", mdfindQuery)
	}
}

func TestPlistHandlesHTMLExtensions(t *testing.T) {
	info := map[string]any{
		"CFBundleDocumentTypes": []any{
			map[string]any{"CFBundleTypeExtensions": []any{"html", "htm"}},
		},
	}
	if !plistHandlesHTML(info) {
		t.Fatal("CFBundleTypeExtensions html/htm should count as HTML support")
	}
}

func TestDiscoverLinuxBrowsersFindsOnlyDefaultBrowser(t *testing.T) {
	home := t.TempDir()
	appsDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	chromeIcon := filepath.Join(home, ".local", "share", "icons", "hicolor", "48x48", "apps", "google-chrome.png")
	if err := os.MkdirAll(filepath.Dir(chromeIcon), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chromeIcon, []byte("\x89PNG\r\n\x1a\n"+strings.Repeat("0", 64)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, "google-chrome.desktop"), []byte("Name=Google Chrome\nIcon=google-chrome\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, "firefox.desktop"), []byte("Name=Firefox\nIcon=firefox\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var commands []string
	probe := browserProbe{
		Goos: "linux",
		Home: home,
		Exists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			commands = append(commands, name)
			if name == "xdg-mime" {
				return []byte("google-chrome.desktop\n"), nil
			}
			return nil, errors.New("unexpected command " + name)
		},
	}

	entries := discoverLinuxBrowsers(context.Background(), probe)
	if len(entries) != 1 {
		t.Fatalf("browsers = %#v, want only the default browser", entries)
	}
	chrome := entries[0]
	if chrome.Brand != "chrome" || !chrome.Default || chrome.IconSource != chromeIcon {
		t.Fatalf("chrome entry = %#v", chrome)
	}
	if len(commands) != 1 || commands[0] != "xdg-mime" {
		t.Fatalf("commands = %#v, want only xdg-mime", commands)
	}
}

func TestDiscoverBrowsersCachesProcessProbe(t *testing.T) {
	resetBrowserCatalogCacheForTest()
	t.Cleanup(resetBrowserCatalogCacheForTest)

	calls := 0
	oldProbe := browserProbeFor
	browserProbeFor = func() browserProbe {
		return browserProbe{
			Goos: "darwin",
			Run: func(context.Context, string, ...string) ([]byte, error) {
				calls++
				return nil, errors.New("no default browser")
			},
			Exists: func(string) bool { return false },
		}
	}
	t.Cleanup(func() { browserProbeFor = oldProbe })

	for i := 0; i < 3; i++ {
		entries := discoverBrowsers()
		if len(entries) != 1 || entries[0].ID != "browser-default" {
			t.Fatalf("browsers = %#v", entries)
		}
	}
	if _, ok := findBrowser("browser-default"); !ok {
		t.Fatal("cached fallback browser was not found")
	}
	if calls != 1 {
		t.Fatalf("browser probe calls = %d, want 1", calls)
	}
}

func TestBuiltinBrowserIconsCoverBrandsAndGeneric(t *testing.T) {
	chrome, ok := builtinBrowserIcon("chrome")
	if !ok || !bytes.Contains(chrome, []byte("<svg")) {
		t.Fatalf("chrome builtin icon missing: ok=%v data=%q", ok, chrome)
	}
	for _, brand := range []string{"chromium", "safari", "edge", "firefox", "arc", "brave", "opera", "vivaldi"} {
		data, ok := builtinBrowserIcon(brand)
		if !ok || !bytes.Contains(data, []byte("<svg")) {
			t.Fatalf("builtin icon missing for %s", brand)
		}
	}
	generic, ok := builtinBrowserIcon("")
	if !ok || !bytes.Contains(generic, []byte("<svg")) {
		t.Fatalf("generic browser icon missing: ok=%v", ok)
	}
	if bytes.Equal(generic, chrome) {
		t.Fatal("generic browser icon must not reuse a brand icon")
	}
	unknown, ok := builtinBrowserIcon("unknown-browser")
	if !ok || !bytes.Equal(unknown, generic) {
		t.Fatal("unknown browser should use the generic browser icon")
	}
}

func TestAppIconFallsBackToBuiltinBrowserIcon(t *testing.T) {
	resetBrowserCatalogCacheForTest()
	t.Cleanup(resetBrowserCatalogCacheForTest)
	data, contentType, err := appIconFor("browser-default")
	if err != nil || contentType != "image/svg+xml" || !bytes.Contains(data, []byte("<svg")) {
		t.Fatalf("browser-default icon = %q, %q, %v", data, contentType, err)
	}

	home := t.TempDir()
	appsDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, "firefox.desktop"), []byte("Name=Firefox\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	probe := browserProbe{
		Goos: "linux",
		Home: home,
		Exists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "xdg-mime" {
				return []byte("firefox.desktop\n"), nil
			}
			return nil, errors.New("unexpected command " + name)
		},
	}
	oldProbe := browserProbeFor
	browserProbeFor = func() browserProbe { return probe }
	t.Cleanup(func() { browserProbeFor = oldProbe })

	entries := discoverBrowsers()
	if len(entries) != 1 || entries[0].Brand != "firefox" {
		t.Fatalf("entries = %#v", entries)
	}
	got, ct, err := appIconFor(entries[0].ID)
	want, _ := builtinBrowserIcon("firefox")
	if err != nil || ct != "image/svg+xml" || !bytes.Equal(got, want) {
		t.Fatalf("fallback icon = %q, %q, %v", got, ct, err)
	}
}
