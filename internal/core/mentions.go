package core

import (
	"context"
	"regexp"
	"strings"

	"see-also/internal/store"
)

// A comment mentions someone with @[Name](user id), which the web app
// writes when a name is picked after @. Agents can write @email instead,
// which becomes the same. Only people who can open the workspace can be
// mentioned; anything else stays plain text and tells no one.

var (
	mentionToken = regexp.MustCompile(`@\[([^\[\]\n]{1,200})\]\(([0-9a-fA-F-]{36})\)`)
	mentionEmail = regexp.MustCompile(`(^|[\s(])@([A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+)`)
)

// MentionToken is how a comment's text mentions p.
func MentionToken(p store.Mentionable) string {
	name := strings.Map(func(r rune) rune {
		if r == '[' || r == ']' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, p.Name)
	if strings.TrimSpace(name) == "" {
		name = p.Email
	}
	return "@[" + name + "](" + p.ID + ")"
}

// Mentionable lists who a comment in ws can mention.
func (c *Core) Mentionable(ctx context.Context, ws *store.Workspace) ([]store.Mentionable, error) {
	people, err := c.Store.Mentionable(ctx, ws)
	if people == nil {
		people = []store.Mentionable{}
	}
	return people, err
}

// resolveMentions rewrites the mentions in body to their canonical form
// (current names; @email made a mention) and returns who it mentions.
func (c *Core) resolveMentions(ctx context.Context, ws *store.Workspace, body string) (string, []string, error) {
	if !strings.Contains(body, "@") {
		return body, nil, nil
	}
	people, err := c.Store.Mentionable(ctx, ws)
	if err != nil {
		return "", nil, err
	}
	byID := map[string]store.Mentionable{}
	byEmail := map[string]store.Mentionable{}
	for _, p := range people {
		byID[strings.ToLower(p.ID)] = p
		byEmail[strings.ToLower(p.Email)] = p
	}
	var ids []string
	seen := map[string]bool{}
	add := func(p store.Mentionable) string {
		if !seen[p.ID] {
			seen[p.ID] = true
			ids = append(ids, p.ID)
		}
		return MentionToken(p)
	}
	body = mentionToken.ReplaceAllStringFunc(body, func(m string) string {
		sub := mentionToken.FindStringSubmatch(m)
		if p, ok := byID[strings.ToLower(sub[2])]; ok {
			return add(p)
		}
		return "@" + sub[1] // not someone here: plain text
	})
	body = mentionEmail.ReplaceAllStringFunc(body, func(m string) string {
		sub := mentionEmail.FindStringSubmatch(m)
		if p, ok := byEmail[strings.ToLower(sub[2])]; ok {
			return sub[1] + add(p)
		}
		return m
	})
	return body, ids, nil
}
