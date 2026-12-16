package web

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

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

func TestDesktopNamesDeduplicatesGioOutput(t *testing.T) {
	raw := "Default application for 'text/html': firefox.desktop\nRegistered applications:\n\tfirefox.desktop\n\tgoogle-chrome.desktop\n"
	got := desktopNames(raw)
	if strings.Join(got, ",") != "firefox.desktop,google-chrome.desktop" {
		t.Fatalf("desktopNames = %#v", got)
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
