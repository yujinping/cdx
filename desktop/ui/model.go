// Package ui renders desktop/app.State with Viva. Every screen is a projection
// of the state model: clicks call app.State methods, and nothing here talks to
// the daemon except through the app.Backend seam.
package ui

import (
	"context"
	"time"

	vapp "github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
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

	theme     gfx.Theme
	themeMode string
	toaster   vui.Toaster

	// Layout: the drag state the two pane dividers keep between frames. The
	// widths themselves live in Local and are read every frame, so a window
	// that grew shows the width the user chose again (R-62).
	sideDiv  dividerState
	rightDiv dividerState
	// pageW is the window's width as the last frame laid it out; the display
	// widths read it when the layout is asked outside a frame (tests).
	pageW float32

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

	// CLI installer seams for the 文件 menu; nil uses the platform installer.
	installCLI   func() (platform.CLIInstallResult, error)
	uninstallCLI func() (platform.CLIInstallResult, error)

	// External link opener seam; nil uses the system browser.
	openURL func(string) error

	// Command palette (Cmd+K).
	paletteOpen     bool
	paletteQuery    string
	paletteSelected int
	paletteThreads  []app.ThreadRow

	// Overlays whose visibility survives a frame.
	searchOpen   bool
	settingsOpen bool
	diagOpen     bool

	// mainTab is the tab shown in the conversation column: "" is the
	// conversation itself, app.TabChanges is the 变更 view, and any other id is
	// a file or diff preview tab.
	mainTab string

	// fileSearch is the workspace file search dialog opened by the right
	// panel's 搜索文件 button.
	fileSearch fileSearchState

	// Overlay state that must survive a frame: settings drafts and cost
	// selections, approval form values, and the image preview.
	settingsTab string
	settings    settingsState
	approvals   approvalState
	viewer      imageViewer

	// filePrompt guards unsaved source edits before an operation that would
	// replace the editor buffer. fileReloadConfirm is the destructive reload
	// confirmation shown after a save conflict.
	filePrompt        filePromptState
	fileReloadConfirm bool

	// Per-pane widget state; each pane's file owns its type and its fields.
	chat     chatState
	composer composerState
	panel    panelState
	sidebar  sidebarState

	// The window's system WebView host and the Markdown preview that reuses
	// one WebView for the current file (mdpreview.go).
	webHost vapp.WebHost
	md      mdPreview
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
	if m.Local != nil && len(m.Local.WSExpanded) > 0 {
		m.sidebar.wsExpanded = make(map[string]bool, len(m.Local.WSExpanded))
		for path, expanded := range m.Local.WSExpanded {
			m.sidebar.wsExpanded[path] = expanded
		}
	}
	return m
}

// The Web UI's scrollbars: a 12px track, an inset of 4 leaving a 4px thumb
// (public/style.css ::-webkit-scrollbar). Every scroll area that declares
// scrollbars shares this geometry. Viva paints a bar over the scroll area's
// right edge rather than taking its width out of the layout, so each scroll
// area leaves scrollbarGutter free on the right: the content ends where the
// track begins, as it does beside the Web UI's classic scrollbar.
const (
	scrollbarSize   = 12
	scrollbarGutter = scrollbarSize
)

// PageConfig is the Viva page this model draws: the view function and the
// theme it paints with.
func (m *Model) PageConfig() vui.PageConfig {
	return vui.PageConfig{
		View:          m.page,
		Theme:         &m.theme,
		ScrollbarSize: scrollbarSize,
		BarStyle:      components.ScrollBarStyle{Inset: 4},
	}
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
	m.themeMode = "light"
	if name == "dark" {
		m.themeMode = "dark"
	}
	m.theme = webTheme(m.themeMode == "dark")
}

// webTheme is the desktop palette. It mirrors the tokens in public/style.css
// (the dark :root and the light override) so the window reads like the Web UI:
// the recessed app background, elevated panels, blue accent, and the Web
// metrics (30px controls, 9/12 radii, 13.5px body text).
func webTheme(dark bool) gfx.Theme {
	metrics := gfx.Metrics{
		ControlHeight: 30,
		RadiusControl: 9,
		RadiusSurface: 12,
		FontSizeS:     11.5,
		FontSizeM:     13.5,
		FontSizeL:     18,
		PadControlX:   10,
		PadSurface:    14,
		GapItem:       6,
	}
	if dark {
		return gfx.Theme{
			Background:          gfx.RGB24(0x2d2d34),
			Foreground:          gfx.RGB24(0xededef),
			Card:                gfx.RGB24(0x33333b),
			CardForeground:      gfx.RGB24(0xededef),
			CardElevated:        gfx.RGB24(0x393942),
			Popover:             gfx.RGB24(0x40404a),
			PopoverForeground:   gfx.RGB24(0xededef),
			Muted:               gfx.RGB24(0x393942),
			MutedForeground:     gfx.RGB24(0x9b9ba4),
			Border:              gfx.RGB24(0x4d4d58),
			Hover:               gfx.RGBA(255, 255, 255, 0.055),
			Input:               gfx.RGB24(0x4d4d58),
			Primary:             gfx.RGB24(0x4f8cff),
			PrimaryForeground:   gfx.RGB24(0xffffff),
			Selection:           gfx.RGBA(164, 139, 255, 0.28),
			SelectionForeground: gfx.RGB24(0xededef),
			Secondary:           gfx.RGB24(0x393942),
			SecondaryForeground: gfx.RGB24(0xededef),
			Accent:              gfx.RGB24(0x393942),
			AccentForeground:    gfx.RGB24(0xededef),
			Ring:                gfx.RGB24(0x4f8cff),
			Success:             gfx.RGB24(0x4ade80),
			Danger:              gfx.RGB24(0xf87171),
			DangerForeground:    gfx.RGB24(0xffffff),
			Warning:             gfx.RGB24(0xeab308),
			Info:                gfx.RGB24(0x4f8cff),
			Chart: [5]gfx.Color{
				gfx.RGB24(0x8ec5ff), gfx.RGB24(0x2b7fff), gfx.RGB24(0x155dfc),
				gfx.RGB24(0x1447e6), gfx.RGB24(0x193cb8),
			},
			Metrics:    metrics,
			Transition: gfx.DefaultMotion(),
		}
	}
	return gfx.Theme{
		Background:          gfx.RGB24(0xf7f7f8),
		Foreground:          gfx.RGB24(0x18181b),
		Card:                gfx.RGB24(0xffffff),
		CardForeground:      gfx.RGB24(0x18181b),
		CardElevated:        gfx.RGB24(0xffffff),
		Popover:             gfx.RGB24(0xffffff),
		PopoverForeground:   gfx.RGB24(0x18181b),
		Muted:               gfx.RGB24(0xf4f4f5),
		MutedForeground:     gfx.RGB24(0x71717a),
		Border:              gfx.RGB24(0xe4e4e7),
		Hover:               gfx.RGBA(24, 24, 27, 0.05),
		Input:               gfx.RGB24(0xe4e4e7),
		Primary:             gfx.RGB24(0x2f6fed),
		PrimaryForeground:   gfx.RGB24(0xffffff),
		Selection:           gfx.RGBA(107, 63, 242, 0.18),
		SelectionForeground: gfx.RGB24(0x18181b),
		Secondary:           gfx.RGB24(0xf4f4f5),
		SecondaryForeground: gfx.RGB24(0x18181b),
		Accent:              gfx.RGB24(0xf4f4f5),
		AccentForeground:    gfx.RGB24(0x18181b),
		Ring:                gfx.RGB24(0x2f6fed),
		Success:             gfx.RGB24(0x15803d),
		Danger:              gfx.RGB24(0xdc2626),
		DangerForeground:    gfx.RGB24(0xffffff),
		Warning:             gfx.RGB24(0xa16207),
		Info:                gfx.RGB24(0x2f6fed),
		Chart: [5]gfx.Color{
			gfx.RGB24(0x8ec5ff), gfx.RGB24(0x2b7fff), gfx.RGB24(0x155dfc),
			gfx.RGB24(0x1447e6), gfx.RGB24(0x193cb8),
		},
		Metrics:    metrics,
		Transition: gfx.DefaultMotion(),
	}
}

// Dark reports whether the dark palette is active.
func (m *Model) Dark() bool { return m.themeMode == "dark" }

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
	if vui.Shortcut(vui.Primary, "s") {
		if tab := m.mainTabActive(); tab != nil && tab.Kind == app.TabKindView && m.fileViewIsSource(&m.S.Panel.View) {
			_, _ = m.saveSourceEditor()
		}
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
	m.mainTab = ""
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
	if err := m.S.OpenThread(m.Context(), id); err == nil {
		m.expandOpenedThread()
	}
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
