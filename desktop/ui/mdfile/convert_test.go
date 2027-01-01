package mdfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConvertReadmeHTML(t *testing.T) {
	source := `<div align="center">

# CDX

**bold**<br>
<img src="docs/hero.webp" alt="Hero" width="100%">

</div>

<table>
<tr>
<td width="50%"><img src="docs/a.webp" alt="A"><br><sub><b>标题</b></sub></td>
<td><p>说明</p><ul><li>项一</li><li>项二</li></ul></td>
</tr>
</table>`
	var asked []string
	got := Convert(source, func(src string) (string, bool) {
		asked = append(asked, src)
		if src == "docs/hero.webp" || src == "docs/a.webp" {
			return "/work/" + src, true
		}
		return "", false
	})

	for _, want := range []string{
		"# CDX",
		"**bold**",
		"<br>",
		"![Hero](/work/docs/hero.webp)",
		"![A](/work/docs/a.webp)",
		"标题",
		"说明",
		"项一",
		"项二",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("converted Markdown missing %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "| --- |") || !strings.Contains(got, "|") {
		t.Errorf("HTML table did not become a Markdown table:\n%s", got)
	}
	if strings.Contains(got, "<table") || strings.Contains(got, "<td") || strings.Contains(got, "<sub") || strings.Contains(got, "<div") {
		t.Errorf("HTML wrapper tags leaked into Markdown:\n%s", got)
	}
	if len(asked) != 2 {
		t.Fatalf("image resolver calls = %v, want two images", asked)
	}
}

func TestConvertHTMLTablePreservesRowsAndUnsupportedSpans(t *testing.T) {
	source := `<table><tr><td>A</td><td>B</td></tr><tr><td rowspan="2">C</td><td>D</td></tr></table>`
	got := Convert(source, nil)
	if !strings.Contains(got, "A") || !strings.Contains(got, "B") || !strings.Contains(got, "C") || !strings.Contains(got, "D") {
		t.Fatalf("table content was lost:\n%s", got)
	}
	if strings.Contains(got, "<table") || strings.Contains(got, "<td") || strings.Contains(got, "rowspan") {
		t.Fatalf("unsupported HTML leaked into Markdown:\n%s", got)
	}
}

func TestConvertHTMLBlocksDangerousMarkup(t *testing.T) {
	source := `<script>boom()</script><style>body{}</style><iframe src="x"></iframe>
<details><summary>more</summary>text</details>
<img src="x.png" alt="safe" onerror="boom()" onclick="x" style="color:red" class="c">
<a href="javascript:boom()">bad</a> <a href="https://example.com">good</a>`
	got := Convert(source, func(string) (string, bool) { return "/work/x.png", true })
	for _, forbidden := range []string{"<script", "boom()", "body{}", "<iframe", "onerror", "onclick", "style=", "class=", "javascript:", "<details", "<img"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("unsafe markup %q leaked:\n%s", forbidden, got)
		}
	}
	if !strings.Contains(got, "more") || !strings.Contains(got, "text") || !strings.Contains(got, "safe") {
		t.Errorf("safe text was lost:\n%s", got)
	}
	if !strings.Contains(got, "[good](https://example.com)") {
		t.Errorf("safe link missing:\n%s", got)
	}
	if strings.Contains(got, "[bad]") {
		t.Errorf("javascript link should fall back to text:\n%s", got)
	}
}

func TestConvertProtectsMarkdownCode(t *testing.T) {
	source := "inline `<img src=\"inline.png\">` text\n\n```html\n<table><tr><td>A</td></tr></table>\n<img src=\"fenced.png\">\n```\n\n<img src=\"real.png\" alt=\"real\">"
	var asked []string
	got := Convert(source, func(src string) (string, bool) {
		asked = append(asked, src)
		return "/work/" + src, true
	})
	if !strings.Contains(got, "`<img src=\"inline.png\">`") || !strings.Contains(got, "<table><tr><td>A</td></tr></table>") || !strings.Contains(got, "<img src=\"fenced.png\">") {
		t.Fatalf("Markdown code was rewritten:\n%s", got)
	}
	if len(asked) != 1 || asked[0] != "real.png" {
		t.Fatalf("resolver calls = %v, want only real.png", asked)
	}
	if !strings.Contains(got, "![real](/work/real.png)") {
		t.Fatalf("real image was not converted:\n%s", got)
	}
}

func TestConvertImageFallbackShowsAltText(t *testing.T) {
	got := Convert(`<img src="https://example.com/x.png" alt="remote badge">`, func(string) (string, bool) { return "", false })
	if got != "remote badge" {
		t.Fatalf("fallback = %q, want alt text", got)
	}
}

func TestConvertPreservesRemoteImageURL(t *testing.T) {
	got := Convert(`<img src="https://example.com/a.png?token=abc&amp;size=2" alt="远程图">`, func(src string) (string, bool) {
		return src, true
	})
	want := `![远程图](https://example.com/a.png?token=abc&size=2)`
	if got != want {
		t.Fatalf("remote image = %q, want %q", got, want)
	}
}

func TestConvertRepositoryReadme(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var localImages int
	got := Convert(string(data), func(source string) (string, bool) {
		if strings.Contains(source, "://") || strings.HasPrefix(source, "//") {
			return "", false
		}
		localImages++
		return filepath.Join(root, source), true
	})
	for _, leaked := range []string{"<table", "<td", "<tr", "<img", "<div", "<sub"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("README converted output leaked %q", leaked)
		}
	}
	if localImages < 10 || strings.Count(got, "![") < 10 {
		t.Fatalf("README local images = %d, Markdown images = %d", localImages, strings.Count(got, "!["))
	}
}
