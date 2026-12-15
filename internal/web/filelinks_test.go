package web

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestResolveFileLinksOnlyReturnsWorkspaceRegularFiles(t *testing.T) {
	_, ts, cwd := newServer(t)
	if err := os.MkdirAll(filepath.Join(cwd, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(cwd, "src", "app.js")
	readme := filepath.Join(cwd, "README.md")
	spaced := filepath.Join(cwd, "space name.txt")
	for _, p := range []string{app, readme, spaced} {
		if err := os.WriteFile(p, []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(cwd, "outside-link.txt")
	if err := os.Symlink(outside, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		link = outside
	}

	body := map[string]any{
		"cwd": cwd,
		"candidates": []map[string]any{
			{"id": "rel", "path": "src/app.js"},
			{"id": "root", "path": "README.md"},
			{"id": "space", "path": "space name.txt"},
			{"id": "abs", "path": app},
			{"id": "missing", "path": "missing.md"},
			{"id": "dir", "path": "src"},
			{"id": "escape", "path": "../outside.txt"},
			{"id": "link", "path": "outside-link.txt"},
			{"id": "outside", "path": outside},
		},
	}
	res := request(t, ts, "POST", "/api/files/resolve", body, nil)
	if res.StatusCode != 200 {
		t.Fatalf("status = %d", res.StatusCode)
	}
	j := decode(t, res)
	if j["ok"] != true {
		t.Fatalf("body = %#v", j)
	}
	rows, ok := j["results"].([]any)
	if !ok || len(rows) != 4 {
		t.Fatalf("results = %#v", j["results"])
	}
	got := make(map[string]map[string]any, len(rows))
	for _, raw := range rows {
		row := raw.(map[string]any)
		got[row["id"].(string)] = row
	}
	for id, wantRel := range map[string]string{
		"rel": "src/app.js", "root": "README.md", "space": "space name.txt", "abs": "src/app.js",
	} {
		row := got[id]
		if row == nil || row["rel"] != wantRel {
			t.Fatalf("id %s = %#v", id, row)
		}
		if _, err := os.Stat(row["path"].(string)); err != nil {
			t.Fatalf("id %s path is not local: %#v (%v)", id, row["path"], err)
		}
	}
}

func TestResolveFileLinksRejectsOversizedOrMalformedRequests(t *testing.T) {
	_, ts, cwd := newServer(t)
	for name, body := range map[string]any{
		"no cwd":       map[string]any{"candidates": []any{}},
		"not an array": map[string]any{"cwd": cwd, "candidates": "src/app.js"},
		"too many": map[string]any{"cwd": cwd, "candidates": func() []map[string]string {
			out := make([]map[string]string, 201)
			for i := range out {
				out[i] = map[string]string{"id": "x", "path": "README.md"}
			}
			return out
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			res := request(t, ts, "POST", "/api/files/resolve", body, nil)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d", res.StatusCode)
			}
			res.Body.Close()
		})
	}
}
