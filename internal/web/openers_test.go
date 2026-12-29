package web

import (
	"context"
	"errors"
	"github.com/yujinping/cdx/internal/kernel"
	"net/http"
	"path/filepath"
	"testing"
)

func TestBootstrapAndPreferenceWritesReuseWarmCapabilities(t *testing.T) {
	_, ts, _ := newServer(t)
	kernel.ResetBrowserCatalogCacheForTest()
	t.Cleanup(kernel.ResetBrowserCatalogCacheForTest)
	kernel.ResetLocalCapabilitiesForTest()
	t.Cleanup(kernel.ResetLocalCapabilitiesForTest)

	browserCalls := 0
	oldProbe := kernel.BrowserProbeFor
	kernel.BrowserProbeFor = func() kernel.BrowserProbe {
		return kernel.BrowserProbe{
			Goos: "darwin",
			Run: func(context.Context, string, ...string) ([]byte, error) {
				browserCalls++
				return nil, errors.New("no default browser")
			},
			Exists: func(string) bool { return false },
		}
	}
	t.Cleanup(func() { kernel.BrowserProbeFor = oldProbe })

	lookCalls := map[string]int{}
	oldLookPath := kernel.LookPath
	kernel.LookPath = func(name string) (string, error) {
		lookCalls[name]++
		if name == "code" {
			return "/fake/code", nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { kernel.LookPath = oldLookPath })
	t.Setenv("CODEX_WEB_EDITOR", "")

	warmProcessCapabilities()
	warmedBrowserCalls := browserCalls
	warmedLookCalls := map[string]int{}
	for name, count := range lookCalls {
		warmedLookCalls[name] = count
	}

	for i := 0; i < 2; i++ {
		res := request(t, ts, "GET", "/api/bootstrap", nil, nil)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("bootstrap status = %d", res.StatusCode)
		}
		res = request(t, ts, "POST", "/api/openers/default", map[string]any{"kind": "files", "id": "code"}, nil)
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("save opener status = %d", res.StatusCode)
		}
	}
	if browserCalls != warmedBrowserCalls {
		t.Fatalf("browser probes after warmup = %d, want %d", browserCalls, warmedBrowserCalls)
	}
	for name, count := range lookCalls {
		if count != warmedLookCalls[name] {
			t.Fatalf("LookPath(%s) after warmup = %d, want %d", name, count, warmedLookCalls[name])
		}
	}
}

func TestDetectEditorAndAvailableOpenersShareCachedProbe(t *testing.T) {
	kernel.ResetBrowserCatalogCacheForTest()
	t.Cleanup(kernel.ResetBrowserCatalogCacheForTest)
	kernel.ResetLocalCapabilitiesForTest()
	t.Cleanup(kernel.ResetLocalCapabilitiesForTest)

	oldLookPath := kernel.LookPath
	calls := map[string]int{}
	kernel.LookPath = func(name string) (string, error) {
		calls[name]++
		if name == "code" {
			return "/fake/code", nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { kernel.LookPath = oldLookPath })

	oldProbe := kernel.BrowserProbeFor
	kernel.BrowserProbeFor = func() kernel.BrowserProbe { return kernel.BrowserProbe{Goos: "plan9"} }
	t.Cleanup(func() { kernel.BrowserProbeFor = oldProbe })
	t.Setenv("CODEX_WEB_EDITOR", "")

	if got := kernel.DetectEditor(); got != "code" {
		t.Fatalf("kernel.DetectEditor = %q, want code", got)
	}
	for i := 0; i < 3; i++ {
		if got := kernel.DetectEditor(); got != "code" {
			t.Fatalf("cached kernel.DetectEditor = %q", got)
		}
		if got := kernel.DefaultOpener(); got != "code" {
			t.Fatalf("kernel.DefaultOpener = %q", got)
		}
		openers := kernel.AvailableOpeners()
		found := false
		for _, opener := range openers {
			if opener.ID == "code" {
				found = opener.Available
			}
		}
		if !found {
			t.Fatal("code should be available")
		}
	}
	for _, name := range []string{"zed", "code", "cursor"} {
		if calls[name] != 1 {
			t.Fatalf("LookPath(%s) calls = %d, want 1", name, calls[name])
		}
	}
}

func TestEditorCapabilityCachesMiss(t *testing.T) {
	kernel.ResetLocalCapabilitiesForTest()
	t.Cleanup(kernel.ResetLocalCapabilitiesForTest)
	oldLookPath := kernel.LookPath
	calls := map[string]int{}
	kernel.LookPath = func(name string) (string, error) {
		calls[name]++
		return "", errors.New("not found")
	}
	t.Cleanup(func() { kernel.LookPath = oldLookPath })
	t.Setenv("CODEX_WEB_EDITOR", "")

	for i := 0; i < 3; i++ {
		if got := kernel.DetectEditor(); got != "" {
			t.Fatalf("kernel.DetectEditor = %q", got)
		}
	}
	for _, name := range []string{"zed", "code", "cursor"} {
		if calls[name] != 1 {
			t.Fatalf("LookPath(%s) calls = %d, want 1", name, calls[name])
		}
	}
}

func TestNormalizeBrowsersDefaultFirstAndFallback(t *testing.T) {
	got := kernel.NormalizeBrowsers([]kernel.BrowserEntry{
		{ID: "browser-b", Label: "Beta"},
		{ID: "browser-a", Label: "Alpha", Default: true},
		{ID: "browser-b", Label: "Duplicate"},
	})
	if len(got) != 2 || got[0].ID != "browser-a" || !got[0].Default {
		t.Fatalf("kernel.NormalizeBrowsers = %#v", got)
	}
	fallback := kernel.NormalizeBrowsers(nil)
	if len(fallback) != 1 || fallback[0].ID != "browser-default" || !fallback[0].Fallback {
		t.Fatalf("fallback = %#v", fallback)
	}
}

func TestOpenPreferencesPersistByKind(t *testing.T) {
	st := kernel.NewStore(t.TempDir(), t.TempDir(), "")
	if err := st.SaveOpenPreference("html", "browser-one"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveOpenPreference("files", "code"); err != nil {
		t.Fatal(err)
	}
	p := st.LoadOpenPreferences()
	if p.HTML != "browser-one" || p.Files != "code" {
		t.Fatalf("preferences = %#v", p)
	}
	if _, err := filepath.Abs(st.OpenPreferencesFile()); err != nil || st.LoadOpenPreferences().HTML == "" {
		t.Fatal("preference file should be readable")
	}
}

func TestBrowserIsOnlyCompatibleWithHTML(t *testing.T) {
	entry := kernel.OpenerInfo{ID: "browser-one", Kind: "browser", Available: true}
	if !kernel.OpenerCompatibleWithFile(entry, "/w/a.HTML") || !kernel.OpenerCompatibleWithFile(entry, "/w/a.htm") {
		t.Fatal("browser should support HTML")
	}
	if kernel.OpenerCompatibleWithFile(entry, "/w/a.js") {
		t.Fatal("browser must not open a non-HTML file")
	}
}

func TestOpenPreferenceRejectsArbitraryApplication(t *testing.T) {
	_, ts, _ := newServer(t)
	res := request(t, ts, "POST", "/api/openers/default", map[string]any{"kind": "files", "id": "sh -c bad"}, nil)
	res.Body.Close()
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("arbitrary application status = %d", res.StatusCode)
	}
}
