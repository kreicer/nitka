package render

import (
	"strings"
	"testing"
)

func TestTextDiffUnchanged(t *testing.T) {
	if d := TextDiff("a\nb\n", "a\nb\n"); d != "" {
		t.Fatalf("unchanged text gives %q", d)
	}
}

func TestTextDiffFoldsUnchangedLines(t *testing.T) {
	old := "1\n2\n3\n4\n5\n6\n7\n8\n9\n"
	d := TextDiff(old, old+"Олег\n")
	if strings.Contains(d, "1<br>") || !strings.Contains(d, `<span class="gap">…</span>`) {
		t.Fatalf("leading lines not folded: %q", d)
	}
	if !strings.Contains(d, "8<br>9<br><ins>Олег") {
		t.Fatalf("context before the change lost: %q", d)
	}
	short := TextDiff("1\n2\n", "1\nx\n")
	if strings.Contains(short, "gap") {
		t.Fatalf("short text folded: %q", short)
	}
}

func TestTextKeepsTableRows(t *testing.T) {
	got := Text("| 1 | 2 | 3 |\n| :- | :- | :- |\n| 4 | 5 | 6 |\n\nОлег\n")
	if want := "1 | 2 | 3\n4 | 5 | 6\nОлег"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
