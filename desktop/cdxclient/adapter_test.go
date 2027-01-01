package cdxclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/app"
)

func TestBackendThreadActionInjectsThreadID(t *testing.T) {
	var gotBody map[string]any
	var gotPath string
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		jsonReplyString(w, 200, `{"ok":true,"result":{"ok":true}}`)
	})
	b := stubClient(srv).Backend()
	body := map[string]any{"name": "新标题"}
	if _, err := b.ThreadAction(context.Background(), "th-1", "rename", body); err != nil {
		t.Fatalf("ThreadAction: %v", err)
	}
	if gotPath != "/api/threads/rename" {
		t.Errorf("path = %q, want /api/threads/rename", gotPath)
	}
	if gotBody["threadId"] != "th-1" || gotBody["name"] != "新标题" {
		t.Errorf("body = %v, want threadId + name", gotBody)
	}
	if _, ok := body["threadId"]; ok {
		t.Error("caller's map was mutated")
	}
}

func TestBackendWorkspaceOp(t *testing.T) {
	var gotBodies []map[string]any
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		gotBodies = append(gotBodies, m)
		jsonReplyString(w, 200, `{"ok":true,"workspaces":[{"path":"/w"}],"hidden":["/h"]}`)
	})
	b := stubClient(srv).Backend()
	for _, op := range []string{"add", "remove", "pin", "unpin"} {
		res, err := b.WorkspaceOp(context.Background(), op, "/w")
		if err != nil {
			t.Fatalf("WorkspaceOp(%s): %v", op, err)
		}
		if len(res.Workspaces) != 1 || res.Workspaces[0].Path != "/w" || len(res.Hidden) != 1 {
			t.Errorf("WorkspaceOp(%s) = %+v", op, res)
		}
	}
	wantOps := []string{"add", "remove", "pin", "unpin"}
	for i, want := range wantOps {
		if gotBodies[i]["op"] != want || gotBodies[i]["path"] != "/w" {
			t.Errorf("body[%d] = %v, want op=%s path=/w", i, gotBodies[i], want)
		}
	}
}

func TestBackendGitCheckoutRefetchesBranches(t *testing.T) {
	var paths []string
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/api/git/checkout":
			if r.URL.Query().Get("cwd") == "" {
				t.Errorf("checkout: cwd missing in query: %s", r.URL.RawQuery)
			}
			jsonReplyString(w, 200, `{"ok":true,"branch":"dev","detached":false}`)
		case "/api/git/branches":
			jsonReplyString(w, 200, `{"ok":true,"repo":true,"cwd":"/w","branch":"dev","branches":[{"name":"dev","current":true}]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	b := stubClient(srv).Backend()
	res, err := b.GitCheckout(context.Background(), "/w", "dev")
	if err != nil {
		t.Fatalf("GitCheckout: %v", err)
	}
	if res.Branch != "dev" || len(res.Branches) != 1 {
		t.Errorf("branches = %+v", res)
	}
	if len(paths) != 2 {
		t.Errorf("paths = %v, want checkout + branches", paths)
	}
}

func TestBackendUploadAndImage(t *testing.T) {
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/upload":
			if ct := r.Header.Get("Content-Type"); ct != "image/png" {
				t.Errorf("upload content-type = %q, want image/png", ct)
			}
			jsonReplyString(w, 200, `{"ok":true,"path":"/tmp/a.png","url":"/api/uploads/a.png","name":"a.png"}`)
		case "/api/image":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte{0x89, 'P', 'N', 'G'})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	b := stubClient(srv).Backend()
	png := []byte("\x89PNG\r\n\x1a\n1234")
	up, err := b.UploadImage(context.Background(), "a.png", png)
	if err != nil || up.Path != "/tmp/a.png" || up.URL != "/api/uploads/a.png" {
		t.Fatalf("UploadImage = %+v, %v", up, err)
	}
	data, err := b.Image(context.Background(), "/tmp/a.png")
	if err != nil || len(data) != 4 {
		t.Fatalf("Image = %v, %v", data, err)
	}
}

func TestBackendSaveSettings(t *testing.T) {
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		if m["gitIgnoreFilter"] != true {
			t.Errorf("patch = %v", m)
		}
		jsonReplyString(w, 200, `{"ok":true,"settings":{"gitIgnoreFilter":true,"changesTab":true,"pinnedMax":3,"attentionReadLimit":3,"defaultPermission":"workspace-write"}}`)
	})
	b := stubClient(srv).Backend()
	res, err := b.SaveSettings(context.Background(), map[string]any{"gitIgnoreFilter": true})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	if !res.OK || !res.Settings.GitIgnoreFilter {
		t.Errorf("settings = %+v", res)
	}
}

func TestAdaptEventAndStatus(t *testing.T) {
	if adaptStatus(Connected) != app.ConnConnected || adaptStatus(Disconnected) != app.ConnDisconnected || adaptStatus(Connecting) != app.ConnConnecting {
		t.Error("status mapping mismatch")
	}
	tid := "th-9"
	ev := adaptEvent(Event{
		Type:     "notification",
		Method:   "item/agentMessage/delta",
		Params:   json.RawMessage(`{"delta":"hi"}`),
		ThreadID: tid,
		TS:       7,
		Version:  "0.16.17",
		Pending:  []api.PendingRequest{{ID: json.RawMessage(`"p1"`), Method: "item/commandExecution/requestApproval"}},
	})
	if ev.ThreadID == nil || *ev.ThreadID != tid {
		t.Errorf("ThreadID = %v", ev.ThreadID)
	}
	if ev.Method != "item/agentMessage/delta" || ev.TS != 7 || ev.Version != "0.16.17" || len(ev.Pending) != 1 {
		t.Errorf("event = %+v", ev)
	}
	noThread := adaptEvent(Event{Type: "hello"})
	if noThread.ThreadID != nil {
		t.Errorf("empty threadId should map to nil, got %q", *noThread.ThreadID)
	}
}

func TestBackendMd2xPreview(t *testing.T) {
	ctx := context.Background()
	var gotQuery string
	srv := newStub(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		if r.URL.Query().Get("path") == "gone.md" {
			jsonReplyString(w, 404, `{"ok":false,"error":{"message":"文件不存在","code":"not_found"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Md2x-Version", "1.8.12")
		w.Header().Set("X-Md2x-Warnings", "1")
		w.WriteHeader(200)
		_, _ = io.WriteString(w, "<h1>hi</h1>")
	})
	b := stubClient(srv).Backend()
	p, err := b.Md2xPreview(ctx, "/repo", "README.md", "dark")
	if err != nil {
		t.Fatalf("Md2xPreview: %v", err)
	}
	if string(p.HTML) != "<h1>hi</h1>" || p.Version != "1.8.12" || p.Warnings != 1 {
		t.Errorf("preview = %+v", p)
	}
	if !strings.Contains(gotQuery, "cwd=%2Frepo") || !strings.Contains(gotQuery, "path=README.md") || !strings.Contains(gotQuery, "theme=dark") {
		t.Errorf("query = %s", gotQuery)
	}

	_, err = b.Md2xPreview(ctx, "/repo", "gone.md", "dark")
	var me *app.Md2xError
	if !errors.As(err, &me) || me.Code != "not_found" {
		t.Fatalf("err = %v, want Md2xError not_found", err)
	}
}
