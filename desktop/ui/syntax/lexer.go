// Package syntax is the desktop app's lightweight, dependency-free syntax
// highlighter. It colours one source line at a time for Viva's code editor and
// text view (a callback, not a grammar engine); unknown languages fall back to
// plain text.
package syntax

import (
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

// Palette holds the colours the highlighter paints with.
type Palette struct {
	Keyword     gfx.Color
	String      gfx.Color
	Comment     gfx.Color
	Number      gfx.Color
	Atom        gfx.Color
	Type        gfx.Color
	Function    gfx.Color
	Punctuation gfx.Color
	Property    gfx.Color
}

// PaletteFor returns the syntax palette for the active theme. It mirrors the
// Web UI's CodeMirror colours (public/style.css .cm-s-cdx) so both clients
// paint code the same way.
func PaletteFor(dark bool) Palette {
	if dark {
		return Palette{
			Keyword:     gfx.RGB24(0xc792ea),
			String:      gfx.RGB24(0x8bd17c),
			Comment:     gfx.RGB24(0x6b6b75),
			Number:      gfx.RGB24(0xf0b429),
			Atom:        gfx.RGB24(0xf0b429),
			Type:        gfx.RGB24(0x6aa8ff),
			Function:    gfx.RGB24(0x6aa8ff),
			Punctuation: gfx.RGB24(0x9ba1ab),
			Property:    gfx.RGB24(0xc9c9cf),
		}
	}
	return Palette{
		Keyword:     gfx.RGB24(0x8250df),
		String:      gfx.RGB24(0x1a7f37),
		Comment:     gfx.RGB24(0x8b949e),
		Number:      gfx.RGB24(0xb35900),
		Atom:        gfx.RGB24(0xb35900),
		Type:        gfx.RGB24(0x0969da),
		Function:    gfx.RGB24(0x0969da),
		Punctuation: gfx.RGB24(0x57606a),
		Property:    gfx.RGB24(0x3f3f46),
	}
}

// highlighter is one Palette bound to the Viva callback shape.
type highlighter struct {
	p Palette
}

// New returns a highlight callback for components.CodeEditorSnapshot.Highlight
// and CodeDiffSnapshot.Highlight.
func New(p Palette) func(language, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	h := highlighter{p: p}
	return h.line
}

// NewLine returns a line-index-aware callback for Viva CodeEditorSnapshot's
// HighlightLine. Markdown fenced blocks are detected from source so HTML
// examples inside them stay plain even when the editor paints only a scrolled
// subset of lines.
func NewLine(p Palette, source string) func(language string, lineIndex int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	h := highlighter{p: p}
	fenced := markdownFences(strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n"))
	return func(language string, lineIndex int, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
		if normalizeLanguage(language) == "markdown" && lineIndex >= 0 && lineIndex < len(fenced) && fenced[lineIndex] {
			return dst[:0]
		}
		return h.line(language, line, dst)
	}
}

func markdownFences(lines []string) []bool {
	fenced := make([]bool, len(lines))
	var marker byte
	width := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if marker == 0 {
			if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
				continue
			}
			marker = trimmed[0]
			for width < len(trimmed) && trimmed[width] == marker {
				width++
			}
			if width < 3 {
				marker, width = 0, 0
				continue
			}
			fenced[i] = true
			continue
		}
		fenced[i] = true
		n := 0
		for n < len(trimmed) && trimmed[n] == marker {
			n++
		}
		if n >= width && strings.TrimSpace(trimmed[n:]) == "" {
			marker, width = 0, 0
		}
	}
	return fenced
}

func (h highlighter) line(language, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	dst = dst[:0]
	lang := normalizeLanguage(language)
	if lang == "" || strings.TrimSpace(line) == "" {
		return dst
	}
	switch lang {
	case "diff":
		return h.diffLine(line, dst)
	case "markdown":
		return h.markdownLine(line, dst)
	case "html":
		return h.markupLine(line, dst)
	case "json":
		return h.jsonLine(line, dst)
	default:
		return h.codeLine(lang, line, dst)
	}
}

// LanguageForPath maps a file name to a language id, or "" for plain text.
func LanguageForPath(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch base {
	case "dockerfile":
		return "shell"
	case "makefile", "gradlew":
		return "shell"
	case "cmakelists.txt":
		return "cmake"
	case "gemfile", "rakefile":
		return "shell"
	}
	ext := strings.ToLower(filepath.Ext(base))
	switch ext {
	case ".go":
		return "go"
	case ".js", ".mjs", ".cjs", ".jsx":
		return "js"
	case ".ts", ".tsx":
		return "ts"
	case ".json":
		return "json"
	case ".md", ".markdown":
		return "markdown"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".py":
		return "python"
	case ".css", ".scss", ".less":
		return "css"
	case ".html", ".htm", ".xml", ".svg":
		return "html"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".diff", ".patch":
		return "diff"
	case ".sql":
		return "sql"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".aidl":
		return "java" // AIDL is Java-like
	case ".gradle":
		return "groovy"
	case ".properties", ".pro":
		return "properties"
	case ".cmake":
		return "cmake"
	case ".proto":
		return "protobuf"
	case ".rs":
		return "rust"
	case ".c", ".h", ".cc", ".cpp", ".hpp":
		return "c"
	case ".rb":
		return "ruby"
	case ".php":
		return "php"
	case ".swift":
		return "swift"
	case ".lua":
		return "lua"
	}
	return ""
}

// normalizeLanguage accepts both ids ("js", "markdown") and common aliases.
func normalizeLanguage(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "text", "plain", "plaintext", "txt":
		return ""
	case "go", "golang":
		return "go"
	case "javascript", "js", "jsx", "mjs", "cjs":
		return "js"
	case "typescript", "ts", "tsx":
		return "ts"
	case "json", "jsonc":
		return "json"
	case "md", "markdown":
		return "markdown"
	case "sh", "bash", "zsh", "shell", "console":
		return "shell"
	case "py", "python":
		return "python"
	case "css", "scss", "less":
		return "css"
	case "html", "htm", "xml", "svg", "markup":
		return "html"
	case "yaml", "yml":
		return "yaml"
	case "toml":
		return "toml"
	case "diff", "patch":
		return "diff"
	case "sql":
		return "sql"
	case "java", "kotlin", "kt", "kts", "aidl", "groovy", "gradle":
		return "c"
	case "c", "cc", "cpp", "c++", "h", "hpp", "rs", "rust", "swift", "php", "cs", "csharp":
		return "c"
	case "rb", "ruby":
		return "ruby"
	case "lua":
		return "lua"
	case "properties", "pro", "gradle.properties":
		return "properties"
	case "cmake":
		return "cmake"
	case "proto", "protobuf":
		return "protobuf"
	}
	return ""
}

// commentPrefix reports the line-comment prefix(es) for a language.
func commentPrefix(lang string) string {
	switch lang {
	case "python", "shell", "yaml", "toml", "properties", "cmake", "ruby":
		return "#"
	case "lua":
		return "--"
	case "sql":
		return "--"
	default:
		return "//"
	}
}

var keywords = map[string]map[string]bool{
	"go": {
		"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
		"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true,
		"goto": true, "if": true, "import": true, "interface": true, "map": true, "package": true,
		"range": true, "return": true, "select": true, "struct": true, "switch": true, "type": true,
		"var": true, "nil": true, "true": true, "false": true, "iota": true,
	},
	"js": {
		"async": true, "await": true, "break": true, "case": true, "catch": true, "class": true,
		"const": true, "continue": true, "debugger": true, "default": true, "delete": true, "do": true,
		"else": true, "export": true, "extends": true, "finally": true, "for": true, "from": true,
		"function": true, "if": true, "import": true, "in": true, "instanceof": true, "let": true,
		"new": true, "of": true, "return": true, "static": true, "super": true, "switch": true,
		"this": true, "throw": true, "try": true, "typeof": true, "var": true, "void": true,
		"while": true, "yield": true, "true": true, "false": true, "null": true, "undefined": true,
	},
	"shell": {
		"if": true, "then": true, "else": true, "elif": true, "fi": true, "for": true, "in": true,
		"do": true, "done": true, "while": true, "case": true, "esac": true, "function": true,
		"return": true, "export": true, "local": true, "echo": true, "exit": true, "set": true,
		"true": true, "false": true, "source": true, "cd": true, "read": true, "eval": true,
	},
	"python": {
		"and": true, "as": true, "assert": true, "async": true, "await": true, "break": true,
		"class": true, "continue": true, "def": true, "del": true, "elif": true, "else": true,
		"except": true, "finally": true, "for": true, "from": true, "global": true, "if": true,
		"import": true, "in": true, "is": true, "lambda": true, "nonlocal": true, "not": true,
		"or": true, "pass": true, "raise": true, "return": true, "try": true, "while": true,
		"with": true, "yield": true, "True": true, "False": true, "None": true,
	},
	"c": {
		"auto": true, "break": true, "case": true, "class": true, "const": true, "continue": true,
		"default": true, "do": true, "else": true, "enum": true, "extern": true, "final": true,
		"fn": true, "for": true, "func": true, "fun": true, "if": true, "impl": true, "import": true,
		"interface": true, "let": true, "match": true, "mut": true, "new": true, "package": true,
		"private": true, "protected": true, "pub": true, "public": true, "return": true, "static": true,
		"struct": true, "switch": true, "this": true, "trait": true, "typedef": true, "union": true,
		"use": true, "using": true, "val": true, "var": true, "void": true, "when": true, "while": true,
		"true": true, "false": true, "null": true, "none": true, "nil": true, "object": true,
		"override": true, "virtual": true, "namespace": true, "template": true, "typename": true,
	},
	"sql": {
		"select": true, "from": true, "where": true, "insert": true, "into": true, "values": true,
		"update": true, "set": true, "delete": true, "create": true, "table": true, "drop": true,
		"alter": true, "join": true, "left": true, "right": true, "inner": true, "on": true,
		"group": true, "by": true, "order": true, "limit": true, "as": true, "and": true, "or": true,
		"not": true, "null": true, "primary": true, "key": true, "index": true,
	},
	"ruby": {
		"def": true, "end": true, "class": true, "module": true, "if": true, "elsif": true,
		"else": true, "unless": true, "while": true, "until": true, "do": true, "return": true,
		"yield": true, "begin": true, "rescue": true, "ensure": true, "true": true, "false": true,
		"nil": true, "self": true, "require": true, "require_relative": true,
	},
	"lua": {
		"function": true, "local": true, "end": true, "if": true, "then": true, "elseif": true,
		"else": true, "for": true, "in": true, "do": true, "while": true, "return": true,
		"and": true, "or": true, "not": true, "nil": true, "true": true, "false": true,
	},
	"protobuf": {
		"syntax": true, "package": true, "import": true, "message": true, "enum": true, "service": true,
		"rpc": true, "returns": true, "repeated": true, "optional": true, "oneof": true, "map": true,
		"stream": true, "reserved": true, "extend": true,
	},
	"cmake": {
		"if": true, "else": true, "elseif": true, "endif": true, "foreach": true, "endforeach": true,
		"function": true, "endfunction": true, "macro": true, "endmacro": true, "set": true,
		"message": true, "add_executable": true, "add_library": true, "target_link_libraries": true,
		"include_directories": true, "project": true, "cmake_minimum_required": true, "option": true,
	},
}

func keywordSet(lang string) map[string]bool {
	if set, ok := keywords[lang]; ok {
		return set
	}
	return nil
}

// codeLine tokenizes a C-like / script line: comment, strings, numbers,
// identifiers (keyword / type / call), and punctuation.
func (h highlighter) codeLine(lang, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	prefix := commentPrefix(lang)
	kw := keywordSet(lang)
	n := len(line)
	i := 0
	for i < n {
		c := line[i]
		// line comment
		if (len(prefix) == 2 && c == prefix[0] && i+1 < n && line[i+1] == prefix[1]) ||
			(len(prefix) == 1 && c == prefix[0]) {
			// In languages where # starts a comment, avoid treating a shell
			// variable like $# or a string-embedded # as a comment; a prefix
			// only starts a comment at the start of a token.
			if i == 0 || line[i-1] == ' ' || line[i-1] == '\t' || line[i-1] == ';' || line[i-1] == '(' {
				dst = append(dst, components.CodeEditorRun{Start: i, End: n, Color: h.p.Comment, Italic: true})
				break
			}
		}
		switch {
		case c == '"' || c == '\'' || c == '`':
			end := scanQuoted(line, i)
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.String})
			i = end
			continue
		case isDigit(c) && (i == 0 || !isIdent(line[i-1])):
			end := scanNumber(line, i)
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Number})
			i = end
			continue
		case isIdentStart(c):
			end := scanIdent(line, i)
			word := line[i:end]
			switch {
			case kw != nil && kw[word]:
				dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Keyword})
			case nextNonSpace(line, end) == '(':
				dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Function})
			case isTypeName(word):
				dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Type})
			}
			i = end
			continue
		case isPunct(c):
			end := i + 1
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Punctuation})
			i = end
			continue
		}
		i++
	}
	return dst
}

// jsonLine colours a JSON line the way CodeMirror's JSON mode does in the Web
// UI: keys are Property, string values are String, true/false/null are Atom,
// numbers are Number (the sign of a negative number stays punctuation), and
// { } [ ] , : are Punctuation.
func (h highlighter) jsonLine(line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	n := len(line)
	for i := 0; i < n; {
		c := line[i]
		switch {
		case c == ' ' || c == '\t':
			i++
		case c == '"':
			end := scanQuoted(line, i)
			color := h.p.String
			if nextNonSpace(line, end) == ':' {
				color = h.p.Property
			}
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: color})
			i = end
		case c == '-':
			dst = append(dst, components.CodeEditorRun{Start: i, End: i + 1, Color: h.p.Punctuation})
			i++
		case isDigit(c):
			end := scanJSONNumber(line, i)
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Number})
			i = end
		case isIdentStart(c):
			end := scanIdent(line, i)
			switch line[i:end] {
			case "true", "false", "null":
				dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Atom})
			}
			i = end
		case isJSONPunct(c):
			dst = append(dst, components.CodeEditorRun{Start: i, End: i + 1, Color: h.p.Punctuation})
			i++
		default:
			i++
		}
	}
	return dst
}

// scanJSONNumber consumes the digits, fraction and exponent of a JSON number.
// A leading minus is left to the caller (the Web UI paints it as an operator).
func scanJSONNumber(line string, start int) int {
	i := start
	for i < len(line) && isDigit(line[i]) {
		i++
	}
	if i < len(line) && line[i] == '.' {
		i++
		for i < len(line) && isDigit(line[i]) {
			i++
		}
	}
	if i < len(line) && (line[i] == 'e' || line[i] == 'E') {
		j := i + 1
		if j < len(line) && (line[j] == '+' || line[j] == '-') {
			j++
		}
		if j < len(line) && isDigit(line[j]) {
			for j < len(line) && isDigit(line[j]) {
				j++
			}
			i = j
		}
	}
	return i
}

func isJSONPunct(c byte) bool {
	switch c {
	case '{', '}', '[', ']', ',', ':':
		return true
	}
	return false
}

// diffLine colours unified-diff lines by their prefix.
func (h highlighter) diffLine(line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if line == "" {
		return dst
	}
	switch {
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "@@"):
		dst = append(dst, components.CodeEditorRun{Start: 0, End: len(line), Color: h.p.Keyword})
	case strings.HasPrefix(line, "+"):
		dst = append(dst, components.CodeEditorRun{Start: 0, End: len(line), Color: h.p.String})
	case strings.HasPrefix(line, "-"):
		dst = append(dst, components.CodeEditorRun{Start: 0, End: len(line), Color: h.p.Number})
	}
	return dst
}

// markdownLine colours headings, inline code, quotes and raw HTML. HTML uses
// the same scanner and colours as .html files, but Markdown code spans win.
func (h highlighter) markdownLine(line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	trimmed := strings.TrimLeft(line, " ")
	lead := len(line) - len(trimmed)
	switch {
	case strings.HasPrefix(trimmed, "#"):
		dst = append(dst, components.CodeEditorRun{Start: lead, End: len(line), Color: h.p.Keyword})
		return dst
	case strings.HasPrefix(trimmed, "> "):
		dst = append(dst, components.CodeEditorRun{Start: lead, End: len(line), Color: h.p.Comment, Italic: true})
		return dst
	case strings.HasPrefix(trimmed, "```"), strings.HasPrefix(trimmed, "~~~"):
		return dst
	}
	return h.markupRuns(line, true, dst)
}

// markupLine colours tags and comments in HTML/XML.
func (h highlighter) markupLine(line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	return h.markupRuns(line, false, dst)
}

// markupRuns scans HTML tags and comments in source order. When codeSpans is
// true, Markdown backtick spans are coloured as strings and their contents are
// skipped so HTML examples are not mistaken for live markup.
func (h highlighter) markupRuns(line string, codeSpans bool, dst []components.CodeEditorRun) []components.CodeEditorRun {
	for i := 0; i < len(line); {
		if codeSpans && line[i] == '`' {
			width := 1
			for i+width < len(line) && line[i+width] == '`' {
				width++
			}
			if end := closingBackticks(line, i+width, width); end >= 0 {
				dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.String})
				i = end
				continue
			}
			i += width
			continue
		}
		if strings.HasPrefix(line[i:], "<!--") {
			end := len(line)
			if close := strings.Index(line[i+4:], "-->"); close >= 0 {
				end = i + 4 + close + 3
			}
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Comment, Italic: true})
			i = end
			continue
		}
		if line[i] == '<' && isMarkupStart(line, i) {
			end := markupEnd(line, i)
			dst = append(dst, components.CodeEditorRun{Start: i, End: end, Color: h.p.Keyword})
			i = end
			continue
		}
		i++
	}
	return dst
}

func closingBackticks(line string, start, width int) int {
	for i := start; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		end := i
		for end < len(line) && line[end] == '`' {
			end++
		}
		if end-i == width {
			return end
		}
		i = end
	}
	return -1
}

func isMarkupStart(line string, start int) bool {
	i := start + 1
	if i >= len(line) {
		return false
	}
	if line[i] == '!' || line[i] == '?' {
		return true
	}
	if line[i] == '/' {
		i++
	}
	if i >= len(line) || !isASCIILetter(line[i]) {
		return false
	}
	for i < len(line) {
		if isASCIILetter(line[i]) || isDigit(line[i]) || line[i] == '-' {
			i++
			continue
		}
		if line[i] == ':' && i+1 < len(line) && isASCIILetter(line[i+1]) {
			i += 2
			continue
		}
		break
	}
	return i == len(line) || line[i] == '>' || line[i] == '/' || line[i] == ' ' || line[i] == '\t'
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func markupEnd(line string, start int) int {
	var quote byte
	for i := start + 1; i < len(line); i++ {
		if quote != 0 {
			if line[i] == quote {
				quote = 0
			}
			continue
		}
		if line[i] == '"' || line[i] == '\'' {
			quote = line[i]
			continue
		}
		if line[i] == '>' {
			return i + 1
		}
	}
	return len(line)
}

func scanQuoted(line string, start int) int {
	q := line[start]
	i := start + 1
	for i < len(line) {
		if line[i] == '\\' && q != '`' {
			i += 2
			continue
		}
		if line[i] == q {
			return i + 1
		}
		i++
	}
	return len(line)
}

func scanNumber(line string, start int) int {
	i := start
	for i < len(line) && (isDigit(line[i]) || line[i] == '.' || line[i] == '_' || line[i] == 'x' ||
		(line[i] >= 'a' && line[i] <= 'f') || (line[i] >= 'A' && line[i] <= 'F')) {
		i++
	}
	return i
}

func scanIdent(line string, start int) int {
	i := start
	for i < len(line) && isIdent(line[i]) {
		i++
	}
	return i
}

func nextNonSpace(line string, i int) byte {
	for ; i < len(line); i++ {
		if line[i] == ' ' || line[i] == '\t' {
			continue
		}
		return line[i]
	}
	return 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
func isIdent(c byte) bool { return isIdentStart(c) || isDigit(c) }
func isPunct(c byte) bool {
	switch c {
	case '(', ')', '{', '}', '[', ']', ';', ',', '.', ':', '=', '+', '-', '*', '/', '<', '>', '!', '&', '|', '%', '?':
		return true
	}
	return false
}

// isTypeName marks PascalCase words (Go/Java/TS types) as types.
func isTypeName(word string) bool {
	if word == "" || word[0] < 'A' || word[0] > 'Z' {
		return false
	}
	hasLower := false
	for i := 1; i < len(word); i++ {
		if word[i] >= 'a' && word[i] <= 'z' {
			hasLower = true
		}
	}
	return hasLower
}
