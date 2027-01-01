package appserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

// feedEvent feeds one app-server notification line straight into the client.
func feedEvent(c *Client, method, params string) {
	c.handleLine(`{"method":"` + method + `","params":` + params + `}`)
}

func findState(states []ThreadState, id string) *ThreadState {
	for i := range states {
		if states[i].ID == id {
			return &states[i]
		}
	}
	return nil
}

func TestThreadStatesLifecycle(t *testing.T) {
	c := New("codex", "test")
	c.stdin = nopWriteCloser{}

	feedEvent(c, "thread/started", `{"thread":{"id":"t1","cwd":"/w/proj","name":"修登录"}}`)
	if got := c.ThreadStates(); len(got) != 0 {
		t.Fatalf("thread/started alone should not expose a state: %#v", got)
	}

	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"active"}}`)
	st := findState(c.ThreadStates(), "t1")
	if st == nil {
		t.Fatal("t1 missing after active status")
	}
	if st.State != StateWorking || st.Title != "修登录" || st.Cwd != "/w/proj" || st.Since == 0 {
		t.Fatalf("after active: %#v", *st)
	}
	workingSince := st.Since

	time.Sleep(3 * time.Millisecond)
	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"active","activeFlags":["waitingOnApproval"]}}`)
	st = findState(c.ThreadStates(), "t1")
	if st == nil || st.State != StateNeedsYou || st.Since <= workingSince {
		t.Fatalf("after waitingOnApproval: %#v", st)
	}
	needsSince := st.Since

	time.Sleep(3 * time.Millisecond)
	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"active"}}`)
	st = findState(c.ThreadStates(), "t1")
	if st == nil || st.State != StateWorking || st.Since <= needsSince {
		t.Fatalf("after back to active: %#v", st)
	}
	workingSince = st.Since

	// The same state again must not move Since.
	time.Sleep(3 * time.Millisecond)
	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"active"}}`)
	st = findState(c.ThreadStates(), "t1")
	if st == nil || st.Since != workingSince {
		t.Fatalf("same state moved Since: %#v", st)
	}

	time.Sleep(3 * time.Millisecond)
	feedEvent(c, "thread/name/updated", `{"threadId":"t1","threadName":"新标题"}`)
	st = findState(c.ThreadStates(), "t1")
	if st == nil || st.Title != "新标题" || st.State != StateWorking || st.Since != workingSince {
		t.Fatalf("after rename: %#v", st)
	}

	feedEvent(c, "turn/completed", `{"threadId":"t1","turn":{"status":"completed"}}`)
	if st = findState(c.ThreadStates(), "t1"); st == nil || st.State != StateIdle {
		t.Fatalf("after turn/completed: %#v", st)
	}

	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"systemError"}}`)
	if st = findState(c.ThreadStates(), "t1"); st == nil || st.State != StateError {
		t.Fatalf("after systemError: %#v", st)
	}

	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"notLoaded"}}`)
	if st = findState(c.ThreadStates(), "t1"); st != nil {
		t.Fatalf("notLoaded thread still listed: %#v", *st)
	}
}

func TestThreadStatesPendingOverride(t *testing.T) {
	c := New("codex", "test")
	c.stdin = nopWriteCloser{}

	feedEvent(c, "thread/status/changed", `{"threadId":"t1","status":{"type":"active"}}`)
	if st := findState(c.ThreadStates(), "t1"); st == nil || st.State != StateWorking {
		t.Fatalf("before request: %#v", st)
	}

	// A server-initiated approval request flips the thread to needs-you.
	c.handleLine(`{"id":900,"method":"item/commandExecution/requestApproval","params":{"threadId":"t1","command":"ls"}}`)
	st := findState(c.ThreadStates(), "t1")
	if st == nil || st.State != StateNeedsYou {
		t.Fatalf("after request: %#v", st)
	}
	needsSince := st.Since

	// A request on a thread we had not seen before also shows up.
	c.handleLine(`{"id":901,"method":"item/commandExecution/requestApproval","params":{"threadId":"t2","command":"ls"}}`)
	if st2 := findState(c.ThreadStates(), "t2"); st2 == nil || st2.State != StateNeedsYou {
		t.Fatalf("t2 after request: %#v", st2)
	}

	time.Sleep(3 * time.Millisecond)
	if _, err := c.Respond(json.RawMessage("900"), json.RawMessage(`{"decision":"accept"}`), nil); err != nil {
		t.Fatalf("respond: %v", err)
	}
	st = findState(c.ThreadStates(), "t1")
	if st == nil || st.State != StateWorking || st.Since <= needsSince {
		t.Fatalf("after respond: %#v", st)
	}
}

func TestThreadStatesSortedByPriority(t *testing.T) {
	c := New("codex", "test")

	feedEvent(c, "turn/completed", `{"threadId":"idle1"}`)
	feedEvent(c, "turn/started", `{"threadId":"work1"}`)
	feedEvent(c, "thread/status/changed", `{"threadId":"err1","status":{"type":"systemError"}}`)
	feedEvent(c, "thread/status/changed", `{"threadId":"wait1","status":{"type":"active","activeFlags":["waitingOnUserInput"]}}`)

	states := c.ThreadStates()
	want := []string{"wait1", "err1", "work1", "idle1"}
	if len(states) != len(want) {
		t.Fatalf("states = %#v", states)
	}
	for i, id := range want {
		if states[i].ID != id {
			ids := make([]string, len(states))
			for j, s := range states {
				ids[j] = s.ID
			}
			t.Fatalf("order = %v, want %v", ids, want)
		}
	}
}

func TestThreadStatesClearedOnExit(t *testing.T) {
	c := New("codex", "test")
	feedEvent(c, "turn/started", `{"threadId":"t1"}`)
	if len(c.ThreadStates()) != 1 {
		t.Fatalf("states before exit = %#v", c.ThreadStates())
	}
	c.failPending("app-server exited")
	if len(c.ThreadStates()) != 0 {
		t.Fatalf("states after exit = %#v", c.ThreadStates())
	}
}

func TestClientDiagnosticsReadOnly(t *testing.T) {
	c := New("codex", "test")
	c.stdin = nopWriteCloser{}
	if c.PID() != 0 {
		t.Fatalf("pid before spawn = %d", c.PID())
	}
	if c.TrackedThreads() != 0 {
		t.Fatalf("tracked before events = %d", c.TrackedThreads())
	}
	feedEvent(c, "thread/started", `{"thread":{"id":"t1","cwd":"/w"}}`)
	if c.TrackedThreads() != 1 {
		t.Fatalf("tracked after thread/started = %d", c.TrackedThreads())
	}
}

func TestCodexHomeForModelConfigDiscovery(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("user home: %v", err)
	}
	t.Setenv("CODEX_HOME", "")
	if got, want := CodexHome(), filepath.Join(home, ".codex"); got != want {
		t.Fatalf("CodexHome() = %q, want %q", got, want)
	}
	t.Setenv("CODEX_HOME", "  /tmp/custom-codex-home  ")
	if got := CodexHome(); got != "/tmp/custom-codex-home" {
		t.Fatalf("CodexHome() with CODEX_HOME = %q, want trimmed custom home", got)
	}
}
