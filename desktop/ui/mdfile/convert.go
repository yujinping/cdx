// Package mdfile turns the safe display HTML used by README files into the
// Markdown subset understood by Desktop's markdown view. It is only for local
// Markdown file previews; chat and model text must not use it.
package mdfile

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Convert parses HTML display tags and returns Markdown for Viva. resolve maps
// an image source from the document to an allowed canonical location; a false
// answer leaves only the alt text.
func Convert(source string, resolve func(string) (string, bool)) string {
	masked, codes, prefix := protectMarkdownCode(source)
	context := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(masked), context)
	if err != nil {
		return restoreCode(masked, codes, prefix)
	}
	c := converter{resolve: resolve}
	var b strings.Builder
	for _, node := range nodes {
		c.writeNode(&b, node)
	}
	out := strings.TrimSpace(collapseBlankLines(b.String()))
	return restoreCode(out, codes, prefix)
}

type converter struct {
	resolve func(string) (string, bool)
}

func (c *converter) writeNode(b *strings.Builder, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		b.WriteString(n.Data)
	case html.CommentNode, html.DoctypeNode:
		return
	case html.ElementNode:
		c.writeElement(b, n)
	default:
		c.writeChildren(b, n)
	}
}

func (c *converter) writeElement(b *strings.Builder, n *html.Node) {
	switch n.Data {
	case "script", "style", "iframe", "object", "embed", "form", "input", "button", "link", "meta", "base", "template", "svg", "math", "title":
		return
	case "b", "strong":
		writeWrapped(b, "<b>", "</b>", c.children(n))
	case "i", "em":
		writeWrapped(b, "<i>", "</i>", c.children(n))
	case "s", "del", "strike":
		writeWrapped(b, "<s>", "</s>", c.children(n))
	case "code":
		writeWrapped(b, "<code>", "</code>", c.children(n))
	case "br":
		b.WriteString("<br>")
	case "img":
		c.writeImage(b, n)
	case "a":
		c.writeLink(b, n)
	case "hr":
		c.writeBlock(b, "---")
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := int(n.Data[1] - '0')
		c.writeBlock(b, strings.Repeat("#", level)+" "+strings.TrimSpace(c.children(n)))
	case "p", "div", "blockquote", "figure", "figcaption", "section", "article", "header", "footer":
		c.writeBlock(b, c.children(n))
	case "ul", "ol":
		c.writeList(b, n)
	case "table":
		c.writeTable(b, n)
	case "pre":
		c.writePre(b, n)
	case "span", "small", "sub", "sup", "u", "font":
		c.writeChildren(b, n)
	default:
		c.writeChildren(b, n)
	}
}

func (c *converter) writeChildren(b *strings.Builder, n *html.Node) {
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		c.writeNode(b, child)
	}
}

func (c *converter) children(n *html.Node) string {
	var b strings.Builder
	c.writeChildren(&b, n)
	return b.String()
}

func (c *converter) writeImage(b *strings.Builder, n *html.Node) {
	alt := markdownLabel(attr(n, "alt"))
	src := strings.TrimSpace(attr(n, "src"))
	if src != "" && c.resolve != nil {
		if dest, ok := c.resolve(src); ok && dest != "" {
			b.WriteString("![")
			b.WriteString(alt)
			b.WriteString("](")
			b.WriteString(escapeImageDestination(dest))
			b.WriteString(")")
			return
		}
	}
	b.WriteString(alt)
}

func escapeImageDestination(dest string) string {
	if parsed, err := url.Parse(dest); err == nil {
		scheme := strings.ToLower(parsed.Scheme)
		if scheme == "http" || scheme == "https" {
			return escapeMarkdownURL(parsed.String())
		}
	}
	return escapeMarkdownPath(dest)
}

func (c *converter) writeLink(b *strings.Builder, n *html.Node) {
	text := c.children(n)
	href, ok := safeLink(attr(n, "href"))
	if !ok || strings.TrimSpace(text) == "" {
		b.WriteString(text)
		return
	}
	b.WriteByte('[')
	b.WriteString(markdownLabel(text))
	b.WriteString("](")
	b.WriteString(escapeMarkdownURL(href))
	b.WriteByte(')')
}

func safeLink(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || containsControl(raw) {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" && !strings.EqualFold(u.Scheme, "mailto") {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "mailto":
		return u.String(), true
	default:
		return "", false
	}
}

func (c *converter) writeList(b *strings.Builder, n *html.Node) {
	var items []string
	number := 1
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode || child.Data != "li" {
			continue
		}
		content := strings.TrimSpace(c.children(child))
		if content == "" {
			continue
		}
		prefix := "- "
		if n.Data == "ol" {
			prefix = strconv.Itoa(number) + ". "
			number++
		}
		content = strings.ReplaceAll(content, "\n", "\n  ")
		items = append(items, prefix+content)
	}
	if len(items) > 0 {
		c.writeBlock(b, strings.Join(items, "\n"))
	}
}

type htmlRow struct {
	cells []string
	span  bool
}

func (c *converter) writeTable(b *strings.Builder, n *html.Node) {
	rows := c.tableRows(n)
	if len(rows) == 0 {
		return
	}
	maxColumns, hasSpan := 0, false
	for i := range rows {
		if len(rows[i].cells) > maxColumns {
			maxColumns = len(rows[i].cells)
		}
		if rows[i].span {
			hasSpan = true
		}
	}
	if hasSpan || maxColumns == 0 {
		var parts []string
		for _, row := range rows {
			for _, cell := range row.cells {
				if cell != "" {
					parts = append(parts, cell)
				}
			}
		}
		c.writeBlock(b, strings.Join(parts, "\n\n"))
		return
	}
	var table strings.Builder
	for i, row := range rows {
		table.WriteByte('|')
		for cell := 0; cell < maxColumns; cell++ {
			value := ""
			if cell < len(row.cells) {
				value = row.cells[cell]
			}
			table.WriteByte(' ')
			table.WriteString(value)
			table.WriteString(" |")
		}
		table.WriteByte('\n')
		if i == 0 {
			table.WriteByte('|')
			for cell := 0; cell < maxColumns; cell++ {
				table.WriteString(" --- |")
			}
			table.WriteByte('\n')
		}
	}
	c.writeBlock(b, table.String())
}

func (c *converter) tableRows(n *html.Node) []htmlRow {
	var rows []htmlRow
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.ElementNode {
			continue
		}
		switch child.Data {
		case "thead", "tbody", "tfoot":
			rows = append(rows, c.tableRows(child)...)
		case "tr":
			row := htmlRow{}
			for cell := child.FirstChild; cell != nil; cell = cell.NextSibling {
				if cell.Type != html.ElementNode || cell.Data != "td" && cell.Data != "th" {
					continue
				}
				row.cells = append(row.cells, flattenCell(c.children(cell)))
				if positiveIntAttr(cell, "colspan") > 1 || positiveIntAttr(cell, "rowspan") > 1 {
					row.span = true
				}
			}
			if len(row.cells) > 0 {
				rows = append(rows, row)
			}
		}
	}
	return rows
}

func flattenCell(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "- ") {
			line = "• " + strings.TrimPrefix(line, "- ")
		}
		parts = append(parts, line)
	}
	out := strings.Join(parts, "<br>")
	for strings.Contains(out, "<br><br>") {
		out = strings.ReplaceAll(out, "<br><br>", "<br>")
	}
	return strings.ReplaceAll(out, "|", `\|`)
}

func (c *converter) writePre(b *strings.Builder, n *html.Node) {
	text := strings.TrimRight(textContent(n), "\n")
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	c.writeBlock(b, fence+"\n"+text+"\n"+fence)
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(n)
	return b.String()
}

func (c *converter) writeBlock(b *strings.Builder, content string) {
	content = strings.TrimSpace(content)
	if content == "" {
		return
	}
	b.WriteString("\n\n")
	b.WriteString(content)
	b.WriteString("\n\n")
}

func writeWrapped(b *strings.Builder, open, close, content string) {
	b.WriteString(open)
	b.WriteString(content)
	b.WriteString(close)
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func positiveIntAttr(n *html.Node, name string) int {
	value, err := strconv.Atoi(strings.TrimSpace(attr(n, name)))
	if err != nil || value < 1 {
		return 1
	}
	return value
}

func markdownLabel(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	r := strings.NewReplacer(`\`, `\\`, `[`, `\[`, `]`, `\]`)
	return r.Replace(strings.TrimSpace(s))
}

func escapeMarkdownPath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 0x80 || isPathSafe(ch) {
			b.WriteByte(ch)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", ch)
	}
	return b.String()
}

func isPathSafe(ch byte) bool {
	return ch == '/' || ch == '.' || ch == '-' || ch == '_' || ch == '~' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9'
}

func escapeMarkdownURL(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch <= ' ' || ch == '(' || ch == ')' || ch == '<' || ch == '>' || ch == '\\' {
			fmt.Fprintf(&b, "%%%02X", ch)
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func containsControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func collapseBlankLines(s string) string {
	for strings.Contains(s, "\n\n\n") {
		s = strings.ReplaceAll(s, "\n\n\n", "\n\n")
	}
	return s
}

func protectMarkdownCode(source string) (string, []string, string) {
	prefix := "CDXMDFILECODE"
	for strings.Contains(source, prefix) {
		prefix += "X"
	}
	token := func(index int) string { return prefix + strconv.Itoa(index) + "END" }
	var codes []string

	lines := strings.SplitAfter(source, "\n")
	var fenced strings.Builder
	for i := 0; i < len(lines); i++ {
		fenceChar, fenceLen, opening := fenceOpen(lines[i])
		if !opening {
			fenced.WriteString(lines[i])
			continue
		}
		start := i
		i++
		for i < len(lines) {
			if fenceClose(lines[i], fenceChar, fenceLen) {
				break
			}
			i++
		}
		end := i + 1
		if end > len(lines) {
			end = len(lines)
		}
		index := len(codes)
		codes = append(codes, strings.Join(lines[start:end], ""))
		fenced.WriteString("\n")
		fenced.WriteString(token(index))
		fenced.WriteString("\n")
	}

	s := fenced.String()
	var out strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '`' {
			out.WriteByte(s[i])
			i++
			continue
		}
		start := i
		for i < len(s) && s[i] == '`' {
			i++
		}
		width := i - start
		if end := closingBackticks(s, i, width); end >= 0 {
			index := len(codes)
			codes = append(codes, s[start:end])
			out.WriteString(token(index))
			i = end
			continue
		}
		out.WriteString(s[start:i])
	}
	return out.String(), codes, prefix
}

func restoreCode(s string, codes []string, prefix string) string {
	for index, code := range codes {
		s = strings.ReplaceAll(s, prefix+strconv.Itoa(index)+"END", code)
	}
	return s
}

func fenceOpen(line string) (byte, int, bool) {
	line = strings.TrimRight(line, "\r\n")
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || trimmed[0] != '`' && trimmed[0] != '~' {
		return 0, 0, false
	}
	ch := trimmed[0]
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.Contains(trimmed[n:], "`") {
		return 0, 0, false
	}
	return ch, n, true
}

func fenceClose(line string, ch byte, width int) bool {
	line = strings.TrimRight(line, "\r\n")
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < width || trimmed[0] != ch {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == ch {
		n++
	}
	return n >= width && strings.TrimSpace(trimmed[n:]) == ""
}

func closingBackticks(s string, start, width int) int {
	for i := start; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := i
		for i < len(s) && s[i] == '`' {
			i++
		}
		if i-run == width {
			return i
		}
	}
	return -1
}
