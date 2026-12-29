package e2e

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	code := m.Run()
	cleanupBuild()
	cleanupHeadless()
	os.Exit(code)
}

// TestHarnessStartsDaemonAndBootstrap is the harness's own red/green check:
// a real cdx daemon with the fake codex answers, the page connects over SSE
// and bootstrap brings the version.
func TestHarnessStartsDaemonAndBootstrap(t *testing.T) {
	a := StartApp(t)
	if a.State.Version == "" {
		t.Fatal("bootstrap did not bring the daemon version")
	}
	if a.State.Boot == nil {
		t.Fatal("bootstrap did not land in the state model")
	}
	if a.Model == nil || a.Session == nil {
		t.Fatal("page model or headless session missing")
	}
	if err := a.Session.Expect("text", "CDX", "within", "2000"); err != nil {
		t.Fatalf("title: %v", err)
	}
}
