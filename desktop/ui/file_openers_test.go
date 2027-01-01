package ui

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

func openerFixture() []api.OpenerInfo {
	return []api.OpenerInfo{
		{ID: "zed", Label: "Zed", Available: true, Kind: "general"},
		{ID: "code", Label: "VS Code", Available: true, Kind: "general"},
		{ID: "chrome", Label: "Google Chrome", Available: true, Kind: "browser"},
		{ID: "safari", Label: "Safari", Available: true, Kind: "browser", DefaultBrowser: true},
		{ID: "dead", Label: "Missing", Available: false, Kind: "browser"},
		{ID: "finder", Label: "Finder", Available: true, Kind: "general"},
	}
}

func openerIDs(list []api.OpenerInfo) []string {
	ids := make([]string, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	return ids
}

func TestCompatibleOpenersParity(t *testing.T) {
	list := openerFixture()
	if got, want := openerIDs(compatibleOpeners(list, "README.HTML")), []string{"safari", "chrome", "zed", "code", "finder"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("html openers = %v, want %v", got, want)
	}
	if got, want := openerIDs(compatibleOpeners(list, "main.go")), []string{"zed", "code", "finder"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("file openers = %v, want %v", got, want)
	}
	if got := openerIDs(compatibleOpeners(nil, "main.go")); len(got) != 1 || got[0] != "default" {
		t.Fatalf("fallback file openers = %v", got)
	}
	if got := openerIDs(compatibleOpeners(nil, "index.html")); !reflect.DeepEqual(got, []string{"browser-default", "default"}) {
		t.Fatalf("fallback html openers = %v", got)
	}
}

func TestCurrentOpenerParity(t *testing.T) {
	list := openerFixture()
	tests := []struct {
		name      string
		path      string
		prefs     api.OpenPreferences
		preferred string
		want      string
	}{
		{"html default browser", "index.html", api.OpenPreferences{}, "code", "safari"},
		{"html saved wins", "index.html", api.OpenPreferences{HTML: "chrome"}, "code", "chrome"},
		{"html invalid saved falls back", "index.html", api.OpenPreferences{HTML: "missing"}, "code", "safari"},
		{"file saved", "main.go", api.OpenPreferences{Files: "code"}, "zed", "code"},
		{"file preferred", "main.go", api.OpenPreferences{}, "code", "code"},
		{"file invalid preferred", "main.go", api.OpenPreferences{}, "missing", "zed"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := currentFileOpener(tc.path, list, tc.prefs, tc.preferred); got != tc.want {
				t.Fatalf("current opener = %q, want %q", got, tc.want)
			}
		})
	}
	if got := openerMenuLabel(api.OpenerInfo{Label: "Safari", DefaultBrowser: true}); got != "Safari · 系统默认" {
		t.Fatalf("default browser label = %q", got)
	}
}

func TestOpenWithForwardsAppAndSavesPreference(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	var opened app.OpenRequest
	var prefKind, prefID string
	f.OpenFn = func(_ context.Context, req app.OpenRequest) error {
		opened = req
		return nil
	}
	f.OpenPreferenceFn = func(_ context.Context, kind, id string) (api.OpenPreferences, error) {
		prefKind, prefID = kind, id
		return api.OpenPreferences{Files: id}, nil
	}
	m.B = f
	m.S.Boot = &api.Bootstrap{OK: true, Openers: openerFixture(), DefaultOpener: "zed"}

	m.chooseFileOpener("/work/main.go", api.OpenerInfo{ID: "code", Label: "VS Code", Available: true, Kind: "general"})
	if opened.Path != "/work/main.go" || opened.App != "code" {
		t.Fatalf("open request = %+v, want app code", opened)
	}
	if prefKind != "files" || prefID != "code" {
		t.Fatalf("preference = %q/%q, want files/code", prefKind, prefID)
	}
	if m.S.Boot.OpenPreferences.Files != "code" {
		t.Fatalf("boot preference = %+v", m.S.Boot.OpenPreferences)
	}

	prefKind, prefID = "", ""
	f.OpenFn = func(context.Context, app.OpenRequest) error { return errors.New("boom") }
	m.chooseFileOpener("/work/main.go", api.OpenerInfo{ID: "zed", Label: "Zed", Available: true, Kind: "general"})
	if prefKind != "" || prefID != "" {
		t.Fatalf("failed open saved preference %q/%q", prefKind, prefID)
	}
}

func TestDefaultBrowserChoiceClearsPreference(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	gotID := "unset"
	f.OpenPreferenceFn = func(_ context.Context, kind, id string) (api.OpenPreferences, error) {
		if kind != "html" {
			t.Fatalf("kind = %q, want html", kind)
		}
		gotID = id
		return api.OpenPreferences{}, nil
	}
	m.B = f
	m.S.Boot = &api.Bootstrap{OK: true, Openers: openerFixture()}
	m.chooseFileOpener("/work/index.html", api.OpenerInfo{ID: "safari", Label: "Safari", Available: true, Kind: "browser", DefaultBrowser: true})
	if gotID != "" {
		t.Fatalf("default browser saved id %q, want empty preference", gotID)
	}
}

func TestPreviewFileActionsOpenOpenerMenu(t *testing.T) {
	m, _ := newTestModel(t)
	f := rightPanelFake()
	var opened string
	f.OpenFn = func(_ context.Context, req app.OpenRequest) error {
		opened = req.App
		return nil
	}
	f.OpenPreferenceFn = func(_ context.Context, _, _ string) (api.OpenPreferences, error) {
		return api.OpenPreferences{}, nil
	}
	m.S.Backend = f
	m.B = f
	m.S.Boot = &api.Bootstrap{OK: true, Openers: openerFixture(), DefaultOpener: "code"}
	m.S.WorkDir = "/work"
	m.S.Panel.Open = true
	if err := m.S.OpenFileTab(context.Background(), "/work/src/main.go"); err != nil {
		t.Fatal(err)
	}
	d := openDriver(t, m)
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	clickHit(t, d, "main.go")
	clickHit(t, d, "文件操作")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	if !m.panel.fileMenu || !hasHit(d.Snapshot(), "打开文件") {
		t.Fatalf("file action menu did not open: %v", labelValues(d.Snapshot()))
	}
	clickHit(t, d, "打开文件")
	if err := d.Paint(); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Zed", "VS Code", "Finder"} {
		if !hasHit(d.Snapshot(), want) {
			t.Fatalf("opener submenu is missing %q: %v", want, labelValues(d.Snapshot()))
		}
	}
	clickHit(t, d, "VS Code")
	if opened != "code" {
		t.Fatalf("opened app = %q, want code", opened)
	}
}
