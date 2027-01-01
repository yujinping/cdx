package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFileViewEndpoint(t *testing.T) {
	_, ts, cwd := newServer(t)

	md := filepath.Join(cwd, "notes.md")
	if err := os.WriteFile(md, []byte("# 标题\n\n正文"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(cwd, "blob.bin")
	if err := os.WriteFile(bin, []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}

	res := request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path="+url.QueryEscape(md), nil, nil)
	if res.StatusCode != 200 {
		var buf bytes.Buffer
		io.Copy(&buf, res.Body)
		res.Body.Close()
		t.Fatalf("status = %d body=%s", res.StatusCode, buf.String())
	}
	body := decode(t, res)
	if body["ok"] != true || body["text"] != "# 标题\n\n正文" || body["path"] != "notes.md" {
		t.Fatalf("body = %#v", body)
	}
	if body["revision"] == "" || body["editable"] != true {
		t.Fatalf("revision/editable = %#v", body)
	}

	// Relative path works too.
	res = request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=notes.md", nil, nil)
	if res.StatusCode != 200 {
		t.Fatalf("relative status = %d", res.StatusCode)
	}
	res.Body.Close()

	// Escaping the workspace is rejected.
	res = request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=../etc/hosts", nil, nil)
	if res.StatusCode != 400 {
		t.Fatalf("traversal status = %d", res.StatusCode)
	}
	res.Body.Close()

	// Binary files are not previewable.
	res = request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=blob.bin", nil, nil)
	if res.StatusCode != 415 {
		t.Fatalf("binary status = %d", res.StatusCode)
	}
	res.Body.Close()
}

func fileErrorCode(t *testing.T, body map[string]any) string {
	t.Helper()
	obj, _ := body["error"].(map[string]any)
	code, _ := obj["code"].(string)
	return code
}

func TestFileSaveEndpoint(t *testing.T) {
	_, ts, cwd := newServer(t)
	target := filepath.Join(cwd, "notes.md")
	if err := os.WriteFile(target, []byte("old\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	res := request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=notes.md", nil, nil)
	read := decode(t, res)
	revision, _ := read["revision"].(string)
	if res.StatusCode != 200 || revision == "" {
		t.Fatalf("GET status=%d body=%#v", res.StatusCode, read)
	}

	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "notes.md", "text": "# 新内容\n", "revision": revision,
	}, nil)
	saved := decode(t, res)
	if res.StatusCode != 200 || saved["ok"] != true || saved["text"] != "# 新内容\n" ||
		saved["revision"] == revision || saved["editable"] != true {
		t.Fatalf("PUT status=%d body=%#v", res.StatusCode, saved)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "# 新内容\n" {
		t.Fatalf("saved file = %q", got)
	}
}

func TestFileSaveEndpointErrorsDoNotWrite(t *testing.T) {
	_, ts, cwd := newServer(t)
	target := filepath.Join(cwd, "notes.md")
	original := []byte("old\n")
	if err := os.WriteFile(target, original, 0o644); err != nil {
		t.Fatal(err)
	}
	res := request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=notes.md", nil, nil)
	read := decode(t, res)
	revision, _ := read["revision"].(string)

	if err := os.WriteFile(target, []byte("external\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "notes.md", "text": "local\n", "revision": revision,
	}, nil)
	body := decode(t, res)
	if res.StatusCode != 409 || fileErrorCode(t, body) != "file_conflict" {
		t.Fatalf("conflict status=%d body=%#v", res.StatusCode, body)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "external\n" {
		t.Fatalf("conflict overwrote file with %q", got)
	}

	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "notes.md", "text": "x",
	}, nil)
	body = decode(t, res)
	if res.StatusCode != 400 || fileErrorCode(t, body) != "file_missing_revision" {
		t.Fatalf("missing revision status=%d body=%#v", res.StatusCode, body)
	}

	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "../outside.txt", "text": "x", "revision": revision,
	}, nil)
	body = decode(t, res)
	if res.StatusCode != 400 || fileErrorCode(t, body) != "path_outside_workspace" {
		t.Fatalf("outside status=%d body=%#v", res.StatusCode, body)
	}

	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "notes.md", "text": "a\x00b", "revision": revision,
	}, nil)
	body = decode(t, res)
	if res.StatusCode != 400 || fileErrorCode(t, body) != "file_not_editable" {
		t.Fatalf("nul status=%d body=%#v", res.StatusCode, body)
	}

	res = request(t, ts, "PUT", "/api/file", map[string]any{
		"cwd": cwd, "path": "missing.md", "text": "x", "revision": revision,
	}, nil)
	body = decode(t, res)
	if res.StatusCode != 404 || fileErrorCode(t, body) != "file_not_found" {
		t.Fatalf("missing status=%d body=%#v", res.StatusCode, body)
	}

	if runtime.GOOS != "windows" {
		res = request(t, ts, "GET", "/api/file?cwd="+url.QueryEscape(cwd)+"&path=notes.md", nil, nil)
		current := decode(t, res)
		currentRevision, _ := current["revision"].(string)
		if err := os.Chmod(target, 0o444); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(target, 0o644) }()
		res = request(t, ts, "PUT", "/api/file", map[string]any{
			"cwd": cwd, "path": "notes.md", "text": "x", "revision": currentRevision,
		}, nil)
		body = decode(t, res)
		if res.StatusCode != 403 || fileErrorCode(t, body) != "file_permission_denied" {
			t.Fatalf("permission status=%d body=%#v", res.StatusCode, body)
		}
	}

	huge := map[string]any{
		"cwd": cwd, "path": "notes.md", "text": strings.Repeat("x", maxFileSaveRequestBytes+1), "revision": revision,
	}
	payload, err := json.Marshal(huge)
	if err != nil {
		t.Fatal(err)
	}
	res = request(t, ts, "PUT", "/api/file", json.RawMessage(payload), nil)
	body = decode(t, res)
	if res.StatusCode != 413 || fileErrorCode(t, body) != "file_too_large" {
		t.Fatalf("large status=%d body=%#v", res.StatusCode, body)
	}
}
