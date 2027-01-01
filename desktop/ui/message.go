package ui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	vui "github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/ui/textview"

	"github.com/yujinping/cdx/desktop/app"
	"github.com/yujinping/cdx/desktop/ui/syntax"
)

// Item roles, matching itemRole in public/activity.js.
const (
	roleSkip    = "skip"
	roleFocus   = "focus"
	roleProcess = "process"
)

// chatImagePreview opens decoded image bytes in the shared image preview.
// It stays a variable so message-view tests can substitute a recording hook.
var chatImagePreview = func(m *Model, title string, data []byte) error {
	return m.openImagePreview(title, data)
}

// diffEntry is one file diff's control and the raw diff it was built from.
type diffEntry struct {
	view   *codeeditor.Diff
	raw    string
	result components.CodeDiffResult
}

// outputEntry is one command output's text view and the text it was given.
type outputEntry struct {
	view *textview.View
	text string
	rev  uint64
}

// itemView renders one conversation item by type.
func (m *Model) itemView(it app.Item, turnID string, rowBox vui.Box) {
	t := vui.PageTheme()
	switch camel(it.Type) {
	case "userMessage":
		m.userMessageView(it, turnID, t, rowBox)
	case "agentMessage":
		m.agentMessageView(it, t, rowBox)
	case "reasoning":
		m.reasoningView(it, t)
	case "commandExecution":
		m.commandView(it, t)
	case "fileChange":
		m.fileChangeView(it, t)
	case "plan":
		m.planView(it, t)
	case "mcpToolCall", "dynamicToolCall":
		m.toolView(it, t)
	case "webSearch":
		m.webSearchView(it, t)
	case "imageView":
		m.imageViewItem(it, t)
	case "systemError":
		m.systemErrorView(it, t)
	case "systemNote":
		m.systemNoteView(it, t)
	case "contextCompaction":
		m.compactionView(it, t)
	default:
		m.genericView(it, t)
	}
}

// ---------------------------------------------------------------- user

func (m *Model) userMessageView(it app.Item, turnID string, t *vui.Theme, rowBox vui.Box) {
	text := firstNonEmpty(it.UserText, it.Text)
	vui.Column().FillWidth().Gap(5).Children(func() {
		vui.Row().Gap(6).Items(vui.Center).Children(func() {
			vui.Text("YOU").FontSize(11).LineHeight(17.05).Color(m.muted2())
			edit := m.rowActionButton("编辑", "回到这条消息之前并重新发送", rowBox)
			if edit.Clicked() {
				turn := turnID
				vui.After(func() { _ = m.S.EditAndResend(m.Context(), turn) })
			}
		})
		vui.Column().FillWidth().PadSides(10, 14, 10, 14).Gap(6).Background(t.CardElevated).
			Border(1, t.Border).Radius(12).Children(func() {
			if strings.TrimSpace(text) != "" {
				vui.Paragraph(text, 0).FontSize(conversationBodySize).LineHeight(conversationBodyLineHeight)
			}
			for _, img := range it.Images {
				m.attachmentRow(img)
			}
		})
	})
}

// rowActionButton is a message-header action (编辑 / 复制). The Web UI keeps it
// invisible until the message row is hovered or the action takes keyboard
// focus (.msg-role .edit-msg); it follows the row's List identity here.
func (m *Model) rowActionButton(label, tip string, rowBox vui.Box) vui.Box {
	// .mini.edit-msg: 10.5px, padding 1px 6px, so the role line stays 20px
	// tall as it is in the Web UI (.msg-role).
	btn := vui.Button(label).Small().Ghost().FontSize(10.5).Height(20).PadLeft(6).PadRight(6).Tooltip(tip)
	return btn.StateFrom(rowBox).Opacity(0).Transition().
		Hover(vui.Look{}.Opacity(1)).Focus(vui.Look{}.Opacity(1))
}

// attachmentRow is one attached image: its name and a way to preview it.
func (m *Model) attachmentRow(path string) {
	name := baseName(path)
	if name == "" {
		name = path
	}
	vui.Row().Gap(6).Children(func() {
		vui.Text(name).Small().Muted().Ellipsis().Grow(1)
		if vui.Button("查看图片").Small().Ghost().Clicked() {
			m.openChatImage(name, path)
		}
	})
}

// openChatImage loads an image through the backend and hands it to the shared
// preview overlay.
func (m *Model) openChatImage(title, path string) {
	data, err := m.S.Backend.Image(m.Context(), path)
	if err != nil {
		m.toast("读取图片失败：" + err.Error())
		return
	}
	if err := chatImagePreview(m, title, data); err != nil {
		m.toast("打开图片失败：" + err.Error())
	}
}

// ---------------------------------------------------------------- agent

func (m *Model) agentMessageView(it app.Item, t *vui.Theme, rowBox vui.Box) {
	text := firstNonEmpty(it.Text, it.Message)
	th := splitThink(text)
	vui.Column().FillWidth().Gap(5).Children(func() {
		vui.Row().Gap(6).Items(vui.Center).Children(func() {
			vui.Text("AI").FontSize(11).LineHeight(17.05).Color(m.muted2())
			if m.rowActionButton("复制", "复制这条消息", rowBox).Clicked() {
				m.copyText(text, "已复制消息")
			}
		})
		if th.HasThink {
			m.thinkBlockView(it, th, t)
		}
		if strings.TrimSpace(th.Answer) != "" {
			key := "msg:" + it.ID
			if th.HasThink {
				key += ":answer"
			}
			vui.Column().FillWidth().Pad(2).Children(func() {
				m.markdownView(key, "回答", th.Answer, m.chatContentWidth()-4)
			})
		}
	})
}

// thinkBlockView folds the  thinking… segment a model leaked into its answer.
func (m *Model) thinkBlockView(it app.Item, th thinkParts, t *vui.Theme) {
	key := "think:" + it.ID
	open := m.foldOpen(key, false)
	label := "思考过程"
	if it.Streaming {
		label = "思考中…"
	}
	vui.Column().FillWidth().Background(t.Card).Border(1, m.borderSoft()).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("✦ " + label).FontSize(12).Bold()
			vui.Badge(strconv.Itoa(thinkChars(th.Thinking)) + " 字")
			if vui.Button(foldLabel("思考", open)).Small().Ghost().FontSize(10.5).Clicked() {
				m.chat.open[key] = !open
			}
		})
		if open {
			vui.Divider().Color(m.borderSoft())
			if strings.TrimSpace(th.Thinking) != "" {
				if it.Streaming {
					vui.Paragraph(th.Thinking, 0).Mono().FontSize(12.5).LineHeight(19.375).
						FillWidth().PadSides(7, 11, 9, 11).Muted()
				} else {
					vui.Column().FillWidth().PadSides(7, 11, 9, 11).Children(func() {
						m.markdownView(key+":body", "思考", th.Thinking, m.chatContentWidth()-22)
					})
				}
			}
		} else if it.Streaming {
			if p := thinkPreview(th.Thinking, 90); p != "" {
				vui.Text(p).FontSize(12).Muted().Ellipsis().FillWidth().PadSides(0, 11, 7, 11)
			}
		}
	})
}

// ---------------------------------------------------------------- reasoning

func (m *Model) reasoningView(it app.Item, t *vui.Theme) {
	summary := reasoningSummary(it)
	content := reasoningContent(it)
	if summary == "" && content == "" {
		return
	}
	key := "reason:" + it.ID
	open := m.foldOpen(key, false)
	live := itemRunning(it)
	label := "思考完成"
	if live {
		label = "思考中…"
	}
	chars := runeCountNoSpace(summary) + runeCountNoSpace(content)
	vui.Column().FillWidth().Background(t.Card).Border(1, m.borderSoft()).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("✦ " + label + " · " + strconv.Itoa(chars) + " 字").FontSize(12).Bold()
			if vui.Button(foldLabel("思考", open)).Small().Ghost().FontSize(10.5).Clicked() {
				m.chat.open[key] = !open
			}
		})
		if open {
			vui.Divider().Color(m.borderSoft())
			vui.Column().FillWidth().Gap(4).PadSides(7, 11, 9, 11).Children(func() {
				if summary != "" {
					vui.Text("摘要").FontSize(11).Mono().Muted()
					m.markdownView(key+":summary", "思考摘要", summary, m.chatContentWidth()-22)
				}
				if content != "" {
					vui.Text("原始思维链").FontSize(11).Mono().Muted()
					m.markdownView(key+":content", "原始思维链", content, m.chatContentWidth()-22)
				}
			})
		} else if live {
			if p := lastLine(firstNonEmpty(content, summary)); p != "" {
				vui.Text(shorten(p, 90)).FontSize(12).Muted().Ellipsis().FillWidth().PadSides(0, 11, 7, 11)
			}
		}
	})
}

// ---------------------------------------------------------------- command

func (m *Model) commandView(it app.Item, t *vui.Theme) {
	st := it.Status
	if st == "" {
		st = "inProgress"
	}
	running := itemRunning(it)
	pill := commandStatusLabel(st)
	intent := commandIntent(it)
	cmd := commandText(it)
	shown, lines, _ := commandOutput(it)
	stats := commandStats(lines, it)

	key := "cmd:" + it.ID
	open := m.foldOpen(key, running || st == "inProgress")

	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Badge(pill)
			vui.Text(intent).Bold().FontSize(12)
			vui.Text(oneLine(cmd)).FontSize(11.5).Mono().Muted().Ellipsis().Grow(1)
			vui.Text(stats).FontSize(11).Muted()
			if vui.Button("复制").Small().Ghost().FontSize(10.5).Tooltip("复制命令和输出").Clicked() {
				m.copyText(joinCopy(cmd, it.AggregatedOutput), "已复制")
			}
			if vui.Button(foldLabel("输出", open)).Small().Ghost().FontSize(10.5).Clicked() {
				m.chat.open[key] = !open
			}
		})
		if !open {
			return
		}
		vui.Divider().Color(m.borderSoft())
		if it.Cwd != "" && it.Cwd != m.S.CurrentCwd() {
			vui.Text(it.Cwd).FontSize(11).Mono().Muted().Ellipsis().FillWidth().PadSides(5, 12, 5, 12)
		}
		if cmd != "" {
			vui.Paragraph("$ "+cmd, 0).Mono().FontSize(12.5).LineHeight(18.75).
				FillWidth().PadSides(9, 12, 9, 12).Background(m.codeBg())
		}
		if lines == 0 {
			empty := "没有输出"
			if running {
				empty = "运行中…"
			}
			vui.Text(empty).FontSize(11.5).Mono().Muted().FillWidth().PadSides(10, 12, 10, 12)
			return
		}
		// While a command runs the Web shows only the last 300 lines.
		text := shown
		if running {
			parts := strings.Split(shown, "\n")
			if len(parts) > 300 {
				text = strings.Join(parts[len(parts)-300:], "\n")
				lines = 300
			}
		}
		vui.Column().FillWidth().Background(m.codeBg()).Children(func() {
			m.commandOutputView(key, text, lines)
		})
	})
}

// commandStatusLabel maps a command status to the pill text.
func commandStatusLabel(st string) string {
	switch st {
	case "inProgress", "running":
		return "运行中"
	case "completed":
		return "完成"
	case "failed":
		return "失败"
	case "declined":
		return "已拒绝"
	}
	return st
}

// commandStats is the one-line summary beside the command title.
func commandStats(lines int, it app.Item) string {
	parts := []string{fmt.Sprintf("输出 %d 行", lines)}
	if it.ExitCode != nil {
		parts = append(parts, fmt.Sprintf("exit %d", *it.ExitCode))
	}
	if it.DurationMs != nil {
		parts = append(parts, fmt.Sprintf("%.1fs", float64(*it.DurationMs)/1000))
	}
	return strings.Join(parts, " · ")
}

// commandOutput trims a command's output the way the Web UI does: keep the
// tail when it exceeds 150000 characters, and report what was dropped.
func commandOutput(it app.Item) (shown string, lines, omitted int) {
	const maxOutput = 150000
	out := it.AggregatedOutput
	viewOmitted := 0
	if len(out) > maxOutput {
		viewOmitted = len(out) - maxOutput
		out = out[len(out)-maxOutput:]
	}
	total := it.OutputOmitted + viewOmitted
	if total > 0 {
		shown = fmt.Sprintf("…（前 %d 字符已省略）\n", total) + out
	} else {
		shown = out
	}
	if shown != "" {
		lines = strings.Count(shown, "\n") + 1
	}
	return shown, lines, total
}

// commandOutputView declares the read-only output text of a command card.
func (m *Model) commandOutputView(key, text string, _ int) {
	m.codeTextView(key, "输出:"+key, text, 12, 18, 12, 10, 360, vui.PageTheme().Foreground, true)
}

// codeTextView declares a scroll-capped fixed-pitch text body. The entry keeps
// its view across paints so streaming updates preserve the scroll state.
func (m *Model) codeTextView(key, label, text string, size, line, padX, padY, maxHeight float32, color gfx.Color, follow bool) {
	e := m.chat.outputs[key]
	if e == nil {
		e = &outputEntry{view: &textview.View{}}
		m.chat.outputs[key] = e
	}
	if e.text != text {
		e.text = text
		e.rev++
	}
	rows := strings.Split(text, "\n")
	h := float32(len(rows))*line + padY*2
	scroll := h > maxHeight
	if scroll {
		h = maxHeight
	}
	e.view.Declare(textview.Spec{
		Label:      label,
		Source:     textview.Strings(rows),
		Font:       gfx.TextStyle{Size: size, Mono: true, Color: color},
		LineHeight: line,
		PadX:       padX,
		PadY:       padY,
		Scroll:     scroll,
		Follow:     follow,
		Wrap:       true,
		Revision:   e.rev,
	}).FillWidth().Height(h)
}

// ---------------------------------------------------------------- file change

func (m *Model) fileChangeView(it app.Item, t *vui.Theme) {
	st := it.Status
	if st == "" {
		st = "inProgress"
	}
	pill := st
	switch st {
	case "inProgress":
		pill = "写入中"
	case "completed":
		pill = "已写入"
	}
	changes := it.Changes
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Badge(pill)
			vui.Text(fmt.Sprintf("%d 个文件改动", len(changes))).FontSize(12).Grow(1)
		})
		if len(changes) == 0 {
			vui.Divider().Color(m.borderSoft())
			vui.Text("没有拿到改动内容").FontSize(12).Muted().FillWidth().PadSides(8, 12, 8, 12)
			return
		}
		vui.Divider().Color(m.borderSoft())
		for i, ch := range changes {
			key := strconv.Itoa(i)
			if it.ID != "" {
				key = it.ID + ":" + key
			}
			open := m.foldOpen("change:"+key, len(changes) <= 2)
			ch := ch
			if i > 0 {
				vui.Divider().Color(m.borderSoft())
			}
			vui.Column().FillWidth().Children(func() {
				vui.Row().FillWidth().Gap(8).PadSides(7, 12, 7, 12).Children(func() {
					kind := ch.Kind
					if kind == "" {
						kind = "update"
					}
					vui.Badge(kind)
					vui.Text(ch.Path).FontSize(12).Mono().Grow(1).Ellipsis()
					if vui.Button(foldLabel("改动", open)).Small().Ghost().FontSize(10.5).Clicked() {
						m.chat.open["change:"+key] = !open
					}
				})
				if open {
					vui.Divider().Color(m.borderSoft())
					vui.Column().FillWidth().Background(m.codeBg()).Children(func() {
						m.diffView(key, ch)
					})
				}
			})
		}
	})
}

// diffView declares one file's unified diff, rebuilt when its text changes.
func (m *Model) diffView(key string, ch app.FileChange) {
	e := m.chat.diffs[key]
	if e == nil {
		e = &diffEntry{view: &codeeditor.Diff{}}
		m.chat.diffs[key] = e
	}
	if e.raw != ch.Diff {
		e.raw = ch.Diff
		e.result = syntax.DiffRowsFor(ch.Path, ch.Diff, "", "")
	}
	e.view.Snapshot = components.CodeDiffSnapshot{
		Result:    e.result,
		Layout:    components.CodeDiffUnified,
		Language:  syntax.LanguageForPath(ch.Path),
		Highlight: m.chat.hlEditor,
		ReadOnly:  true,
		FontSize:  11.5,
	}
	rows := len(e.result.Rows)
	h := float32(rows)*17.25 + 16
	if h < 64 {
		h = 64
	}
	if h > 300 {
		h = 300
	}
	codeeditor.DiffView("改动:"+key, e.view).FillWidth().Height(h)
}

// ---------------------------------------------------------------- plan

func (m *Model) planView(it app.Item, t *vui.Theme) {
	text := firstNonEmpty(it.Text, it.Message)
	if strings.TrimSpace(text) == "" {
		return
	}
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("计划").Bold().FontSize(12)
		})
		vui.Divider().Color(m.borderSoft())
		vui.Column().FillWidth().PadSides(8, 12, 10, 12).Children(func() {
			m.markdownView("plan:"+it.ID, "计划", text, m.chatContentWidth()-24)
		})
	})
}

// ---------------------------------------------------------------- tools

func (m *Model) toolView(it app.Item, t *vui.Theme) {
	ok := camel(it.Status) == "completed" || (it.Success != nil && *it.Success)
	name := firstNonEmpty(it.Tool, it.Name, "工具")
	if it.Server != "" {
		name = it.Server + " · " + name
	}
	body := firstNonEmpty(it.Text, it.Message)
	if body == "" {
		body = "{}"
	}
	key := "tool:" + it.ID
	canFold := m.collapseProcess()
	open := !canFold || m.foldOpen(key, false)
	pill := it.Status
	if pill == "" {
		if ok {
			pill = "ok"
		} else {
			pill = "…"
		}
	}
	brief := shorten(oneLine(body), 80)
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Badge(pill)
			vui.Text(name).FontSize(12).Grow(1).Ellipsis()
			vui.Text(brief).FontSize(11.5).Muted().Ellipsis()
			if vui.Button("复制").Small().Ghost().FontSize(10.5).Tooltip("复制工具结果").Clicked() {
				m.copyText(body, "已复制")
			}
			if canFold {
				if vui.Button(foldLabel("工具", open)).Small().Ghost().FontSize(10.5).Clicked() {
					m.chat.open[key] = !open
				}
			}
		})
		if open {
			vui.Divider().Color(m.borderSoft())
			m.codeTextView("tool:"+it.ID, "工具:"+it.ID, clipRunes(body, 6000), 11.5, 17.25, 12, 8, 200, vui.PageTheme().MutedForeground, false)
		}
	})
}

func (m *Model) webSearchView(it app.Item, t *vui.Theme) {
	results := it.Summary
	if len(results) == 0 {
		results = it.Content
	}
	key := "search:" + it.ID
	canFold := m.collapseProcess()
	open := !canFold || m.foldOpen(key, false)
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Row().FillWidth().Gap(8).PadSides(8, 12, 8, 12).Children(func() {
			vui.Text("联网搜索：" + it.Query).FontSize(12).Grow(1).Ellipsis()
			vui.Text(fmt.Sprintf("%d 条结果", len(results))).FontSize(11.5).Muted()
			if canFold {
				if vui.Button(foldLabel("结果", open)).Small().Ghost().FontSize(10.5).Clicked() {
					m.chat.open[key] = !open
				}
			}
		})
		if open {
			vui.Divider().Color(m.borderSoft())
			vui.Column().FillWidth().Gap(4).PadSides(8, 12, 8, 12).Children(func() {
				for _, r := range results {
					vui.Paragraph("· "+r, 0).FontSize(12)
				}
			})
		}
	})
}

// ---------------------------------------------------------------- images

func (m *Model) imageViewItem(it app.Item, t *vui.Theme) {
	path := firstNonEmpty(it.Text, it.Message)
	if path == "" && len(it.Images) > 0 {
		path = it.Images[0]
	}
	vui.Column().FillWidth().PadSides(8, 12, 8, 12).Gap(6).Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		if path == "" {
			vui.Text("图片").Bold()
			vui.Text("图片路径缺失").Small().Muted()
			return
		}
		name := baseName(path)
		if name == "" {
			name = path
		}
		vui.Row().Gap(6).Children(func() {
			vui.Badge("图片")
			vui.Text(name).Grow(1).Ellipsis()
			if vui.Button("查看图片").Small().Ghost().Clicked() {
				m.openChatImage(name, path)
			}
		})
	})
}

// ---------------------------------------------------------------- system

func (m *Model) systemErrorView(it app.Item, t *vui.Theme) {
	msg := firstNonEmpty(it.Message, it.Text)
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Danger).Radius(10).Clip().Children(func() {
		vui.Text("出错了").Bold().FontSize(12).Color(t.Danger).FillWidth().PadSides(8, 12, 8, 12)
		if strings.TrimSpace(msg) != "" {
			vui.Divider().Color(t.Danger)
			vui.Paragraph(msg, 0).FontSize(12).FillWidth().PadSides(8, 12, 8, 12)
		}
	})
}

func (m *Model) systemNoteView(it app.Item, t *vui.Theme) {
	msg := firstNonEmpty(it.Message, it.Text)
	if strings.TrimSpace(msg) == "" {
		return
	}
	vui.Row().FillWidth().Gap(6).Children(func() {
		vui.Text("·").Muted()
		vui.Text(msg).Small().Muted().Grow(1).Ellipsis()
	})
}

func (m *Model) compactionView(it app.Item, t *vui.Theme) {
	label := "上下文已压缩"
	if it.StartedAtMs > 0 {
		label = "正在压缩上下文…"
	}
	vui.Row().FillWidth().Gap(6).Children(func() {
		vui.Text("·").Muted()
		vui.Text(label).Small().Muted()
	})
}

func (m *Model) genericView(it app.Item, t *vui.Theme) {
	label := it.Type
	if label == "" {
		label = "事件"
	}
	body := firstNonEmpty(it.Text, it.Message, strings.Join(it.Content, "\n"))
	vui.Column().FillWidth().Background(t.Card).Border(1, t.Border).Radius(10).Clip().Children(func() {
		vui.Text(label).Bold().FontSize(12).FillWidth().PadSides(8, 12, 8, 12)
		if strings.TrimSpace(body) != "" {
			vui.Divider().Color(m.borderSoft())
			vui.Paragraph(clipRunes(body, 1500), 0).Mono().FontSize(11.5).LineHeight(17.25).
				FillWidth().PadSides(8, 12, 8, 12).Muted()
		}
	})
}

// ---------------------------------------------------------------- process fold

// groupView renders the header of a folded process group: what happened, how
// long it took, and the live line while it runs.
func (m *Model) groupView(r chatRow) {
	t := vui.PageTheme()
	summary, _, failed := activitySummary(r.groupItems)
	open := r.groupOpen
	// The Web UI draws the fold as one dashed button spanning the content
	// column (.activity-head): caret, live dot, summary, failure count, the
	// live line while it runs, then 展开 / 收起 on the trailing edge.
	btn := vui.Button(foldLabel("过程", open)).Ghost().FillWidth().Height(32).Shrink(0).
		Border(1, t.Border).Dashed().Radius(8).PadSides(7, 10, 7, 10).Gap(8)
	btn.Children(func() {
		if open {
			vui.Icon(ChevronDown).Width(12).Height(12).Color(t.MutedForeground)
		} else {
			vui.Icon(ChevronRight).Width(12).Height(12).Color(t.MutedForeground)
		}
		if r.groupLive {
			vui.Row().Width(7).Height(7).Radius(4).Background(t.Primary)
		} else {
			vui.Row().Width(7).Height(7).Radius(4).Background(t.MutedForeground)
		}
		vui.Text(summary).FontSize(12).Color(t.MutedForeground)
		if failed > 0 {
			vui.Text(fmt.Sprintf("失败 %d", failed)).FontSize(11).Color(t.Danger)
		}
		if r.groupLive {
			active := activeItem(r.groupItems)
			started := time.Time{}
			if cur := m.S.Current; cur != nil {
				started = cur.TurnStartedAt
			}
			ms := m.stepElapsed(r.groupItems, active, started)
			hasOut := active != nil && active.AggregatedOutput != ""
			vui.Text(activityLiveText(true, active, ms, hasOut)).FontSize(11.5).Color(t.MutedForeground).Grow(1).Ellipsis()
		}
		// .activity-act sits right after the summary (the Web's .spacer is an
		// unstyled span); only a running group's live line pushes it out.
		act := "展开"
		if open {
			act = "收起"
		}
		vui.Text(act).FontSize(11.5).Color(t.MutedForeground)
	})
	if btn.Clicked() {
		key, was := r.groupKey, r.groupOpen
		vui.After(func() {
			if was {
				m.chat.groupMode[key] = "collapsed"
			} else {
				m.chat.groupMode[key] = "expanded"
			}
		})
	}
}

// activitySummary is the fold header: 过程 · 命令 1 · 文件 2 · 用时 3s.
func activitySummary(items []app.Item) (label string, running bool, failed int) {
	counts := map[string]int{}
	var dur int64
	for _, it := range items {
		if itemRole(it) == roleSkip {
			continue
		}
		typ := camel(it.Type)
		if itemRunning(it) {
			running = true
		}
		if itemFailed(it) {
			failed++
		}
		dur += durationOf(it)
		switch typ {
		case "reasoning":
			counts["reasoning"]++
		case "agentMessage":
			counts["commentary"]++
		case "commandExecution":
			counts["command"]++
		case "fileChange", "imageGeneration":
			counts["file"] += fileCount(it)
		case "mcpToolCall", "dynamicToolCall":
			counts["tool"]++
		case "webSearch":
			counts["search"]++
		case "team":
			counts["team"]++
		case "plan":
			counts["plan"]++
		default:
			counts["other"]++
		}
	}
	bits := []string{"过程"}
	add := func(k, name string) {
		if counts[k] > 0 {
			bits = append(bits, fmt.Sprintf("%s %d", name, counts[k]))
		}
	}
	add("reasoning", "思考")
	add("commentary", "进展")
	add("command", "命令")
	add("file", "文件")
	add("tool", "工具")
	add("search", "搜索")
	add("team", "团队")
	add("plan", "计划")
	add("other", "其他")
	if !running && dur >= 1000 {
		bits = append(bits, "用时 "+clockText(dur))
	}
	return strings.Join(bits, " · "), running, failed
}

// activityLiveText is the running sentence, matching activityLiveText in
// public/activity.js.
func activityLiveText(running bool, active *app.Item, elapsedMs int64, hasOutput bool) string {
	if !running {
		return ""
	}
	clk := clock(elapsedMs)
	if active == nil {
		return "思考中… · " + clk
	}
	step := latestStep(*active)
	if step == "" {
		step = "运行中"
	}
	if camel(active.Type) == "commandExecution" && !hasOutput && elapsedMs >= 10000 {
		return "已运行 " + clk + " · 暂无输出"
	}
	return "运行中：" + step + " · " + clk
}

// latestStep is the one-line description of the newest process step.
func latestStep(it app.Item) string {
	switch camel(it.Type) {
	case "commandExecution":
		return commandIntent(it)
	case "agentMessage":
		line := firstLine(it.Text)
		if line == "" {
			line = "进展"
		}
		return shorten(line, 40)
	case "reasoning":
		if itemRunning(it) {
			return "思考中"
		}
		return "思考"
	case "fileChange":
		return fmt.Sprintf("写入 %d 个文件", fileCount(it))
	case "imageGeneration":
		return "生成图片"
	case "mcpToolCall", "dynamicToolCall":
		return "调用 " + firstNonEmpty(it.Tool, it.Name, "工具")
	case "webSearch":
		return "联网搜索：" + shorten(it.Query, 30)
	case "team":
		return "等待子智能体"
	case "plan":
		return "更新计划"
	case "imageView":
		return "查看图片"
	}
	if it.Type == "" {
		return "过程"
	}
	return shorten(it.Type, 40)
}

// itemRole classifies an item as focus (always shown) or process (folded).
func itemRole(it app.Item) string {
	typ := camel(it.Type)
	if typ == "" {
		return roleSkip
	}
	switch typ {
	case "userMessage", "systemError", "systemNote", "contextCompaction":
		return roleFocus
	case "agentMessage":
		if !isCommentaryPhase(it.Phase) {
			return roleFocus
		}
		if strings.TrimSpace(firstNonEmpty(it.Text, it.Message)) != "" {
			return roleProcess
		}
		return roleSkip
	case "reasoning":
		if reasoningText(it) != "" {
			return roleProcess
		}
		return roleSkip
	case "plan":
		if strings.TrimSpace(firstNonEmpty(it.Text, it.Message)) != "" {
			return roleProcess
		}
		return roleSkip
	}
	return roleProcess
}

func isCommentaryPhase(phase string) bool {
	p := camel(phase)
	return p == "commentary" || p == "partialAnswer"
}

// itemRunning reports whether an item is still in flight.
func itemRunning(it app.Item) bool {
	if it.Streaming {
		return true
	}
	switch camel(it.Status) {
	case "inProgress", "running", "pendingInit":
		return true
	}
	return false
}

// itemFailed reports whether an item ended in failure.
func itemFailed(it app.Item) bool {
	switch camel(it.Status) {
	case "failed", "declined", "errored":
		return true
	}
	return false
}

// mdLookFor maps the syntax palette onto a markdown code look.
func mdLookFor(theme gfx.Theme, p syntax.Palette) components.MarkdownLook {
	look := components.MarkdownLookFor(theme)
	look.Code[components.CodeComment] = p.Comment
	look.Code[components.CodeString] = p.String
	look.Code[components.CodeNumber] = p.Number
	look.Code[components.CodeKeyword] = p.Keyword
	look.Code[components.CodeFunction] = p.Function
	look.Code[components.CodeVariable] = p.Type
	look.Code[components.CodeKey] = p.Property
	look.Code[components.CodeAdded] = theme.Success
	look.Code[components.CodeRemoved] = theme.Danger
	return look
}

// mdHighlight adapts the syntax highlighter to the markdown code callback,
// classifying each coloured run by the palette colour that produced it.
func mdHighlight(p syntax.Palette) func(language, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
	hl := syntax.New(p)
	var buf []components.CodeEditorRun
	return func(language, line string, dst []components.MarkdownCodeRun) []components.MarkdownCodeRun {
		buf = hl(language, line, buf[:0])
		for _, r := range buf {
			dst = append(dst, components.MarkdownCodeRun{Start: r.Start, End: r.End, Class: mdCodeClass(p, r.Color)})
		}
		return dst
	}
}

func mdCodeClass(p syntax.Palette, c gfx.Color) components.MarkdownCodeClass {
	switch c {
	case p.Keyword:
		return components.CodeKeyword
	case p.String:
		return components.CodeString
	case p.Comment:
		return components.CodeComment
	case p.Number, p.Atom:
		return components.CodeNumber
	case p.Function:
		return components.CodeFunction
	case p.Type:
		return components.CodeVariable
	case p.Property:
		return components.CodeKey
	}
	return 0
}

// ---------------------------------------------------------------- text helpers

func camel(s string) string {
	if s == "" || (!strings.ContainsAny(s, "_-") && !isUpperStart(s)) {
		return s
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
		return b.String()
	}
	r := []rune(s)
	r[0] = []rune(strings.ToLower(string(r[0])))[0]
	return string(r)
}

func isUpperStart(s string) bool {
	return s[0] >= 'A' && s[0] <= 'Z'
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func reasoningSummary(it app.Item) string {
	return strings.TrimSpace(firstNonEmpty(it.SummaryText, strings.Join(it.Summary, "\n")))
}

func reasoningContent(it app.Item) string {
	return strings.TrimSpace(firstNonEmpty(it.ContentText, strings.Join(it.Content, "\n")))
}

func reasoningText(it app.Item) string {
	return strings.TrimSpace(reasoningSummary(it) + "\n" + reasoningContent(it))
}

func commandText(it app.Item) string {
	return strings.TrimSpace(strings.Join(it.Command, " "))
}

var (
	reGitStatus = regexp.MustCompile(`\bgit\s+status\b`)
	reGitDiff   = regexp.MustCompile(`\bgit\s+diff\b`)
	reGitLog    = regexp.MustCompile(`\bgit\s+log\b`)
	reGitAdd    = regexp.MustCompile(`\bgit\s+add\b`)
	reGitCommit = regexp.MustCompile(`\bgit\s+commit\b`)
	reTest      = regexp.MustCompile(`\b(?:go\s+test|npm\s+test|pnpm\s+test|yarn\s+test|pytest|jest|vitest)\b`)
	reBuild     = regexp.MustCompile(`\b(?:go\s+build|npm\s+run\s+build|pnpm\s+build|yarn\s+build|make)\b`)
	reInstall   = regexp.MustCompile(`\b(?:npm|pnpm|yarn)\s+(?:install|add)\b|\bgo\s+mod\s+(?:download|tidy)\b`)
	reList      = regexp.MustCompile(`\b(?:ls|find|tree)\b`)
	reRead      = regexp.MustCompile(`\b(?:cat|head|tail|less|sed)\b`)
	reSearchCmd = regexp.MustCompile(`\b(?:rg|grep|ag|ack)\b`)
	reNet       = regexp.MustCompile(`\b(?:curl|wget)\b`)
	reMkdir     = regexp.MustCompile(`\bmkdir\b`)
	reMv        = regexp.MustCompile(`\bmv\b`)
	reCp        = regexp.MustCompile(`\bcp\b`)
	reRm        = regexp.MustCompile(`\brm\b`)
	reChmod     = regexp.MustCompile(`\bchmod\b`)
	rePathLine  = regexp.MustCompile(`^[A-Za-z0-9_./~\-]+\.[A-Za-z0-9][A-Za-z0-9_\-]*:[0-9]+`)
)

// commandIntent names what a command is doing, matching commandIntent in
// public/activity.js.
func commandIntent(it app.Item) string {
	cmd := commandText(it)
	switch {
	case reGitStatus.MatchString(cmd):
		return "查看 Git 状态"
	case reGitDiff.MatchString(cmd):
		return "查看 Git 改动"
	case reGitLog.MatchString(cmd):
		return "查看 Git 历史"
	case reGitAdd.MatchString(cmd):
		return "暂存 Git 改动"
	case reGitCommit.MatchString(cmd):
		return "提交 Git 改动"
	case reTest.MatchString(cmd):
		return "运行测试"
	case reBuild.MatchString(cmd):
		return "构建项目"
	case reInstall.MatchString(cmd):
		return "安装依赖"
	case reList.MatchString(cmd):
		return "查看目录"
	case reRead.MatchString(cmd):
		return "查看文件"
	case reSearchCmd.MatchString(cmd):
		return "搜索代码"
	case reNet.MatchString(cmd):
		return "网络请求"
	case reMkdir.MatchString(cmd):
		return "创建目录"
	case reMv.MatchString(cmd):
		return "移动文件"
	case reCp.MatchString(cmd):
		return "复制文件"
	case reRm.MatchString(cmd):
		return "删除文件"
	case reChmod.MatchString(cmd):
		return "修改权限"
	}
	return "执行命令"
}

func fileCount(it app.Item) int {
	if camel(it.Type) == "imageGeneration" {
		return 1
	}
	if n := len(it.Changes); n > 0 {
		return n
	}
	return 1
}

func durationOf(it app.Item) int64 {
	if it.DurationMs != nil && *it.DurationMs > 0 {
		return *it.DurationMs
	}
	return 0
}

// clockText formats a duration as the fold header does: 3s / 2m 5s / 1h 20m.
func clockText(ms int64) string {
	total := (ms + 500) / 1000
	if total < 60 {
		return strconv.FormatInt(total, 10) + "s"
	}
	m := total / 60
	s := total % 60
	if m < 60 {
		if s == 0 {
			return strconv.FormatInt(m, 10) + "m"
		}
		return fmt.Sprintf("%dm %ds", m, s)
	}
	h := m / 60
	if m%60 == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh %dm", h, m%60)
}

// clock formats a running timer as m:ss (or h:mm:ss past an hour).
func clock(ms int64) string {
	total := ms / 1000
	if total < 0 {
		total = 0
	}
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// shorten collapses whitespace and clips to max runes with an ellipsis.
func shorten(text string, max int) string {
	s := oneLine(text)
	if max <= 0 {
		return s
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return string(r[:max-1]) + "…"
}

// clipRunes clips to max runes without an ellipsis.
func clipRunes(text string, max int) string {
	r := []rune(text)
	if max <= 0 || len(r) <= max {
		return text
	}
	return string(r[:max])
}

// oneLine collapses runs of whitespace into single spaces.
func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// firstLine is the first non-empty trimmed line of text.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			return s
		}
	}
	return ""
}

// lastLine is the last non-empty trimmed line of text.
func lastLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if s := strings.TrimSpace(lines[i]); s != "" {
			return s
		}
	}
	return ""
}

// runeCountNoSpace counts the non-whitespace runes of text.
func runeCountNoSpace(text string) int {
	n := 0
	for _, r := range text {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			n++
		}
	}
	return n
}

func joinCopy(cmd, out string) string {
	switch {
	case cmd != "" && out != "":
		return cmd + "\n" + out
	case cmd != "":
		return cmd
	case out != "":
		return out
	}
	return ""
}

// ---------------------------------------------------------------- think

// thinkParts is the result of splitting a leaked  thinking… segment; the
// splitter itself lives in desktop/app so the completion notification and the
// transcript fold the same blocks the same way.
type thinkParts = app.ThinkParts

// splitThink mirrors public/think.js: it moves every  thinking… block out of
// the answer, keeping unclosed blocks (streaming) and dropping stray closers.
func splitThink(text string) thinkParts { return app.SplitThink(text) }

func thinkChars(thinking string) int { return runeCountNoSpace(thinking) }

// thinkPreview is the compact streaming preview: the last non-empty line,
// clipped to max runes.
func thinkPreview(thinking string, max int) string {
	tail := lastLine(thinking)
	if max <= 0 {
		return tail
	}
	r := []rune(tail)
	if len(r) <= max {
		return tail
	}
	return string(r[:max]) + "…"
}

// fileRefAt returns the bare path:line token of text that contains byte
// offset off, or "" when the offset is not on a file reference.
func fileRefAt(text string, off int) string {
	if off < 0 || off > len(text) {
		return ""
	}
	start := strings.LastIndexByte(text[:off], '\n') + 1
	end := strings.IndexByte(text[off:], '\n')
	if end < 0 {
		end = len(text)
	} else {
		end += off
	}
	line := text[start:end]
	for i := 0; i < len(line); i++ {
		if i > 0 && isPathByte(line[i-1]) {
			continue
		}
		if !isPathByte(line[i]) {
			continue
		}
		loc := rePathLine.FindStringIndex(line[i:])
		if loc == nil {
			continue
		}
		tokStart, tokEnd := start+i, start+i+loc[1]
		if tokEnd < len(text) && isPathByte(text[tokEnd]) {
			continue
		}
		if off >= tokStart && off <= tokEnd {
			return text[tokStart:tokEnd]
		}
	}
	return ""
}

// ---------------------------------------------------------------- linkify

// linkifyText turns bare path:line references into markdown links so a click
// opens the file in the right panel. Fenced and inline code, existing links
// and URLs are left alone.
func linkifyText(src string) string {
	if !strings.Contains(src, ":") {
		return src
	}
	lines := strings.Split(src, "\n")
	inFence := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		lines[i] = linkifyLine(line)
	}
	return strings.Join(lines, "\n")
}

func linkifyLine(line string) string {
	if !strings.Contains(line, ":") || !strings.Contains(line, ".") {
		return line
	}
	var b strings.Builder
	i := 0
	for i < len(line) {
		ch := line[i]
		if ch == '`' {
			if end := strings.IndexByte(line[i+1:], '`'); end >= 0 {
				b.WriteString(line[i : i+end+2])
				i += end + 2
				continue
			}
		}
		if ch == '[' {
			if close := strings.IndexByte(line[i:], ']'); close > 0 && i+close+1 < len(line) && line[i+close+1] == '(' {
				if end := strings.IndexByte(line[i+close+2:], ')'); end >= 0 {
					n := close + 2 + end + 1
					b.WriteString(line[i : i+n])
					i += n
					continue
				}
			}
		}
		if strings.HasPrefix(line[i:], "http://") || strings.HasPrefix(line[i:], "https://") {
			j := i
			for j < len(line) && !isSpaceByte(line[j]) && line[j] != ')' && line[j] != '>' && line[j] != '"' {
				j++
			}
			b.WriteString(line[i:j])
			i = j
			continue
		}
		if (i == 0 || !isPathByte(line[i-1])) && isPathByte(ch) {
			if loc := rePathLine.FindStringIndex(line[i:]); loc != nil {
				end := i + loc[1]
				if end >= len(line) || !isPathByte(line[end]) {
					tok := line[i:end]
					b.WriteString("[" + tok + "](" + tok + ")")
					i = end
					continue
				}
			}
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isPathByte(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '_', '.', '/', '-', '~':
		return true
	}
	return false
}

func isSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}
