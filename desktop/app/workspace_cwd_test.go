package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/yujinping/cdx/api"
	"github.com/yujinping/cdx/desktop/platform"
)

// LoadBootstrap picks the current workspace like Web's boot():
// stored cwd (when allowed) → first saved workspace → boot cwd.
func TestBootstrapInitialCwd(t *testing.T) {
	cases := []struct {
		name       string
		workspaces []api.WorkspaceView
		localCwd   string
		bootCwd    string
		want       string
	}{
		{"first saved workspace", []api.WorkspaceView{{Path: "/Users/edy/workspace/cdx"}}, "", "/Users/edy", "/Users/edy/workspace/cdx"},
		{"boot cwd when nothing saved", nil, "", "/Users/edy", "/Users/edy"},
		{"stored cwd kept when allowed", []api.WorkspaceView{{Path: "/Users/edy/workspace/cdx"}}, "/Users/edy/workspace/cdx/sub", "/Users/edy", "/Users/edy/workspace/cdx/sub"},
		{"stored cwd outside roots falls back", []api.WorkspaceView{{Path: "/Users/edy/workspace/cdx"}}, "/elsewhere", "/Users/edy", "/Users/edy/workspace/cdx"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeBackend{}
			b.bootstrapFn = func(context.Context) (api.Bootstrap, error) {
				return api.Bootstrap{
					OK:         true,
					CWD:        tc.bootCwd,
					Workspaces: api.WorkspacesPayload{Workspaces: tc.workspaces},
				}, nil
			}
			s := newTestState(t, b)
			s.Local.Cwd = tc.localCwd
			if err := s.LoadBootstrap(context.Background()); err != nil {
				t.Fatal(err)
			}
			if s.WorkDir != tc.want {
				t.Fatalf("WorkDir = %q, want %q", s.WorkDir, tc.want)
			}
		})
	}
}

// Opening a thread switches the current workspace to the thread's cwd (Web's
// applyResumeSettings → setCwd(thread.cwd)) and remembers it locally.
func TestOpenThreadFollowsThreadCwd(t *testing.T) {
	b := &fakeBackend{}
	s, cfg := newLocalState(t, b)
	s.WorkDir = "/work/a"
	b.routeRPC(func(method string, _ map[string]any) (json.RawMessage, error) {
		switch method {
		case "thread/resume":
			return json.RawMessage(`{"thread":{"id":"t9","name":"会话九","cwd":"/work/b"}}`), nil
		case "thread/turns/list":
			return json.RawMessage(`{"data":[]}`), nil
		}
		return nil, errTest
	})
	if err := s.OpenThread(context.Background(), "t9"); err != nil {
		t.Fatal(err)
	}
	if s.WorkDir != "/work/b" {
		t.Fatalf("WorkDir = %q, want the thread cwd", s.WorkDir)
	}
	if cfg.Cwd != "/work/b" {
		t.Fatalf("Local.Cwd = %q, want /work/b", cfg.Cwd)
	}
	if reloaded := platform.LoadLocalConfig(cfg.Path()); reloaded.Cwd != "/work/b" {
		t.Fatalf("persisted cwd = %q", reloaded.Cwd)
	}
	// A new conversation keeps the workspace the last thread was in.
	s.NewThread()
	if s.WorkDir != "/work/b" {
		t.Fatalf("new conversation switched cwd to %q", s.WorkDir)
	}
}

// Removing the current workspace moves cwd to the next saved workspace, then
// the home directory, then "/" (Web's removeWorkspace).
func TestRemoveWorkspaceSwitchesCwd(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.Boot = &api.Bootstrap{OK: true, Home: "/home"}
	s.WorkDir = "/w1"
	b.wsOpFn = func(context.Context, string, string) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{OK: true, Workspaces: []api.WorkspaceView{{Path: "/w2"}}}, nil
	}
	if err := s.RemoveWorkspace(context.Background(), "/w1"); err != nil {
		t.Fatal(err)
	}
	if s.WorkDir != "/w2" {
		t.Fatalf("WorkDir after removing /w1 = %q, want /w2", s.WorkDir)
	}

	b.wsOpFn = func(context.Context, string, string) (api.WorkspacesResponse, error) {
		return api.WorkspacesResponse{OK: true}, nil
	}
	if err := s.RemoveWorkspace(context.Background(), "/w2"); err != nil {
		t.Fatal(err)
	}
	if s.WorkDir != "/home" {
		t.Fatalf("WorkDir after the last workspace = %q, want /home", s.WorkDir)
	}

	s.Boot = &api.Bootstrap{OK: true}
	s.WorkDir = "/w3"
	if err := s.RemoveWorkspace(context.Background(), "/w3"); err != nil {
		t.Fatal(err)
	}
	if s.WorkDir != "/" {
		t.Fatalf("WorkDir without home = %q, want /", s.WorkDir)
	}
}
