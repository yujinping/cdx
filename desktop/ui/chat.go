package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

// Turn rail geometry, mirroring the Web UI's --turn-rail-w (54px): the rail is
// reserved on the right of the message column whether or not it has marks.
const (
	chatRailWidth = float32(54)
	chatRailGap   = float32(4)
	chatRailInset = chatRailWidth + chatRailGap + 16 // 54 rail + 4 gap + 16 gutter = Web's 20+54
)

// Row kinds of the flattened conversation.
const (
	rowItem  = "item"
	rowGroup = "group"
)

// chatRow is one line of the flattened conversation: a conversation item, or
// the header of a folded process group. Rows are rebuilt from app.State on
// every paint and never kept past the frame.
type chatRow struct {
	kind       string
	key        int // stable List row identity
	turnID     string
	turnIndex  int
	itemID     string
	item       app.Item
	groupKey   string
	groupItems []app.Item
	groupOpen  bool // the reader explicitly expanded the group
	groupLive  bool // the group is the live tail: its header ticks, and the line under the list stays off
}

// railGroup is one mark of the turn rail: a turn the reader can jump to.
type railGroup struct {
	turnID string
	index  int // 1-based turn number in the rail
	title  string
	label  string
}

// chatState is the conversation pane's widget state: the virtualized message
// list, the fold memory, the markdown and code controls kept across paints,
// and the jump highlight.
type chatState struct {
	list vui.ListState
	rows []chatRow

	rowKeys map[string]int
	nextKey int

	open      map[string]bool   // per-item fold state ("cmd:<id>", "think:<id>", ...)
	groupMode map[string]string // process group override: "" (auto) | "expanded" | "collapsed"

	md      map[string]*mdEntry
	diffs   map[string]*diffEntry
	outputs map[string]*outputEntry

	themeKey  string
	threadKey string

	hlEditor   func(language, line string, dst []components.CodeEditorRun) []components.CodeEditorRun
	hlMarkdown func(language, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun
	mdLook     components.MarkdownLook

	lastJump  string         // search target identity already scrolled to
	highlight int            // row index highlighted for the search target, -1 for none
	openLine  map[string]int // path → line from a path:line link, for the right panel

	scroll *vui.ScrollState // the message list's scroll area, refreshed every paint
}

// chatView declares the conversation column: the message stream, the turn
// rail, process folding and the live activity line.
func (m *Model) chatView() {
	t := vui.PageTheme()
	m.syncChatCaches()

	// #messages uses three width bands. The rail overlays the right gutter and
	// disappears below 900px, where the stream switches to symmetric padding.
	layout := m.chatLayout()
	vui.Column().Grow(1).FillHeight().PadSides(layout.padTop, layout.padSide, layout.padBottom, layout.padSide).Children(func() {
		cur := m.S.Current
		if cur == nil || len(cur.Turns) == 0 {
			if cur != nil && cur.LoadError != "" {
				vui.Paragraph("加载会话失败："+cur.LoadError, 0).Color(t.Danger)
			}
			m.emptyChatView()
			return
		}
		if cur.LoadError != "" {
			vui.Paragraph("加载会话失败："+cur.LoadError, 0).Color(t.Danger)
		}
		if cur.HistoryTailTrimmed {
			vui.Text("较早的回合已移出窗口").Small().Muted()
		}
		if cur.HasEarlier {
			if vui.Button("加载更早").Small().Clicked() {
				vui.After(func() { _ = m.S.LoadEarlier(m.Context()) })
			}
		}

		rows := m.buildRows(cur)
		rows = m.syncScroll(cur, rows)
		m.chat.rows = rows

		vui.Stack().FillWidth().Grow(1).Children(func() {
			m.listView(rows)
			if layout.showRail {
				m.railView(m.turnRail(cur))
			}
			m.latestView(cur)
		})

		if cur.Running && !rowsRunning(rows) {
			vui.Text(m.liveLine(cur)).Small().Muted()
		}
	})
}

// emptyChatView is the placeholder of a conversation without turns:「让 AI 动手」
// with its three starter prompts (the Web UI's #empty block).
func (m *Model) emptyChatView() {
	t := vui.PageTheme()
	// .empty { margin-top: clamp(64px, 13vh, 132px) } — the placeholder sits
	// near the top of the message pane rather than centred in it.
	top := float32(0.13) * vui.PageBounds().Height
	if top < 64 {
		top = 64
	}
	if top > 132 {
		top = 132
	}
	vui.Column().FillWidth().Grow(1).Items(vui.Center).Justify(vui.Start).PadTop(top).Children(func() {
		vui.Row().Width(42).Height(42).Radius(12).Border(1, t.Border).Background(m.panel2()).
			Items(vui.Center).Justify(vui.Center).Children(func() {
			vui.Icon(Sparkle).Width(18).Height(18).Color(m.textDim())
		})
		vui.Row().Height(18)
		vui.Text("让 AI 动手").FontSize(20).Weight(gfx.WeightSemibold)
		vui.Row().Height(10)
		// .empty p: 13.5px, line-height 1.6, text-wrap: balance within 460px.
		// At the real window width Chrome balances the sentence after 「它」;
		// splitting there keeps the same two equal-width lines instead of
		// letting a Paragraph rewrap it.
		vui.Column().Items(vui.Center).Children(func() {
			vui.Text("在左侧工作区树里选一个目录，然后描述任务。它").FontSize(13.5).Color(t.MutedForeground)
			vui.Text("会读代码、改文件、跑命令，需要权限时先问你。").FontSize(13.5).Color(t.MutedForeground)
		})
		vui.Row().Height(22)
		vui.Row().Gap(10).Items(vui.Center).Children(func() {
			m.starterChip("介绍这个项目", "看一下这个项目，用几句话说明它是做什么的")
			m.starterChip("跑测试并修复", "跑一下测试，失败的话帮我修")
			m.starterChip("Review 改动", "git diff 里有什么改动？帮我 review")
		})
	})
}

// starterChip fills the composer with a starter prompt.
func (m *Model) starterChip(label, prompt string) {
	t := vui.PageTheme()
	// .empty .chips button: 12.5px, 7px 13px padding, 35px tall.
	btn := vui.Button(label).Ghost().Small().FontSize(12.5).Border(1, t.Border).Background(t.Card).
		Radius(8).Height(35).PadSides(7, 13, 7, 13)
	if btn.Clicked() {
		m.fillDraft(prompt)
	}
}

// fillDraft puts text into the composer field and the app draft.
func (m *Model) fillDraft(text string) {
	m.S.SetDraft(text)
	m.draftField.SetText(text)
	m.draft = text
}

// listView declares the virtualized message list. Every row keeps its identity
// across paints so focus, hover and the scroll anchor follow it.
//
// The rows follow the Web UI's .item flow: each item sits in a 1040px column
// centred in the pane, leaves 18px below itself, and a user message leaves
// another 20px of air above it (.item.user { margin-top: 20px }).
func (m *Model) listView(rows []chatRow) {
	m.chat.list.Key = m.chatRowKey
	m.chat.list.NoTypeahead = true
	vui.Column().FillWidth().Grow(1).Children(func() {
		area := vui.List(&m.chat.list, len(rows), func(row vui.ListRow) {
			if row.Index < 0 || row.Index >= len(rows) {
				return
			}
			r := rows[row.Index]
			var prev *chatRow
			if row.Index > 0 {
				prev = &rows[row.Index-1]
			}
			el := row.Element.FillWidth().MaxWidth(contentMax).Self(vui.Center).
				PadTop(conversationRowTopGap(prev, r, row.Index)).
				PadBottom(conversationRowBottomGap(r))
			if row.Index == m.chat.highlight {
				hl := vui.PageTheme().Primary
				hl.Alpha = 0.18
				el = el.Background(hl).Radius(6).Hit(vui.ID(), highlightHitLabel)
			}
			el.Children(func() { m.chatRowView(r, el) })
		}).Grow(1).Follow(true).PadRight(scrollbarGutter).AlwaysScrollbars()
		// The list's scroll area, for the jump-to-latest button to read how far
		// the reader sits above the end; refreshed every paint, while the area
		// is in scope.
		m.chat.scroll = area.ScrollState()
	})
}

// latestReveal is how far above the end the list must be scrolled before the
// jump-to-latest button shows: the Web UI's updateLatest uses the same 160px.
const latestReveal = 160

// latestView floats the jump-to-latest button over the message list when the
// reader has scrolled away from the end (the Web UI's #btn-latest): a round
// ↓ at the bottom right, or 回到最新 while the newest turns are trimmed away.
func (m *Model) latestView(cur *app.Conversation) {
	trimmed := cur.HistoryTailTrimmed
	gap := float32(0)
	if m.chat.scroll != nil {
		gap = m.chat.scroll.Max() - m.chat.scroll.Offset
	}
	if !trimmed && gap < latestReveal {
		return
	}
	t := vui.PageTheme()
	text, label := "↓", "跳到最新"
	if trimmed {
		text, label = "回到最新", "回到最新"
	}
	btn := vui.Button("").Absolute().Right(28).Bottom(16).Ghost().Label(label).Tooltip(label).
		Height(32).Radius(16).Background(m.panel2()).Border(1, t.Border).Shadow(gfx.ShadowMD)
	if trimmed {
		btn = btn.FontSize(12).PadSides(0, 14, 0, 14)
	} else {
		btn = btn.FontSize(13).IconOnly().Width(32)
	}
	btn.Children(func() { vui.Text(text) })
	if btn.Clicked() {
		vui.After(func() {
			if trimmed {
				_ = m.S.SyncLatest(m.Context())
			}
			m.chat.list.ScrollToEnd()
		})
	}
}

// highlightHitLabel is the hit label of the row a search jump landed on.
const highlightHitLabel = "定位高亮"

func (m *Model) chatRowKey(i int) int {
	if i < 0 || i >= len(m.chat.rows) {
		return 0
	}
	return m.chat.rows[i].key
}

// chatRowView renders one flattened row.
func (m *Model) chatRowView(r chatRow, rowBox vui.Box) {
	if r.kind == rowGroup {
		m.groupView(r)
		return
	}
	m.itemView(r.item, r.turnID, rowBox)
}

// ---------------------------------------------------------------- row building

// turnPart is a run of items of one turn: either a process group (foldable) or
// a single focus item (a user message, an answer, an error).
type turnPart struct {
	key   string
	items []app.Item
	group bool
}

// splitTurn cuts a turn's items into process groups and focus items, matching
// itemRole in public/activity.js.
func splitTurn(turn app.Turn, turnIndex int) []turnPart {
	turnKey := turn.ID
	if turnKey == "" {
		turnKey = "#" + strconv.Itoa(turnIndex)
	}
	var parts []turnPart
	var run []app.Item
	flush := func() {
		if len(run) == 0 {
			return
		}
		first := run[0].ID
		if first == "" {
			first = "#" + strconv.Itoa(len(parts))
		}
		parts = append(parts, turnPart{key: "act:" + turnKey + ":" + first, items: run, group: true})
		run = nil
	}
	for _, it := range turn.Items {
		switch itemRole(it) {
		case roleSkip:
			continue
		case roleFocus:
			flush()
			parts = append(parts, turnPart{items: []app.Item{it}})
		default:
			run = append(run, it)
		}
	}
	flush()
	return parts
}

// buildRows flattens the conversation into list rows. A process group folds to
// one working-time line: expanded shows every item, while a folded group shows
// none whether it runs or not. The reader's choice is remembered in groupMode.
func (m *Model) buildRows(cur *app.Conversation) []chatRow {
	collapse := m.collapseProcess()
	parts := make([][]turnPart, len(cur.Turns))
	lastGroup := ""
	for ti := range cur.Turns {
		parts[ti] = splitTurn(cur.Turns[ti], ti)
		for _, part := range parts[ti] {
			if part.group {
				lastGroup = part.key
			}
		}
	}
	// The live tail is the newest group while a turn runs and the conversation
	// does not end on an answer or a user message.
	liveTail := cur.Running && !endsOnFocus(cur)

	rows := make([]chatRow, 0, len(cur.Turns)*3)
	for ti := range cur.Turns {
		turn := cur.Turns[ti]
		for _, part := range parts[ti] {
			if part.group && collapse {
				open := m.chat.groupMode[part.key] == "expanded"
				live := liveTail && part.key == lastGroup && !open
				rows = append(rows, chatRow{
					kind: rowGroup, turnID: turn.ID, turnIndex: ti,
					groupKey: part.key, groupItems: part.items,
					groupOpen: open, groupLive: live,
				})
				if open {
					for _, it := range part.items {
						rows = append(rows, chatRow{kind: rowItem, turnID: turn.ID, turnIndex: ti, itemID: it.ID, item: it})
					}
				}
				continue
			}
			for _, it := range part.items {
				rows = append(rows, chatRow{kind: rowItem, turnID: turn.ID, turnIndex: ti, itemID: it.ID, item: it})
			}
		}
	}
	for i := range rows {
		rows[i].key = m.keyFor(rows[i].identity())
	}
	return rows
}

// endsOnFocus reports whether the conversation's last visible item is a focus
// item (a user message, an answer, an error), which is not a process step.
func endsOnFocus(cur *app.Conversation) bool {
	for ti := len(cur.Turns) - 1; ti >= 0; ti-- {
		items := cur.Turns[ti].Items
		for i := len(items) - 1; i >= 0; i-- {
			switch itemRole(items[i]) {
			case roleSkip:
				continue
			case roleFocus:
				return true
			default:
				return false
			}
		}
	}
	return false
}

// activeItem is the newest running item of a process group, if any.
func activeItem(items []app.Item) *app.Item {
	for i := len(items) - 1; i >= 0; i-- {
		if itemRunning(items[i]) {
			it := items[i]
			return &it
		}
	}
	return nil
}

// identity is the row's stable name across paints.
func (r chatRow) identity() string {
	if r.kind == rowGroup {
		return "g:" + r.groupKey
	}
	if r.itemID == "" {
		return fmt.Sprintf("i:%s:%d", r.turnID, r.turnIndex)
	}
	return "i:" + r.turnID + "\x00" + r.itemID
}

// keyFor hands out List row identities in 0..2^31-1, stable per name.
func (m *Model) keyFor(identity string) int {
	if m.chat.rowKeys == nil {
		m.chat.rowKeys = map[string]int{}
	}
	if k, ok := m.chat.rowKeys[identity]; ok {
		return k
	}
	if m.chat.nextKey >= 1<<31-1 {
		m.chat.rowKeys = map[string]int{}
		m.chat.nextKey = 0
	}
	k := m.chat.nextKey
	m.chat.nextKey++
	m.chat.rowKeys[identity] = k
	return k
}

// collapseProcess reports whether process items fold into a group header.
func (m *Model) collapseProcess() bool {
	if m.S.Local == nil {
		return true
	}
	return m.S.Local.CollapseProcess
}

// rowsRunning reports whether a rendered group header already carries the live
// activity line, so the conversation does not repeat it underneath.
func rowsRunning(rows []chatRow) bool {
	for _, r := range rows {
		if r.kind == rowGroup && r.groupLive {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- jumps

// syncScroll consumes a search jump target (also set by the rail and path
// links): it scrolls the list to the target row, opens the process group that
// hides it, and remembers the row so it can be highlighted.
func (m *Model) syncScroll(cur *app.Conversation, rows []chatRow) []chatRow {
	m.chat.highlight = -1
	target := m.S.Search.Target
	if target == nil || target.ThreadID != m.S.CurrentID {
		m.chat.lastJump = ""
		return rows
	}
	id := target.TurnID + "\x00" + target.ItemID
	idx := rowIndexFor(rows, target)
	if idx < 0 && target.ItemID != "" {
		// The item may sit inside a collapsed process group: open it.
		if key, ok := groupKeyForItem(cur, target.ItemID); ok && m.chat.groupMode[key] != "expanded" {
			m.chat.groupMode[key] = "expanded"
			rows = m.buildRows(cur)
			idx = rowIndexFor(rows, target)
		}
	}
	if idx < 0 {
		return rows
	}
	if m.chat.lastJump != id {
		m.chat.lastJump = id
		m.chat.list.ScrollTo(idx, vui.ListStart)
	}
	if target.Highlight {
		m.chat.highlight = idx
	}
	return rows
}

func rowIndexFor(rows []chatRow, target *app.JumpTarget) int {
	for i := range rows {
		r := rows[i]
		if target.TurnID != "" && r.turnID != target.TurnID {
			continue
		}
		if target.ItemID != "" {
			if r.kind == rowItem && r.itemID == target.ItemID {
				return i
			}
			continue
		}
		return i
	}
	return -1
}

// groupKeyForItem finds the process group that holds an item.
func groupKeyForItem(cur *app.Conversation, itemID string) (string, bool) {
	for ti := range cur.Turns {
		for _, part := range splitTurn(cur.Turns[ti], ti) {
			if !part.group {
				continue
			}
			for _, it := range part.items {
				if it.ID == itemID {
					return part.key, true
				}
			}
		}
	}
	return "", false
}

// ---------------------------------------------------------------- turn rail

// turnRail lists the turns as rail marks, labelled by their first user message.
func (m *Model) turnRail(cur *app.Conversation) []railGroup {
	if len(cur.Turns) < 2 {
		return nil
	}
	out := make([]railGroup, 0, len(cur.Turns))
	for _, turn := range cur.Turns {
		if len(turn.Items) == 0 {
			continue
		}
		title := ""
		for _, it := range turn.Items {
			if it.Type == "userMessage" {
				title = clipRunes(oneLine(firstNonEmpty(it.UserText, it.Text)), 60)
				break
			}
		}
		if title == "" {
			title = "空消息"
		}
		n := len(out) + 1
		out = append(out, railGroup{
			turnID: turn.ID, index: n, title: title,
			label: fmt.Sprintf("跳到第 %d 轮：%s", n, title),
		})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// railView declares the turn rail beside the message list: one thin mark per
// turn, right-aligned and vertically centred in the reserved 54px rail, as the
// Web UI's .turn-rail.
func (m *Model) railView(rail []railGroup) {
	t := vui.PageTheme()
	active := m.activeRailTurn(rail)
	// .turn-rail: an overlay in the right gutter (grid-area 1/1, justify-self
	// end), so the message column keeps its full width. The stream pads itself
	// by chatRailInset, so the rail pulls back out by those edges to reach the
	// pane's right edge; 12px stays clear of the scrollbar (Web's padding-right).
	layout := m.chatLayout()
	col := vui.Column().Width(chatRailWidth).Absolute().
		Top(-layout.padTop).Bottom(-layout.padBottom).Right(-layout.padSide).
		PadRight(12).
		Items(vui.End).Justify(vui.Center).Gap(2)
	col.Children(func() {
		for _, g := range rail {
			fg := t.MutedForeground
			fg.Alpha = 0.62
			markW := float32(11)
			if g.turnID == active {
				fg = t.Foreground
				markW = 20
			}
			row := vui.Row().Width(34).Height(12).Items(vui.Center).Justify(vui.End).
				Hit(vui.ID(), g.label).Tooltip(g.label)
			row.Children(func() {
				vui.Row().Width(markW).Height(2).Radius(2).Background(fg)
			})
			if row.Clicked() {
				turnID := g.turnID
				vui.After(func() {
					m.S.JumpToTurn(turnID, "")
					m.chat.lastJump = ""
				})
			}
		}
	})
}

// activeRailTurn is the turn the reader is looking at: the search target when
// there is one, else the turn of the first visible row, else the last turn
// when the list is at its end.
func (m *Model) activeRailTurn(rail []railGroup) string {
	if len(rail) == 0 {
		return ""
	}
	if target := m.S.Search.Target; target != nil && target.ThreadID == m.S.CurrentID {
		for _, g := range rail {
			if g.turnID == target.TurnID {
				return g.turnID
			}
		}
	}
	first, last := m.chat.list.Visible()
	if first >= 0 && first <= last && first < len(m.chat.rows) {
		if m.chat.list.AtEnd() {
			return rail[len(rail)-1].turnID
		}
		return m.chat.rows[first].turnID
	}
	return ""
}

// ---------------------------------------------------------------- activity

// liveLine is the running activity sentence under the list when no process
// group is showing it.
func (m *Model) liveLine(cur *app.Conversation) string {
	var active *app.Item
	for ti := len(cur.Turns) - 1; ti >= 0 && active == nil; ti-- {
		items := cur.Turns[ti].Items
		for i := len(items) - 1; i >= 0; i-- {
			if itemRunning(items[i]) {
				it := items[i]
				active = &it
				break
			}
		}
	}
	ms := m.elapsedMs(cur, active)
	hasOutput := active != nil && active.AggregatedOutput != ""
	return activityLiveText(true, active, ms, hasOutput)
}

// elapsedMs is how long the running turn has been going: from the active
// item's start, else the earliest start of the turn, else the turn start.
func (m *Model) elapsedMs(cur *app.Conversation, active *app.Item) int64 {
	var items []app.Item
	for _, t := range cur.Turns {
		items = append(items, t.Items...)
	}
	return m.stepElapsed(items, active, cur.TurnStartedAt)
}

// stepElapsed times the active step of items, falling back to the earliest
// start among them and then to the turn start.
func (m *Model) stepElapsed(items []app.Item, active *app.Item, turnStarted time.Time) int64 {
	now := time.Now()
	if m.S.Now != nil {
		now = m.S.Now()
	}
	start := int64(0)
	if active != nil && active.StartedAtMs > 0 {
		start = active.StartedAtMs
	}
	if start == 0 {
		for _, it := range items {
			if it.StartedAtMs > 0 && (start == 0 || it.StartedAtMs < start) {
				start = it.StartedAtMs
			}
		}
	}
	if start == 0 && !turnStarted.IsZero() {
		start = turnStarted.UnixMilli()
	}
	if start == 0 {
		return 0
	}
	if d := now.UnixMilli() - start; d > 0 {
		return d
	}
	return 0
}

// ---------------------------------------------------------------- cache life

// syncChatCaches resets per-conversation widget state on a thread switch and
// rebuilds the theme-dependent highlight callbacks when the theme flips.
func (m *Model) syncChatCaches() {
	key := m.threadKey()
	if key != m.chat.threadKey {
		m.chat.threadKey = key
		m.chat.md = map[string]*mdEntry{}
		m.chat.diffs = map[string]*diffEntry{}
		m.chat.outputs = map[string]*outputEntry{}
		m.chat.open = map[string]bool{}
		m.chat.groupMode = map[string]string{}
		m.chat.openLine = map[string]int{}
		m.chat.lastJump = ""
		m.chat.highlight = -1
		m.chat.rowKeys = map[string]int{}
		m.chat.nextKey = 0
	}
	if m.chat.open == nil {
		m.chat.open = map[string]bool{}
	}
	if m.chat.groupMode == nil {
		m.chat.groupMode = map[string]string{}
	}
	if m.chat.openLine == nil {
		m.chat.openLine = map[string]int{}
	}
	if m.chat.md == nil {
		m.chat.md = map[string]*mdEntry{}
	}
	if m.chat.diffs == nil {
		m.chat.diffs = map[string]*diffEntry{}
	}
	if m.chat.outputs == nil {
		m.chat.outputs = map[string]*outputEntry{}
	}

	theme := "light"
	if m.Dark() {
		theme = "dark"
	}
	if m.chat.themeKey != theme || m.chat.hlEditor == nil {
		m.chat.themeKey = theme
		p := syntax.PaletteFor(m.Dark())
		m.chat.hlEditor = syntax.New(p)
		m.chat.hlMarkdown = mdHighlight(p)
		m.chat.mdLook = mdLookFor(m.theme, p)
		for _, e := range m.chat.md {
			e.theme = "" // force the new look and highlighter on the next paint
		}
	}
}

// foldOpen is a per-item fold's remembered state, or def when untouched.
func (m *Model) foldOpen(key string, def bool) bool {
	if v, ok := m.chat.open[key]; ok {
		return v
	}
	return def
}

// foldLabel names the toggle of a fold: 展开思考 / 收起思考.
func foldLabel(kind string, open bool) string {
	if open {
		return "收起" + kind
	}
	return "展开" + kind
}

// copyText puts text on the clipboard and toasts the outcome.
func (m *Model) copyText(text, done string) {
	if err := vui.SetClipboardText(text); err != nil {
		m.toast("复制失败：" + err.Error())
		return
	}
	m.toast(done)
}

// openLink follows a markdown link: a local path opens in the right panel (and
// remembers its line), an http(s) link opens in the browser.
func (m *Model) openLink(dest string) {
	d := strings.TrimSpace(dest)
	if d == "" {
		return
	}
	if strings.HasPrefix(d, "http://") || strings.HasPrefix(d, "https://") {
		if err := vapp.OpenURL(d); err != nil {
			m.toast("打开链接失败：" + err.Error())
		}
		return
	}
	path, line := splitPathLine(d)
	if path == "" {
		return
	}
	if line > 0 {
		m.chat.openLine[path] = line
	}
	m.openFile(path)
}

// splitPathLine splits "path:12" into its path and 1-based line.
func splitPathLine(dest string) (string, int) {
	if i := strings.LastIndex(dest, ":"); i > 0 {
		if n, err := strconv.Atoi(dest[i+1:]); err == nil && n > 0 {
			return dest[:i], n
		}
	}
	return dest, 0
}

// displayPath turns a file:// URL or plain path into a readable path.
func displayPath(path string) string {
	p := strings.TrimPrefix(path, "file://")
	return p
}

// baseName is the file name of a path, for image cards and file rows.
func baseName(path string) string {
	p := strings.TrimRight(displayPath(path), "/")
	if p == "" {
		return ""
	}
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		p = p[i+1:]
	}
	if p == "" {
		return filepath.Base(displayPath(path))
	}
	return p
}
