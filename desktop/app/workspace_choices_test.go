package app

import (
	"testing"

	"github.com/yujinping/cdx/api"
)

func TestWorkspaceChoicesKeepOrderAndDescribeFullPath(t *testing.T) {
	choices := WorkspaceChoices([]api.WorkspaceView{
		{Path: "/Users/edy/ws/cdx", Exists: true},
		{Path: "/Users/edy/ws/blog", Exists: true},
	}, "/Users/edy/ws/cdx", nil)
	if len(choices) != 2 {
		t.Fatalf("choices = %+v", choices)
	}
	if choices[0].Label != "cdx" || choices[0].Desc != "/Users/edy/ws/cdx" {
		t.Fatalf("choice = %+v", choices[0])
	}
}

func TestWorkspaceChoicesSkipHiddenMissingButKeepCurrent(t *testing.T) {
	choices := WorkspaceChoices([]api.WorkspaceView{
		{Path: "/a/keep", Exists: true},
		{Path: "/a/hidden", Exists: true},
		{Path: "/a/gone", Exists: false},
		{Path: "/a/current-hidden", Exists: true},
	}, "/a/current-hidden", []string{"/a/hidden", "/a/current-hidden"})
	got := make([]string, len(choices))
	for i := range choices {
		got[i] = choices[i].Value
	}
	if len(got) != 2 || got[0] != "/a/keep" || got[1] != "/a/current-hidden" {
		t.Fatalf("choices = %v", got)
	}
}

func TestWorkspaceChoicesAppendMissingCurrentAndDeduplicate(t *testing.T) {
	choices := WorkspaceChoices([]api.WorkspaceView{
		{Path: "/a/one", Exists: true},
		{Path: "/a/one", Exists: true},
	}, "/b/two", nil)
	if len(choices) != 2 || choices[1].Value != "/b/two" || choices[1].Label != "two" {
		t.Fatalf("choices = %+v", choices)
	}
	empty := WorkspaceChoices(nil, "", nil)
	if len(empty) != 0 {
		t.Fatalf("empty choices = %+v", empty)
	}
}
