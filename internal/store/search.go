package store

import (
	"context"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Snippet highlights are wrapped in these runes; the client turns them into marks.
const (
	MarkStart = "\x02"
	MarkStop  = "\x03"
)

type SearchHit struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Icon      string `json:"icon"`
	Domain    string `json:"domain"`
	Freshness string `json:"freshness"`
	IsStub    bool   `json:"is_stub"`
	Draft     bool   `json:"draft"`
	Summary   string `json:"summary"`
	Snippet   string `json:"snippet"`
}

// prefixQuery turns typed text into a tsquery where every word may be a prefix,
// so results appear while the user is still typing.
func prefixQuery(q string) string {
	var words []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}) {
		words = append(words, w+":*")
	}
	return strings.Join(words, " & ")
}

func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.TrimSpace(q)) + "%"
}

// Search finds pages by words (full-text, any language separated by spaces)
// and by fuzzy title match (trigrams) for typos and word parts.
func Search(ctx context.Context, db DB, space int64, q, domain string, limit int) ([]SearchHit, error) {
	tsq := prefixQuery(q)
	if tsq == "" {
		return []SearchHit{}, nil
	}
	rows, err := db.Query(ctx, `
		WITH q AS (SELECT to_tsquery('simple', $2) AS tsq)
		SELECT id, title, icon, domain, freshness, is_stub,
			EXISTS (SELECT 1 FROM drafts d WHERE d.space_id = pages.space_id AND d.page_id = pages.id), summary,
			ts_headline('simple', body_text, q.tsq,
				'MaxWords=18, MinWords=6, MaxFragments=1, StartSel=`+MarkStart+`, StopSel=`+MarkStop+`')
		FROM pages, q
		WHERE space_id = $1
			AND ($4 = '' OR domain = $4)
			AND (search @@ q.tsq OR title ILIKE $3 OR body_text ILIKE $3 OR word_similarity($5, title) > 0.4)
		ORDER BY ts_rank(search, q.tsq) + word_similarity($5, title) DESC, title
		LIMIT $6`, space, tsq, likePattern(q), domain, strings.TrimSpace(q), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (SearchHit, error) {
		var h SearchHit
		err := r.Scan(&h.ID, &h.Title, &h.Icon, &h.Domain, &h.Freshness, &h.IsStub, &h.Draft, &h.Summary, &h.Snippet)
		return h, err
	})
}

// Domains lists domains with page counts.
func Domains(ctx context.Context, db DB, space int64) (map[string]int, error) {
	rows, err := db.Query(ctx, `SELECT domain, count(*) FROM pages WHERE space_id = $1 GROUP BY domain`, space)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	res := map[string]int{}
	for rows.Next() {
		var d string
		var n int
		if err := rows.Scan(&d, &n); err != nil {
			return nil, err
		}
		res[d] = n
	}
	return res, rows.Err()
}
