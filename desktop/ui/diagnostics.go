package ui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	vui "github.com/vivaui/viva/ui"
)

// openDiag shows runtime diagnostics.
func (m *Model) openDiag() {
	m.diagOpen = true
	if m.S != nil {
		_ = m.S.LoadDiag(m.Context())
	}
}

func (m *Model) diagModal() {
	vui.Modal(&m.diagOpen, "诊断", vui.ModalSpec{Width: 560}, func() {
		if m.S == nil || m.S.Diag == nil {
			vui.Text("加载中…").Muted()
			return
		}
		d := m.S.Diag
		vui.Column().FillWidth().Gap(8).Children(func() {
			diagRow("CDX 内存（RSS）", formatBytes(d.CdxRssBytes))
			diagRow("app-server PID", strconv.Itoa(d.AppServer.PID))
			if d.AppServer.RSSBytes == nil {
				diagRow("app-server 内存", "—")
			} else {
				diagRow("app-server 内存", formatBytes(*d.AppServer.RSSBytes))
			}
			diagRow("goroutines", strconv.Itoa(d.Goroutines))
			diagRow("运行时长", formatUptime(d.UptimeMs))
			diagRow("会话数", strconv.Itoa(d.Threads))
			diagRow("本地加载", fmt.Sprintf("%d 个会话 · %d 个待处理", len(m.S.Threads), len(m.S.Pending)))
		})
	}, nil)
}

func diagRow(label, value string) {
	vui.Row().FillWidth().Items(vui.Center).Gap(10).Children(func() {
		vui.Text(label).Muted().Width(160).Shrink(0)
		vui.Text(value).Grow(1)
	})
}

func formatBytes(n int64) string {
	if n <= 0 {
		return "0 B"
	}
	const unit = 1024
	value := float64(n)
	names := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for value >= unit && i < len(names)-1 {
		value /= unit
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", value, names[i])
}

func formatUptime(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	seconds := ms / 1000
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%d 分 %d 秒", minutes, seconds%60)
	}
	hours := minutes / 60
	if hours < 24 {
		if rem := minutes % 60; rem > 0 {
			return fmt.Sprintf("%d 小时 %d 分", hours, rem)
		}
		return fmt.Sprintf("%d 小时", hours)
	}
	days := hours / 24
	if rem := hours % 24; rem > 0 {
		return fmt.Sprintf("%d 天 %d 小时", days, rem)
	}
	return fmt.Sprintf("%d 天", days)
}

// fmtConfigNumber mirrors the Web UI's fmtNum: 10000 → 10.0k, 1000000 → 1.0M.
func fmtConfigNumber(n json.Number) string {
	f, err := n.Float64()
	if err != nil {
		return n.String()
	}
	switch {
	case f >= 1e6:
		return fmt.Sprintf("%.1fM", f/1e6)
	case f >= 1e3:
		return fmt.Sprintf("%.1fk", f/1e3)
	}
	return n.String()
}

func formatConfigValue(raw json.RawMessage, unit string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "未设置"
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		text := strings.TrimSpace(string(trimmed))
		if text == "" {
			return "未设置"
		}
		return text
	}
	var text string
	switch v := value.(type) {
	case string:
		text = v
	case json.Number:
		text = fmtConfigNumber(v)
	case bool:
		text = strconv.FormatBool(v)
	case nil:
		return "未设置"
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		text = string(encoded)
	}
	if strings.TrimSpace(text) == "" {
		return "未设置"
	}
	if unit != "" {
		text += " " + unit
	}
	return text
}
