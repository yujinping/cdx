package web

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"testing"
)

func TestBootstrapAndPreferenceWritesReuseWarmCapabilities(t *testing.T) {
	_, ts, _ := newServer(t)
	resetBrowserCatalogCacheForTest()
	t.Cleanup(resetBrowserCatalogCacheForTest)
	resetLocalCapabilitiesForTest()
	t.Cleanup(resetLocalCapabilitiesForTest)

	browserCalls := 0
	oldProbe := browserProbeFor
	browserProbeFor = func() browserProbe {
		return browserProbe{
			Goos: "darwin",
			Run: func(context.Context, string, ...string) ([]byte, error) {
				browserCalls++
				return nil, errors.New("no default browser")
			},
			Exists: func(string) bool { return false },
		}
	}
	t.Cleanup(func() { browserProbeFor = oldProbe })

	lookCalls := map[string]int{}
	oldLookPath := lookPath
	lookPath = func(name string) (string, error) {
		lookCalls[name]++
		if name == "code" {
			return "/fake/code", nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = oldLookPath })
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
	resetBrowserCatalogCacheForTest()
	t.Cleanup(resetBrowserCatalogCacheForTest)
	resetLocalCapabilitiesForTest()
	t.Cleanup(resetLocalCapabilitiesForTest)

	oldLookPath := lookPath
	calls := map[string]int{}
	lookPath = func(name string) (string, error) {
		calls[name]++
		if name == "code" {
			return "/fake/code", nil
		}
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = oldLookPath })

	oldProbe := browserProbeFor
	browserProbeFor = func() browserProbe { return browserProbe{Goos: "plan9"} }
	t.Cleanup(func() { browserProbeFor = oldProbe })
	t.Setenv("CODEX_WEB_EDITOR", "")

	if got := DetectEditor(); got != "code" {
		t.Fatalf("DetectEditor = %q, want code", got)
	}
	for i := 0; i < 3; i++ {
		if got := DetectEditor(); got != "code" {
			t.Fatalf("cached DetectEditor = %q", got)
		}
		if got := DefaultOpener(); got != "code" {
			t.Fatalf("DefaultOpener = %q", got)
		}
		openers := AvailableOpeners()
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
	resetLocalCapabilitiesForTest()
	t.Cleanup(resetLocalCapabilitiesForTest)
	oldLookPath := lookPath
	calls := map[string]int{}
	lookPath = func(name string) (string, error) {
		calls[name]++
		return "", errors.New("not found")
	}
	t.Cleanup(func() { lookPath = oldLookPath })
	t.Setenv("CODEX_WEB_EDITOR", "")

	for i := 0; i < 3; i++ {
		if got := DetectEditor(); got != "" {
			t.Fatalf("DetectEditor = %q", got)
		}
	}
	for _, name := range []string{"zed", "code", "cursor"} {
		if calls[name] != 1 {
			t.Fatalf("LookPath(%s) calls = %d, want 1", name, calls[name])
		}
	}
}

func TestNormalizeBrowsersDefaultFirstAndFallback(t *testing.T) {
	got := normalizeBrowsers([]browserEntry{
		{ID: "browser-b", Label: "Beta"},
		{ID: "browser-a", Label: "Alpha", Default: true},
		{ID: "browser-b", Label: "Duplicate"},
	})
	if len(got) != 2 || got[0].ID != "browser-a" || !got[0].Default {
		t.Fatalf("normalizeBrowsers = %#v", got)
	}
	fallback := normalizeBrowsers(nil)
	if len(fallback) != 1 || fallback[0].ID != "browser-default" || !fallback[0].Fallback {
		t.Fatalf("fallback = %#v", fallback)
	}
}

func TestOpenPreferencesPersistByKind(t *testing.T) {
	st := NewStore(t.TempDir(), t.TempDir(), "")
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
	if _, err := filepath.Abs(st.openPreferencesFile()); err != nil || st.LoadOpenPreferences().HTML == "" {
		t.Fatal("preference file should be readable")
	}
}

func TestBrowserIsOnlyCompatibleWithHTML(t *testing.T) {
	entry := OpenerInfo{ID: "browser-one", Kind: "browser", Available: true}
	if !openerCompatibleWithFile(entry, "/w/a.HTML") || !openerCompatibleWithFile(entry, "/w/a.htm") {
		t.Fatal("browser should support HTML")
	}
	if openerCompatibleWithFile(entry, "/w/a.js") {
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
