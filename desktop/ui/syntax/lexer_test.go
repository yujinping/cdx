package syntax

import (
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
		Type:        gfx.RGB(1, 0, 1),
		Function:    gfx.RGB(0, 1, 1),
		Punctuation: gfx.RGB(128, 128, 128),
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
	if r, ok := findRun(runs, 2, 7); !ok || r.Color != testPalette().String {
		t.Fatalf("string run missing: %+v", runs)
	}
	if r, ok := findRun(runs, 9, 12); !ok || r.Color != testPalette().Number {
		t.Fatalf("number run missing: %+v", runs)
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

func TestPaletteForDerivesFromTheme(t *testing.T) {
	theme := gfx.LightTheme()
	p := PaletteFor(theme)
	if p.Keyword == (gfx.Color{}) || p.String == (gfx.Color{}) || p.Comment == (gfx.Color{}) {
		t.Fatalf("palette should be populated from the theme: %+v", p)
	}
}
