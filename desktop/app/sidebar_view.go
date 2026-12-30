package app

import "sort"

const (
	ViewModeTree      = "tree"
	ViewModeWorkspace = "workspace"
	ViewModeAttention = "attention"
)

var workspaceSessionLimitCounts = map[int]bool{5: true, 10: true, 15: true, 20: true}

// NormalizeWorkspaceSessionLimit applies the Web-side defaults: disabled by
// default and only 5/10/15/20 are valid counts.
func NormalizeWorkspaceSessionLimit(enabled bool, count int) (bool, int) {
	if !workspaceSessionLimitCounts[count] {
		count = 10
	}
	return enabled, count
}

// WorkspaceSessionWindow keeps the newest N candidates while never hiding the
// current thread. The original row order is preserved; sorting happens later.
func WorkspaceSessionWindow(list []ThreadRow, enabled bool, count int, currentID string) ([]ThreadRow, int) {
	_, count = NormalizeWorkspaceSessionLimit(enabled, count)
	if !enabled {
		return append([]ThreadRow(nil), list...), 0
	}
	type ranked struct {
		index int
		at    int64
	}
	rankedRows := make([]ranked, len(list))
	for i := range list {
		rankedRows[i] = ranked{index: i, at: ThreadActivityTime(list[i])}
	}
	sort.SliceStable(rankedRows, func(i, j int) bool { return rankedRows[i].at > rankedRows[j].at })
	selected := make(map[int]bool, count+1)
	for i := 0; i < len(rankedRows) && i < count; i++ {
		selected[rankedRows[i].index] = true
	}
	current := -1
	for i := range list {
		if currentID != "" && list[i].ID == currentID {
			current = i
			break
		}
	}
	if current >= 0 {
		selected[current] = true
	}
	for len(selected) > count {
		oldest := -1
		var oldestAt int64
		for index := range selected {
			if index == current {
				continue
			}
			at := ThreadActivityTime(list[index])
			if oldest < 0 || at < oldestAt || (at == oldestAt && index < oldest) {
				oldest, oldestAt = index, at
			}
		}
		if oldest < 0 {
			break
		}
		delete(selected, oldest)
	}
	visible := make([]ThreadRow, 0, len(selected))
	for i := range list {
		if selected[i] {
			visible = append(visible, list[i])
		}
	}
	return visible, len(list) - len(visible)
}

// WorkspaceSessionCount is the sidebar count label: shown/candidate when the
// per-workspace session limit hid anything, otherwise the plain total.
type WorkspaceSessionCountValue struct {
	Shown     int
	Candidate int
	Truncated bool
	Label     string
}

func WorkspaceSessionCount(node WorkspaceTreeNode) WorkspaceSessionCountValue {
	shown := node.Total
	candidate := node.CandidateTotal
	if candidate < shown {
		candidate = shown
	}
	out := WorkspaceSessionCountValue{Shown: shown, Candidate: candidate, Truncated: candidate > shown, Label: itoa(shown)}
	if out.Truncated {
		out.Label = itoa(shown) + "/" + itoa(candidate)
	}
	return out
}

// EnqueueAttentionRead moves an id to the tail of the bounded read queue.
func EnqueueAttentionRead(queue []string, id string, limit int) []string {
	if id == "" {
		return trimAttentionReadQueue(queue, limit)
	}
	if limit < 0 {
		limit = 3
	}
	if limit > 9 {
		limit = 9
	}
	if limit == 0 {
		return []string{}
	}
	next := make([]string, 0, len(queue)+1)
	for _, existing := range queue {
		if existing != id {
			next = append(next, existing)
		}
	}
	next = append(next, id)
	if len(next) > limit {
		next = next[len(next)-limit:]
	}
	return next
}

func trimAttentionReadQueue(queue []string, limit int) []string {
	if limit < 0 {
		limit = 3
	}
	if limit > 9 {
		limit = 9
	}
	if limit == 0 || len(queue) == 0 {
		return []string{}
	}
	if len(queue) > limit {
		queue = queue[len(queue)-limit:]
	}
	return append([]string(nil), queue...)
}

// RemoveAttentionRead removes an id from the read queue.
func RemoveAttentionRead(queue []string, id string) []string {
	out := make([]string, 0, len(queue))
	for _, existing := range queue {
		if existing != id {
			out = append(out, existing)
		}
	}
	return out
}

// AttentionEntry is a thread row in the attention view.
type AttentionEntry struct {
	Thread    ThreadRow
	Workspace string
}

// AttentionGroup is one priority section in the attention view.
type AttentionGroup struct {
	Key   string
	Label string
	Items []AttentionEntry
}

// AttentionGroups builds the same four priority groups as
// public/attentionview.js. Empty groups are omitted.
func AttentionGroups(threads []ThreadRow, currentID string, readQueue []string, limit int) []AttentionGroup {
	awaiting := make([]AttentionEntry, 0)
	running := make([]AttentionEntry, 0)
	unread := make([]AttentionEntry, 0)
	higher := map[string]bool{}
	for _, thread := range threads {
		if thread.ID == "" {
			continue
		}
		entry := AttentionEntry{Thread: thread, Workspace: WorkspaceName(thread.Cwd)}
		switch {
		case thread.Awaiting:
			awaiting = append(awaiting, entry)
			higher[thread.ID] = true
		case thread.Running:
			running = append(running, entry)
			higher[thread.ID] = true
		case thread.Unread && thread.ID != currentID:
			unread = append(unread, entry)
			higher[thread.ID] = true
		}
	}
	read := make([]AttentionEntry, 0)
	if limit < 0 {
		limit = 3
	}
	if limit > 9 {
		limit = 9
	}
	if limit > 0 {
		byID := make(map[string]ThreadRow, len(threads))
		for _, thread := range threads {
			if thread.ID != "" {
				byID[thread.ID] = thread
			}
		}
		ids := make([]string, 0, len(readQueue))
		seen := map[string]bool{}
		for _, id := range readQueue {
			if seen[id] || higher[id] {
				continue
			}
			if _, ok := byID[id]; !ok {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
		if len(ids) > limit {
			ids = ids[len(ids)-limit:]
		}
		for _, id := range ids {
			thread := byID[id]
			read = append(read, AttentionEntry{Thread: thread, Workspace: WorkspaceName(thread.Cwd)})
		}
	}
	all := []AttentionGroup{
		{Key: "awaiting", Label: "等你处理", Items: awaiting},
		{Key: "running", Label: "运行中", Items: running},
		{Key: "unread", Label: "刚完成未看", Items: unread},
		{Key: "read", Label: "已读", Items: read},
	}
	out := make([]AttentionGroup, 0, len(all))
	for _, group := range all {
		if len(group.Items) > 0 {
			out = append(out, group)
		}
	}
	return out
}
