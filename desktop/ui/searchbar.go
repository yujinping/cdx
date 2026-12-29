package ui

import (
	"fmt"

	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
)

// searchBarView is the in-conversation search strip. It sits at the top of
// the conversation column so results never cover the messages they point at.
func (m *Model) searchBarView() {
	if !m.searchOpen {
		return
	}
	t := vui.PageTheme()
	vui.Column().FillWidth().PadX(12).PadY(7).Gap(6).Background(t.Card).Children(func() {
		vui.Row().FillWidth().Gap(8).Children(func() {
			field := vui.TextField(&m.S.Search.Query, "会话内搜索", "搜索当前会话…").Grow(1).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Key == gfx.KeyEscape {
					m.toggleSearch()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			if field.Changed() || field.Submitted() {
				if err := m.S.SearchThread(m.Context(), m.S.Search.Query); err != nil {
					m.toast("搜索失败：" + err.Error())
				}
			}
			if vui.Button("关闭搜索").Small().Clicked() {
				m.toggleSearch()
			}
		})

		q := m.S.Search.Query
		if q == "" {
			return
		}
		if !m.S.Search.Available {
			vui.Text("该会话暂不支持全文搜索").Muted()
			return
		}
		hits := m.S.Search.Hits
		if len(hits) == 0 {
			vui.Text("没有匹配").Muted()
			return
		}
		count := fmt.Sprintf("%d 条", len(hits))
		if m.S.Search.Truncated {
			count += "（已截断）"
		}
		vui.Text(count).Muted()
		for i := range hits {
			vui.KeyInt(i)
			hit := hits[i]
			vui.Row().FillWidth().Items(vui.Center).Gap(6).Children(func() {
				vui.Text(searchHitRole(hit.Role)).Small().Muted()
				if vui.Button(hit.Snippet).Small().Link().Clicked() {
					m.jumpToSearchHit(i)
				}
			})
		}
	})
}

// searchHitRole is the role label the Web results show before each snippet.
func searchHitRole(role string) string {
	switch role {
	case "user":
		return "你"
	case "assistant":
		return "AI"
	case "":
		return "消息"
	default:
		return role
	}
}

func (m *Model) jumpToSearchHit(index int) {
	target, ok := m.S.JumpToHit(index)
	if !ok {
		return
	}
	// Search hits may be older than the loaded turn window. Page backwards
	// until the target is present, stopping when history is exhausted.
	for pages := 0; pages < 100; pages++ {
		if m.S.ItemLoaded(target) || m.S.Current == nil || !m.S.Current.HasEarlier {
			break
		}
		if err := m.S.LoadEarlier(m.Context()); err != nil {
			break
		}
	}
}
