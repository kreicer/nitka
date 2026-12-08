// Package page parses and writes page files: YAML frontmatter followed by a
// Markdown body.
package page

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.yaml.in/yaml/v3"
)

const (
	Current           = "current"
	PossiblyOutdated  = "possibly_outdated"
	StateOK           = "ok"
	StateChanged      = "changed"
	StateDeleted      = "deleted"
	idAlphabet        = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	idLength          = 10
	frontmatterDelim  = "---\n"
	frontmatterCloser = "\n---\n"
)

// AgentComment is written at the top of every frontmatter.
const AgentComment = `# AI agents: read AGENTS.md in the repository root first.
# If ` + "`summary`" + ` or ` + "`answers`" + ` is empty or does not match the page text, update them
# (summary: 1-2 sentences; answers: questions this page answers; use the page language).
# If ` + "`freshness`" + ` is ` + "`possibly_outdated`" + `, check the dependencies marked ` + "`changed`" + ` or
# ` + "`deleted`" + ` before relying on the page; dependencies can be outdated themselves.
# Never change ` + "`id`" + `, ` + "`author`" + `, ` + "`freshness`" + ` or ` + "`state`" + `: the system keeps them.
`

var ErrNoFrontmatter = errors.New("page: no frontmatter")

type Dependency struct {
	ID       string `yaml:"id"`
	Reviewed string `yaml:"reviewed"`
	State    string `yaml:"state"`
}

type Page struct {
	ID        string       `yaml:"id"`
	Title     string       `yaml:"title"`
	Icon      string       `yaml:"icon,omitempty"`
	Author    string       `yaml:"author"`
	Domain    string       `yaml:"domain"`
	Freshness string       `yaml:"freshness"`
	Summary   string       `yaml:"summary"`
	Answers   []string     `yaml:"answers"`
	DependsOn []Dependency `yaml:"depends_on"`
	Body      string       `yaml:"-"`
}

func Parse(data []byte) (*Page, error) {
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.HasPrefix(s, frontmatterDelim) {
		return nil, ErrNoFrontmatter
	}
	rest := s[len(frontmatterDelim):]
	var meta, body string
	if strings.HasPrefix(rest, frontmatterDelim) {
		body = rest[len(frontmatterDelim):]
	} else {
		end := strings.Index(rest, frontmatterCloser)
		if end < 0 {
			return nil, ErrNoFrontmatter
		}
		meta, body = rest[:end+1], rest[end+len(frontmatterCloser):]
	}
	var p Page
	if err := yaml.Unmarshal([]byte(meta), &p); err != nil {
		return nil, fmt.Errorf("page: frontmatter: %w", err)
	}
	p.Body = strings.TrimPrefix(body, "\n")
	return &p, nil
}

func (p *Page) Format() []byte {
	q := *p
	if q.Answers == nil {
		q.Answers = []string{}
	}
	if q.DependsOn == nil {
		q.DependsOn = []Dependency{}
	}
	var meta bytes.Buffer
	enc := yaml.NewEncoder(&meta)
	enc.SetIndent(2)
	if err := enc.Encode(&q); err != nil {
		panic(err) // only plain strings and slices: cannot fail
	}
	var b bytes.Buffer
	b.WriteString(frontmatterDelim)
	b.WriteString(AgentComment)
	b.Write(meta.Bytes())
	b.WriteString(frontmatterDelim)
	if p.Body != "" {
		b.WriteString("\n")
		b.WriteString(p.Body)
		if !strings.HasSuffix(p.Body, "\n") {
			b.WriteString("\n")
		}
	}
	return b.Bytes()
}

// IsStub reports whether the page has no text yet.
func (p *Page) IsStub() bool { return strings.TrimSpace(p.Body) == "" }

// These renderers feed ContentHash and SameText only. Changing hashRenderer
// changes every hash and needs a migration that clears hash_at_commit and
// rebuilds the index; reading uses its own renderer in package render.
var (
	textRenderer = goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote))
	hashRenderer = goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote),
		goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(unwrapPageLinks{}, 100))),
	)
)

// unwrapPageLinks replaces links to wiki pages with their text: they are
// navigation, so adding or retargeting one is not a content change.
type unwrapPageLinks struct{}

func (unwrapPageLinks) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	var links []*ast.Link
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if l, ok := n.(*ast.Link); ok && entering && bytes.HasPrefix(l.Destination, []byte("/p/")) {
			links = append(links, l)
		}
		return ast.WalkContinue, nil
	})
	for _, l := range links {
		parent := l.Parent()
		for c := l.FirstChild(); c != nil; c = l.FirstChild() {
			parent.InsertBefore(parent, l, c)
		}
		parent.RemoveChild(parent, l)
	}
}

func renderHTML(r goldmark.Markdown, body string) ([]byte, error) {
	var buf bytes.Buffer
	if err := r.Convert([]byte(body), &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SameText reports whether two bodies differ only in Markdown formatting.
func SameText(a, b string) (bool, error) {
	ha, err := renderHTML(textRenderer, a)
	if err != nil {
		return false, err
	}
	hb, err := renderHTML(textRenderer, b)
	return bytes.Equal(ha, hb), err
}

// ContentHash identifies what a reader sees: it changes when the rendered body
// changes and not when only Markdown formatting, links to wiki pages or
// metadata change.
func (p *Page) ContentHash() (string, error) {
	html, err := renderHTML(hashRenderer, p.Body)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(html)
	return hex.EncodeToString(sum[:]), nil
}

// Freshness derives the page mark from dependency states.
func (p *Page) ComputedFreshness() string {
	for _, d := range p.DependsOn {
		if d.State != StateOK {
			return PossiblyOutdated
		}
	}
	return Current
}

func NewID() string {
	b := make([]byte, idLength)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b)
}

// Path is where the page file lives: one folder per domain, slug of the title
// plus the id, so names never collide.
func (p *Page) Path() string {
	name := p.ID
	if s := Slug(p.Title); s != "" {
		name = s + "--" + p.ID
	}
	if p.Domain == "" {
		return name + ".md"
	}
	return Slug(p.Domain) + "/" + name + ".md"
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "g", 'д': "d", 'е': "e", 'ё': "e", 'ж': "zh",
	'з': "z", 'и': "i", 'й': "y", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o",
	'п': "p", 'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts",
	'ч': "ch", 'ш': "sh", 'щ': "shch", 'ъ': "", 'ы': "y", 'ь': "", 'э': "e", 'ю': "yu",
	'я': "ya", 'і': "i", 'ї': "yi", 'є': "ye", 'ґ': "g",
}

// Slug keeps ASCII letters and digits, transliterates Cyrillic and joins words
// with "-". Other scripts are dropped; the id still makes the name unique.
func Slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		var part string
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			part = string(r)
		default:
			var known bool
			if part, known = translit[r]; known && part == "" {
				continue
			}
		}
		if part == "" {
			dash = b.Len() > 0
			continue
		}
		if dash {
			b.WriteByte('-')
			dash = false
		}
		b.WriteString(part)
	}
	const max = 60
	out := b.String()
	if len(out) > max {
		out = strings.TrimRight(out[:max], "-")
	}
	return out
}
