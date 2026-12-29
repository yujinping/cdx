package kernel

import "testing"

func TestReadProcessRSSParsesPSStyleOutput(t *testing.T) {
	if rss, ok := ReadProcessRSSBytes(0); ok || rss != 0 {
		t.Fatalf("pid 0 rss = %d ok=%v", rss, ok)
	}
	old := RunPS
	RunPS = func(pid int) (string, error) { return "  2048\n", nil }
	t.Cleanup(func() { RunPS = old })
	rss, ok := ReadProcessRSSBytes(123)
	if !ok || rss != 2048*1024 {
		t.Fatalf("rss = %d ok=%v", rss, ok)
	}
	RunPS = func(pid int) (string, error) { return "not-a-number", nil }
	if _, ok := ReadProcessRSSBytes(123); ok {
		t.Fatal("garbage ps output should not parse")
	}
}
