package app

import (
	"context"
	"strings"

	"github.com/yujinping/cdx/api"
)

// JumpTarget is the in-conversation location a search hit scrolls to.
type JumpTarget struct {
	ThreadID  string
	TurnID    string
	ItemID    string
	Highlight bool
}

// SearchState is the in-conversation search bar.
type SearchState struct {
	Query     string
	Hits      []api.ThreadSearchHit
	Available bool
	Truncated bool
	Active    int
	Target    *JumpTarget
	Loading   bool
}

// QuickSwitch is the Cmd+K thread switcher.
type QuickSwitch struct {
	Open  bool
	Query string
	Items []ThreadRow
	Index int
}

// SearchThread runs GET /api/thread-search for the open conversation.
func (s *State) SearchThread(ctx context.Context, query string) error {
	q := strings.TrimSpace(query)
	s.Search.Query = q
	s.Search.Active = 0
	if q == "" || s.CurrentID == "" {
		s.Search.Hits = nil
		s.Search.Available = false
		s.Search.Truncated = false
		return nil
	}
	id := s.CurrentID
	s.Search.Loading = true
	resp, err := s.Backend.ThreadSearch(ctx, id, q, 0)
	s.Search.Loading = false
	if err != nil {
		return err
	}
	if s.CurrentID != id {
		return nil
	}
	s.Search.Hits = resp.Matches
	s.Search.Available = resp.Available
	s.Search.Truncated = resp.Truncated
	if s.Search.Active >= len(resp.Matches) {
		s.Search.Active = 0
	}
	return nil
}

// SearchMove moves the active hit by delta (wraps).
func (s *State) SearchMove(delta int) {
	n := len(s.Search.Hits)
	if n == 0 {
		return
	}
	s.Search.Active = (s.Search.Active + delta + n) % n
}

// JumpToHit points the conversation at the active (or given) hit. If the item
// is not in the loaded window the UI is expected to page older turns until it
// appears or HasEarlier becomes false.
func (s *State) JumpToHit(index int) (JumpTarget, bool) {
	if index < 0 || index >= len(s.Search.Hits) {
		index = s.Search.Active
	}
	if index < 0 || index >= len(s.Search.Hits) {
		return JumpTarget{}, false
	}
	s.Search.Active = index
	hit := s.Search.Hits[index]
	target := JumpTarget{ThreadID: s.CurrentID, TurnID: hit.TurnID, ItemID: hit.ItemID, Highlight: true}
	s.Search.Target = &target
	return target, true
}

// JumpToTurn sets a direct jump target (path:line link, step bar click).
func (s *State) JumpToTurn(turnID, itemID string) JumpTarget {
	target := JumpTarget{ThreadID: s.CurrentID, TurnID: turnID, ItemID: itemID, Highlight: true}
	s.Search.Target = &target
	return target
}

// ClearSearch resets the search bar and any pending jump target.
func (s *State) ClearSearch() {
	s.Search = SearchState{}
}

// ItemLoaded reports whether the jump target is already in the loaded window.
func (s *State) ItemLoaded(target JumpTarget) bool {
	if s.Current == nil {
		return false
	}
	for _, t := range s.Current.Turns {
		if target.TurnID != "" && t.ID != target.TurnID {
			continue
		}
		for _, it := range t.Items {
			if target.ItemID == "" || it.ID == target.ItemID {
				return true
			}
		}
		if target.ItemID == "" && (target.TurnID == "" || t.ID == target.TurnID) {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------- Cmd+K

// OpenQuickSwitch opens the Cmd+K thread switcher with the full list.
func (s *State) OpenQuickSwitch() {
	s.Quick = QuickSwitch{Open: true, Items: OrderThreads(s.Threads, "updated")}
}

// CloseQuickSwitch closes the switcher.
func (s *State) CloseQuickSwitch() { s.Quick = QuickSwitch{} }

// SetQuickSwitchQuery filters the switcher by title or workspace path.
func (s *State) SetQuickSwitchQuery(query string) {
	s.Quick.Query = query
	s.Quick.Index = 0
	s.Quick.Items = FilterThreads(OrderThreads(s.Threads, "updated"), query)
}

// QuickSwitchMove moves the selection by delta (wraps).
func (s *State) QuickSwitchMove(delta int) {
	n := len(s.Quick.Items)
	if n == 0 {
		return
	}
	s.Quick.Index = (s.Quick.Index + delta + n) % n
}

// QuickSwitchPick returns the selected thread id and closes the switcher.
func (s *State) QuickSwitchPick() (string, bool) {
	if !s.Quick.Open || len(s.Quick.Items) == 0 {
		return "", false
	}
	if s.Quick.Index < 0 || s.Quick.Index >= len(s.Quick.Items) {
		return "", false
	}
	id := s.Quick.Items[s.Quick.Index].ID
	s.CloseQuickSwitch()
	return id, true
}
