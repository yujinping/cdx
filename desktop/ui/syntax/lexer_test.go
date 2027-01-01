package syntax

import (
	"reflect"
	"strings"
	"testing"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

func testPalette() Palette {
	return Palette{
		Keyword:     gfx.RGB(1, 0, 0),
		String:      gfx.RGB(0, 1, 0),
		Comment:     gfx.RGB(0, 0, 1),
		Number:      gfx.RGB(1, 1, 0),
		Atom:        gfx.RGB(1, 100, 0),
		Type:        gfx.RGB(1, 0, 1),
		Function:    gfx.RGB(0, 1, 1),
		Punctuation: gfx.RGB(128, 128, 128),
		Property:    gfx.RGB(200, 200, 200),
	}
}

func runsFor(lang, line string) []components.CodeEditorRun {
	return New(testPalette())(lang, line, nil)
}

func findRun(runs []components.CodeEditorRun, start, end int) (components.CodeEditorRun, bool) {
	for _, r := range runs {
		if r.Start == start && r.End == end {
			return r, true
		}
	}
	return components.CodeEditorRun{}, false
}

func TestLanguageForPath(t *testing.T) {
	cases := map[string]string{
		"main.go":          "go",
		"app.js":           "js",
		"app.tsx":          "ts",
		"data.json":        "json",
		"README.md":        "markdown",
		"run.sh":           "shell",
		"script.py":        "python",
		"styles.css":       "css",
		"index.html":       "html",
		"config.yaml":      "yaml",
		"config.toml":      "toml",
		"fix.patch":        "diff",
		"query.sql":        "sql",
		"Main.java":        "java",
		"build.gradle":     "groovy",
		"gradlew":          "shell",
		"local.properties": "properties",
		"CMakeLists.txt":   "cmake",
		"service.proto":    "protobuf",
		"lib.rs":           "rust",
		"Main.kt":          "kotlin",
		"IFoo.aidl":        "java",
		"proguard.pro":     "properties",
		"unknown.zzz":      "",
		"Makefile":         "shell",
		"Dockerfile":       "shell",
	}
	for path, want := range cases {
		if got := LanguageForPath(path); got != want {
			t.Errorf("LanguageForPath(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestHighlightGoLine(t *testing.T) {
	line := "func main() { // hi"
	runs := runsFor("go", line)
	if r, ok := findRun(runs, 0, 4); !ok || r.Color != testPalette().Keyword {
		t.Fatalf("func should be a keyword run, got %+v", runs)
	}
	if r, ok := findRun(runs, 5, 9); !ok || r.Color != testPalette().Function {
		t.Fatalf("main( should be a function run, got %+v", runs)
	}
	idx := len("func main() { ")
	if r, ok := findRun(runs, idx, len(line)); !ok || r.Color != testPalette().Comment || !r.Italic {
		t.Fatalf("// hi should be an italic comment run, got %+v", runs)
	}
}

func TestHighlightJSONNumbersAndStrings(t *testing.T) {
	line := `  "key": 123,`
	runs := runsFor("json", line)
	if r, ok := findRun(runs, 2, 7); !ok || r.Color != testPalette().Property {
		t.Fatalf("key should be a property run: %+v", runs)
	}
	if r, ok := findRun(runs, 9, 12); !ok || r.Color != testPalette().Number {
		t.Fatalf("number run missing: %+v", runs)
	}
}

func TestHighlightJSONTokens(t *testing.T) {
	line := `{"key": "value", "n": -12.5e3, "b": true, "z": null, "arr": [1, 2]}`
	runs := runsFor("json", line)
	p := testPalette()
	cases := []struct {
		name       string
		start, end int
		color      gfx.Color
	}{
		{"object open", 0, 1, p.Punctuation},
		{"key", 1, 6, p.Property},
		{"key colon", 6, 7, p.Punctuation},
		{"string value", 8, 15, p.String},
		{"comma", 15, 16, p.Punctuation},
		{"minus sign", 22, 23, p.Punctuation},
		{"negative number", 23, 29, p.Number},
		{"true", 36, 40, p.Atom},
		{"null", 47, 51, p.Atom},
		{"array open", 60, 61, p.Punctuation},
		{"number one", 61, 62, p.Number},
		{"number two", 64, 65, p.Number},
		{"array close", 65, 66, p.Punctuation},
		{"object close", 66, 67, p.Punctuation},
	}
	for _, c := range cases {
		r, ok := findRun(runs, c.start, c.end)
		if !ok || r.Color != c.color {
			t.Errorf("%s (%d..%d) = %+v (found %v), want color %v; all runs: %+v",
				c.name, c.start, c.end, r, ok, c.color, runs)
		}
	}
}

func TestHighlightJSONKeyEdgeCases(t *testing.T) {
	p := testPalette()

	escaped := `"a\"b": 1`
	runs := runsFor("json", escaped)
	if r, ok := findRun(runs, 0, 6); !ok || r.Color != p.Property {
		t.Fatalf("escaped key should be a property run: %+v", runs)
	}

	spaced := `"a" : 1`
	runs = runsFor("json", spaced)
	if r, ok := findRun(runs, 0, 3); !ok || r.Color != p.Property {
		t.Fatalf("key with space before colon should be a property run: %+v", runs)
	}

	colonValue := `"a": "x: y"`
	runs = runsFor("json", colonValue)
	if r, ok := findRun(runs, 5, 11); !ok || r.Color != p.String {
		t.Fatalf("value containing a colon should stay a string run: %+v", runs)
	}

	notAtom := `"k": truex`
	runs = runsFor("json", notAtom)
	for _, r := range runs {
		if r.Color == p.Atom {
			t.Fatalf("truex must not be an atom run: %+v", runs)
		}
	}
}

func TestHighlightShellCommentDetection(t *testing.T) {
	if runs := runsFor("shell", "# just a comment"); len(runs) == 0 || runs[0].Color != testPalette().Comment {
		t.Fatalf("whole-line comment should be a comment run, got %+v", runs)
	}
	runs := runsFor("shell", `echo "$HOME"  # trailing`)
	if r, ok := findRun(runs, 0, 4); !ok || r.Color != testPalette().Keyword {
		t.Fatalf("echo should be a keyword, got %+v", runs)
	}
	if r, ok := findRun(runs, 5, 12); !ok || r.Color != testPalette().String {
		t.Fatalf("quoted string missing: %+v", runs)
	}
	if r, ok := findRun(runs, 14, len(`echo "$HOME"  # trailing`)); !ok || r.Color != testPalette().Comment {
		t.Fatalf("trailing comment missing: %+v", runs)
	}
}

func TestHighlightPlainTextReturnsNoRuns(t *testing.T) {
	if runs := runsFor("", "just text 123"); len(runs) != 0 {
		t.Fatalf("plain text should not be highlighted, got %+v", runs)
	}
	if runs := runsFor("text", "func main()"); len(runs) != 0 {
		t.Fatalf("text alias should not be highlighted, got %+v", runs)
	}
}

func TestHighlightMarkdownAndHTML(t *testing.T) {
	md := runsFor("markdown", "## Title")
	if len(md) != 1 || md[0].Color != testPalette().Keyword {
		t.Fatalf("markdown heading = %+v", md)
	}
	md = runsFor("markdown", "run `go test` now")
	if r, ok := findRun(md, 4, 13); !ok || r.Color != testPalette().String {
		t.Fatalf("inline code run missing: %+v", md)
	}
	html := runsFor("html", `<div class="x">body</div>`)
	if r, ok := findRun(html, 0, 15); !ok || r.Color != testPalette().Keyword {
		t.Fatalf("html tag run = %+v", html)
	}
}

func TestHighlightMarkdownUsesHTMLRules(t *testing.T) {
	for _, line := range []string{
		`<div align="center">`,
		`</div>`,
		`<img src="hero.webp" width="100%" />`,
		`<table><tr><td>CDX</td></tr></table>`,
		`<!-- hero --><p>text</p>`,
		`<!DOCTYPE html>`,
		`<?xml version="1.0"?>`,
		`<svg:path d="M0 0" />`,
	} {
		md := runsFor("markdown", line)
		html := runsFor("html", line)
		if !reflect.DeepEqual(md, html) {
			t.Errorf("markdown %q = %+v, want html runs %+v", line, md, html)
		}
	}
}

func TestHighlightMarkdownHTMLCommentsAndUnclosedTags(t *testing.T) {
	p := testPalette()
	line := `<!-- note --> <div class="x"`
	runs := runsFor("markdown", line)
	commentEnd := len(`<!-- note -->`)
	if r, ok := findRun(runs, 0, commentEnd); !ok || r.Color != p.Comment || !r.Italic {
		t.Fatalf("HTML comment run missing: %+v", runs)
	}
	if r, ok := findRun(runs, commentEnd+1, len(line)); !ok || r.Color != p.Keyword {
		t.Fatalf("unclosed tag should run to line end: %+v", runs)
	}
}

func TestHighlightMarkdownDoesNotTagCodeOrNonHTML(t *testing.T) {
	p := testPalette()
	code := "run `<div align=\"center\">` now"
	runs := runsFor("markdown", code)
	for _, r := range runs {
		if r.Color == p.Keyword || r.Color == p.Comment {
			t.Fatalf("inline code/comment was highlighted as markup: %+v", runs)
		}
	}
	start := strings.IndexByte(code, '`')
	end := strings.LastIndexByte(code, '`') + 1
	if r, ok := findRun(runs, start, end); !ok || r.Color != p.String {
		t.Fatalf("inline code run missing: %+v", runs)
	}
	comment := "run `<!-- note -->` now"
	commentStart := strings.IndexByte(comment, '`')
	commentEnd := strings.LastIndexByte(comment, '`') + 1
	if r, ok := findRun(runsFor("markdown", comment), commentStart, commentEnd); !ok || r.Color != p.String {
		t.Fatalf("inline HTML comment should be string code: %+v", runsFor("markdown", comment))
	} else if r.Color == p.Comment {
		t.Fatalf("inline HTML comment should not be markup: %+v", r)
	}

	for _, line := range []string{
		`&lt;div&gt;`,
		`a < b > c`,
		`<https://example.com>`,
		"```html",
		"~~~",
	} {
		for _, r := range runsFor("markdown", line) {
			if r.Color == p.Keyword || r.Color == p.Comment {
				t.Errorf("%q must not contain markup highlighting: %+v", line, runsFor("markdown", line))
			}
		}
	}
}

func TestHighlightMarkdownFencedLines(t *testing.T) {
	source := "before <span>\n```html\n<div>example</div>\n```\nafter <img>\n~~~\n<p>raw</p>\n~~~"
	lines := strings.Split(source, "\n")
	hl := NewLine(testPalette(), source)
	p := testPalette()
	for _, idx := range []int{2, 6} {
		if runs := hl("markdown", idx, lines[idx], nil); len(runs) != 0 {
			t.Fatalf("fenced line %d highlighted markup: %+v", idx, runs)
		}
	}
	for _, tc := range []struct {
		idx  int
		line string
	}{{0, "before <span>"}, {4, "after <img>"}} {
		runs := hl("markdown", tc.idx, tc.line, nil)
		if len(runs) == 0 || runs[0].Color != p.Keyword {
			t.Fatalf("live HTML line %d not highlighted: %+v", tc.idx, runs)
		}
	}
}

func TestHighlighterReusesDst(t *testing.T) {
	dst := make([]components.CodeEditorRun, 0, 8)
	h := New(testPalette())
	dst = h("go", "var x = 1", dst)
	if len(dst) == 0 {
		t.Fatal("expected runs")
	}
	dst = h("go", "// comment", dst)
	if len(dst) != 1 || dst[0].Start != 0 {
		t.Fatalf("dst should be reset, got %+v", dst)
	}
}

func TestPaletteForMatchesWebUI(t *testing.T) {
	dark, light := PaletteFor(true), PaletteFor(false)
	cases := []struct {
		name                string
		gotDark, gotLight   gfx.Color
		wantDark, wantLight gfx.Color
	}{
		{"Keyword", dark.Keyword, light.Keyword, gfx.RGB24(0xc792ea), gfx.RGB24(0x8250df)},
		{"String", dark.String, light.String, gfx.RGB24(0x8bd17c), gfx.RGB24(0x1a7f37)},
		{"Comment", dark.Comment, light.Comment, gfx.RGB24(0x6b6b75), gfx.RGB24(0x8b949e)},
		{"Number", dark.Number, light.Number, gfx.RGB24(0xf0b429), gfx.RGB24(0xb35900)},
		{"Atom", dark.Atom, light.Atom, gfx.RGB24(0xf0b429), gfx.RGB24(0xb35900)},
		{"Type", dark.Type, light.Type, gfx.RGB24(0x6aa8ff), gfx.RGB24(0x0969da)},
		{"Function", dark.Function, light.Function, gfx.RGB24(0x6aa8ff), gfx.RGB24(0x0969da)},
		{"Punctuation", dark.Punctuation, light.Punctuation, gfx.RGB24(0x9ba1ab), gfx.RGB24(0x57606a)},
		{"Property", dark.Property, light.Property, gfx.RGB24(0xc9c9cf), gfx.RGB24(0x3f3f46)},
	}
	for _, c := range cases {
		if c.gotDark != c.wantDark {
			t.Errorf("%s dark = %v, want %v", c.name, c.gotDark, c.wantDark)
		}
		if c.gotLight != c.wantLight {
			t.Errorf("%s light = %v, want %v", c.name, c.gotLight, c.wantLight)
		}
	}
}
