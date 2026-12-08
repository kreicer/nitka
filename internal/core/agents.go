package core

import (
	"bytes"
	"context"
	"errors"

	"nitka/internal/gitrepo"
)

const AgentsFile = "AGENTS.md"

// AgentsGuide is kept in the repository root for agents that work with the
// files. Nitka owns it: local edits are replaced on the next start.
const AgentsGuide = `# Nitka wiki: guide for AI agents

This file is maintained by Nitka and is rewritten on server start. Do not edit it.

This repository is a Nitka wiki. Every page is a Markdown file with YAML
frontmatter. People read and edit the wiki in the browser; you may work with
the files directly and commit as usual.

## Page file

` + "```" + `markdown
---
# (comment for agents, kept by the system)
id: 01JC8Z6Q4M
title: How to connect to the VPN
author: alice
domain: infra
freshness: current
summary: One or two sentences about what the page says.
answers:
  - How do I connect to the VPN?
depends_on:
  - id: 01JC8Y2K7P
    reviewed: 3f1c0d9e8a7b6c5d4e3f2a1b0c9d8e7f6a5b4c3d
    state: ok
---

Page text in Markdown.
` + "```" + `

- ` + "`id`" + `, ` + "`author`" + `, ` + "`freshness`" + ` and ` + "`state`" + ` are kept by the system: never change them.
- ` + "`summary`" + ` and ` + "`answers`" + ` serve search and agents. Keep them in line with the
  text, in the language of the page.
- ` + "`domain`" + ` is the topic. Files live in a folder per domain, named
  ` + "`<domain>/<title>--<id>.md`" + `; the name is not significant and Nitka renames the
  file when the page is edited in the browser.

## Dependencies and links

A dependency (` + "`depends_on`" + `) means "this page relies on that one". When the text
of a dependency changes, the dependent page is marked ` + "`possibly_outdated`" + ` and the
dependency gets ` + "`state: changed`" + ` (or ` + "`deleted`" + `). Use dependencies only for
facts the page relies on.

For navigation ("see the page about volumes", tables of contents) use a plain
link to the page by id: ` + "`[volumes](/p/01JC8Z6Q4M)`" + `. Links do not mark anything,
and adding or changing them is not treated as a change of the text.

## Checking an outdated page

1. Find the dependency file: ` + "`git grep -l '^id: <id>$'`" + `.
2. See what changed since the page was last checked:
   ` + "`git diff <reviewed> HEAD -- <dependency file>`" + `.
3. Update the page if needed. Then confirm the dependency: set its ` + "`reviewed`" + ` to
   the full hash of the current commit (` + "`git rev-parse HEAD`" + `). The system
   recomputes ` + "`state`" + ` and ` + "`freshness`" + `.

Marks do not cascade: a ` + "`current`" + ` page may rely on a page that is itself
` + "`possibly_outdated`" + `. Check the ` + "`freshness`" + ` of dependencies too.

## Creating a page

- ` + "`id`" + `: 10 characters from ` + "`0123456789ABCDEFGHJKMNPQRSTVWXYZ`" + `, unique in the wiki.
- ` + "`title`" + `, ` + "`domain`" + ` and ` + "`author`" + ` (the login of the person you work for).
- ` + "`reviewed`" + ` of every dependency: the full hash of a commit where that page already
  exists, usually the current ` + "`HEAD`" + `. An empty ` + "`reviewed`" + ` marks the page outdated.
- Leave ` + "`freshness`" + ` and ` + "`state`" + ` out: the system adds them.

Files without frontmatter, like this one or a README, are not pages.
`

// EnsureAgentsGuide commits AGENTS.md if it is missing or differs.
func (s *Space) EnsureAgentsGuide(ctx context.Context) error {
	for {
		head, err := s.Repo.Head(ctx)
		if err != nil {
			return err
		}
		if head != "" {
			if data, ok, err := s.Repo.ReadFile(ctx, head, AgentsFile); err != nil {
				return err
			} else if ok && bytes.Equal(data, []byte(AgentsGuide)) {
				return nil
			}
		}
		_, err = s.Repo.Commit(ctx, head, []gitrepo.Change{{Path: AgentsFile, Content: []byte(AgentsGuide)}},
			s.System, "Updated "+AgentsFile+" for AI agents")
		if errors.Is(err, gitrepo.ErrRefMoved) {
			continue
		}
		return err
	}
}
