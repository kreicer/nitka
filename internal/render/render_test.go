package render

import (
	"strings"
	"testing"
)

func TestXSS(t *testing.T) {
	cases := []string{
		"<script>alert(1)</script>\n",
		"текст <img src=x onerror=alert(1)> текст\n",
		"[x](javascript:alert(1))\n",
		"[x](JaVaScRiPt:alert(1))\n",
		"![x](data:text/html,<script>alert(1)</script>)\n",
		"<a href=\"javascript:alert(1)\">x</a>\n",
		"[x](vbscript:msgbox)\n",
	}
	for _, c := range cases {
		r, err := Page(c)
		if err != nil {
			t.Fatal(err)
		}
		low := strings.ToLower(r.HTML)
		for _, bad := range []string{"<script", "<img src=\"x\"", "<img src=x", "href=\"javascript", "src=\"data:", "href=\"vbscript"} {
			if strings.Contains(low, bad) {
				t.Errorf("%q rendered %q", c, r.HTML)
			}
		}
	}
}

func TestRawHTMLIsVisibleText(t *testing.T) {
	r, _ := Page("Нажмите <kbd>Ctrl</kbd>.\n\n<details>\nскрыто\n</details>\n")
	if !strings.Contains(r.HTML, "&lt;kbd&gt;Ctrl&lt;/kbd&gt;") || !strings.Contains(r.HTML, "&lt;details&gt;") {
		t.Fatal(r.HTML)
	}
}

func TestEmptyLinesOfEditor(t *testing.T) {
	r, _ := Page("- пункт\n\n  <br />\n\n<br />\n\nтекст\n")
	if strings.Contains(r.HTML, "br") {
		t.Fatal(r.HTML)
	}
}

func TestImageSize(t *testing.T) {
	r, _ := Page("![схема](/files/0b6f2c9e-1d7a-4c3e-9f1a-2b3c4d5e6f70#w=50)\n")
	if !strings.Contains(r.HTML, `src="/files/0b6f2c9e-1d7a-4c3e-9f1a-2b3c4d5e6f70#w=50"`) {
		t.Fatal(r.HTML)
	}
}

func TestAllowedContent(t *testing.T) {
	src := "## Шаги\n\n- [x] готово\n\n```go\nx := 1\n```\n\n[сайт](https://example.com) [внутр](/p/ABC) [почта](mailto:a@b.c)\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\nСноска[^1].\n\n[^1]: Текст.\n"
	r, err := Page(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<h2 id="`, `type="checkbox"`, `class="language-go"`, `href="https://example.com"`, `href="/p/ABC"`, `href="mailto:a@b.c"`, `<table>`, `class="footnote-ref"`} {
		if !strings.Contains(r.HTML, want) {
			t.Errorf("missing %s in %s", want, r.HTML)
		}
	}
	if len(r.TOC) != 1 || r.TOC[0].Text != "Шаги" || r.TOC[0].ID == "" {
		t.Errorf("toc %+v", r.TOC)
	}
}

func TestText(t *testing.T) {
	got := Text("# Заголовок\n\nАбзац с **жирным** и `кодом`\nна две строки.\n\n| a | b |\n|---|---|\n| x | y |\n")
	want := "Заголовок\nАбзац с жирным и кодом на две строки.\na | b\nx | y"
	if got != want {
		t.Fatalf("got %q", got)
	}
}
