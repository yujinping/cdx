package app

import (
	"reflect"
	"testing"
)

func sessionThread(id string, at int64, flags func(*ThreadRow)) ThreadRow {
	row := ThreadRow{ID: id, Name: id, Cwd: "/work/alpha", UpdatedAt: at}
	if flags != nil {
		flags(&row)
	}
	return row
}

func TestWorkspaceSessionWindowLimitsAndAlwaysKeepsCurrent(t *testing.T) {
	rows := []ThreadRow{
		sessionThread("old", 1, nil),
		sessionThread("mid", 2, nil),
		sessionThread("new", 3, nil),
	}
	visible, omitted := WorkspaceSessionWindow(rows, true, 5, "old")
	if len(visible) != 3 || omitted != 0 {
		t.Fatalf("window smaller than limit = %v omitted %d", visible, omitted)
	}

	many := make([]ThreadRow, 0, 8)
	for i := 1; i <= 8; i++ {
		many = append(many, sessionThread(itoa(100+i), int64(i), nil))
	}
	visible, omitted = WorkspaceSessionWindow(many, true, 5, many[0].ID)
	if len(visible) != 5 || omitted != 3 {
		t.Fatalf("visible/omitted = %d/%d, want 5/3", len(visible), omitted)
	}
	foundCurrent := false
	for _, row := range visible {
		if row.ID == many[0].ID {
			foundCurrent = true
		}
	}
	if !foundCurrent {
		t.Fatal("current thread was hidden by the workspace limit")
	}
	visible, omitted = WorkspaceSessionWindow(many, false, 5, "")
	if len(visible) != 8 || omitted != 0 {
		t.Fatalf("disabled limit = %d/%d", len(visible), omitted)
	}
}

func TestWorkspaceSessionCountShowsShownOverCandidate(t *testing.T) {
	node := WorkspaceTreeNode{Total: 5, CandidateTotal: 8}
	count := WorkspaceSessionCount(node)
	if count.Shown != 5 || count.Candidate != 8 || !count.Truncated || count.Label != "5/8" {
		t.Fatalf("count = %+v", count)
	}
	node.Total, node.CandidateTotal = 3, 3
	if got := WorkspaceSessionCount(node); got.Truncated || got.Label != "3" {
		t.Fatalf("untruncated count = %+v", got)
	}
}

func TestAttentionGroupsFollowWebPriorityAndReadQueue(t *testing.T) {
	threads := []ThreadRow{
		sessionThread("a", 1, func(r *ThreadRow) { r.Awaiting = true; r.Running = true }),
		sessionThread("b", 2, func(r *ThreadRow) { r.Running = true; r.Unread = true }),
		sessionThread("c", 3, func(r *ThreadRow) { r.Unread = true }),
		sessionThread("d", 4, func(r *ThreadRow) { r.Unread = true }),
		sessionThread("e", 5, func(r *ThreadRow) { r.Cwd = "/work/gamma" }),
		sessionThread("idle", 6, nil),
	}
	queue := EnqueueAttentionRead(EnqueueAttentionRead(nil, "e", 3), "c", 3)
	groups := AttentionGroups(threads, "d", queue, 3)
	gotKeys := make([]string, len(groups))
	for i := range groups {
		gotKeys[i] = groups[i].Key
	}
	if want := []string{"awaiting", "running", "unread", "read"}; !reflect.DeepEqual(gotKeys, want) {
		t.Fatalf("groups = %v, want %v", gotKeys, want)
	}
	if len(groups[0].Items) != 1 || groups[0].Items[0].Thread.ID != "a" {
		t.Fatalf("awaiting = %+v", groups[0].Items)
	}
	if len(groups[1].Items) != 1 || groups[1].Items[0].Thread.ID != "b" {
		t.Fatalf("running = %+v", groups[1].Items)
	}
	unreadIDs := make([]string, len(groups[2].Items))
	for i := range groups[2].Items {
		unreadIDs[i] = groups[2].Items[i].Thread.ID
	}
	if !reflect.DeepEqual(unreadIDs, []string{"c"}) {
		t.Fatalf("unread = %v", unreadIDs)
	}
	if len(groups[3].Items) != 1 || groups[3].Items[0].Thread.ID != "e" || groups[3].Items[0].Workspace != "gamma" {
		t.Fatalf("read = %+v", groups[3].Items)
	}
}

func TestAttentionReadQueueNormalisesAndZeroClears(t *testing.T) {
	queue := EnqueueAttentionRead([]string{"a", "b"}, "c", 2)
	if !reflect.DeepEqual(queue, []string{"b", "c"}) {
		t.Fatalf("queue = %v", queue)
	}
	if got := EnqueueAttentionRead(queue, "d", 0); len(got) != 0 {
		t.Fatalf("zero-limit queue = %v", got)
	}
	if got := RemoveAttentionRead([]string{"a", "b"}, "a"); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("remove = %v", got)
	}
}

func TestAttentionGroupsHideEmptyGroupsAndCurrentUnread(t *testing.T) {
	groups := AttentionGroups(nil, "", nil, 3)
	if len(groups) != 0 {
		t.Fatalf("empty attention groups = %+v", groups)
	}
	threads := []ThreadRow{
		sessionThread("run", 1, func(r *ThreadRow) { r.Running = true }),
		sessionThread("unread", 2, func(r *ThreadRow) { r.Unread = true }),
	}
	groups = AttentionGroups(threads, "unread", nil, 3)
	if len(groups) != 1 || groups[0].Key != "running" {
		t.Fatalf("groups = %+v", groups)
	}
}
