package web

import (
	"bytes"
	"io"
	"net/url"
	"os"
	"path/filepath"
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
