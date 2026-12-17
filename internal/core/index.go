package core

import (
	"context"
	"io"
	"log/slog"
	"path"
	"runtime/debug"
	"sort"
	"strings"

	"see-also/internal/gitstore"
	"see-also/internal/markdown"
	"see-also/internal/store"
)

// reindex brings the search index from the commit it was built at to the
// current head and returns the paths that changed.
func (c *Core) reindex(ctx context.Context, ws *store.Workspace) (changed []string, head string, err error) {
	lock := c.wsLock(ws.ID)
	lock.Lock()
	defer lock.Unlock()

	repo := c.Repo(ws)
	if head, err = repo.Head(MainBranch); err != nil || head == "" {
		return nil, head, err
	}
	indexed, err := c.Store.IndexedCommit(ctx, ws.ID)
	if err != nil {
		return nil, head, err
	}
	if indexed == head {
		return nil, head, nil
	}
	if indexed != "" {
		if known, _ := repo.Resolve(indexed); known == "" {
			indexed = ""
		}
	}
	if indexed == "" {
		if err := c.Store.ClearDocs(ctx, ws.ID); err != nil {
			return nil, head, err
		}
	}
	changes, err := repo.ChangedPaths(indexed, head)
	if err != nil {
		return nil, head, err
	}
	for _, ch := range changes {
		changed = append(changed, ch.Path)
		if ch.Status == "D" {
			err = c.Store.DeleteDoc(ctx, ws.ID, ch.Path)
		} else {
			err = c.indexFile(ctx, ws, repo, head, ch.Path)
		}
		if err != nil {
			return changed, head, err
		}
	}
	return changed, head, c.Store.SetIndexedCommit(ctx, ws.ID, head)
}

func (c *Core) indexFile(ctx context.Context, ws *store.Workspace, repo *gitstore.Repo, commit, p string) error {
	doc := &store.Doc{Path: p, Title: path.Base(p)}
	kind := KindByExt(p)
	if kind == "markdown" || kind == "text" {
		data, err := repo.ReadFile(commit, p)
		if err != nil {
			return err
		}
		if len(data) <= maxInlineText && !looksBinary(data) {
			if kind == "markdown" {
				o := safeParse(p, data)
				doc.Title, doc.NavOrder, doc.Body, doc.GoogleDoc = o.Title, o.NavOrder, o.Text, o.GoogleDoc
				doc.Summary, doc.BodyHash, doc.Covers = o.Summary, o.BodyHash, o.Covers
				doc.Provides, doc.Consumes, doc.Designs = o.Provides, o.Consumes, o.Designs
				for _, h := range o.Headings {
					doc.Headings = append(doc.Headings, store.Heading{Level: h.Level, Text: h.Text, ID: h.ID})
				}
				for _, l := range o.Links {
					doc.Links = append(doc.Links, store.Link{Href: l.Href, Text: l.Text})
				}
			} else {
				doc.Body = string(data)
			}
		}
	}
	if kind == "office" {
		if f, err := c.Open(ctx, ws, commit, p); err == nil {
			if f.Size <= maxFileSize {
				if data, err := io.ReadAll(f); err == nil {
					doc.Body = officeText(p, data)
				}
			}
			f.Close()
		}
	}
	doc.Words = markdown.Words(doc.Body)
	return c.Store.PutDoc(ctx, ws.ID, doc)
}

// EnsureIndexed catches the index up, for example after the server was down
// while someone pushed, or on first start with existing repositories.
func (c *Core) EnsureIndexed(ctx context.Context) error {
	workspaces, err := c.Store.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for i := range workspaces {
		if _, _, err := c.reindex(ctx, &workspaces[i]); err != nil {
			return err
		}
	}
	return nil
}

// Search runs a full-text search over the workspace.
func (c *Core) Search(ctx context.Context, ws *store.Workspace, query, pathPrefix string, limit int) ([]store.SearchHit, error) {
	if strings.TrimSpace(query) == "" {
		return []store.SearchHit{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return c.Store.Search(ctx, ws.ID, query, strings.Trim(pathPrefix, "/"), limit)
}

// Outline returns the indexed title, headings and links of a file.
func (c *Core) Outline(ctx context.Context, ws *store.Workspace, p string) (*store.Doc, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	doc, err := c.Store.GetDoc(ctx, ws.ID, p)
	if err == store.ErrNotFound {
		return nil, ErrNotFound
	}
	return doc, err
}

type BrokenLink struct {
	Path   string `json:"path"`   // the file containing the link
	Href   string `json:"href"`   // the link as written
	Reason string `json:"reason"` // what is wrong with it
}

// CheckLinks finds links between files in the workspace that point at a
// file or heading that does not exist. Links to other sites are not checked.
func (c *Core) CheckLinks(ctx context.Context, ws *store.Workspace, pathPrefix string) ([]BrokenLink, error) {
	repo, head, err := c.resolve(ws, "")
	if err != nil {
		return nil, err
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	dirs := map[string]bool{"": true, ".": true}
	for _, e := range entries {
		files[e.Path] = true
		for d := path.Dir(e.Path); d != "." && d != "/"; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	links, err := c.Store.DocLinks(ctx, ws.ID, strings.Trim(pathPrefix, "/"))
	if err != nil {
		return nil, err
	}
	headingCache := map[string]map[string]bool{}
	headingsOf := func(p string) map[string]bool {
		if ids, ok := headingCache[p]; ok {
			return ids
		}
		ids := map[string]bool{}
		if doc, err := c.Store.GetDoc(ctx, ws.ID, p); err == nil {
			for _, h := range doc.Headings {
				ids[h.ID] = true
			}
		}
		headingCache[p] = ids
		return ids
	}

	broken := []BrokenLink{}
	for from, ls := range links {
		for _, l := range ls {
			target, fragment, external := resolveLink(from, l.Href)
			if external {
				continue
			}
			switch {
			case target == from || target == "":
				if fragment != "" && !headingsOf(from)[fragment] {
					broken = append(broken, BrokenLink{from, l.Href, "no heading #" + fragment + " in this file"})
				}
			case files[target]:
				if fragment != "" && markdown.IsMarkdown(target) && !headingsOf(target)[fragment] {
					broken = append(broken, BrokenLink{from, l.Href, "no heading #" + fragment + " in " + target})
				}
			case dirs[target]:
			default:
				broken = append(broken, BrokenLink{from, l.Href, target + " does not exist"})
			}
		}
	}
	sort.Slice(broken, func(i, j int) bool {
		if broken[i].Path != broken[j].Path {
			return broken[i].Path < broken[j].Path
		}
		return broken[i].Href < broken[j].Href
	})
	return broken, nil
}

// Backlink is a page that links to another.
type Backlink struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

// Backlinks lists the pages that link to p, by title.
func (c *Core) Backlinks(ctx context.Context, ws *store.Workspace, p string) ([]Backlink, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	links, err := c.Store.DocLinks(ctx, ws.ID, "")
	if err != nil {
		return nil, err
	}
	out := []Backlink{}
	for from, ls := range links {
		if from == p {
			continue
		}
		for _, l := range ls {
			target, _, external := resolveLink(from, l.Href)
			if external || target != p {
				continue
			}
			title := path.Base(from)
			if doc, err := c.Store.GetDoc(ctx, ws.ID, from); err == nil && doc.Title != "" {
				title = doc.Title
			}
			out = append(out, Backlink{Path: from, Title: title})
			break
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title) })
	return out, nil
}

// resolveLink turns a link written in file `from` into a workspace path and
// a heading id. external is true for links that leave the workspace.
func resolveLink(from, href string) (target, fragment string, external bool) {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "//") || strings.Contains(strings.SplitN(href, "/", 2)[0], ":") {
		return "", "", true // has a scheme (https:, mailto:, ...) or is protocol-relative
	}
	href, fragment, _ = strings.Cut(href, "#")
	href, _, _ = strings.Cut(href, "?")
	fragment = strings.ToLower(fragment)
	if href == "" {
		return from, fragment, false
	}
	if decoded, err := urlUnescape(href); err == nil {
		href = decoded
	}
	if strings.HasPrefix(href, "/") {
		target = path.Clean(strings.TrimPrefix(href, "/"))
	} else {
		target = path.Clean(path.Join(path.Dir(from), href))
	}
	if target == "." {
		target = ""
	}
	if strings.HasPrefix(target, "../") || target == ".." {
		return "", "", true // points outside the workspace; cannot be checked
	}
	return target, fragment, false
}

// safeParse reads a Markdown file for the index. A document that trips a bug
// in the parser is indexed by its name only, rather than stopping the
// server: indexing runs at startup and after every change, so a panic there
// would bring the server down again on every restart.
func safeParse(p string, data []byte) (o markdown.Outline) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("could not read a document for the index", "path", p, "panic", r, "stack", string(debug.Stack()))
			o = markdown.Outline{Title: path.Base(p)}
		}
	}()
	return markdown.Parse(p, data)
}
