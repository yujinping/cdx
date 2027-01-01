package app

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// ThreadRow is one conversation in the sidebar. The JSON tags mirror the
// app-server `thread/list` record; runtime metadata never comes from the wire.
type ThreadRow struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Preview        string          `json:"preview"`
	Cwd            string          `json:"cwd"`
	CreatedAt      int64           `json:"createdAt"`
	UpdatedAt      int64           `json:"updatedAt"`
	FirstMessageAt int64           `json:"firstMessageAt"`
	Status         json.RawMessage `json:"status"`

	// Runtime metadata (folded from thread/status/changed and turn/* events).
	Running  bool `json:"-"`
	Awaiting bool `json:"-"`
	Unread   bool `json:"-"`
}

// UnmarshalJSON decodes one app-server thread record. The app-server sends
// timestamps as (fractional) Unix seconds while rows we build locally use
// milliseconds; both are accepted and normalised to milliseconds with the
// same heuristic as the Web UI's relTime (anything below 1e12 is seconds).
func (t *ThreadRow) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID             string          `json:"id"`
		Name           string          `json:"name"`
		Preview        string          `json:"preview"`
		Cwd            string          `json:"cwd"`
		CreatedAt      json.Number     `json:"createdAt"`
		UpdatedAt      json.Number     `json:"updatedAt"`
		FirstMessageAt json.Number     `json:"firstMessageAt"`
		Status         json.RawMessage `json:"status"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*t = ThreadRow{
		ID:             raw.ID,
		Name:           raw.Name,
		Preview:        raw.Preview,
		Cwd:            raw.Cwd,
		CreatedAt:      threadTimeMs(raw.CreatedAt),
		UpdatedAt:      threadTimeMs(raw.UpdatedAt),
		FirstMessageAt: threadTimeMs(raw.FirstMessageAt),
		Status:         raw.Status,
	}
	return nil
}

// threadTimeMs converts an app-server timestamp (Unix seconds, possibly
// fractional) or one of our millisecond timestamps into milliseconds.
func threadTimeMs(n json.Number) int64 {
	if n == "" {
		return 0
	}
	v, err := n.Float64()
	if err != nil || v <= 0 {
		return 0
	}
	if v < 1e12 {
		v *= 1000
	}
	return int64(v)
}

// ThreadActivityTime is the max of the three timestamps; 0 when unknown.
func ThreadActivityTime(t ThreadRow) int64 {
	max := int64(0)
	for _, v := range []int64{t.UpdatedAt, t.CreatedAt, t.FirstMessageAt} {
		if v > max {
			max = v
		}
	}
	return max
}

// ThreadLabel is the display title: name, else the first 80 runes of preview,
// else the untitled placeholder.
func ThreadLabel(t ThreadRow) string {
	if strings.TrimSpace(t.Name) != "" {
		return t.Name
	}
	if r := []rune(strings.TrimSpace(t.Preview)); len(r) > 0 {
		if len(r) > 80 {
			r = r[:80]
		}
		return string(r)
	}
	return "未命名会话"
}

// MergeThreadRecord fills missing display fields from prev and keeps the
// newest timestamp. Runtime flags (running/awaiting/unread) are preserved
// because server records never carry them.
func MergeThreadRecord(prev, next ThreadRow) ThreadRow {
	if prev.ID == "" {
		return next
	}
	if next.ID == "" {
		return prev
	}
	out := prev
	out.ID = next.ID
	if next.Name != "" {
		out.Name = next.Name
	}
	if next.Preview != "" {
		out.Preview = next.Preview
	}
	if next.Cwd != "" {
		out.Cwd = next.Cwd
	}
	if len(next.Status) > 0 && string(next.Status) != "null" {
		out.Status = next.Status
	}
	out.CreatedAt = maxInt64(prev.CreatedAt, next.CreatedAt)
	out.UpdatedAt = maxInt64(prev.UpdatedAt, next.UpdatedAt)
	out.FirstMessageAt = maxInt64(prev.FirstMessageAt, next.FirstMessageAt)
	return out
}

// NormalizeThreads de-duplicates by ID, merging later records into earlier
// ones so the first occurrence keeps its position.
func NormalizeThreads(list []ThreadRow) []ThreadRow {
	rows := make([]ThreadRow, 0, len(list))
	at := make(map[string]int, len(list))
	for _, t := range list {
		if t.ID == "" {
			continue
		}
		if i, ok := at[t.ID]; ok {
			rows[i] = MergeThreadRecord(rows[i], t)
		} else {
			at[t.ID] = len(rows)
			rows = append(rows, t)
		}
	}
	return rows
}

// OrderThreads sorts a copy: "title" orders by label (numeric-aware,
// case-insensitive, Chinese-friendly byte order), anything else by activity
// time descending. Both are stable.
func OrderThreads(list []ThreadRow, mode string) []ThreadRow {
	rows := make([]ThreadRow, len(list))
	copy(rows, list)
	if mode == "title" {
		sort.SliceStable(rows, func(i, j int) bool {
			return compareNames(ThreadLabel(rows[i]), ThreadLabel(rows[j])) < 0
		})
		return rows
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return ThreadActivityTime(rows[i]) > ThreadActivityTime(rows[j])
	})
	return rows
}

// compareNames approximates JS localeCompare('zh', {numeric:true,
// sensitivity:'base'}): case-insensitive, digit runs compare numerically, and
// non-digits compare by rune. Marked as a documented divergence from ICU
// collation in e2e/parity notes.
func compareNames(a, b string) int {
	ar := []rune(strings.ToLower(a))
	br := []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ar) && j < len(br) {
		ad, bd := unicode.IsDigit(ar[i]), unicode.IsDigit(br[j])
		if ad && bd {
			si, sj := i, j
			for i < len(ar) && unicode.IsDigit(ar[i]) {
				i++
			}
			for j < len(br) && unicode.IsDigit(br[j]) {
				j++
			}
			an := strings.TrimLeft(string(ar[si:i]), "0")
			bn := strings.TrimLeft(string(br[sj:j]), "0")
			if len(an) != len(bn) {
				if len(an) < len(bn) {
					return -1
				}
				return 1
			}
			if an != bn {
				if an < bn {
					return -1
				}
				return 1
			}
			continue
		}
		if ar[i] != br[j] {
			if ar[i] < br[j] {
				return -1
			}
			return 1
		}
		i++
		j++
	}
	switch {
	case i < len(ar):
		return 1
	case j < len(br):
		return -1
	}
	return 0
}

// decodeThreadRows decodes raw thread records, skipping malformed entries.
func decodeThreadRows(raw []json.RawMessage) []ThreadRow {
	rows := make([]ThreadRow, 0, len(raw))
	for _, item := range raw {
		var t ThreadRow
		if err := json.Unmarshal(item, &t); err != nil || t.ID == "" {
			continue
		}
		rows = append(rows, t)
	}
	return rows
}

// decodeThreadRow decodes one thread record.
func decodeThreadRow(raw json.RawMessage) (ThreadRow, bool) {
	var t ThreadRow
	if err := json.Unmarshal(raw, &t); err != nil || t.ID == "" {
		return ThreadRow{}, false
	}
	return t, true
}

// cursorString turns a JSON cursor (string or null) into a plain string.
func cursorString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "null" || trimmed == `""` {
		return ""
	}
	return trimmed
}

// statusFlags parses a thread status object into running/awaiting flags.
func statusFlags(raw json.RawMessage) (running, awaiting bool) {
	if len(raw) == 0 {
		return false, false
	}
	var st struct {
		Type        string   `json:"type"`
		ActiveFlags []string `json:"activeFlags"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return false, false
	}
	if st.Type != "active" {
		return false, false
	}
	running = true
	for _, f := range st.ActiveFlags {
		if f == "waitingOnApproval" || f == "waitingOnUserInput" {
			awaiting = true
		}
	}
	return running, awaiting
}

// ------------------------------------------------------------- title policy

var shortCommands = map[string]bool{
	"好": true, "好的": true, "可以": true, "行": true, "继续": true, "批准": true,
	"同意": true, "确认": true, "是": true, "是的": true, "收到": true,
	"ok": true, "okay": true, "yes": true, "continue": true, "approve": true,
	"approved": true, "confirm": true, "confirmed": true,
	"go ahead": true, "please go ahead": true, "proceed": true,
}

const titlePunct = "，。.!！?？、,;；:：…"

// ShouldKeepTitle reports whether a short instruction should NOT replace the
// thread title (mirrors public/titlepolicy.js shouldKeepTitle).
func ShouldKeepTitle(text string, enabled, hasAttachments bool) bool {
	if !enabled || hasAttachments {
		return false
	}
	raw := strings.TrimSpace(text)
	if raw == "" || strings.Contains(raw, "```") || strings.Contains(raw, "~~~") {
		return false
	}
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), ">") {
			return false
		}
	}
	normalized := strings.Join(strings.Fields(raw), " ")
	normalized = strings.Trim(normalized, titlePunct)
	normalized = strings.ToLower(normalized)
	return shortCommands[normalized]
}

// TitleFromQuestion derives a title from the first non-empty line of a user
// question: fenced code stripped, whitespace collapsed, 40 runes max.
func TitleFromQuestion(text string) string {
	cleaned := stripFencedCode(text)
	line := ""
	for _, l := range strings.Split(cleaned, "\n") {
		if trimmed := strings.TrimSpace(l); trimmed != "" {
			line = trimmed
			break
		}
	}
	line = strings.Join(strings.Fields(line), " ")
	r := []rune(line)
	if len(r) > 40 {
		r = r[:40]
	}
	return string(r)
}

var fencedCodeRe = regexp.MustCompile("(?s)```.*?```")

func stripFencedCode(text string) string {
	return fencedCodeRe.ReplaceAllString(text, " ")
}

// FilterThreads performs the Cmd+K local filter: case-insensitive substring
// over the display label or the workspace path. Order is preserved.
func FilterThreads(list []ThreadRow, query string) []ThreadRow {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return list
	}
	out := make([]ThreadRow, 0, len(list))
	for _, t := range list {
		if strings.Contains(strings.ToLower(ThreadLabel(t)), q) ||
			strings.Contains(strings.ToLower(t.Cwd), q) {
			out = append(out, t)
		}
	}
	return out
}

// NextThreadID returns the neighbouring thread id for Alt+↑/↓. delta -1 is
// older (previous row), +1 is newer (next row). Empty when there is no
// neighbour.
func NextThreadID(list []ThreadRow, currentID string, delta int) string {
	if len(list) == 0 {
		return ""
	}
	if currentID == "" {
		return list[0].ID
	}
	idx := -1
	for i, t := range list {
		if t.ID == currentID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ""
	}
	next := idx + delta
	if next < 0 || next >= len(list) {
		return ""
	}
	return list[next].ID
}

// ------------------------------------------------------------- state queries

// ThreadByID returns the row for id (nil when not loaded).
func (s *State) ThreadByID(id string) *ThreadRow {
	for i := range s.Threads {
		if s.Threads[i].ID == id {
			return &s.Threads[i]
		}
	}
	return nil
}

// CurrentThread returns the row of the open conversation (nil when new).
func (s *State) CurrentThread() *ThreadRow {
	if s.CurrentID == "" {
		return nil
	}
	return s.ThreadByID(s.CurrentID)
}

// UpsertThread inserts or merges one thread row, keeping runtime flags.
func (s *State) UpsertThread(t ThreadRow) {
	if t.ID == "" {
		return
	}
	for i := range s.Threads {
		if s.Threads[i].ID == t.ID {
			s.Threads[i] = MergeThreadRecord(s.Threads[i], t)
			return
		}
	}
	s.Threads = append([]ThreadRow{t}, s.Threads...)
}

// MarkThreadRead clears the unread flag (and updates the badge count).
func (s *State) MarkThreadRead(id string) {
	if t := s.ThreadByID(id); t != nil && t.Unread {
		t.Unread = false
		s.refreshCounts()
	}
}

// VisibleThreads returns the rows for the current view: archived filter,
// search query, then the selected sort order.
func (s *State) VisibleThreads() []ThreadRow {
	list := FilterThreads(append([]ThreadRow(nil), s.Threads...), s.SearchQuery)
	return OrderThreads(list, s.SortMode)
}

// WorkspaceGroup is one workspace section in the sidebar.
type WorkspaceGroup struct {
	Path           string
	Pinned         bool
	Exists         bool
	Threads        []ThreadRow
	AllThreads     []ThreadRow
	CandidateTotal int
}

// WorkspaceGroups groups the loaded threads under saved workspaces, the
// current working directory, and any other cwd seen in the list. Hidden
// workspaces are skipped unless a search is active.
func (s *State) WorkspaceGroups() []WorkspaceGroup {
	ignoreHidden := s.SearchQuery != "" || s.ArchivedFilter == "only"
	hidden := make(map[string]bool, len(s.Hidden))
	for _, h := range s.Hidden {
		hidden[h] = true
	}
	seen := map[string]bool{}
	paths := make([]string, 0, len(s.Workspaces)+2)
	byPath := map[string]apiWorkspace{}
	saved := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] || (!ignoreHidden && hidden[p]) {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}
	for _, w := range s.Workspaces {
		byPath[w.Path] = apiWorkspace{Pinned: w.Pinned, Exists: w.Exists}
		saved[w.Path] = true
		add(w.Path)
	}
	add(s.WorkDir)
	byUpdated := append([]ThreadRow(nil), s.Threads...)
	sort.SliceStable(byUpdated, func(i, j int) bool {
		return byUpdated[i].UpdatedAt > byUpdated[j].UpdatedAt
	})
	for _, t := range byUpdated {
		add(t.Cwd)
	}
	groups := make([]WorkspaceGroup, 0, len(paths))
	for _, p := range paths {
		candidates := make([]ThreadRow, 0)
		for _, t := range s.Threads {
			if (t.Cwd) == p {
				candidates = append(candidates, t)
			}
		}
		allThreads := OrderThreads(candidates, s.SortMode)
		visible, _ := WorkspaceSessionWindow(candidates, s.SessionLimitEnabled, s.SessionLimitCount, s.CurrentID)
		w := byPath[p]
		exists := true
		if saved[p] {
			exists = w.Exists
		}
		groups = append(groups, WorkspaceGroup{
			Path:           p,
			Pinned:         w.Pinned,
			Exists:         exists,
			Threads:        OrderThreads(visible, s.SortMode),
			AllThreads:     allThreads,
			CandidateTotal: len(candidates),
		})
	}
	return groups
}

type apiWorkspace struct {
	Pinned bool
	Exists bool
}

// SetSearchQuery updates the sidebar search text.
func (s *State) SetSearchQuery(q string) { s.SearchQuery = strings.TrimSpace(q) }

// SetSortMode sets "updated" or "title" and persists the choice locally.
func (s *State) SetSortMode(mode string) {
	if mode != "title" {
		mode = "updated"
	}
	s.SortMode = mode
	if s.Local != nil {
		s.Local.SortMode = mode
		s.saveLocal()
	}
}

// SetArchivedFilter sets "hide" or "only" and persists the choice locally.
func (s *State) SetArchivedFilter(filter string) {
	if filter != "only" {
		filter = "hide"
	}
	s.ArchivedFilter = filter
	if s.Local != nil {
		s.Local.ArchivedFilter = filter
		s.saveLocal()
	}
}

// SetViewMode selects tree, flat workspace, or attention mode and persists it.
func (s *State) SetViewMode(mode string) {
	if mode != ViewModeWorkspace && mode != ViewModeAttention {
		mode = ViewModeTree
	}
	s.ViewMode = mode
	if s.Local != nil {
		s.Local.ViewMode = mode
		s.saveLocal()
	}
}

// SetSessionLimit enables or disables the per-workspace session window and
// persists both the switch and its count.
func (s *State) SetSessionLimit(enabled bool, count int) {
	s.SessionLimitEnabled, s.SessionLimitCount = NormalizeWorkspaceSessionLimit(enabled, count)
	if s.Local != nil {
		s.Local.SessionLimitEnabled = s.SessionLimitEnabled
		s.Local.SessionLimitCount = s.SessionLimitCount
		s.saveLocal()
	}
}

// LoadThreads fetches one page of sessions. reset=true replaces the list
// except for the open thread and running rows (so live state never vanishes).
func (s *State) LoadThreads(ctx context.Context, reset bool) error {
	q := ThreadsQuery{
		Limit:    50,
		Archived: s.ArchivedFilter == "only",
		Search:   s.SearchQuery,
	}
	if !reset {
		q.Cursor = s.ThreadsCursor
	}
	resp, err := s.Backend.Threads(ctx, q)
	if err != nil {
		s.Toast("加载会话失败：" + err.Error())
		return err
	}
	rows := decodeThreadRows(resp.Data)
	if reset {
		keep := make([]ThreadRow, 0, 2)
		for _, t := range s.Threads {
			if t.ID == s.CurrentID || t.Running {
				keep = append(keep, t)
			}
		}
		s.Threads = NormalizeThreads(append(keep, rows...))
	} else {
		s.Threads = NormalizeThreads(append(s.Threads, rows...))
	}
	if resp.ReadStates != nil {
		s.readStates = resp.ReadStates
	}
	s.ThreadsCursor = cursorString(resp.NextCursor)
	s.ThreadsHasMore = s.ThreadsCursor != ""
	s.refreshCounts()
	return nil
}

// LoadMoreThreads fetches the next page. It is a no-op when no cursor exists.
func (s *State) LoadMoreThreads(ctx context.Context) error {
	if !s.ThreadsHasMore || s.ThreadsCursor == "" {
		return nil
	}
	return s.LoadThreads(ctx, false)
}

// RefreshThreads resets to the first page.
func (s *State) RefreshThreads(ctx context.Context) error {
	return s.LoadThreads(ctx, true)
}

// refreshCounts recomputes the unread badge (excluding the open thread).
func (s *State) refreshCounts() {
	n := 0
	for _, t := range s.Threads {
		if t.Unread && t.ID != s.CurrentID {
			n++
		}
	}
	s.Unread = n
}

// AttentionBadge is the dock/window badge text: "●3" or "●" or "".
func (s *State) AttentionBadge() string {
	if s.Unread > 0 {
		if s.Unread > 1 {
			return "●" + itoa(s.Unread)
		}
		return "●"
	}
	if len(s.Pending) > 0 {
		return "●"
	}
	return ""
}

// WindowTitle is "●2 CDX" when attention is needed, else "CDX".
func (s *State) WindowTitle() string {
	if b := s.AttentionBadge(); b != "" {
		return b + " CDX"
	}
	return "CDX"
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
