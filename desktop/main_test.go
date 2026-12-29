package main

import "testing"

func TestParseArgs(t *testing.T) {
	if a, err := parseArgs(nil); err != nil || a != actRun {
		t.Fatalf("no args: %v %v", a, err)
	}
	if a, err := parseArgs([]string{"--version"}); err != nil || a != actVersion {
		t.Fatalf("--version: %v %v", a, err)
	}
	if a, err := parseArgs([]string{"--help"}); err != nil || a != actHelp {
		t.Fatalf("--help: %v %v", a, err)
	}
	if _, err := parseArgs([]string{"extra"}); err == nil {
		t.Fatal("positional arg should error")
	}
	if _, err := parseArgs([]string{"--nope"}); err == nil {
		t.Fatal("unknown flag should error")
	}
}
