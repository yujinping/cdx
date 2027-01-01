package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/yujinping/cdx/api"
)

// History pagination constants (mirrors public/threadpage.js).
const (
	HistoryPageTurns   = 40
	HistoryWindowTurns = 120
)

// Turn is one user/assistant exchange. Items keep the render order.
type Turn struct {
	ID     string
	Status string
	Items  []Item
}

// Item is a normalized conversation item. The app-server (camelCase) and the
// history endpoint (snake_case/PascalCase) shapes are normalized once, on the
// way in, by decodeItem.
type Item struct {
	ID               string
	Type             string // userMessage | agentMessage | reasoning | commandExecution | fileChange | plan | ...
	Status           string
	Phase            string
	Text             string
	Message          string
	SummaryText      string
	ContentText      string
	Summary          []string
	Content          []string
	AggregatedOutput string
	OutputOmitted    int
	Command          []string
	Cwd              string
	ExitCode         *int
	DurationMs       *int64
	Changes          []FileChange
	StartedAtMs      int64
	UserText         string
	Images           []string
	Tool             string
	Name             string
	Server           string
	Query            string
	Success          *bool
	Streaming        bool
	TurnID           string
}

// FileChange is one patched file inside a fileChange item.
type FileChange struct {
	Path string
	Kind string
	Diff string
}

// QueuedMessage is a message waiting for the current turn to finish.
type QueuedMessage struct {
	Text   string
	Images []string
	Skills []api.Skill
}

// Editing marks an edit-and-resend in progress (fork from a turn).
type Editing struct {
	TurnID string
	Text   string
	Images []string
}

// Conversation is the currently open conversation.
type Conversation struct {
	ThreadID string
	Title    string
	Cwd      string
	Turns    []Turn

	Cursor     string // nextCursor for older pages
	HasEarlier bool

	Running       bool
	Awaiting      bool
	TurnID        string
	TurnStartedAt time.Time

	// ModelProvider is the provider the backend confirmed for this thread;
	// "" means unconfirmed (legacy thread) and must not be fabricated.
	ModelProvider string
	// ModelSource is the config profile source confirmed for this thread;
	// "" means unconfirmed (ambiguous or legacy thread) and must not be guessed.
	ModelSource string

	Draft       string
	DraftImages []string
	Queue       []QueuedMessage
	Editing     *Editing

	HistoryTailTrimmed bool
	LoadError          string
}

// ------------------------------------------------------------- pagination

// TurnsPage is an ascending page plus the cursor for the next older page.
type TurnsPage struct {
	Turns      []Turn
	NextCursor string
}

// PageTurnsAsc reverses a desc page into old→new order.
func PageTurnsAsc(turns []Turn) []Turn {
	out := make([]Turn, len(turns))
	for i := range turns {
		out[i] = turns[len(turns)-1-i]
	}
	return out
}

// MergeOlderTurns prepends an older page, de-duplicating by id and keeping the
// current version of any overlapping turn.
func MergeOlderTurns(current, older []Turn) []Turn {
	seen := make(map[string]bool, len(current))
	for _, t := range current {
		if t.ID != "" {
			seen[t.ID] = true
		}
	}
	prefix := make([]Turn, 0, len(older))
	for _, t := range older {
		if t.ID != "" && seen[t.ID] {
			continue
		}
		if t.ID != "" {
			seen[t.ID] = true
		}
		prefix = append(prefix, t)
	}
	return append(prefix, current...)
}

// MergeLatestTurns folds the newest page into the window. With overlap, older
// loaded turns stay and same-id turns are updated; without overlap the window
// is replaced (a gap would otherwise hide turns).
func MergeLatestTurns(current, latest []Turn) (turns []Turn, resetWindow bool) {
	if len(latest) == 0 {
		return append([]Turn(nil), current...), false
	}
	if len(current) == 0 {
		return append([]Turn(nil), latest...), true
	}
	curIDs := make(map[string]bool, len(current))
	for _, t := range current {
		if t.ID != "" {
			curIDs[t.ID] = true
		}
	}
	overlap := false
	for _, t := range latest {
		if t.ID != "" && curIDs[t.ID] {
			overlap = true
			break
		}
	}
	if !overlap {
		return append([]Turn(nil), latest...), true
	}
	byID := make(map[string]Turn, len(latest))
	for _, t := range latest {
		if t.ID != "" {
			if _, ok := byID[t.ID]; !ok {
				byID[t.ID] = t
			}
		}
	}
	out := make([]Turn, 0, len(current)+len(latest))
	seen := make(map[string]bool, len(current)+len(latest))
	for _, t := range current {
		if t.ID != "" {
			if next, ok := byID[t.ID]; ok {
				out = append(out, next)
				seen[t.ID] = true
				continue
			}
			seen[t.ID] = true
		}
		out = append(out, t)
	}
	for _, t := range latest {
		if t.ID == "" || seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		out = append(out, t)
	}
	return out, false
}

// TrimWindowTurns caps the loaded window at limit turns. It trims from the
// newest end (the tail) so the reader keeps the old end they scrolled to; it
// never trims while a turn is running or when the active turn would be cut.
func TrimWindowTurns(turns []Turn, limit int, running bool, activeTurnID string) (kept, trimmed []Turn) {
	list := append([]Turn(nil), turns...)
	max := limit
	if max < 1 {
		max = HistoryWindowTurns
	}
	if len(list) <= max || running {
		return list, nil
	}
	if activeTurnID != "" {
		for i, t := range list {
			if t.ID == activeTurnID && i >= max {
				return list, nil
			}
		}
	}
	return list[:max], list[max:]
}

// SlimTurns keeps only id/status (for lightweight bookkeeping).
func SlimTurns(turns []Turn) []Turn {
	out := make([]Turn, 0, len(turns))
	for _, t := range turns {
		if t.ID == "" {
			continue
		}
		out = append(out, Turn{ID: t.ID, Status: t.Status})
	}
	return out
}

// ------------------------------------------------------------- open / load

type threadDetail struct {
	Thread         ThreadRow
	Model          string
	ModelProvider  string
	ModelSource    string
	ApprovalPolicy string
	Sandbox        string
}

// OpenThreadData is the daemon response a thread switch needs. FetchOpenThread
// collects it without touching State, so a UI thread can call it from a
// background goroutine and hand the result back through ApplyOpenThread.
type OpenThreadData struct {
	id     string
	detail threadDetail
	page   TurnsPage
	usage  *api.UsageSnapshot
}

// OpenThread loads the newest page (40 turns) of a conversation. Concurrent
// calls are serialized: a slower earlier response is discarded when a later
// call has already started (last request wins).
func (s *State) OpenThread(ctx context.Context, id string) error {
	seq := s.nextOpenSeq()
	if id == "" {
		return nil
	}
	data, err := s.FetchOpenThread(ctx, id)
	if err != nil {
		s.setOpenError(seq, err, id)
		return err
	}
	s.ApplyOpenThread(seq, data)
	return nil
}

// OpenThreadAsync performs the same switch as OpenThread but does the daemon
// round trips on its own goroutine. deliver runs the apply step wherever the
// caller's window thread lives, so every write to State happens there. Call it
// from the window thread: the call order picks the winner of concurrent opens.
func (s *State) OpenThreadAsync(ctx context.Context, id string, deliver func(func())) {
	seq := s.nextOpenSeq()
	if id == "" {
		return
	}
	go func() {
		data, err := s.FetchOpenThread(ctx, id)
		deliver(func() {
			if err != nil {
				s.setOpenError(seq, err, id)
				return
			}
			s.ApplyOpenThread(seq, data)
		})
	}()
}

func (s *State) nextOpenSeq() int {
	s.mu.Lock()
	s.resumeSeq++
	seq := s.resumeSeq
	s.mu.Unlock()
	return seq
}

// FetchOpenThread reads everything a thread switch needs from the daemon. It
// does not touch State, so it is safe outside the window thread. The usage
// request is best-effort: the conversation must open even if it fails.
func (s *State) FetchOpenThread(ctx context.Context, id string) (OpenThreadData, error) {
	detail, err := s.readThreadDetail(ctx, id)
	if err != nil {
		return OpenThreadData{}, err
	}
	page, err := s.turnsPage(ctx, id, "", HistoryPageTurns)
	if err != nil {
		return OpenThreadData{}, err
	}
	data := OpenThreadData{id: id, detail: detail, page: page}
	if resp, err := s.Backend.ThreadUsage(ctx, id); err == nil && resp.OK && resp.Usage != nil {
		usage := *resp.Usage
		data.usage = &usage
	}
	return data, nil
}

// ApplyOpenThread installs data fetched by FetchOpenThread. It runs on the
// window thread and reports whether this open is still the latest one.
func (s *State) ApplyOpenThread(seq int, data OpenThreadData) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq != s.resumeSeq {
		// A later OpenThread/NewThread owns the screen now.
		return false
	}
	id := data.id
	detail := data.detail
	page := data.page
	prevQueue := 0
	if s.Current != nil {
		prevQueue = len(s.Current.Queue)
	}
	conv := &Conversation{
		ThreadID:      id,
		Title:         ThreadLabel(detail.Thread),
		Cwd:           detail.Thread.Cwd,
		Turns:         page.Turns,
		Cursor:        page.NextCursor,
		HasEarlier:    page.NextCursor != "",
		Draft:         s.draftFor(id),
		DraftImages:   append([]string(nil), s.imagesFor(id)...),
		ModelProvider: detail.ModelProvider,
		ModelSource:   s.resolveThreadSource(detail),
	}
	// Active turn = last in-progress turn in the loaded window.
	for i := len(conv.Turns) - 1; i >= 0; i-- {
		if conv.Turns[i].Status == "inProgress" {
			conv.TurnID = conv.Turns[i].ID
			break
		}
	}
	if conv.TurnID != "" {
		conv.Running = true
	}
	if running, awaiting := statusFlags(detail.Thread.Status); running {
		conv.Running = true
		conv.Awaiting = awaiting
	}
	s.Current = conv
	s.CurrentID = id
	s.SwitchingTo = ""
	s.AutoSend = nil
	s.Completion = Completion{}
	if snap, ok := s.usageByThread[id]; ok {
		s.setUsageSnapshot(&snap)
	} else {
		s.setUsageSnapshot(nil)
	}
	if prevQueue > 0 {
		s.Toast("已切换会话，之前排队的消息已丢弃")
	}
	s.Banner = nil

	// Preserve runtime metadata on the row (or insert it if missing).
	row := detail.Thread
	if row.Cwd == "" {
		if existing := s.ThreadByID(id); existing != nil {
			row.Cwd = existing.Cwd
		}
	}
	if row.Cwd != "" {
		// The Web UI's applyResumeSettings → setCwd(thread.cwd).
		s.setCwd(row.Cwd)
	}
	row.Cwd = firstNonEmpty(row.Cwd, s.WorkDir)
	if conv.Cwd == "" {
		conv.Cwd = row.Cwd
	}
	wasUnread := false
	if existing := s.ThreadByID(id); existing != nil {
		wasUnread = existing.Unread
		merged := MergeThreadRecord(*existing, row)
		merged.Running = conv.Running
		merged.Awaiting = conv.Awaiting
		merged.Unread = false
		*existing = merged
	} else {
		row.Running = conv.Running
		row.Awaiting = conv.Awaiting
		s.Threads = append([]ThreadRow{row}, s.Threads...)
	}
	if wasUnread {
		s.AttentionReadQueue = EnqueueAttentionRead(s.AttentionReadQueue, id, s.attentionReadLimit())
	}
	s.applyResumePermission(detail)
	s.applyThreadModel(detail)
	s.refreshCounts()
	s.applyUsage(id, data.usage)
	return true
}

func (s *State) attentionReadLimit() int {
	if !s.SettingsLoaded {
		return 3
	}
	limit := s.Settings.AttentionReadLimit
	if limit < 0 {
		return 0
	}
	if limit > 9 {
		return 9
	}
	return limit
}

func (s *State) setOpenError(seq int, err error, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq != s.resumeSeq {
		return
	}
	s.SwitchingTo = ""
	s.PushBanner("读取会话失败："+err.Error(), func(ctx context.Context) error {
		return s.OpenThread(ctx, id)
	})
}

func (s *State) applyResumePermission(detail threadDetail) {
	if detail.Sandbox == "" && detail.ApprovalPolicy == "" {
		return
	}
	s.Permission = PresetFromPolicy(detail.Sandbox, detail.ApprovalPolicy)
}

// resolveThreadSource fills the thread's source only when the response named
// it or the (provider, model) pair belongs to exactly one catalog source.
// Ambiguous or unknown pairs keep "" — the desktop must never guess an
// endpoint.
func (s *State) resolveThreadSource(detail threadDetail) string {
	if detail.ModelSource != "" {
		return detail.ModelSource
	}
	return s.sourceForPair(detail.ModelProvider, detail.Model)
}

// applyThreadModel installs the triple the backend reported for the thread.
// Loading is not an explicit user choice; a pair missing from the catalog is
// kept as a single session option instead of being dropped or guessed.
func (s *State) applyThreadModel(detail threadDetail) {
	s.modelExplicit = false
	if detail.Model == "" {
		s.sessionModel = nil
		if s.Boot == nil {
			return
		}
		if cur := s.ModelChoice(); cur.Model == "" || !s.catalogHas(cur) {
			sel := s.defaultModelChoice()
			s.ModelSource, s.ModelProvider, s.Model = sel.Source, sel.Provider, sel.Model
		}
		return
	}
	source := s.resolveThreadSource(detail)
	sel := api.ModelSelection{Source: source, Provider: detail.ModelProvider, Model: detail.Model}
	s.ModelSource, s.ModelProvider, s.Model = sel.Source, sel.Provider, sel.Model
	s.sessionModel = nil
	for _, m := range s.catalogModels() {
		if modelMatchesSelection(m, sel) {
			return
		}
	}
	description := "来自该会话"
	if detail.ModelProvider == "" {
		description = "来自该会话 · provider 未确认"
	}
	s.sessionModel = &api.Model{
		Source:        source,
		SourceLabel:   s.sourceLabelOf(source),
		Value:         detail.Model,
		Label:         detail.Model,
		Provider:      detail.ModelProvider,
		ProviderLabel: detail.ModelProvider,
		Description:   description,
	}
}

// catalogHas reports whether the catalog contains the full triple.
func (s *State) catalogHas(sel api.ModelSelection) bool {
	for _, m := range s.catalogModels() {
		if modelMatchesSelection(m, sel) {
			return true
		}
	}
	return false
}

// readThreadDetail calls thread/resume (preferred) and falls back to
// thread/read for empty threads that have no rollout yet.
func (s *State) readThreadDetail(ctx context.Context, id string) (threadDetail, error) {
	raw, err := s.Backend.RPC(ctx, "thread/resume", map[string]any{
		"threadId":     id,
		"excludeTurns": true,
	}, 0)
	if err != nil {
		raw, err = s.Backend.RPC(ctx, "thread/read", map[string]any{"threadId": id}, 0)
		if err != nil {
			return threadDetail{}, err
		}
	}
	var res struct {
		Thread         json.RawMessage `json:"thread"`
		Model          string          `json:"model"`
		ModelProvider  string          `json:"modelProvider"`
		Source         string          `json:"source"`
		ApprovalPolicy *string         `json:"approvalPolicy"`
		Sandbox        json.RawMessage `json:"sandbox"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return threadDetail{}, err
	}
	var detail threadDetail
	detail.Model = res.Model
	detail.ModelProvider = res.ModelProvider
	detail.ModelSource = res.Source
	if res.ApprovalPolicy != nil {
		detail.ApprovalPolicy = *res.ApprovalPolicy
	}
	detail.Sandbox = sandboxValue(res.Sandbox)
	if len(res.Thread) > 0 {
		if row, ok := decodeThreadRow(res.Thread); ok {
			detail.Thread = row
		}
		var meta struct {
			Model         string `json:"model"`
			ModelProvider string `json:"modelProvider"`
			Source        string `json:"source"`
		}
		if json.Unmarshal(res.Thread, &meta) == nil {
			if detail.Model == "" {
				detail.Model = meta.Model
			}
			if detail.ModelProvider == "" {
				detail.ModelProvider = meta.ModelProvider
			}
			if detail.ModelSource == "" {
				detail.ModelSource = meta.Source
			}
		}
	}
	if detail.Thread.ID == "" {
		detail.Thread.ID = id
	}
	return detail, nil
}

func sandboxValue(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		return obj.Type
	}
	return ""
}

// turnsPage calls thread/turns/list and returns an ascending page.
func (s *State) turnsPage(ctx context.Context, threadID, cursor string, limit int) (TurnsPage, error) {
	if limit <= 0 {
		limit = HistoryPageTurns
	}
	params := map[string]any{
		"threadId":      threadID,
		"limit":         limit,
		"sortDirection": "desc",
		"itemsView":     "full",
	}
	if cursor != "" {
		params["cursor"] = cursor
	}
	raw, err := s.Backend.RPC(ctx, "thread/turns/list", params, 0)
	if err != nil {
		return TurnsPage{}, err
	}
	var res struct {
		Data       []json.RawMessage `json:"data"`
		NextCursor json.RawMessage   `json:"nextCursor"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return TurnsPage{}, err
	}
	turns := make([]Turn, 0, len(res.Data))
	for _, tr := range res.Data {
		turns = append(turns, decodeTurn(tr))
	}
	return TurnsPage{Turns: PageTurnsAsc(turns), NextCursor: cursorString(res.NextCursor)}, nil
}

func decodeTurn(raw json.RawMessage) Turn {
	var t struct {
		ID     string            `json:"id"`
		Status string            `json:"status"`
		Items  []json.RawMessage `json:"items"`
	}
	_ = json.Unmarshal(raw, &t)
	turn := Turn{ID: t.ID, Status: t.Status}
	for _, it := range t.Items {
		item := decodeItem(it)
		if item.ID == "" {
			continue
		}
		item.TurnID = t.ID
		turn.Items = append(turn.Items, item)
	}
	return turn
}

// LoadEarlier prepends the next older page (40 turns) and caps the window.
func (s *State) LoadEarlier(ctx context.Context) error {
	if s.Current == nil || !s.Current.HasEarlier || s.Current.Cursor == "" {
		return nil
	}
	id := s.CurrentID
	cursor := s.Current.Cursor
	s.mu.Lock()
	seq := s.resumeSeq
	s.mu.Unlock()

	page, err := s.turnsPage(ctx, id, cursor, HistoryPageTurns)
	if err != nil {
		s.PushBanner("加载更早的会话失败："+err.Error(), func(ctx context.Context) error {
			return s.LoadEarlier(ctx)
		})
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if seq != s.resumeSeq || s.CurrentID != id || s.Current == nil {
		return nil
	}
	merged := MergeOlderTurns(s.Current.Turns, page.Turns)
	kept, trimmed := TrimWindowTurns(merged, HistoryWindowTurns, s.Current.Running, s.Current.TurnID)
	s.Current.Turns = kept
	if len(trimmed) > 0 {
		s.Current.HistoryTailTrimmed = true
	}
	s.Current.Cursor = page.NextCursor
	s.Current.HasEarlier = page.NextCursor != ""
	return nil
}

// SyncLatest folds the newest page into the current conversation and refreshes
// metadata (used on reconnect, after a completed turn and on focus).
func (s *State) SyncLatest(ctx context.Context) error {
	if s.CurrentID == "" {
		return nil
	}
	id := s.CurrentID
	s.mu.Lock()
	seq := s.resumeSeq
	s.mu.Unlock()

	detail, err := s.readThreadDetail(ctx, id)
	if err != nil {
		return err
	}
	page, err := s.turnsPage(ctx, id, "", HistoryPageTurns)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if seq != s.resumeSeq || s.CurrentID != id || s.Current == nil {
		return nil
	}
	merged, reset := MergeLatestTurns(s.Current.Turns, page.Turns)
	if reset {
		s.Current.Cursor = page.NextCursor
		s.Current.HasEarlier = page.NextCursor != ""
		s.Current.HistoryTailTrimmed = false
	}
	s.Current.Turns = merged
	kept, trimmed := TrimWindowTurns(s.Current.Turns, HistoryWindowTurns, s.Current.Running, s.Current.TurnID)
	s.Current.Turns = kept
	if len(trimmed) > 0 {
		s.Current.HistoryTailTrimmed = true
	}
	if detail.Thread.ID != "" {
		s.Current.Title = ThreadLabel(detail.Thread)
		if detail.Thread.Cwd != "" {
			s.Current.Cwd = detail.Thread.Cwd
		}
	}
	running, awaiting := statusFlags(detail.Thread.Status)
	s.Current.Running = running
	s.Current.Awaiting = awaiting
	s.Current.TurnID = ""
	for i := len(s.Current.Turns) - 1; i >= 0; i-- {
		if s.Current.Turns[i].Status == "inProgress" {
			s.Current.TurnID = s.Current.Turns[i].ID
			break
		}
	}
	if t := s.ThreadByID(id); t != nil {
		t.Running = running
		t.Awaiting = awaiting
	}
	return nil
}

// Stop interrupts the running turn and clears any queued messages.
func (s *State) Stop(ctx context.Context) error {
	if s.Current == nil || s.Current.TurnID == "" {
		s.Toast("当前没有可停止的回合")
		return nil
	}
	_, err := s.Backend.RPC(ctx, "turn/interrupt", map[string]any{
		"threadId": s.Current.ThreadID,
		"turnId":   s.Current.TurnID,
	}, 0)
	if err != nil {
		s.Toast(err.Error())
		return err
	}
	if len(s.Current.Queue) > 0 {
		s.Current.Queue = nil
		s.Toast("已停止，排队的消息也一并清空")
	}
	return nil
}

// ------------------------------------------------------------- item helpers

func decodeItem(raw json.RawMessage) Item {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return Item{}
	}
	it := Item{
		ID:               firstString(m, "id", "ID"),
		Type:             camelType(firstString(m, "type", "Type")),
		Status:           firstString(m, "status", "Status"),
		Phase:            firstString(m, "phase", "Phase"),
		Text:             firstString(m, "text", "Text"),
		Message:          firstString(m, "message", "Message"),
		AggregatedOutput: firstString(m, "aggregatedOutput", "aggregated_output", "AggregatedOutput"),
		Cwd:              firstString(m, "cwd", "Cwd"),
		Tool:             firstString(m, "tool", "Tool"),
		Name:             firstString(m, "name", "Name"),
		Server:           firstString(m, "server", "Server"),
		Query:            firstString(m, "query", "Query"),
		StartedAtMs:      firstInt64(m, "startedAtMs", "started_at_ms", "StartedAtMs"),
	}
	if v, ok := firstInt(m, "exitCode", "exit_code", "ExitCode"); ok {
		it.ExitCode = &v
	}
	if v, ok := firstInt64p(m, "durationMs", "duration_ms", "DurationMs"); ok {
		it.DurationMs = &v
	}
	if v, ok := firstBool(m, "success", "Success"); ok {
		it.Success = &v
	}
	it.Command = parseCommand(m)
	it.Summary, it.Content = parseTextLists(m)
	it.Changes = parseChanges(m)
	it.UserText, it.Images = parseUserMessage(m)
	if it.Type == "userMessage" && it.Text == "" {
		it.Text = it.UserText
	}
	return it
}

func camelType(s string) string {
	if s == "" {
		return ""
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '-' })
	if len(parts) > 1 {
		var b strings.Builder
		for i, p := range parts {
			if p == "" {
				continue
			}
			if i == 0 {
				b.WriteString(strings.ToLower(p))
			} else {
				b.WriteString(strings.ToUpper(p[:1]) + p[1:])
			}
		}
		s = b.String()
	}
	r := []rune(s)
	if len(r) > 0 {
		r[0] = toLowerRune(r[0])
	}
	return string(r)
}

func toLowerRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}

func firstString(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	}
	return ""
}

func firstInt64(m map[string]json.RawMessage, keys ...string) int64 {
	v, _ := firstInt64p(m, keys...)
	return v
}

func firstInt64p(m map[string]json.RawMessage, keys ...string) (int64, bool) {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var f float64
		if json.Unmarshal(raw, &f) == nil {
			return int64(f), true
		}
		var n int64
		if json.Unmarshal(raw, &n) == nil {
			return n, true
		}
	}
	return 0, false
}

func firstInt(m map[string]json.RawMessage, keys ...string) (int, bool) {
	v, ok := firstInt64p(m, keys...)
	return int(v), ok
}

func firstBool(m map[string]json.RawMessage, keys ...string) (bool, bool) {
	for _, k := range keys {
		raw, ok := m[k]
		if !ok || len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			return b, true
		}
	}
	return false, false
}

func parseCommand(m map[string]json.RawMessage) []string {
	for _, k := range []string{"command", "Command"} {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var arr []string
		if json.Unmarshal(raw, &arr) == nil {
			return arr
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && s != "" {
			return []string{s}
		}
	}
	return nil
}

func parseTextLists(m map[string]json.RawMessage) (summary, content []string) {
	for _, k := range []string{"summary", "Summary"} {
		if arr := stringList(m[k]); arr != nil {
			summary = arr
			break
		}
	}
	for _, k := range []string{"content", "Content"} {
		if arr := stringList(m[k]); arr != nil {
			content = arr
			break
		}
	}
	return summary, content
}

func stringList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) != nil {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, el := range arr {
		var s string
		if json.Unmarshal(el, &s) == nil {
			out = append(out, s)
			continue
		}
		var obj struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(el, &obj) == nil && obj.Text != "" {
			out = append(out, obj.Text)
		}
	}
	return out
}

func parseChanges(m map[string]json.RawMessage) []FileChange {
	for _, k := range []string{"changes", "Changes"} {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) != nil {
			return nil
		}
		out := make([]FileChange, 0, len(arr))
		for _, el := range arr {
			var obj struct {
				Path string          `json:"path"`
				Kind json.RawMessage `json:"kind"`
				Diff string          `json:"diff"`
			}
			if json.Unmarshal(el, &obj) != nil || obj.Path == "" {
				continue
			}
			kind := ""
			var ks string
			if json.Unmarshal(obj.Kind, &ks) == nil {
				kind = ks
			} else {
				var ko struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(obj.Kind, &ko) == nil {
					kind = ko.Type
				}
			}
			if kind == "" {
				kind = "update"
			}
			out = append(out, FileChange{Path: obj.Path, Kind: kind, Diff: obj.Diff})
		}
		return out
	}
	return nil
}

func parseUserMessage(m map[string]json.RawMessage) (text string, images []string) {
	for _, k := range []string{"content", "Content"} {
		raw, ok := m[k]
		if !ok || len(raw) == 0 {
			continue
		}
		var arr []json.RawMessage
		if json.Unmarshal(raw, &arr) != nil {
			continue
		}
		texts := make([]string, 0, len(arr))
		for _, el := range arr {
			var obj struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Path string `json:"path"`
			}
			if json.Unmarshal(el, &obj) != nil {
				continue
			}
			switch obj.Type {
			case "text", "":
				if obj.Text != "" {
					texts = append(texts, obj.Text)
				}
			case "localImage", "image":
				if obj.Path != "" {
					images = append(images, obj.Path)
				}
			}
		}
		if len(texts) > 0 {
			text = strings.Join(texts, "\n")
		}
		break
	}
	return text, images
}

// mergeItem folds an incoming item into the previous version of the same id.
// Longer streaming text always wins; final items stop the streaming flag.
func mergeItem(prev, item Item, final bool) Item {
	if prev.ID == "" {
		next := item
		if next.Type == "reasoning" {
			next.SummaryText = strings.Join(next.Summary, "\n")
			next.ContentText = strings.Join(next.Content, "\n")
		}
		if next.Type == "commandExecution" {
			next.AggregatedOutput, next.OutputOmitted = trimCommandOutput(next.AggregatedOutput, 0)
		}
		next.Streaming = next.Status == "inProgress" || (!final && next.Type == "agentMessage")
		if final {
			next.Streaming = false
		}
		return next
	}
	next := prev
	if item.Type != "" {
		next.Type = item.Type
	}
	if item.Status != "" {
		next.Status = item.Status
	}
	if item.Phase != "" {
		next.Phase = item.Phase
	}
	if item.Message != "" {
		next.Message = item.Message
	}
	if item.Cwd != "" {
		next.Cwd = item.Cwd
	}
	if item.Tool != "" {
		next.Tool = item.Tool
	}
	if item.Name != "" {
		next.Name = item.Name
	}
	if item.Server != "" {
		next.Server = item.Server
	}
	if item.Query != "" {
		next.Query = item.Query
	}
	if item.ExitCode != nil {
		next.ExitCode = item.ExitCode
	}
	if item.DurationMs != nil {
		next.DurationMs = item.DurationMs
	}
	if item.Success != nil {
		next.Success = item.Success
	}
	if item.StartedAtMs != 0 {
		next.StartedAtMs = item.StartedAtMs
	}
	if len(item.Command) > 0 {
		next.Command = item.Command
	}
	if len(item.Changes) > 0 {
		next.Changes = item.Changes
	}
	if len(item.Images) > 0 {
		next.Images = item.Images
	}
	if item.UserText != "" {
		next.UserText = item.UserText
	}
	if item.TurnID != "" {
		next.TurnID = item.TurnID
	}
	switch next.Type {
	case "agentMessage", "plan":
		if len(item.Text) >= len(prev.Text) {
			next.Text = item.Text
		}
	case "userMessage", "systemError", "systemNote":
		if item.Text != "" {
			next.Text = item.Text
		}
		if item.UserText != "" {
			next.UserText = item.UserText
		}
		if next.Text == "" && next.UserText != "" {
			next.Text = next.UserText
		}
	case "reasoning":
		s := strings.Join(item.Summary, "\n")
		c := strings.Join(item.Content, "\n")
		if len(s) >= len(prev.SummaryText) {
			next.SummaryText = s
		}
		if len(c) >= len(prev.ContentText) {
			next.ContentText = c
		}
	case "commandExecution":
		picked := prev.AggregatedOutput
		omitted := prev.OutputOmitted
		if len(item.AggregatedOutput) >= len(prev.AggregatedOutput) {
			picked = item.AggregatedOutput
			omitted = item.OutputOmitted
		}
		next.AggregatedOutput, next.OutputOmitted = trimCommandOutput(picked, omitted)
	default:
		if len(item.Text) >= len(prev.Text) {
			next.Text = item.Text
		}
	}
	if item.Status != "" && item.Status != "inProgress" {
		next.Streaming = false
	}
	if final {
		next.Streaming = false
	}
	return next
}

// Command output caps (mirrors public/cmdcap.js).
const (
	commandOutputLimit  = 1 << 20
	commandOutputHead   = 64 << 10
	commandOutputTrimAt = commandOutputLimit * 3 / 2
)

func appendCommandOutput(prev string, omitted int, delta string) (string, int) {
	joined := prev + delta
	if len(joined) <= commandOutputTrimAt {
		return joined, omitted
	}
	return trimCommandOutput(joined, omitted)
}

func trimCommandOutput(text string, omitted int) (string, int) {
	if len(text) <= commandOutputLimit {
		return text, omitted
	}
	head := commandOutputHead
	if head > commandOutputLimit {
		head = commandOutputLimit
	}
	if nl := strings.LastIndex(text[:head], "\n"); nl >= 0 && nl+1 >= head/2 {
		head = nl + 1
	}
	marker := "\n… 已省略 " + strconv.Itoa(omitted) + " 个字符 …\n"
	tailLen := commandOutputLimit - head - len(marker)
	if tailLen < 0 {
		tailLen = 0
	}
	tailStart := len(text) - tailLen
	if tailStart < head {
		tailStart = head
	}
	dropped := tailStart - head
	total := omitted + dropped
	marker = "\n… 已省略 " + strconv.Itoa(total) + " 个字符 …\n"
	tailLen = commandOutputLimit - head - len(marker)
	if tailLen < 0 {
		tailLen = 0
	}
	tailStart = len(text) - tailLen
	if tailStart < head {
		tailStart = head
	}
	return text[:head] + marker + text[tailStart:], total
}

// ensureTurnIndex finds or creates the turn an item belongs to.
func (s *State) ensureTurnIndex(turnID string) int {
	if s.Current == nil {
		s.Current = &Conversation{ThreadID: s.CurrentID}
	}
	target := turnID
	if target == "" {
		target = s.Current.TurnID
	}
	if target == "" {
		if len(s.Current.Turns) > 0 {
			return len(s.Current.Turns) - 1
		}
		target = "live"
	}
	for i := range s.Current.Turns {
		if s.Current.Turns[i].ID == target {
			return i
		}
	}
	s.Current.Turns = append(s.Current.Turns, Turn{ID: target, Status: "inProgress"})
	return len(s.Current.Turns) - 1
}

func (s *State) findItemIndex(itemID string) (int, int) {
	if s.Current == nil || itemID == "" {
		return -1, -1
	}
	for ti := range s.Current.Turns {
		for ii := range s.Current.Turns[ti].Items {
			if s.Current.Turns[ti].Items[ii].ID == itemID {
				return ti, ii
			}
		}
	}
	return -1, -1
}

func (s *State) upsertItem(raw Item, turnID string, final bool) {
	if raw.ID == "" {
		return
	}
	if s.Current == nil {
		return
	}
	if ti, ii := s.findItemIndex(raw.ID); ti >= 0 {
		prev := s.Current.Turns[ti].Items[ii]
		merged := mergeItem(prev, raw, final)
		if turnID != "" {
			merged.TurnID = turnID
		}
		s.Current.Turns[ti].Items[ii] = merged
		return
	}
	target := s.ensureTurnIndex(turnID)
	item := mergeItem(Item{}, raw, final)
	item.TurnID = s.Current.Turns[target].ID
	s.Current.Turns[target].Items = append(s.Current.Turns[target].Items, item)
	if item.Type == "userMessage" {
		s.maybeAutoTitle(item)
	}
}

func (s *State) applyDelta(itemID, field, delta, typ string) {
	if itemID == "" || s.Current == nil {
		return
	}
	ti, ii := s.findItemIndex(itemID)
	if ti < 0 {
		target := s.ensureTurnIndex("")
		s.Current.Turns[target].Items = append(s.Current.Turns[target].Items, Item{
			ID:        itemID,
			Type:      typ,
			Streaming: true,
			TurnID:    s.Current.Turns[target].ID,
		})
		ti, ii = target, len(s.Current.Turns[target].Items)-1
	}
	it := &s.Current.Turns[ti].Items[ii]
	switch field {
	case "text":
		it.Text += delta
	case "summaryText":
		it.SummaryText += delta
	case "contentText":
		it.ContentText += delta
	case "aggregatedOutput":
		it.AggregatedOutput, it.OutputOmitted = appendCommandOutput(it.AggregatedOutput, it.OutputOmitted, delta)
	}
	it.Streaming = true
}

// AppendSystemNote adds a local note item to the open conversation.
func (s *State) AppendSystemNote(msg string) {
	if s.Current == nil {
		return
	}
	s.localSeq++
	s.upsertItem(Item{ID: "note-" + strconv.Itoa(s.localSeq), Type: "systemNote", Message: msg, Text: msg}, "", true)
}

// AppendSystemError adds a local error item to the open conversation.
func (s *State) AppendSystemError(msg string) {
	if s.Current == nil {
		return
	}
	s.localSeq++
	s.upsertItem(Item{ID: "err-" + strconv.Itoa(s.localSeq), Type: "systemError", Message: msg, Text: msg}, "", true)
}

// lastAssistantText returns the latest agent message text (used for previews).
func (s *State) lastAssistantText() string {
	if s.Current == nil {
		return ""
	}
	for ti := len(s.Current.Turns) - 1; ti >= 0; ti-- {
		items := s.Current.Turns[ti].Items
		for ii := len(items) - 1; ii >= 0; ii-- {
			if items[ii].Type == "agentMessage" && items[ii].Text != "" {
				return items[ii].Text
			}
		}
	}
	return ""
}

// TurnCount returns the number of loaded turns in the open conversation.
func (s *State) TurnCount() int {
	if s.Current == nil {
		return 0
	}
	return len(s.Current.Turns)
}
