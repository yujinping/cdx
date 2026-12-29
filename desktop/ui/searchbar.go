package ui

import (
	"fmt"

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
			field := vui.TextField(&m.S.Search.Query, "会话内搜索", "搜索当前会话…").Grow(1)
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
			if vui.Button(hit.Snippet).Small().Link().Clicked() {
				m.jumpToSearchHit(i)
			}
		}
	})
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
