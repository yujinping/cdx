package ui

// Conversation geometry and type copied from the Web UI's #messages, .item,
// .msg-role, .md and item-card rules. Keeping these values together prevents a
// generic widget metric from drifting away from the conversation surface.
const (
	contentMax                     = float32(1040)
	conversationBodySize           = float32(14)
	conversationBodyLineHeight     = float32(21.7)
	conversationMarkdownLineHeight = float32(22.68)
	conversationCodeSize           = float32(12.5)
	conversationItemGap            = float32(18)
	conversationActivityGap        = float32(10)
	conversationUserTopGap         = float32(20)
)

// conversationLayout is the response of #messages at one conversation-pane
// width. Desktop's side panes are fixed chrome, so their conversation pane is
// the equivalent of the Web UI's viewport for these three breakpoint bands.
type conversationLayout struct {
	padTop    float32
	padSide   float32
	padBottom float32
	showRail  bool
}

func conversationLayoutAt(width float32) conversationLayout {
	switch {
	case width > 900:
		return conversationLayout{padTop: 22, padSide: chatRailInset, padBottom: 8, showRail: true}
	case width > 820:
		return conversationLayout{padTop: 22, padSide: 20, padBottom: 8}
	default:
		return conversationLayout{padTop: 16, padSide: 12, padBottom: 8}
	}
}

func (m *Model) chatLayout() conversationLayout {
	return conversationLayoutAt(m.mainColumnWidth())
}

// chatContentWidth is the width Viva gives one conversation row after the
// responsive stream padding and scrollbar gutter and before its 1040px cap.
func (m *Model) chatContentWidth() float32 {
	layout := m.chatLayout()
	width := m.mainColumnWidth() - layout.padSide*2 - scrollbarGutter
	if width > contentMax {
		width = contentMax
	}
	if width < 120 {
		width = 120
	}
	return width
}

func conversationRowBottomGap(r chatRow) float32 {
	if r.kind == rowGroup {
		return conversationActivityGap
	}
	return conversationItemGap
}

func conversationUserMargin(r chatRow) float32 {
	if r.kind == rowItem && camel(r.item.Type) == "userMessage" {
		return conversationUserTopGap
	}
	return 0
}

// conversationRowTopGap models the CSS vertical-margin collapse between two
// items: the previous item's bottom margin and the next one's top margin do not
// sum, the larger one wins.
func conversationRowTopGap(prev *chatRow, current chatRow, index int) float32 {
	top := conversationUserMargin(current)
	if index == 0 || prev == nil {
		return top
	}
	below := conversationRowBottomGap(*prev)
	if top < below {
		return 0
	}
	return top - below
}
