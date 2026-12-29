package app

import (
	"context"
	"testing"

	"github.com/yujinping/cdx/api"
)

func TestSearchThread(t *testing.T) {
	b := &fakeBackend{}
	s := newTestState(t, b)
	s.CurrentID = "t1"

	hits := []api.ThreadSearchHit{
		{TurnID: "turn1", ItemID: "item1", Role: "user", Snippet: "hello"},
		{TurnID: "turn2", ItemID: "item2", Role: "assistant", Snippet: "world"},
	}
	var gotQuery, gotThread string
	var gotLimit int
	b.searchFn = func(_ context.Context, threadID, query string, limit int) (api.ThreadSearchResponse, error) {
		gotThread, gotQuery, gotLimit = threadID, query, limit
		return api.ThreadSearchResponse{OK: true, Available: true, Truncated: true, Matches: hits}, nil
	}
	if err := s.SearchThread(context.Background(), "  hello  "); err != nil {
		t.Fatal(err)
	}
	if gotThread != "t1" || gotQuery != "hello" || gotLimit != 0 {
		t.Fatalf("call = %q %q %d", gotThread, gotQuery, gotLimit)
	}
	if s.Search.Query != "hello" || len(s.Search.Hits) != 2 || !s.Search.Available || !s.Search.Truncated {
		t.Fatalf("search = %+v", s.Search)
	}
	if s.Search.Loading {
		t.Fatal("loading not cleared")
	}

	// Empty query clears state and does not call the backend.
	before := b.searchCalls
	if err := s.SearchThread(context.Background(), "   "); err != nil {
		t.Fatal(err)
	}
	if b.searchCalls != before {
		t.Fatal("empty query hit backend")
	}
	if s.Search.Query != "" || s.Search.Hits != nil || s.Search.Available || s.Search.Truncated {
		t.Fatalf("cleared search = %+v", s.Search)
	}

	// Error: loading is cleared, error returned.
	b.searchFn = func(context.Context, string, string, int) (api.ThreadSearchResponse, error) {
		return api.ThreadSearchResponse{}, errTest
	}
	if err := s.SearchThread(context.Background(), "x"); err == nil {
		t.Fatal("expected error")
	}
	if s.Search.Loading {
		t.Fatal("loading stuck after error")
	}

	// Stale response for a previous thread is discarded.
	b.searchFn = func(context.Context, string, string, int) (api.ThreadSearchResponse, error) {
		s.CurrentID = "t2"
		return api.ThreadSearchResponse{OK: true, Matches: hits}, nil
	}
	if err := s.SearchThread(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if len(s.Search.Hits) != 0 {
		t.Fatalf("stale hits applied = %+v", s.Search.Hits)
	}

	// No current thread: clears without calling backend.
	s.CurrentID = ""
	before = b.searchCalls
	if err := s.SearchThread(context.Background(), "x"); err != nil {
		t.Fatal(err)
	}
	if b.searchCalls != before {
		t.Fatal("no-thread search hit backend")
	}
}

func TestSearchMoveAndJump(t *testing.T) {
	s, _ := testState()
	s.Search.Hits = []api.ThreadSearchHit{
		{TurnID: "turn1", ItemID: "i1"},
		{TurnID: "turn2", ItemID: "i2"},
		{TurnID: "turn3", ItemID: "i3"},
	}
	s.SearchMove(1)
	if s.Search.Active != 1 {
		t.Fatalf("active = %d", s.Search.Active)
	}
	s.SearchMove(2)
	if s.Search.Active != 0 {
		t.Fatalf("wrap forward = %d", s.Search.Active)
	}
	s.SearchMove(-1)
	if s.Search.Active != 2 {
		t.Fatalf("wrap back = %d", s.Search.Active)
	}
	// Empty hits: no-op.
	empty := newTestState(t, &fakeBackend{})
	empty.SearchMove(1)
	if empty.Search.Active != 0 {
		t.Fatalf("empty active = %d", empty.Search.Active)
	}

	// JumpToHit with explicit index.
	target, ok := s.JumpToHit(1)
	if !ok || target.TurnID != "turn2" || target.ItemID != "i2" || !target.Highlight || target.ThreadID != "t1" {
		t.Fatalf("target = %+v ok=%v", target, ok)
	}
	if s.Search.Active != 1 || s.Search.Target == nil || s.Search.Target.TurnID != "turn2" {
		t.Fatalf("jump state = %+v", s.Search)
	}
	// Invalid index falls back to Active.
	target, ok = s.JumpToHit(-1)
	if !ok || target.TurnID != "turn2" {
		t.Fatalf("fallback target = %+v ok=%v", target, ok)
	}
	// No hits at all.
	s.Search.Hits = nil
	if _, ok := s.JumpToHit(0); ok {
		t.Fatal("jump without hits succeeded")
	}
	// JumpToTurn sets direct target.
	jt := s.JumpToTurn("turnX", "itemX")
	if jt.TurnID != "turnX" || jt.ItemID != "itemX" || !jt.Highlight || s.Search.Target == nil {
		t.Fatalf("jump to turn = %+v", jt)
	}
	s.ClearSearch()
	if s.Search.Query != "" || s.Search.Target != nil || s.Search.Hits != nil {
		t.Fatalf("clear search = %+v", s.Search)
	}
}

func TestItemLoaded(t *testing.T) {
	s, _ := testState()
	s.Current = &Conversation{ThreadID: "t1", Turns: []Turn{
		{ID: "turn1", Items: []Item{{ID: "i1"}}},
		{ID: "turn2", Items: []Item{{ID: "i2"}}},
	}}
	if !s.ItemLoaded(JumpTarget{TurnID: "turn1", ItemID: "i1"}) {
		t.Fatal("loaded item not found")
	}
	if s.ItemLoaded(JumpTarget{TurnID: "turn1", ItemID: "i2"}) {
		t.Fatal("wrong turn matched")
	}
	if s.ItemLoaded(JumpTarget{TurnID: "turn3", ItemID: "i3"}) {
		t.Fatal("missing turn matched")
	}
	// Item-only target matches wherever it is.
	if !s.ItemLoaded(JumpTarget{ItemID: "i2"}) {
		t.Fatal("item-only target not found")
	}
	// Turn-only target matches when the turn exists.
	if !s.ItemLoaded(JumpTarget{TurnID: "turn2"}) {
		t.Fatal("turn-only target not found")
	}
	s.Current = nil
	if s.ItemLoaded(JumpTarget{TurnID: "turn1", ItemID: "i1"}) {
		t.Fatal("nil conversation should not load")
	}
}

func TestQuickSwitch(t *testing.T) {
	s, _ := testState()
	s.Threads = []ThreadRow{
		{ID: "t1", Name: "Alpha", Cwd: "/work/a", UpdatedAt: 100},
		{ID: "t2", Name: "Beta", Cwd: "/work/b", UpdatedAt: 300},
		{ID: "t3", Name: "Gamma", Cwd: "/other/c", UpdatedAt: 200},
	}
	s.OpenQuickSwitch()
	if !s.Quick.Open || len(s.Quick.Items) != 3 {
		t.Fatalf("quick = %+v", s.Quick)
	}
	// Default order is updated descending.
	if s.Quick.Items[0].ID != "t2" || s.Quick.Items[1].ID != "t3" || s.Quick.Items[2].ID != "t1" {
		t.Fatalf("order = %+v", s.Quick.Items)
	}
	s.SetQuickSwitchQuery("be")
	if len(s.Quick.Items) != 1 || s.Quick.Items[0].ID != "t2" || s.Quick.Index != 0 {
		t.Fatalf("title filter = %+v", s.Quick)
	}
	// Workspace path filter.
	s.SetQuickSwitchQuery("/other")
	if len(s.Quick.Items) != 1 || s.Quick.Items[0].ID != "t3" {
		t.Fatalf("path filter = %+v", s.Quick.Items)
	}
	s.SetQuickSwitchQuery("")
	if len(s.Quick.Items) != 3 {
		t.Fatalf("cleared filter = %+v", s.Quick.Items)
	}
	s.QuickSwitchMove(1)
	if s.Quick.Index != 1 {
		t.Fatalf("index = %d", s.Quick.Index)
	}
	s.QuickSwitchMove(2)
	if s.Quick.Index != 0 {
		t.Fatalf("wrap = %d", s.Quick.Index)
	}
	s.QuickSwitchMove(-1)
	if s.Quick.Index != 2 {
		t.Fatalf("back wrap = %d", s.Quick.Index)
	}
	id, ok := s.QuickSwitchPick()
	if !ok || id != "t1" {
		t.Fatalf("pick = %q %v", id, ok)
	}
	if s.Quick.Open || len(s.Quick.Items) != 0 {
		t.Fatalf("pick did not close = %+v", s.Quick)
	}
	if _, ok := s.QuickSwitchPick(); ok {
		t.Fatal("pick when closed should fail")
	}
	s.OpenQuickSwitch()
	s.SetQuickSwitchQuery("zzz")
	if _, ok := s.QuickSwitchPick(); ok {
		t.Fatal("pick with no items should fail")
	}
	s.OpenQuickSwitch()
	s.CloseQuickSwitch()
	if s.Quick.Open {
		t.Fatal("close did not close")
	}
}
