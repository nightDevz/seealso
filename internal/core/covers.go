package core

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"

	"see-also/internal/markdown"
	"see-also/internal/store"
)

// Pages linked to code. A page's front matter can list the code it describes
// (`covers:`, internal/markdown/covers.go), and the interfaces its service
// provides and consumes (`provides:`, `consumes:`). Code repositories report
// their pushes; a push that changes covered code marks the pages that cover
// it, until their text changes or someone confirms they still hold. Agents
// and pull request checks ask which pages cover some files, and which pages
// depend on the interfaces those files implement (DocsForPaths).
//
// None of this is required: most pages (product decisions, QA plans, how the
// team works) describe no code and carry none of these keys.

var codeRepoNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// AddCodeRepo registers a code repository and returns it with the secret it
// reports pushes with, which is shown once.
func (c *Core) AddCodeRepo(ctx context.Context, ws *store.Workspace, name, branch string) (*store.CodeRepo, string, error) {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".git")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:] // owner/name: pages say just the name
	}
	if !codeRepoNameRe.MatchString(name) {
		return nil, "", invalid("give the repository's name, as pages will write it in covers: letters, digits, dots, dashes and underscores, for example billing-api")
	}
	branch = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(branch), "refs/heads/"))
	if branch == "" {
		branch = "main"
	}
	raw := make([]byte, 24)
	rand.Read(raw)
	secret := base64.RawURLEncoding.EncodeToString(raw)
	repo, err := c.Store.CreateCodeRepo(ctx, ws.ID, name, branch, secret)
	if errors.Is(err, store.ErrNameTaken) {
		return nil, "", invalid("this workspace already has a code repository called %s", name)
	}
	return repo, secret, err
}

// linkedDoc is a page linked to code or services, with its entries parsed.
type linkedDoc struct {
	store.CoveringDoc
	code     []markdown.Cover // what it covers, and the code of what it provides
	provides []markdown.Provide
}

// codeOf: a provided interface's own code, or else everything the page covers.
func (d *linkedDoc) codeOf(p markdown.Provide) []markdown.Cover {
	if len(p.Code) > 0 {
		return p.Code
	}
	return markdown.ParseCovers(d.Covers)
}

// services names the repositories a page covers code in, standing for its service.
func (d *linkedDoc) services() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, c := range d.code {
		if c.Repo != "" && !seen[strings.ToLower(c.Repo)] {
			seen[strings.ToLower(c.Repo)] = true
			out = append(out, c.Repo)
		}
	}
	return out
}

func (c *Core) linkedDocs(ctx context.Context, ws *store.Workspace) ([]*linkedDoc, error) {
	docs, err := c.Store.CoveringDocs(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*linkedDoc, 0, len(docs))
	for _, d := range docs {
		if hidden(d.Path) {
			continue
		}
		ld := &linkedDoc{CoveringDoc: d, code: markdown.ParseCovers(d.Covers), provides: markdown.ParseProvides(d.Provides)}
		for _, p := range ld.provides {
			ld.code = append(ld.code, p.Code...)
		}
		out = append(out, ld)
	}
	return out, nil
}

// CodeCommit is one commit of a push to a code repository.
type CodeCommit struct {
	ID      string    `json:"id"`
	URL     string    `json:"url"`
	Author  string    `json:"author"`
	Message string    `json:"message"`
	At      time.Time `json:"timestamp"`
	Paths   []string  `json:"paths"` // the files it added, changed or removed
}

// CodePushResult is what a push did.
type CodePushResult struct {
	Ignored string   `json:"ignored,omitempty"` // why nothing was looked at
	Flagged []string `json:"flagged"`           // pages now marked as possibly out of date
}

// CodePushed marks the pages that cover code a push changed. A page whose
// text changed after a commit was made is not marked for that commit: it was
// probably updated with the change, for example by the agent that made it.
func (c *Core) CodePushed(ctx context.Context, ws *store.Workspace, repo *store.CodeRepo, branch string, commits []CodeCommit) (*CodePushResult, error) {
	out := &CodePushResult{Flagged: []string{}}
	branch = strings.TrimPrefix(branch, "refs/heads/")
	if repo.Branch != "*" && branch != "" && branch != repo.Branch {
		out.Ignored = "the push was to " + branch + "; only " + repo.Branch + " is followed"
		return out, nil
	}
	if len(commits) > 0 {
		c.Store.CodeRepoPushed(ctx, repo.ID, commits[len(commits)-1].ID)
	}
	docs, err := c.linkedDocs(ctx, ws)
	if err != nil {
		return nil, err
	}
	flagged := map[string]bool{}
	for _, commit := range commits {
		if commit.At.IsZero() {
			commit.At = time.Now()
		}
		hits := map[string][]string{}
		for _, d := range docs {
			if d.TextChangedAt.After(commit.At) {
				continue
			}
			for _, file := range commit.Paths {
				for _, cv := range d.code {
					if cv.Match(repo.Name, file) {
						hits[d.Path] = append(hits[d.Path], file)
						break
					}
				}
			}
		}
		if len(hits) == 0 {
			continue
		}
		change := store.CodeChange{Repo: repo.Name, Commit: commit.ID, URL: commit.URL, Author: commit.Author, Message: firstLine(commit.Message), CommittedAt: commit.At}
		if err := c.Store.RecordCodeChange(ctx, ws.ID, change, hits); err != nil {
			return nil, err
		}
		for p := range hits {
			flagged[p] = true
		}
	}
	for p := range flagged {
		out.Flagged = append(out.Flagged, p)
	}
	sort.Strings(out.Flagged)
	if len(out.Flagged) > 0 {
		c.emit(Event{WorkspaceID: ws.ID, Type: "code", Paths: out.Flagged, Via: repo.Name})
	}
	return out, nil
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "…"
	}
	return strings.TrimSpace(s)
}

// ConfirmCode records that a page still matches the code it covers.
func (c *Core) ConfirmCode(ctx context.Context, ws *store.Workspace, actor Actor, p string) error {
	p, err := CleanPath(p)
	if err != nil {
		return err
	}
	cleared, err := c.Store.ClearCodeChanges(ctx, ws.ID, p)
	if err != nil || !cleared {
		return err
	}
	e := Event{WorkspaceID: ws.ID, Type: "code", Paths: []string{p}, Via: actor.Via}
	if actor.User != nil {
		e.Actor, e.ActorID = actor.User.Name, actor.User.ID
	}
	c.emit(e)
	return nil
}

// DocForPaths is a page that covers some of the files asked about.
type DocForPaths struct {
	Path         string `json:"path"`
	Title        string `json:"title"`
	Summary      string `json:"summary,omitempty"`
	SummaryStale bool   `json:"summary_stale,omitempty"`
	// Covers are the page's entries that matched; Files the files asked about that they match.
	Covers []string `json:"covers"`
	Files  []string `json:"files"`
	// CodeChanges are changes to the code the page covers made since the page was last updated.
	CodeChanges []store.CodeChange `json:"code_changes,omitempty"`
}

// DocRef points at a page, with what a reader needs to decide whether to open it.
type DocRef struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Summary string `json:"summary,omitempty"`
	// Services are the code repositories the page covers code in: its service, usually.
	Services []string `json:"services,omitempty"`
}

// AffectedInterface is an interface whose code the files implement, with
// the pages that depend on it.
type AffectedInterface struct {
	Name       string   `json:"name"`
	Files      []string `json:"files"`       // the files asked about that implement it
	ProvidedBy []DocRef `json:"provided_by"` // the pages that say they provide it
	ConsumedBy []DocRef `json:"consumed_by"` // the pages that depend on it: other services, QA plans, decisions
}

// DocsForPathsResult answers which pages describe some files of a repository,
// and which pages depend on the interfaces those files implement.
type DocsForPathsResult struct {
	Repositories []string            `json:"repositories"` // the code repositories this workspace knows, by name
	Documents    []DocForPaths       `json:"documents"`
	Interfaces   []AffectedInterface `json:"interfaces,omitempty"`
	Uncovered    []string            `json:"uncovered,omitempty"` // files no page covers
}

func refOf(d *linkedDoc) DocRef {
	return DocRef{Path: d.Path, Title: d.Title, Summary: d.Summary, Services: d.services()}
}

// DocsForPaths finds the pages that cover any of the files, and the pages
// that consume what those files implement. repo may be empty, to match
// entries of every repository.
func (c *Core) DocsForPaths(ctx context.Context, ws *store.Workspace, repo string, files []string) (*DocsForPathsResult, error) {
	clean := []string{}
	for _, f := range files {
		if f = strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(f), "./"), "/"); f != "" {
			clean = append(clean, f)
		}
	}
	if len(clean) == 0 {
		return nil, invalid("give the paths of the files, relative to the repository's root, for example services/billing/invoice.go")
	}
	if len(clean) > 3000 {
		return nil, invalid("ask about at most 3000 files at a time")
	}
	repos, err := c.Store.ListCodeRepos(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	out := &DocsForPathsResult{Repositories: []string{}, Documents: []DocForPaths{}}
	for _, r := range repos {
		out.Repositories = append(out.Repositories, r.Name)
	}
	docs, err := c.linkedDocs(ctx, ws)
	if err != nil {
		return nil, err
	}
	covered := map[string]bool{}
	matching := func(covers []markdown.Cover) []string {
		var hit []string
		for _, f := range clean {
			for _, cv := range covers {
				if cv.Match(repo, f) {
					hit = append(hit, f)
					break
				}
			}
		}
		return hit
	}

	// The pages that cover the files.
	for _, d := range docs {
		hit := DocForPaths{Path: d.Path, Title: d.Title, Summary: d.Summary, SummaryStale: d.SummaryStale, Covers: []string{}, Files: []string{}}
		matched := map[string]bool{}
		for _, cv := range d.code {
			used := false
			for _, f := range clean {
				if cv.Match(repo, f) {
					used = true
					covered[f] = true
					if !matched[f] {
						matched[f] = true
						hit.Files = append(hit.Files, f)
					}
				}
			}
			if used && !contains(hit.Covers, cv.String()) {
				hit.Covers = append(hit.Covers, cv.String())
			}
		}
		if len(hit.Files) == 0 {
			continue
		}
		if hit.CodeChanges, err = c.Store.CodeChangesOf(ctx, ws.ID, d.Path); err != nil {
			return nil, err
		}
		if len(hit.CodeChanges) == 0 {
			hit.CodeChanges = nil
		}
		out.Documents = append(out.Documents, hit)
	}
	sort.SliceStable(out.Documents, func(i, j int) bool { return len(out.Documents[i].Files) > len(out.Documents[j].Files) })

	// The interfaces those files implement, and who depends on them.
	byName := map[string]*AffectedInterface{}
	var order []string
	for _, d := range docs {
		for _, p := range d.provides {
			hit := matching(d.codeOf(p))
			if len(hit) == 0 {
				continue
			}
			key := strings.ToLower(p.Name)
			a := byName[key]
			if a == nil {
				a = &AffectedInterface{Name: p.Name, Files: []string{}, ProvidedBy: []DocRef{}, ConsumedBy: []DocRef{}}
				byName[key] = a
				order = append(order, key)
			}
			for _, f := range hit {
				if !contains(a.Files, f) {
					a.Files = append(a.Files, f)
				}
			}
			a.ProvidedBy = append(a.ProvidedBy, refOf(d))
		}
	}
	for _, key := range order {
		a := byName[key]
		for _, d := range docs {
			for _, name := range d.Consumes {
				if markdown.SameContract(name, a.Name) {
					a.ConsumedBy = append(a.ConsumedBy, refOf(d))
					break
				}
			}
		}
		out.Interfaces = append(out.Interfaces, *a)
	}
	// Interfaces someone depends on first.
	sort.SliceStable(out.Interfaces, func(i, j int) bool { return len(out.Interfaces[i].ConsumedBy) > len(out.Interfaces[j].ConsumedBy) })

	for _, f := range clean {
		if !covered[f] {
			out.Uncovered = append(out.Uncovered, f)
		}
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// InterfaceLink is an interface a page provides or consumes, with the pages
// on the other side: who consumes what it provides, who provides what it consumes.
type InterfaceLink struct {
	Name  string   `json:"name"`
	Code  []string `json:"code,omitempty"` // for one it provides: the code that implements it
	Pages []DocRef `json:"pages"`
}

// interfacesOf links a page's provides and consumes to the pages on the other side.
func (c *Core) interfacesOf(ctx context.Context, ws *store.Workspace, p string, provides, consumes []string) (prov, cons []InterfaceLink) {
	if len(provides) == 0 && len(consumes) == 0 {
		return nil, nil
	}
	docs, err := c.linkedDocs(ctx, ws)
	if err != nil {
		slog.Error("reading linked pages failed", "workspace", ws.Slug, "error", err)
		return nil, nil
	}
	for _, pr := range markdown.ParseProvides(provides) {
		link := InterfaceLink{Name: pr.Name, Pages: []DocRef{}}
		for _, cv := range pr.Code {
			link.Code = append(link.Code, cv.String())
		}
		for _, d := range docs {
			if d.Path == p {
				continue
			}
			for _, name := range d.Consumes {
				if markdown.SameContract(name, pr.Name) {
					link.Pages = append(link.Pages, refOf(d))
					break
				}
			}
		}
		prov = append(prov, link)
	}
	for _, name := range consumes {
		link := InterfaceLink{Name: name, Pages: []DocRef{}}
		for _, d := range docs {
			if d.Path == p {
				continue
			}
			for _, pr := range d.provides {
				if markdown.SameContract(pr.Name, name) {
					link.Pages = append(link.Pages, refOf(d))
					break
				}
			}
		}
		cons = append(cons, link)
	}
	return prov, cons
}

// CodeLinks are a page's links to code and to services, as its front matter has them.
type CodeLinks struct {
	Covers   []string `json:"covers"`
	Provides []string `json:"provides"`
	Consumes []string `json:"consumes"`
}

// SetCodeLinks writes a page's covers, provides and consumes into its front
// matter, for a person in the browser. base is the version they read.
func (c *Core) SetCodeLinks(ctx context.Context, ws *store.Workspace, actor Actor, p string, links CodeLinks, base string) (*SummaryResult, error) {
	f, err := c.File(ctx, ws, "", p)
	if err != nil {
		return nil, err
	}
	if f.Kind != "markdown" || f.Content == nil {
		return nil, invalid("only Markdown pages can be linked to code")
	}
	if f.Google != nil {
		return nil, invalid("%s is a copy of a Google Doc and is replaced whenever the doc changes, so it cannot be linked to code here", f.Path)
	}
	covers, err := markdown.CleanCovers(links.Covers)
	if err != nil {
		return nil, invalid("covers: %s", err.Error())
	}
	provides, err := markdown.CleanProvides(links.Provides)
	if err != nil {
		return nil, invalid("provides: %s", err.Error())
	}
	consumes, err := markdown.CleanConsumes(links.Consumes)
	if err != nil {
		return nil, invalid("consumes: %s", err.Error())
	}
	src := markdown.SetList([]byte(*f.Content), "covers", covers)
	src = markdown.SetList(src, "provides", provides)
	src = markdown.SetList(src, "consumes", consumes)
	content := string(src)
	if content == *f.Content {
		return &SummaryResult{Commit: f.Commit}, nil
	}
	message := "Link " + f.Path + " to code and services"
	if len(covers)+len(provides)+len(consumes) == 0 {
		message = "Unlink " + f.Path + " from code and services"
	}
	return c.saveFrontMatter(ctx, ws, actor, f, base, content, message, "Only the page's links to code and services change.")
}

// saveFrontMatter saves a change to a page's front matter, or proposes it
// where the folder is reviewed.
func (c *Core) saveFrontMatter(ctx context.Context, ws *store.Workspace, actor Actor, f *File, base, content, message, description string) (*SummaryResult, error) {
	return c.saveChanges(ctx, ws, actor, base, f.Commit, []Change{{Path: f.Path, Content: &content}}, message, description)
}

// codeChangesOf lists a page's unanswered code changes, for its current version.
func (c *Core) codeChangesOf(ctx context.Context, ws *store.Workspace, p string) []store.CodeChange {
	changes, err := c.Store.CodeChangesOf(ctx, ws.ID, p)
	if err != nil {
		slog.Error("reading code changes failed", "workspace", ws.Slug, "path", p, "error", err)
		return nil
	}
	if len(changes) == 0 {
		return nil
	}
	return changes
}
