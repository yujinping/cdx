package app

import (
	"reflect"
	"testing"

	"github.com/yujinping/cdx/api"
)

func treeTestGroup(path string, threads int, extra func(*WorkspaceGroup)) WorkspaceGroup {
	rows := make([]ThreadRow, threads)
	for i := range rows {
		rows[i] = ThreadRow{ID: path + "-" + itoa(i), Cwd: path}
	}
	group := WorkspaceGroup{Path: path, Exists: true, Threads: rows, CandidateTotal: threads}
	if extra != nil {
		extra(&group)
	}
	return group
}

func treePaths(nodes []WorkspaceTreeNode) []string {
	out := make([]string, len(nodes))
	for i := range nodes {
		out[i] = nodes[i].Path
	}
	return out
}

func TestWorkspaceTreeBuildsCompressedSyntheticDirectories(t *testing.T) {
	groups := []WorkspaceGroup{
		treeTestGroup("/Users/edy/workspace/yujinping.top/cdx", 1, nil),
		treeTestGroup("/Users/edy/workspace/yujinping.top/dsh-auth", 2, nil),
		treeTestGroup("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue", 1, nil),
		treeTestGroup("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/single/single-kotlin", 1, nil),
		treeTestGroup("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk/jiangsu/jiangsu_dx_yk_player", 1, nil),
		treeTestGroup("/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel", 1, nil),
	}
	roots := BuildWorkspaceTree(groups)
	if got, want := treePaths(roots), []string{
		"/Users/edy/workspace/yujinping.top",
		"/Users/edy/workspace/nanguang-projects/codeup.aliyun.com",
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
	if !roots[0].Synthetic || !roots[1].Synthetic {
		t.Fatalf("branch roots must be synthetic: %+v", roots)
	}
	if got, want := treePaths(roots[1].Children), []string{
		"/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/epg/single/single-vue",
		"/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/apk",
		"/Users/edy/workspace/nanguang-projects/codeup.aliyun.com/biz/vorrel",
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("children = %v, want %v", got, want)
	}
	if roots[0].Total != 3 || roots[1].Total != 4 {
		t.Fatalf("totals = %d/%d, want 3/4", roots[0].Total, roots[1].Total)
	}
}

func TestWorkspaceTreeReusesRealParentAndSummarisesCounts(t *testing.T) {
	groups := []WorkspaceGroup{
		treeTestGroup("/a", 1, func(g *WorkspaceGroup) { g.Pinned = true }),
		treeTestGroup("/a/b", 2, nil),
		treeTestGroup("/a/b/c", 1, nil),
	}
	roots := BuildWorkspaceTree(groups)
	if len(roots) != 1 || roots[0].Synthetic {
		t.Fatalf("roots = %+v", roots)
	}
	if roots[0].Path != "/a" || !roots[0].Pinned {
		t.Fatalf("real root was not preserved: %+v", roots[0])
	}
	if roots[0].Total != 4 || roots[0].Children[0].Total != 3 || roots[0].Children[0].Children[0].Total != 1 {
		t.Fatalf("totals = %d/%d/%d", roots[0].Total, roots[0].Children[0].Total, roots[0].Children[0].Children[0].Total)
	}
	if got := ParentWorkspacePath(roots, "/a/b/c"); got == nil || *got != "/a/b" {
		t.Fatalf("parent of /a/b/c = %v", got)
	}
}

func TestWorkspaceTreeNormalisesWindowsAndUNCVolumes(t *testing.T) {
	roots := BuildWorkspaceTree([]WorkspaceGroup{
		{Path: `c:\repos\team-a\x`, Exists: true},
		{Path: `C:/Repos/Team-A/y`, Exists: true},
		{Path: `C:\repos\team-b\z`, Exists: true},
		{Path: `D:\work\w`, Exists: true},
	})
	if got, want := treePaths(roots), []string{"C:/repos/team-a", `C:\repos\team-b\z`, `D:\work\w`}; !reflect.DeepEqual(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
	if !roots[0].Synthetic || roots[0].Total != 0 {
		t.Fatalf("synthetic root = %+v", roots[0])
	}
	if !WorkspacePathIsAncestor(`c:\repos\team-a`, `C:/Repos/Team-A/y`) {
		t.Fatal("Windows ancestor comparison should be case-insensitive")
	}
	unc := BuildWorkspaceTree([]WorkspaceGroup{
		{Path: `\\server\share\a\x`, Exists: true},
		{Path: `\\server\share\a\y`, Exists: true},
		{Path: `\\server\share\b\z`, Exists: true},
	})
	if got, want := treePaths(unc), []string{"//server/share/a", `\\server\share\b\z`}; !reflect.DeepEqual(got, want) {
		t.Fatalf("UNC roots = %v, want %v", got, want)
	}
}

func TestWorkspaceTreeHasNoSyntheticNodesForOnePath(t *testing.T) {
	roots := BuildWorkspaceTree([]WorkspaceGroup{{Path: "/a/b/c", Exists: true}})
	if got, want := treePaths(roots), []string{"/a/b/c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
	if roots[0].Synthetic {
		t.Fatal("a single real workspace must not become synthetic")
	}
}

func TestWorkspaceTreeAncestors(t *testing.T) {
	roots := BuildWorkspaceTree([]WorkspaceGroup{
		treeTestGroup("/a", 1, nil),
		treeTestGroup("/a/b/c", 1, nil),
		treeTestGroup("/a/b/d", 1, nil),
	})
	if got, want := WorkspaceAncestors(roots, "/a/b/c"), []string{"/a/b", "/a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ancestors = %v, want %v", got, want)
	}
	if got := WorkspaceAncestors(roots, "/a"); len(got) != 0 {
		t.Fatalf("root ancestors = %v, want none", got)
	}
	if got := WorkspaceAncestors(roots, "/not/in/tree"); len(got) != 0 {
		t.Fatalf("unknown ancestors = %v, want none", got)
	}
}

// The boot home directory is not a workspace unless it is the current cwd or
// saved: with cwd inside a saved workspace the home directory stays synthetic
// and gets compressed away, leaving the same forest as the Web UI.
func TestWorkspaceTreeCompressesBootHomeWhenCwdElsewhere(t *testing.T) {
	s, _ := testState()
	s.Workspaces = []api.WorkspaceView{
		{Path: "/Users/edy/workspace/yujinping.top/cdx", Exists: true},
		{Path: "/Users/edy/workspace/nanguang-projects/single-vue", Exists: true},
	}
	s.WorkDir = "/Users/edy/workspace/yujinping.top/cdx"
	s.Threads = []ThreadRow{{ID: "t1", Cwd: "/Users/edy/orca/projects/Home", UpdatedAt: 1}}
	roots := BuildWorkspaceTree(s.WorkspaceGroups())
	if got, want := treePaths(roots), []string{"/Users/edy/workspace", "/Users/edy/orca/projects/Home"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("roots = %v, want %v", got, want)
	}
}
