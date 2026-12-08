package render

import (
	"html"
	"strings"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// contextLines is how many unchanged lines are kept next to a change; longer
// unchanged stretches are folded into "…".
const contextLines = 2

type diffStyle struct {
	ins, del func(string) string
	text     func(string) string
	gap, nl  string
}

var htmlDiff = diffStyle{
	ins:  func(s string) string { return "<ins>" + escape(s) + "</ins>" },
	del:  func(s string) string { return "<del>" + escape(s) + "</del>" },
	text: escape,
	gap:  `<span class="gap">…</span>`,
	nl:   "<br>",
}

var plainDiff = diffStyle{
	ins:  func(s string) string { return "{+" + s + "+}" },
	del:  func(s string) string { return "[-" + s + "-]" },
	text: func(s string) string { return s },
	gap:  "…",
	nl:   "\n",
}

// TextDiff shows how the readable text changed: the new text with removed
// parts in <del> and added parts in <ins>, so no Markdown knowledge is needed.
// It returns "" when the text did not change.
func TextDiff(oldText, newText string) string { return textDiff(oldText, newText, htmlDiff) }

// PlainDiff is TextDiff for agents: removed parts in [-…-], added in {+…+}.
func PlainDiff(oldText, newText string) string { return textDiff(oldText, newText, plainDiff) }

func textDiff(oldText, newText string, st diffStyle) string {
	dmp := diffmatchpatch.New()
	diffs := dmp.DiffCleanupSemantic(dmp.DiffMain(oldText, newText, false))
	changed := false
	for _, d := range diffs {
		if d.Type != diffmatchpatch.DiffEqual {
			changed = true
		}
	}
	if !changed {
		return ""
	}
	var b strings.Builder
	for i, d := range diffs {
		switch d.Type {
		case diffmatchpatch.DiffInsert:
			b.WriteString(st.ins(d.Text))
		case diffmatchpatch.DiffDelete:
			b.WriteString(st.del(d.Text))
		default:
			b.WriteString(fold(d.Text, i == 0, i == len(diffs)-1, st))
		}
	}
	return b.String()
}

// fold keeps the unchanged lines next to the changes around it. The first
// element of lines continues the line of the previous change, the last one
// starts the line of the next change.
func fold(text string, first, last bool, st diffStyle) string {
	lines := strings.Split(text, "\n")
	head, tail := contextLines+1, contextLines+1
	if first {
		head = 0
	}
	if last {
		tail = 0
	}
	if head+tail >= len(lines) {
		return st.text(text)
	}
	var parts []string
	if head > 0 {
		parts = append(parts, st.text(strings.Join(lines[:head], "\n")))
	}
	parts = append(parts, st.gap)
	if tail > 0 {
		parts = append(parts, st.text(strings.Join(lines[len(lines)-tail:], "\n")))
	}
	return strings.Join(parts, st.nl)
}

func escape(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "\n", "<br>")
}
