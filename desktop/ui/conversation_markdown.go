package ui

import (
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	mdparse "github.com/vivaui/viva/markdown"
	vui "github.com/vivaui/viva/ui"
)

// Conversation markdown is laid out block by block so the transcript can
// follow the Web UI's .md rules. Viva scales every heading from the body size
// (h1 is 1.4x, not the browser's 2em) and spaces blocks by a fraction of the
// body line height; the conversation needs the Web sizes 28 / 17 / 15.5 / 14,
// the 1.35 heading line height and the CSS margins between blocks instead.

// mdEntry is one message's markdown control, kept across paints so the parse
// and layout caches survive streaming updates.
type mdEntry struct {
	theme  string
	src    string
	blocks []mdBlock
}

// mdBlock is one top-level block of a message's markdown and the control that
// lays it out. kind, level and quote come from the parse of the whole message
// so spacing can be decided without parsing it again.
type mdBlock struct {
	kind  mdparse.Kind
	level int
	quote int
	state *mdBlockState
}

// mdBlockState is one block's layout cache. It mirrors what
// markdown.State does for a whole document, which cannot be used here because
// a block parsed outside its document would not keep its list level.
type mdBlockState struct {
	source   string
	drop     int // synthetic list blocks the source prepends; see blockSource
	view     components.MarkdownView
	look     components.MarkdownLook
	handlers vui.Handlers
	drawFn   func(*vui.DrawContext)
	width    float32
	size     float32
	line     float32
	laid     bool
	dirty    bool
	rect     gfx.Rect
}

func newMDBlockState() *mdBlockState {
	s := &mdBlockState{}
	s.drawFn = func(d *vui.DrawContext) { s.paint(d) }
	return s
}

func (s *mdBlockState) ensureLayout(canvas *gfx.Canvas, style components.MarkdownStyle, width float32) {
	if s.laid && !s.dirty && s.width == width && s.size == style.Size && s.line == style.LineHeight {
		return
	}
	var doc mdparse.Document
	doc.Parse(s.source)
	if s.drop > 0 && s.drop <= len(doc.Blocks) {
		doc.Blocks = doc.Blocks[s.drop:]
	}
	s.view.Layout(canvas, style, &doc, width)
	s.width = width
	s.size = style.Size
	s.line = style.LineHeight
	s.laid = true
	s.dirty = false
}

func (s *mdBlockState) paint(d *vui.DrawContext) {
	s.rect = d.Rect
	if d.Rect.Width <= 0 || d.Rect.Height <= 0 {
		return
	}
	s.view.Paint(d.Canvas, components.MarkdownPaint{
		Look:  s.look,
		X:     d.Rect.X,
		Y:     d.Rect.Y,
		Clip:  d.Rect,
		Links: s.handlers.Parts(),
	})
}

// offsetAt maps a window point inside the block to the nearest rendered byte
// offset of that block's text.
func (s *mdBlockState) offsetAt(point gfx.Point) (int, bool) {
	if s.rect.Width <= 0 || point.X < s.rect.X || point.X > s.rect.X+s.rect.Width ||
		point.Y < s.rect.Y || point.Y > s.rect.Y+s.rect.Height {
		return 0, false
	}
	return s.view.OffsetAt(point)
}

// setSource splits a parsed message into top-level blocks and reuses the block
// controls across streaming updates by position.
func (e *mdEntry) setSource(src string) {
	var doc mdparse.Document
	doc.Parse(src)
	old := e.blocks
	blocks := make([]mdBlock, 0, len(doc.Blocks))
	for i, b := range doc.Blocks {
		var state *mdBlockState
		if i < len(old) {
			state = old[i].state
		} else {
			state = newMDBlockState()
		}
		source, drop := markdownBlockSource(src[b.Start:b.End], b.Kind, b.Level)
		if state.source != source || state.drop != drop {
			state.source, state.drop = source, drop
			state.dirty = true
		}
		blocks = append(blocks, mdBlock{kind: b.Kind, level: b.Level, quote: b.Quote, state: state})
	}
	e.blocks = blocks
}

// markdownBlockSource returns the markdown for one block. A list item or a
// paragraph inside a list carries its level only while the list above it is
// present, so those blocks are parsed behind a synthetic nested list; drop
// says how many blocks to remove after the parse to leave only the block.
func markdownBlockSource(src string, kind mdparse.Kind, level int) (source string, drop int) {
	if level <= 0 || (kind != mdparse.Item && kind != mdparse.Paragraph) {
		return src, 0
	}
	var prefix strings.Builder
	for i := 0; i < level; i++ {
		prefix.WriteString(strings.Repeat("  ", i))
		prefix.WriteString("- x\n")
	}
	prefix.WriteString("\n")
	return prefix.String() + src, level
}

// conversationMarkdownHeading is the Web .md h1-h4 font size and the scale
// Viva applies to it: h1 has no rule of its own in the stylesheet and keeps
// the browser's 2em, which is 28px at the 14px body.
func conversationMarkdownHeading(level int) (size, scale float32) {
	switch level {
	case 1:
		return 28, 1.4
	case 2:
		return 17, 1.25
	case 3:
		return 15.5, 1.1
	default:
		return 14, 1
	}
}

func conversationMarkdownStyle(m *Model, kind mdparse.Kind, level int) components.MarkdownStyle {
	style := components.MarkdownStyle{
		Size:           conversationBodySize,
		CodeSize:       conversationCodeSize,
		LineHeight:     conversationMarkdownLineHeight,
		InlineCodePadX: 5,
		InlineCodePadY: 1,
		CodePadX:       14,
		CodePadY:       12,
		Highlight:      m.chat.hlMarkdown,
	}
	switch kind {
	case mdparse.Heading:
		// Viva multiplies the body size and line by its own heading scale, so
		// pass both divided by that scale to land on the Web sizes.
		size, scale := conversationMarkdownHeading(level)
		style.Size = size / scale
		style.LineHeight = size * 1.35 / scale
	case mdparse.Table:
		// .md table { font-size: 12.5px } inheriting the 1.55 line height.
		style.Size = 12.5
		style.LineHeight = 12.5 * 1.55
	}
	return style
}

// conversationMarkdownGap is the CSS margin between two blocks: adjacent
// vertical margins collapse to the larger of the previous block's bottom
// margin and this block's top margin.
func conversationMarkdownGap(prev, cur mdBlock) float32 {
	return max(markdownBlockMarginBottom(prev, cur), markdownBlockMarginTop(prev, cur))
}

func markdownBlockMarginTop(prev, cur mdBlock) float32 {
	if cur.quote > 0 && prev.quote == 0 {
		return 8 // .md blockquote { margin: 8px 0 }
	}
	switch cur.kind {
	case mdparse.Heading:
		return 14
	case mdparse.Code:
		return 8 // .md pre.code { margin: 8px 0 10px }
	case mdparse.Rule:
		return 12 // .md hr { margin: 12px 0 }
	case mdparse.Table:
		return 8 // .md .table-wrap { margin: 8px 0 }
	case mdparse.Item:
		return 2 // .md li { margin: 2px 0 }
	}
	return 0
}

func markdownBlockMarginBottom(prev, cur mdBlock) float32 {
	if prev.quote > 0 && cur.quote == 0 {
		return 8
	}
	switch prev.kind {
	case mdparse.Heading:
		return 6
	case mdparse.Paragraph:
		return 8 // .md p { margin: 0 0 8px }
	case mdparse.Item:
		if cur.kind == mdparse.Item || (cur.kind == mdparse.Paragraph && cur.level > 0) {
			return 2
		}
		return 9 // .md ul, .md ol { margin: 0 0 9px }
	case mdparse.Code:
		return 10
	case mdparse.Rule:
		return 12
	case mdparse.Table:
		return 8
	}
	return 0
}

// markdownBlockPointer routes a click on a message's markdown: first to a
// link the block painted, then to a path:line reference under the pointer.
func (m *Model) markdownBlockPointer(e *mdEntry) func(gfx.PointerEvent) gfx.EventResult {
	return func(ev gfx.PointerEvent) gfx.EventResult {
		if ev.Kind != gfx.PointerDown || ev.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		for i := range e.blocks {
			st := e.blocks[i].state
			if at, ok := ev.Target.In(st.handlers.Parts()); ok {
				if dest := st.view.Link(at); dest != "" {
					m.openLink(dest)
					return gfx.EventResult{Handled: true}
				}
			}
		}
		for i := range e.blocks {
			st := e.blocks[i].state
			off, ok := st.offsetAt(gfx.Point{X: ev.X, Y: ev.Y})
			if !ok {
				continue
			}
			if ref := fileRefAt(e.plainText(), e.plainBase(i)+off); ref != "" {
				m.openLink(ref)
				return gfx.EventResult{Handled: true}
			}
		}
		return gfx.EventResult{}
	}
}

func (e *mdEntry) plainText() string {
	var b strings.Builder
	for i, block := range e.blocks {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(block.state.view.PlainText())
	}
	return b.String()
}

func (e *mdEntry) plainBase(index int) int {
	base := 0
	for i := 0; i < index && i < len(e.blocks); i++ {
		base += len(e.blocks[i].state.view.PlainText()) + 1
	}
	return base
}

// markdownView renders markdown text with one control per block kept across
// paints, sized to the conversation column.
func (m *Model) markdownView(key, label, text string, width float32) {
	e := m.chat.md[key]
	if e == nil {
		e = &mdEntry{}
		m.chat.md[key] = e
	}
	if e.theme != m.chat.themeKey {
		e.theme = m.chat.themeKey
		for _, b := range e.blocks {
			b.state.dirty = true
		}
	}
	src := linkifyText(text)
	if e.src != src {
		e.src = src
		e.setSource(src)
	}
	if width < 120 {
		width = 120
	}
	if len(e.blocks) == 0 {
		return
	}
	pointer := m.markdownBlockPointer(e)
	for i := range e.blocks {
		b := &e.blocks[i]
		st := b.state
		st.look = m.chat.mdLook
		st.handlers.Pointer = pointer
		style := conversationMarkdownStyle(m, b.kind, b.level)
		st.ensureLayout(vui.Canvas(), style, width)
		gap := float32(0)
		if i > 0 {
			gap = conversationMarkdownGap(e.blocks[i-1], *b)
		}
		vui.Control(label, &st.handlers).Draw(st.drawFn).FillWidth().Height(st.view.Height()).MarginTop(gap)
	}
}
