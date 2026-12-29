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
	Type        gfx.Color
	Function    gfx.Color
	Punctuation gfx.Color
}

// PaletteFor derives a syntax palette from the active Viva theme.
func PaletteFor(t gfx.Theme) Palette {
	return Palette{
		Keyword:     t.Chart[0],
		String:      t.Success,
		Comment:     t.MutedForeground,
		Number:      t.Chart[1],
		Type:        t.Chart[2],
		Function:    t.InfoColor(),
		Punctuation: t.MutedForeground,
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

// markdownLine colours headings, list markers, inline code and quotes.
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
	}
	for i := 0; i < len(line); i++ {
		if line[i] == '`' {
			end := strings.IndexByte(line[i+1:], '`')
			if end < 0 {
				break
			}
			dst = append(dst, components.CodeEditorRun{Start: i, End: i + end + 2, Color: h.p.String})
			i += end + 1
		}
	}
	return dst
}

// markupLine colours tags and comments in HTML/XML.
func (h highlighter) markupLine(line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if idx := strings.Index(line, "<!--"); idx >= 0 {
		dst = append(dst, components.CodeEditorRun{Start: idx, End: len(line), Color: h.p.Comment, Italic: true})
		if idx == 0 {
			return dst
		}
	}
	lt := strings.IndexByte(line, '<')
	if lt < 0 {
		return dst
	}
	gt := strings.IndexByte(line[lt:], '>')
	end := len(line)
	if gt >= 0 {
		end = lt + gt + 1
	}
	dst = append(dst, components.CodeEditorRun{Start: lt, End: end, Color: h.p.Keyword})
	return dst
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
