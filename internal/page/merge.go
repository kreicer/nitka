package page

import (
	"fmt"
	"slices"
)

// MergeText merges three versions of the body and returns the number of conflicts.
type MergeText func(ours, base, theirs string) (merged string, conflicts int, err error)

// Conflict lists the parts of a page that both sides changed differently.
type Conflict struct {
	Fields []string
	Body   bool
}

func (c *Conflict) Error() string {
	return fmt.Sprintf("page: conflict in fields %v, body %v", c.Fields, c.Body)
}

// Merge combines ours and theirs, both derived from base. System fields
// (freshness and dependency states) are taken from theirs: they are recomputed
// after every commit anyway. Other fields merge one by one; dependencies merge
// per id. On conflict it returns theirs unchanged together with *Conflict.
func Merge(base, ours, theirs *Page, text MergeText) (*Page, error) {
	res := *theirs
	var c Conflict

	pick := func(name string, b, o, t string, dst *string) {
		switch {
		case o == t, o == b:
			*dst = t
		case t == b:
			*dst = o
		default:
			c.Fields = append(c.Fields, name)
		}
	}
	pick("id", base.ID, ours.ID, theirs.ID, &res.ID)
	pick("title", base.Title, ours.Title, theirs.Title, &res.Title)
	pick("icon", base.Icon, ours.Icon, theirs.Icon, &res.Icon)
	pick("author", base.Author, ours.Author, theirs.Author, &res.Author)
	pick("domain", base.Domain, ours.Domain, theirs.Domain, &res.Domain)
	pick("summary", base.Summary, ours.Summary, theirs.Summary, &res.Summary)

	switch {
	case slices.Equal(ours.Answers, theirs.Answers), slices.Equal(ours.Answers, base.Answers):
		res.Answers = theirs.Answers
	case slices.Equal(theirs.Answers, base.Answers):
		res.Answers = ours.Answers
	default:
		c.Fields = append(c.Fields, "answers")
	}

	res.DependsOn = mergeDeps(base.DependsOn, ours.DependsOn, theirs.DependsOn)

	switch {
	case ours.Body == theirs.Body, ours.Body == base.Body:
		res.Body = theirs.Body
	case theirs.Body == base.Body:
		res.Body = ours.Body
	default:
		merged, n, err := text(ours.Body, base.Body, theirs.Body)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			c.Body = true
		} else {
			res.Body = merged
		}
	}

	if len(c.Fields) > 0 || c.Body {
		return theirs, &c
	}
	return &res, nil
}

// mergeDeps applies each side's additions, removals and review updates per
// dependency id. Two different reviews of the same dependency are both
// confirmations, so the one from ours wins instead of conflicting.
func mergeDeps(base, ours, theirs []Dependency) []Dependency {
	index := func(ds []Dependency) map[string]Dependency {
		m := make(map[string]Dependency, len(ds))
		for _, d := range ds {
			m[d.ID] = d
		}
		return m
	}
	b, o, t := index(base), index(ours), index(theirs)

	var res []Dependency
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		bd, inB := b[id]
		od, inO := o[id]
		td, inT := t[id]
		switch {
		case inO && inT:
			d := td
			if od.Reviewed != bd.Reviewed || !inB {
				d.Reviewed = od.Reviewed
			}
			res = append(res, d)
		case inO && !inB:
			res = append(res, od)
		case inT && !inB:
			res = append(res, td)
		case inO && inB && od.Reviewed != bd.Reviewed:
			res = append(res, od) // theirs removed it, ours re-reviewed: keep
		case inT && inB && td.Reviewed != bd.Reviewed:
			res = append(res, td)
		}
	}
	for _, d := range theirs {
		add(d.ID)
	}
	for _, d := range ours {
		add(d.ID)
	}
	return res
}
