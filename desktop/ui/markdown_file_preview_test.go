package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	vapp "github.com/vivaui/viva/app"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

// The tests in this file exercise the Viva Markdown fallback used when the
// system WebView or md2x is unavailable. The WebView success path lives in
// mdpreview_test.go.
func TestMarkdownFallbackPreviewConvertsHTMLAndLoadsImageOnce(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	imageData := testImagePNG(t)
	var imageCalls atomic.Int32
	f.ImageFn = func(context.Context, string) ([]byte, error) {
		imageCalls.Add(1)
		return imageData, nil
	}
	content := `<table><tr>
<td><img src="docs/icon.png" alt="图标"><br><b>表格单元</b></td>
<td><img src="docs/icon.png" alt="重复图标"> 第二格</td>
</tr></table>
<img src="https://example.com/remote.png" alt="外链徽章">`
	baseFile := f.FileFn
	f.FileFn = func(ctx context.Context, cwd, path string) (api.FileViewResponse, error) {
		if path == "/work/README.md" {
			return api.FileViewResponse{OK: true, Path: path, Size: int64(len(content)), Text: content}, nil
		}
		return baseFile(ctx, cwd, path)
	}
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = "/work"
	m.S.Boot = &api.Bootstrap{OK: true, CWD: "/work"}
	m.S.Workspaces = []api.WorkspaceView{{Path: "/work", Exists: true}}
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), "/work/README.md"); err != nil {
		t.Fatal(err)
	}

	d := openDriverWithDelivery(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "README.md")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	var snapshot vapp.Snapshot
	for len(snapshot.Images) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("Markdown image did not load: images=%d calls=%d", len(snapshot.Images), imageCalls.Load())
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		snapshot = d.Snapshot()
		time.Sleep(5 * time.Millisecond)
	}

	if !hasTextContaining(snapshot, "表格单元") || !hasTextContaining(snapshot, "第二格") {
		t.Fatalf("HTML table cells were not rendered: %v", labelValues(snapshot))
	}
	if hasTextContaining(snapshot, "<table") || hasTextContaining(snapshot, "<img") {
		t.Fatalf("raw HTML leaked into the Markdown preview: %v", labelValues(snapshot))
	}
	if got := imageCalls.Load(); got != 1 {
		t.Fatalf("image backend calls = %d, want one for the repeated local image", got)
	}
	if !hasTextContaining(snapshot, "系统 WebView 不可用") {
		t.Fatalf("fallback preview does not say it is degraded: %v", labelValues(snapshot))
	}
}

func openDriverWithDelivery(t *testing.T, m *Model) *vapp.Driver {
	t.Helper()
	page := vui.NewPage(m.PageConfig())
	cfg := desktop.Configure(page, vapp.Config{
		Title: "CDX", Width: 1200, Height: 800, MinWidth: 640, MinHeight: 480, Delivery: m.D,
	})
	driver, err := vapp.NewDriver(cfg, nil)
	if err != nil {
		t.Fatalf("NewDriver: %v", err)
	}
	t.Cleanup(driver.Close)
	return driver
}

func TestMarkdownFallbackRemoteImageLoadsAsynchronously(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	d := openDriverWithDelivery(t, m)
	release := make(chan struct{})
	var calls atomic.Int32
	f.RemoteImageFn = func(ctx context.Context, rawURL string) (app.RemoteImage, error) {
		if rawURL != "https://cdn.example.com/logo.png?token=abc" {
			return app.RemoteImage{}, fmt.Errorf("unexpected URL %q", rawURL)
		}
		calls.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
			return app.RemoteImage{}, ctx.Err()
		}
		return app.RemoteImage{Data: testImagePNG(t), Ext: ".png"}, nil
	}
	m.B = f
	m.S.WorkDir = "/work"
	m.panel.mdPath = "/work/README.md"
	const rawURL = "https://cdn.example.com/logo.png?token=abc"
	if _, ok := m.markdownImage(rawURL); ok {
		t.Fatal("first remote image lookup unexpectedly blocked")
	}
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 1 {
		t.Fatalf("remote image calls = %d, want one background request", calls.Load())
	}
	if !m.panel.mdImages.isPending(rawURL) {
		t.Fatal("remote image is not pending while the backend request is blocked")
	}
	close(release)
	deadline = time.Now().Add(2 * time.Second)
	for {
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		if _, ok := m.markdownImage(rawURL); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("remote image did not decode and enter the cache")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() != 1 {
		t.Fatalf("remote image calls after cache hit = %d, want one", calls.Load())
	}
}

func TestDesktopReadmeFallbackPreviewLoadsAllLocalImages(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	readmePath := filepath.Join(root, "README.md")
	readme, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatal(err)
	}
	m, _ := newTestModel(t)
	f := rightPanelFake()
	var imageCalls atomic.Int32
	f.ImageFn = func(_ context.Context, path string) ([]byte, error) {
		imageCalls.Add(1)
		if _, err := filepath.Rel(root, path); err != nil {
			return nil, err
		}
		return os.ReadFile(path)
	}
	var remoteCalls atomic.Int32
	f.RemoteImageFn = func(_ context.Context, rawURL string) (app.RemoteImage, error) {
 		remoteCalls.Add(1)
 		if !strings.HasPrefix(rawURL, "https://img.shields.io/") {
 			return app.RemoteImage{}, fmt.Errorf("unexpected URL %q", rawURL)
 		}
 		return app.RemoteImage{Data: testImagePNG(t), Ext: ".png"}, nil
 	}
	f.FileFn = func(_ context.Context, _, path string) (api.FileViewResponse, error) {
		if path != readmePath {
			return api.FileViewResponse{}, fmt.Errorf("unexpected file %s", path)
		}
		return api.FileViewResponse{OK: true, Path: path, Size: int64(len(readme)), Text: string(readme)}, nil
	}
	m.S.Backend = f
	m.B = f
	m.S.WorkDir = root
	m.S.Boot = &api.Bootstrap{OK: true, CWD: root}
	m.S.Workspaces = []api.WorkspaceView{{Path: root, Exists: true}}
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), readmePath); err != nil {
		t.Fatal(err)
	}

	d := openDriverWithDelivery(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "README.md")
	deadline := time.Now().Add(10 * time.Second)
	for len(m.panel.mdImages.bitmaps) < 19 {
		if time.Now().After(deadline) {
			t.Fatalf("README images loaded=%d failed=%d pending=%d calls=%d remoteCalls=%d", len(m.panel.mdImages.bitmaps), len(m.panel.mdImages.failed), len(m.panel.mdImages.pending), imageCalls.Load(), remoteCalls.Load())
		}
		if err := d.Paint(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(m.panel.mdImages.failed) != 0 || len(m.panel.mdImages.pending) != 0 {
		t.Fatalf("README image state: loaded=%d failed=%v pending=%v", len(m.panel.mdImages.bitmaps), m.panel.mdImages.failed, m.panel.mdImages.pending)
	}
	if got := remoteCalls.Load(); got != 4 {
		t.Fatalf("README remote image calls = %d, want 4", got)
	}
	snapshot := d.Snapshot()
	if len(snapshot.Images) == 0 {
		t.Fatal("README preview did not paint any image")
	}
	if hasTextContaining(snapshot, "<table") || hasTextContaining(snapshot, "<img") {
		t.Fatalf("raw HTML leaked into the README preview: %v", labelValues(snapshot))
	}
}
