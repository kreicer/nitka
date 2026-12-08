package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"nitka/internal/gitrepo"
)

// DomainsFile keeps the look of domains: icon and color, by domain name.
const DomainsFile = "domains.yaml"

// Colors are names, not CSS values: the UI maps each one to a shade that
// works in both light and dark themes. A domain without a color gets one
// picked from its name; NoColor turns that off.
var Colors = []string{"gray", "brown", "orange", "yellow", "green", "teal", "blue", "purple", "pink", "red"}

const NoColor = "none"

type DomainStyle struct {
	Icon  string `yaml:"icon,omitempty" json:"icon"`
	Color string `yaml:"color,omitempty" json:"color"`
}

// Domains returns the styles from domains.yaml at the head; a missing or
// broken file means no styles.
func (s *Space) Domains(ctx context.Context) (map[string]DomainStyle, error) {
	head, err := s.Repo.Head(ctx)
	if err != nil {
		return nil, err
	}
	return s.domainsAt(ctx, head)
}

func (s *Space) domainsAt(ctx context.Context, commit string) (map[string]DomainStyle, error) {
	m := map[string]DomainStyle{}
	if commit == "" {
		return m, nil
	}
	data, ok, err := s.Repo.ReadFile(ctx, commit, DomainsFile)
	if err != nil || !ok {
		return m, err
	}
	if err := yaml.Unmarshal(data, &m); err != nil {
		s.log().Warn("domains.yaml is not valid", "err", err)
		return map[string]DomainStyle{}, nil
	}
	if m == nil {
		m = map[string]DomainStyle{}
	}
	return m, nil
}

// RenameDomain moves every page of domain old to domain name, together with
// its style, in one commit. Renaming into an existing domain merges them.
func (s *Space) RenameDomain(ctx context.Context, user, old, name string) error {
	old, name = strings.TrimSpace(old), strings.TrimSpace(name)
	if old == "" || name == "" {
		return fmt.Errorf("%w: domain name cannot be empty", ErrInvalid)
	}
	if old == name {
		return nil
	}
	for {
		if err := s.Process(ctx); err != nil {
			return err
		}
		refs, err := s.List(ctx, false)
		if err != nil {
			return err
		}
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		var changes []gitrepo.Change
		for _, r := range refs {
			if r.Domain != old {
				continue
			}
			p, path, err := s.Find(ctx, head, r.ID)
			if err != nil {
				return err
			}
			if p.Domain != old {
				continue
			}
			p.Domain = name
			if p.Path() != path {
				changes = append(changes, gitrepo.Change{Path: path, Delete: true})
			}
			changes = append(changes, gitrepo.Change{Path: p.Path(), Content: p.Format()})
		}
		styles, err := s.domainsAt(ctx, head)
		if err != nil {
			return err
		}
		if st, ok := styles[old]; ok {
			delete(styles, old)
			if _, taken := styles[name]; !taken {
				styles[name] = st
			}
			data, err := yaml.Marshal(styles)
			if err != nil {
				return err
			}
			changes = append(changes, gitrepo.Change{Path: DomainsFile, Content: data})
		}
		if len(changes) == 0 {
			return fmt.Errorf("%w: domain %q not found", ErrInvalid, old)
		}
		_, err = s.Repo.Commit(ctx, head, changes, UserIdentity(user), "Renamed domain \""+old+"\" to \""+name+"\"")
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		if err != nil {
			return err
		}
		return s.Process(ctx)
	}
}

// SetDomain changes the icon and color of a domain in domains.yaml.
func (s *Space) SetDomain(ctx context.Context, user, name string, st DomainStyle) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("%w: domain name cannot be empty", ErrInvalid)
	}
	st.Icon = strings.TrimSpace(st.Icon)
	if st.Icon != "" && !iconRe.MatchString(st.Icon) {
		return fmt.Errorf("%w: unknown icon %q", ErrInvalid, st.Icon)
	}
	if st.Color != "" && st.Color != NoColor && !slices.Contains(Colors, st.Color) {
		return fmt.Errorf("%w: unknown color %q", ErrInvalid, st.Color)
	}
	for {
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		m, err := s.domainsAt(ctx, head)
		if err != nil {
			return err
		}
		if m[name] == st {
			return nil
		}
		if st == (DomainStyle{}) {
			delete(m, name)
		} else {
			m[name] = st
		}
		data, err := yaml.Marshal(m)
		if err != nil {
			return err
		}
		change := gitrepo.Change{Path: DomainsFile, Content: data}
		_, err = s.Repo.Commit(ctx, head, []gitrepo.Change{change}, UserIdentity(user), "Changed domain \""+name+"\"")
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		return err
	}
}
