package web

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yujinping/cdx/internal/kernel"
)

var (
	_ = time.Second
	_ = context.Background
)

func TestAppIconFallsBackToBuiltinBrowserIcon(t *testing.T) {
	kernel.ResetBrowserCatalogCacheForTest()
	t.Cleanup(kernel.ResetBrowserCatalogCacheForTest)
	data, contentType, err := kernel.AppIconFor("browser-default")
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
	probe := kernel.BrowserProbe{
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
	oldProbe := kernel.BrowserProbeFor
	kernel.BrowserProbeFor = func() kernel.BrowserProbe { return probe }
	t.Cleanup(func() { kernel.BrowserProbeFor = oldProbe })

	entries := kernel.DiscoverBrowsers()
	if len(entries) != 1 || entries[0].Brand != "firefox" {
		t.Fatalf("entries = %#v", entries)
	}
	got, ct, err := kernel.AppIconFor(entries[0].ID)
	want, _ := kernel.BuiltinBrowserIcon("firefox")
	if err != nil || ct != "image/svg+xml" || !bytes.Equal(got, want) {
		t.Fatalf("fallback icon = %q, %q, %v", got, ct, err)
	}
}
