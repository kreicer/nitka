package page

import (
	"strings"
	"testing"
)

func TestFormatParseRoundTrip(t *testing.T) {
	p := &Page{
		ID: "01JC8Z6Q4M", Title: "Как подключиться к VPN", Author: "anna", Domain: "infra",
		Freshness: PossiblyOutdated, Summary: "Подключение к VPN.",
		Answers:   []string{"Как подключиться к VPN?"},
		DependsOn: []Dependency{{ID: "01JC8Y2K7P", Reviewed: "a1b2c3d", State: StateChanged}},
		Body:      "# VPN\n\nТекст.\n",
	}
	out := p.Format()
	if !strings.HasPrefix(string(out), "---\n# AI agents:") {
		t.Fatalf("no agent comment:\n%s", out)
	}
	q, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(q.Format()) != string(out) {
		t.Fatalf("not stable:\n%s\n---\n%s", out, q.Format())
	}
	if q.Body != p.Body || q.DependsOn[0] != p.DependsOn[0] || q.Title != p.Title {
		t.Fatalf("lost data: %+v", q)
	}
}

func TestParseWithoutFrontmatter(t *testing.T) {
	if _, err := Parse([]byte("# just text\n")); err != ErrNoFrontmatter {
		t.Fatalf("got %v", err)
	}
}

func TestContentHashIgnoresFormatting(t *testing.T) {
	hash := func(body string) string {
		h, err := (&Page{Body: body}).ContentHash()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	a := "Список:\n\n* один\n* два\n\n***\n"
	b := "Список:\n\n- один\n- два\n\n---\n"
	if hash(a) != hash(b) {
		t.Fatal("formatting changed the hash")
	}
	if hash(a) == hash("Список:\n\n- один\n- три\n") {
		t.Fatal("content change kept the hash")
	}
	meta := &Page{Title: "другой", Summary: "другое", Body: a}
	if h, _ := meta.ContentHash(); h != hash(a) {
		t.Fatal("metadata changed the hash")
	}
}

func TestContentHashIgnoresPageLinks(t *testing.T) {
	hash := func(body string) string {
		h, err := (&Page{Body: body}).ContentHash()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	plain := "См. страницу про **volumes** и VPN.\n"
	if hash(plain) != hash("См. страницу про [**volumes**](/p/01JC8Z6Q4M) и [VPN](/p/01JC8Y2K7P).\n") {
		t.Fatal("a link to a wiki page changed the hash")
	}
	if hash("[VPN](/p/01JC8Y2K7P)\n") != hash("[VPN](/p/0000000000)\n") {
		t.Fatal("retargeting a wiki link changed the hash")
	}
	if hash("VPN\n") == hash("[VPN](https://example.com/vpn)\n") {
		t.Fatal("an external link kept the hash")
	}
	if hash("[VPN](/p/01JC8Y2K7P)\n") == hash("[VPN клиент](/p/01JC8Y2K7P)\n") {
		t.Fatal("link text change kept the hash")
	}
	if same, _ := SameText(plain, "См. страницу про [**volumes**](/p/01JC8Z6Q4M) и VPN.\n"); same {
		t.Fatal("SameText ignored an added link: saving it would not commit")
	}
}

func TestPath(t *testing.T) {
	p := &Page{ID: "01JC8Z6Q4M", Title: "Как подключиться к VPN?", Domain: "infra"}
	if got := p.Path(); got != "infra/kak-podklyuchitsya-k-vpn--01JC8Z6Q4M.md" {
		t.Fatal(got)
	}
	p = &Page{ID: "01JC8Z6Q4M", Title: "知识库"}
	if got := p.Path(); got != "01JC8Z6Q4M.md" {
		t.Fatal(got)
	}
	if got := Slug("Объём подъезда"); got != "obem-podezda" {
		t.Fatal(got)
	}
}

func noText(t *testing.T) MergeText {
	return func(o, b, th string) (string, int, error) {
		t.Fatal("text merge should not be needed")
		return "", 0, nil
	}
}

func TestMergeFields(t *testing.T) {
	base := &Page{ID: "A", Title: "t", Summary: "s", Body: "b\n", Freshness: Current,
		DependsOn: []Dependency{{ID: "B", Reviewed: "c1", State: StateOK}}}
	ours := clonePage(base)
	ours.Title = "новый заголовок"
	theirs := clonePage(base)
	theirs.Freshness = PossiblyOutdated
	theirs.DependsOn[0].State = StateChanged
	theirs.Summary = "новое описание"

	m, err := Merge(base, ours, theirs, noText(t))
	if err != nil {
		t.Fatal(err)
	}
	if m.Title != "новый заголовок" || m.Summary != "новое описание" {
		t.Fatalf("fields not merged: %+v", m)
	}
	if m.Freshness != PossiblyOutdated || m.DependsOn[0].State != StateChanged {
		t.Fatalf("system fields must come from theirs: %+v", m)
	}
}

func TestMergeFieldConflict(t *testing.T) {
	base := &Page{ID: "A", Title: "t"}
	ours, theirs := clonePage(base), clonePage(base)
	ours.Title, theirs.Title = "x", "y"
	_, err := Merge(base, ours, theirs, noText(t))
	c, ok := err.(*Conflict)
	if !ok || len(c.Fields) != 1 || c.Fields[0] != "title" {
		t.Fatalf("got %v", err)
	}
}

func TestMergeDeps(t *testing.T) {
	base := &Page{ID: "A", DependsOn: []Dependency{{ID: "B", Reviewed: "c1"}, {ID: "C", Reviewed: "c1"}}}
	ours, theirs := clonePage(base), clonePage(base)
	ours.DependsOn[0].Reviewed = "c2"
	theirs.DependsOn = append(theirs.DependsOn[1:], Dependency{ID: "D", Reviewed: "c3"})
	m, err := Merge(base, ours, theirs, noText(t))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range m.DependsOn {
		got[d.ID] = d.Reviewed
	}
	want := map[string]string{"B": "c2", "C": "c1", "D": "c3"}
	if len(got) != len(want) || got["B"] != "c2" || got["C"] != "c1" || got["D"] != "c3" {
		t.Fatalf("got %v want %v", got, want)
	}
}

func clonePage(p *Page) *Page {
	q := *p
	q.Answers = append([]string(nil), p.Answers...)
	q.DependsOn = append([]Dependency(nil), p.DependsOn...)
	return &q
}
