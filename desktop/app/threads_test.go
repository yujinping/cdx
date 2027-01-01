package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/yujinping/cdx/api"
)

func TestThreadLabelAndActivityTime(t *testing.T) {
	if got := ThreadLabel(ThreadRow{Name: "  标题  "}); got != "  标题  " {
		t.Fatalf("name label = %q", got)
	}
	preview := strings.Repeat("字", 100)
	got := ThreadLabel(ThreadRow{Preview: preview})
	if r := []rune(got); len(r) != 80 {
		t.Fatalf("preview label length = %d, want 80", len(r))
	}
	if got := ThreadLabel(ThreadRow{}); got != "未命名会话" {
		t.Fatalf("empty label = %q", got)
	}
	if got := ThreadActivityTime(ThreadRow{CreatedAt: 10, UpdatedAt: 30, FirstMessageAt: 20}); got != 30 {
		t.Fatalf("activity = %d, want 30", got)
	}
	if got := ThreadActivityTime(ThreadRow{}); got != 0 {
		t.Fatalf("zero activity = %d", got)
	}
}

// app-server 的 thread 记录把时间写成 Unix 秒（可带小数），而本地行用毫秒；
// 两种都要解出来，否则 decodeThreadRow 拿不到 ID，新会话直接失败。
func TestThreadRowUnmarshalTimestamps(t *testing.T) {
	var row ThreadRow
	raw := `{"id":"t1","name":"x","createdAt":1798571616.602116,"updatedAt":1798571617.25,"firstMessageAt":1798571618}`
	if err := json.Unmarshal([]byte(raw), &row); err != nil {
		t.Fatalf("unmarshal seconds: %v", err)
	}
	if row.ID != "t1" {
		t.Fatalf("id = %q, want t1", row.ID)
	}
	if row.CreatedAt != 1798571616602 || row.UpdatedAt != 1798571617250 || row.FirstMessageAt != 1798571618000 {
		t.Fatalf("seconds timestamps = %d %d %d", row.CreatedAt, row.UpdatedAt, row.FirstMessageAt)
	}

	var ms ThreadRow
	if err := json.Unmarshal([]byte(`{"id":"t2","updatedAt":1700000000123}`), &ms); err != nil {
		t.Fatalf("unmarshal milliseconds: %v", err)
	}
	if ms.UpdatedAt != 1700000000123 {
		t.Fatalf("millisecond timestamp = %d", ms.UpdatedAt)
	}

	var empty ThreadRow
	if err := json.Unmarshal([]byte(`{"id":"t3","createdAt":null}`), &empty); err != nil {
		t.Fatalf("unmarshal null: %v", err)
	}
	if empty.CreatedAt != 0 {
		t.Fatalf("null timestamp = %d, want 0", empty.CreatedAt)
	}
}

func TestOrderThreadsUpdatedAndTitle(t *testing.T) {
	list := []ThreadRow{
		{ID: "a", Name: "会话 10", UpdatedAt: 1},
		{ID: "b", Name: "会话 2", UpdatedAt: 5},
		{ID: "c", Name: "Alpha", UpdatedAt: 3},
	}
	byTime := OrderThreads(list, "updated")
	if got := []string{byTime[0].ID, byTime[1].ID, byTime[2].ID}; strings.Join(got, ",") != "b,c,a" {
		t.Fatalf("updated order = %v", got)
	}
	byTitle := OrderThreads(list, "title")
	// "Alpha" < "会话 2" < "会话 10" (case-insensitive, numeric-aware)
	if got := []string{byTitle[0].ID, byTitle[1].ID, byTitle[2].ID}; strings.Join(got, ",") != "c,b,a" {
		t.Fatalf("title order = %v", got)
	}
}

func TestMergeAndNormalizeThreads(t *testing.T) {
	prev := ThreadRow{
		ID: "t1", Name: "旧名", Preview: "预览", Cwd: "/work",
		CreatedAt: 10, UpdatedAt: 20, FirstMessageAt: 15,
		Running: true, Unread: true,
	}
	next := ThreadRow{
		ID: "t1", Name: "", Preview: "新预览", Cwd: "",
		CreatedAt: 5, UpdatedAt: 30, FirstMessageAt: 12,
	}
	merged := MergeThreadRecord(prev, next)
	if merged.Name != "旧名" || merged.Preview != "新预览" || merged.Cwd != "/work" {
		t.Fatalf("merged fields = %+v", merged)
	}
	if merged.CreatedAt != 10 || merged.UpdatedAt != 30 || merged.FirstMessageAt != 15 {
		t.Fatalf("merged timestamps = %+v", merged)
	}
	if !merged.Running || !merged.Unread {
		t.Fatalf("runtime flags lost: %+v", merged)
	}

	rows := NormalizeThreads([]ThreadRow{
		{ID: "a", Name: "A", UpdatedAt: 1},
		{ID: ""},
		{ID: "b", Name: "B"},
		{ID: "a", Name: "A2", UpdatedAt: 9},
	})
	if len(rows) != 2 || rows[0].ID != "a" || rows[0].Name != "A2" || rows[0].UpdatedAt != 9 {
		t.Fatalf("normalized = %+v", rows)
	}
}

func TestFilterThreadsAndNextThreadID(t *testing.T) {
	list := []ThreadRow{
		{ID: "a", Name: "Fix Login", Cwd: "/work/app"},
		{ID: "b", Name: "重构内核", Cwd: "/work/cdx"},
		{ID: "c", Preview: "hello world", Cwd: "/tmp"},
	}
	if got := FilterThreads(list, "LOGIN"); len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("filter by name = %+v", got)
	}
	if got := FilterThreads(list, "cdx"); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("filter by cwd = %+v", got)
	}
	if got := FilterThreads(list, "  "); len(got) != 3 {
		t.Fatalf("blank filter = %d", len(got))
	}
	if got := NextThreadID(list, "b", -1); got != "a" {
		t.Fatalf("prev = %q", got)
	}
	if got := NextThreadID(list, "b", 1); got != "c" {
		t.Fatalf("next = %q", got)
	}
	if got := NextThreadID(list, "a", -1); got != "" {
		t.Fatalf("edge prev = %q", got)
	}
	if got := NextThreadID(list, "c", 1); got != "" {
		t.Fatalf("edge next = %q", got)
	}
	if got := NextThreadID(list, "", 1); got != "a" {
		t.Fatalf("empty current = %q", got)
	}
	if got := NextThreadID(nil, "a", 1); got != "" {
		t.Fatalf("empty list = %q", got)
	}
}

func TestTitlePolicy(t *testing.T) {
	cases := []struct {
		text     string
		enabled  bool
		hasImage bool
		want     bool
	}{
		{"好的", true, false, true},
		{"好的。", true, false, true},
		{"  OK  ", true, false, true},
		{"好的", false, false, false},
		{"好的", true, true, false},
		{"好的\n```go\nx\n```", true, false, false},
		{"> 好的", true, false, false},
		{"帮我重构这个模块", true, false, false},
		{"", true, false, false},
	}
	for _, c := range cases {
		if got := ShouldKeepTitle(c.text, c.enabled, c.hasImage); got != c.want {
			t.Errorf("ShouldKeepTitle(%q,%v,%v) = %v, want %v", c.text, c.enabled, c.hasImage, got, c.want)
		}
	}

	title := TitleFromQuestion("\n\n```go\npackage main\n```\n  修复   登录  bug  ")
	if title != "修复 登录 bug" {
		t.Fatalf("title = %q", title)
	}
	long := strings.Repeat("长", 50)
	if got := []rune(TitleFromQuestion(long)); len(got) != 40 {
		t.Fatalf("long title runes = %d", len(got))
	}
}

func TestLoadThreadsPagingAndRefresh(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"
	s.Threads = []ThreadRow{{ID: "t1", Name: "当前"}, {ID: "run", Name: "运行中", Running: true}}

	page := 0
	b.threadsFn = func(_ context.Context, q ThreadsQuery) (api.ThreadsResponse, error) {
		page++
		switch page {
		case 1:
			if q.Cursor != "" || q.Limit != 50 || q.Archived {
				t.Fatalf("first query = %+v", q)
			}
			return api.ThreadsResponse{
				OK:         true,
				Data:       []json.RawMessage{json.RawMessage(`{"id":"t2","name":"二","updatedAt":2}`), json.RawMessage(`{"id":"t1","name":"新名","updatedAt":9}`)},
				NextCursor: json.RawMessage(`"cur-1"`),
				ReadStates: map[string]json.RawMessage{"t2": json.RawMessage(`1`)},
			}, nil
		case 2:
			if q.Cursor != "cur-1" {
				t.Fatalf("second query cursor = %q", q.Cursor)
			}
			return api.ThreadsResponse{
				OK:   true,
				Data: []json.RawMessage{json.RawMessage(`{"id":"t3","name":"三","updatedAt":1}`)},
			}, nil
		default:
			return api.ThreadsResponse{OK: true}, nil
		}
	}

	if err := s.LoadThreads(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	// reset keeps the open thread and running rows, merges the refreshed t1.
	ids := []string{}
	for _, row := range s.Threads {
		ids = append(ids, row.ID)
	}
	if !strings.Contains(strings.Join(ids, ","), "t2") || !strings.Contains(strings.Join(ids, ","), "run") {
		t.Fatalf("threads after reset = %v", ids)
	}
	if row := s.ThreadByID("t1"); row == nil || row.Name != "新名" {
		t.Fatalf("t1 row = %+v", row)
	}
	if row := s.ThreadByID("run"); row == nil || !row.Running {
		t.Fatalf("running row lost after reset: %+v", row)
	}
	if !s.ThreadsHasMore || s.ThreadsCursor != "cur-1" {
		t.Fatalf("cursor = %q hasMore=%v", s.ThreadsCursor, s.ThreadsHasMore)
	}
	if string(s.readStates["t2"]) != "1" {
		t.Fatalf("readStates = %v", s.readStates)
	}

	if err := s.LoadMoreThreads(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.ThreadByID("t3") == nil || s.ThreadsHasMore {
		t.Fatalf("after load more: t3=%v hasMore=%v", s.ThreadByID("t3"), s.ThreadsHasMore)
	}
	if err := s.LoadMoreThreads(context.Background()); err != nil || page != 2 {
		t.Fatalf("load more without cursor should be no-op: err=%v page=%d", err, page)
	}
}

func TestLoadThreadsErrorToasts(t *testing.T) {
	b := &fakeBackend{threadsFn: func(context.Context, ThreadsQuery) (api.ThreadsResponse, error) {
		return api.ThreadsResponse{}, errTest
	}}
	s := newTestState(t, b)
	if err := s.LoadThreads(context.Background(), true); err == nil {
		t.Fatal("expected error")
	}
	if len(s.Toasts) == 0 {
		t.Fatal("expected failure toast")
	}
}

func TestUnreadBadgeAndWindowTitle(t *testing.T) {
	s, _ := testState()
	s.Threads = []ThreadRow{{ID: "t1"}, {ID: "t2", Running: true}, {ID: "t3"}}
	// turn/completed for a background thread marks it unread.
	s.ApplyEvent(notification("turn/completed", "t2", map[string]any{
		"threadId": "t2",
		"turn":     map[string]any{"id": "x", "status": "completed"},
	}))
	if s.ThreadByID("t2").Unread != true {
		t.Fatal("background thread should be unread")
	}
	if s.Unread != 1 || s.AttentionBadge() != "●" {
		t.Fatalf("unread=%d badge=%q", s.Unread, s.AttentionBadge())
	}
	if s.WindowTitle() != "● CDX" {
		t.Fatalf("window title = %q", s.WindowTitle())
	}

	s.ApplyEvent(notification("turn/completed", "t3", map[string]any{
		"threadId": "t3",
		"turn":     map[string]any{"id": "y", "status": "completed"},
	}))
	if s.Unread != 2 || s.AttentionBadge() != "●2" || s.WindowTitle() != "●2 CDX" {
		t.Fatalf("unread=%d badge=%q title=%q", s.Unread, s.AttentionBadge(), s.WindowTitle())
	}

	s.MarkThreadRead("t2")
	if s.Unread != 1 {
		t.Fatalf("unread after read = %d", s.Unread)
	}

	s.Unread = 0
	s.AddPending(apiPending(1, "item/commandExecution/requestApproval", "t1"))
	if s.AttentionBadge() != "●" {
		t.Fatalf("pending badge = %q", s.AttentionBadge())
	}
	s.Pending = nil
	if s.AttentionBadge() != "" || s.WindowTitle() != "CDX" {
		t.Fatalf("idle badge=%q title=%q", s.AttentionBadge(), s.WindowTitle())
	}
}

func TestWorkspaceGroups(t *testing.T) {
	s, _ := testState()
	s.Workspaces = []api.WorkspaceView{{Path: "/work", Pinned: true, Exists: true}, {Path: "/hidden", Exists: true}}
	s.Hidden = []string{"/hidden"}
	s.WorkDir = "/work"
	s.Threads = []ThreadRow{
		{ID: "a", Name: "A", Cwd: "/work", UpdatedAt: 10},
		{ID: "b", Name: "B", Cwd: "/other", UpdatedAt: 20},
	}
	groups := s.WorkspaceGroups()
	found := map[string]WorkspaceGroup{}
	for _, g := range groups {
		found[g.Path] = g
	}
	if _, ok := found["/hidden"]; ok {
		t.Fatal("hidden workspace should be skipped")
	}
	if g := found["/work"]; !g.Pinned || len(g.Threads) != 1 || g.Threads[0].ID != "a" {
		t.Fatalf("/work group = %+v", g)
	}
	if g := found["/other"]; len(g.Threads) != 1 || g.Threads[0].ID != "b" {
		t.Fatalf("/other group = %+v", g)
	}

	// Searching reveals hidden workspaces.
	s.SetSearchQuery("B")
	if len(s.WorkspaceGroups()) == 0 {
		t.Fatal("search should keep groups")
	}
	s.SetSearchQuery("")
	s.SetArchivedFilter("only")
	if found := s.WorkspaceGroups(); !containsPath(found, "/hidden") {
		t.Fatalf("archived-only should reveal hidden workspaces: %+v", found)
	}
}

func containsPath(groups []WorkspaceGroup, path string) bool {
	for _, g := range groups {
		if g.Path == path {
			return true
		}
	}
	return false
}

func TestVisibleThreadsSortAndSearch(t *testing.T) {
	s, _ := testState()
	s.Threads = []ThreadRow{
		{ID: "a", Name: "Beta", UpdatedAt: 1},
		{ID: "b", Name: "Alpha", UpdatedAt: 2},
	}
	s.SetSortMode("title")
	vis := s.VisibleThreads()
	if len(vis) != 2 || vis[0].ID != "b" {
		t.Fatalf("title sorted = %+v", vis)
	}
	s.SetSearchQuery("bet")
	vis = s.VisibleThreads()
	if len(vis) != 1 || vis[0].ID != "a" {
		t.Fatalf("filtered = %+v", vis)
	}
	s.SetSortMode("garbage")
	if s.SortMode != "updated" {
		t.Fatalf("invalid sort mode = %q", s.SortMode)
	}
	s.SetArchivedFilter("garbage")
	if s.ArchivedFilter != "hide" {
		t.Fatalf("invalid archived filter = %q", s.ArchivedFilter)
	}
}

func TestUpsertThreadAndCurrentThread(t *testing.T) {
	s, _ := testState()
	row := s.CurrentThread()
	if row == nil || row.ID != "t1" {
		t.Fatalf("current thread = %+v", row)
	}
	s.UpsertThread(ThreadRow{ID: "new", Name: "新", Cwd: "/work"})
	if s.Threads[0].ID != "new" {
		t.Fatalf("upsert should prepend: %+v", s.Threads)
	}
	s.UpsertThread(ThreadRow{ID: "new", Name: "改名"})
	if s.ThreadByID("new").Name != "改名" {
		t.Fatalf("upsert merge failed: %+v", s.ThreadByID("new"))
	}
	s.UpsertThread(ThreadRow{ID: ""})
	if len(s.Threads) != 2 {
		t.Fatalf("empty id should be ignored: %+v", s.Threads)
	}
}

// The server already filtered the list by the search term; the sidebar must
// not run a second local filter that drops rows the server returned (the
// current and running rows are kept on purpose).
func TestWorkspaceGroupsSkipsLocalSearchFilter(t *testing.T) {
	s, _ := testState()
	s.Workspaces = []api.WorkspaceView{{Path: "/work", Exists: true}}
	s.WorkDir = "/work"
	s.SearchQuery = "match"
	s.CurrentID = "b"
	s.Threads = []ThreadRow{
		{ID: "a", Name: "match here", Cwd: "/work", UpdatedAt: 3},
		{ID: "b", Name: "当前会话", Cwd: "/work", UpdatedAt: 2},
		{ID: "c", Name: "运行中", Cwd: "/work", UpdatedAt: 1, Running: true},
	}
	groups := s.WorkspaceGroups()
	if len(groups) != 1 {
		t.Fatalf("groups = %+v", groups)
	}
	if len(groups[0].Threads) != 3 {
		t.Fatalf("workspace rows = %+v, want all three server rows", groups[0].Threads)
	}
}

// Workspace paths are ordered by updatedAt, like Web's threadGroups(): saved
// workspaces, then the current cwd, then the remaining cwds newest first.
func TestWorkspaceGroupsOrdersThreadCwdsByUpdatedAt(t *testing.T) {
	s, _ := testState()
	s.Workspaces = []api.WorkspaceView{{Path: "/saved", Exists: true}}
	s.WorkDir = "/cwd"
	s.Threads = []ThreadRow{
		// A bigger createdAt must not outrank a newer updatedAt.
		{ID: "a", Cwd: "/early", UpdatedAt: 5, CreatedAt: 1000},
		{ID: "b", Cwd: "/late", UpdatedAt: 10},
	}
	var got []string
	for _, g := range s.WorkspaceGroups() {
		got = append(got, g.Path)
	}
	want := []string{"/saved", "/cwd", "/late", "/early"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("paths = %v, want %v", got, want)
	}
}
