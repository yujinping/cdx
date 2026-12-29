// Package ui renders desktop/app.State with Viva. Every screen is a projection
// of the state model: clicks call app.State methods, and nothing here talks to
// the daemon except through the app.Backend seam.
package ui

import (
	"context"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/imagepreview"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/platform"
)

// Model is the root page model: the app state, the backend seam, the Viva
// Delivery that carries background updates to the window thread, and the
// widget state that must survive a frame.
type Model struct {
	S     *app.State
	B     app.Backend
	D     *vapp.Delivery
	Local *platform.LocalConfig

	ctx context.Context

	theme   gfx.Theme
	toaster vui.Toaster

	// Layout: splitter positions in pixels (sidebar width, right panel width).
	sideSplit  vui.SplitterState
	rightSplit vui.SplitterState
	// sideSpan and rightSpan remember the room each splitter had last frame so
	// a window resize is told apart from a drag (only a drag is persisted).
	sideSpan  float32
	rightSpan float32
	// sideSettle is the frame after the sidebar width was set from outside the
	// splitter (a double click restoring the default), when the stale Pos must
	// not be read as a drag.
	sideSettle bool
	// rightSettle is the frame after the splitter was given a new span, when
	// the splitter may clamp Pos to the room it has.
	rightSettle bool

	// Composer binding. The TextArea edits draftField (a Field owns the
	// editor's undo history and selection, which the native Edit menu drives);
	// draft mirrors its text for the rest of the model, and draftFor is the
	// thread key the text belongs to, so switching threads reloads it.
	draft      string
	draftField vui.Field
	draftFor   string

	// Clipboard seams for the menu-driven edit commands; nil uses the
	// system clipboard.
	readClipboard  func() (string, error)
	writeClipboard func(string) error

	// Command palette (Cmd+K).
	paletteOpen     bool
	paletteQuery    string
	paletteSelected int
	paletteThreads  []app.ThreadRow

	// Overlays whose visibility survives a frame.
	searchOpen   bool
	settingsOpen bool
	diagOpen     bool

	// Overlay state that must survive a frame: settings drafts and cost
	// selections, approval form values, and the image preview.
	settingsTab string
	settings    settingsState
	approvals   approvalState
	viewer      imageViewer

	// Per-pane widget state; each pane's file owns its type and its fields.
	chat     chatState
	composer composerState
	panel    panelState
	sidebar  sidebarState
}

// New builds the page model from the loaded local config. It does no I/O.
func New(s *app.State, b app.Backend, d *vapp.Delivery, local *platform.LocalConfig) *Model {
	m := &Model{S: s, B: b, D: d, Local: local, ctx: context.Background()}
	if m.Local == nil && s != nil {
		m.Local = s.Local
	}
	if s != nil && s.Reconnect == nil && b != nil {
		s.Reconnect = func(ctx context.Context) error { return s.LoadBootstrap(ctx) }
	}
	m.sideSplit.Pos = m.sideWidth()
	if s != nil && local != nil && local.RightPanelOpen {
		s.Panel.Open = true
	}
	m.applyTheme(m.themeName())
	m.settingsTab = settingsTabGeneral
	m.settings.syncFrom(s, m.Local)
	m.approvals.questions = map[string]*questionDraft{}
	m.viewer.preview = imagepreview.New()
	m.draft = s.Draft()
	m.draftField.SetText(m.draft)
	m.draftFor = m.threadKey()
	return m
}

// PageConfig is the Viva page this model draws: the view function and the
// theme it paints with.
func (m *Model) PageConfig() vui.PageConfig {
	return vui.PageConfig{View: m.page, Theme: &m.theme}
}

// Start subscribes to /api/events for the lifetime of ctx, loads the first
// screen, and hands every update to the window thread through the Viva
// Delivery.
func (m *Model) Start(ctx context.Context) {
	if m.B == nil || m.D == nil || m.S == nil {
		return
	}
	m.ctx = ctx
	// Post refuses updates until the window loop is bound, and these goroutines
	// start before the window exists: wait for it rather than touching the
	// model from the wrong thread.
	post := func(fn func()) { m.post(ctx, fn) }
	go func() {
		err := m.B.Events(ctx, func(ev app.Event) {
			post(func() { m.S.ApplyEvent(ev) })
		}, func(st app.ConnStatus) {
			post(func() { m.S.SetConn(st) })
		})
		if err != nil && ctx.Err() == nil {
			post(func() { m.S.PushBanner("事件流已断开："+err.Error(), m.S.Reconnect) })
		}
	}()
	go post(func() {
		_ = m.S.LoadBootstrap(ctx)
	})
}

// post hands an update to the window thread, retrying until the window loop is
// bound or ctx ends. It is the only way background work touches the model.
func (m *Model) post(ctx context.Context, fn func()) {
	if m.D == nil {
		return
	}
	for !m.D.Post(fn) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// Context is the lifetime context used by click handlers.
func (m *Model) Context() context.Context {
	if m.ctx != nil {
		return m.ctx
	}
	return context.Background()
}

// ---------------------------------------------------------------- theme

func (m *Model) themeName() string {
	if m.Local != nil && m.Local.Theme == "dark" {
		return "dark"
	}
	return "light"
}

func (m *Model) applyTheme(name string) {
	if name == "dark" {
		m.theme = gfx.DarkTheme()
		return
	}
	m.theme = gfx.LightTheme()
}

// Dark reports whether the dark palette is active.
func (m *Model) Dark() bool { return m.theme.Background == gfx.DarkTheme().Background }

// ToggleTheme flips light/dark and persists the choice locally.
func (m *Model) ToggleTheme() {
	if m.Dark() {
		m.SetTheme("light")
		return
	}
	m.SetTheme("dark")
}

// SetTheme applies "light" or "dark" and saves it to the local config.
func (m *Model) SetTheme(name string) {
	if name != "dark" {
		name = "light"
	}
	m.applyTheme(name)
	if m.Local != nil {
		m.Local.Theme = name
		_ = m.Local.Save()
	}
}

// ---------------------------------------------------------------- layout sizes

func (m *Model) sideWidth() float32 {
	if m.Local != nil && m.Local.SidebarWidth >= platform.MinSidebarWidth {
		return m.Local.SidebarWidth
	}
	return platform.DefaultSidebarWidth
}

func (m *Model) rightWidth() float32 {
	if m.Local != nil && m.Local.RightPanelWidth >= platform.MinRightPanelWidth {
		return m.Local.RightPanelWidth
	}
	return platform.DefaultRightPanelWidth
}

// ---------------------------------------------------------------- shortcuts

// shortcuts declares the page-level keyboard shortcuts. They run during the
// paint that sees the key, before any widget.
func (m *Model) shortcuts() {
	if vui.Shortcut(vui.Primary, "n") {
		m.newThread()
	}
	if vui.Shortcut(vui.Primary, "k") {
		m.togglePalette()
	}
	if vui.Shortcut(vui.Primary, "f") {
		m.toggleSearch()
	}
	if vui.Shortcut(vui.Primary, ".") {
		_ = m.S.Stop(m.Context())
	}
	if vui.Shortcut(vui.Primary, "enter") {
		m.submitComposer()
	}
	if vui.Shortcut(vui.Alt, "up") {
		_ = m.S.MoveThread(m.Context(), -1)
	}
	if vui.Shortcut(vui.Alt, "down") {
		_ = m.S.MoveThread(m.Context(), 1)
	}
	if vui.Shortcut(0, "escape") {
		m.handleEscape()
	}
}

// handleEscape runs Escape in the Web shortcut order: close the search strip
// first, then decline the top-most approval Escape can answer. Widgets call
// it when the keyboard focus is a text field, where a page Shortcut does not
// act; the page Shortcut covers the rest.
func (m *Model) handleEscape() bool {
	if m.searchOpen {
		m.toggleSearch()
		return true
	}
	if m.S == nil {
		return false
	}
	denied, _ := m.S.DenyFirstEsc(m.Context())
	return denied
}

func (m *Model) newThread() {
	m.S.NewThread()
	m.syncDraft()
}

// toggleSearch opens or closes the in-conversation search bar (Cmd+F).
func (m *Model) toggleSearch() {
	if m.searchOpen {
		m.searchOpen = false
		if m.S != nil {
			m.S.ClearSearch()
		}
		return
	}
	m.searchOpen = true
	if m.S != nil {
		m.S.Search.Query = ""
		m.S.Search.Hits = nil
	}
}

// ---------------------------------------------------------------- palette

func (m *Model) togglePalette() {
	if m.paletteOpen {
		m.paletteOpen = false
		return
	}
	m.paletteOpen = true
	m.paletteQuery = ""
	m.paletteSelected = 0
	m.fillPalette("")
}

func (m *Model) fillPalette(query string) {
	m.paletteThreads = m.paletteThreads[:0]
	if m.S == nil {
		return
	}
	list := app.FilterThreads(append([]app.ThreadRow(nil), m.S.Threads...), query)
	list = app.OrderThreads(list, "updated")
	m.paletteThreads = append(m.paletteThreads, list...)
	if m.paletteSelected >= len(m.paletteThreads) || m.paletteSelected < 0 {
		m.paletteSelected = 0
	}
}

func (m *Model) choosePalette(index int) {
	if index < 0 || index >= len(m.paletteThreads) {
		return
	}
	id := m.paletteThreads[index].ID
	m.paletteOpen = false
	_ = m.S.OpenThread(m.Context(), id)
}

func (m *Model) choosePaletteSelected() {
	if len(m.paletteThreads) == 0 {
		return
	}
	m.choosePalette(m.paletteSelected)
}

func (m *Model) movePaletteSelection(delta int) {
	n := len(m.paletteThreads)
	if n == 0 {
		return
	}
	m.paletteSelected = (m.paletteSelected + delta + n) % n
}

// ---------------------------------------------------------------- draft sync

func (m *Model) threadKey() string {
	if m.S == nil {
		return ""
	}
	if m.S.CurrentID != "" {
		return m.S.CurrentID
	}
	return "new:" + m.S.WorkDir
}

// syncDraft keeps the composer's text field and the state's per-thread draft
// in step: on thread switch it loads the stored draft, otherwise it pushes
// what the user typed. The field is the source of truth; m.draft mirrors it.
func (m *Model) syncDraft() {
	if m.S == nil {
		return
	}
	text := m.draftField.Text()
	key := m.threadKey()
	if key != m.draftFor {
		m.draftFor = key
		stored := m.S.Draft()
		if text != stored {
			m.draftField.SetText(stored)
		}
		m.draft = stored
		return
	}
	m.draft = text
	if text != m.S.Draft() {
		m.S.SetDraft(text)
	}
}

// ---------------------------------------------------------------- toasts

// toast shows a short message.
func (m *Model) toast(msg string) {
	if msg == "" {
		return
	}
	m.toaster.Show("", msg, vui.ToastDefault)
	m.S.Toast(msg)
}
