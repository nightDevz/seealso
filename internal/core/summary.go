package core

import (
	"context"
	"log/slog"
	"strings"

	"see-also/internal/markdown"
	"see-also/internal/store"
)

// Summaries let agents find their way around a workspace without reading
// every document: each Markdown document can carry a `summary:` in its front
// matter (internal/markdown/summary.go), the index keeps them, and the
// overview lists them. Agents must give one when they change a document.

// Overview is what an agent reads first: every document, with its summary.
type Overview struct {
	Workspace string                `json:"workspace"`
	Name      string                `json:"name"`
	Commit    string                `json:"commit"`
	Documents []store.OverviewEntry `json:"documents"`
	Total     int                   `json:"total"`
	// Missing counts the Markdown documents without a summary; Stale those
	// whose text changed since their summary was written.
	Missing int `json:"missing_summaries"`
	Stale   int `json:"stale_summaries"`
	// CodeChanged counts the documents whose code changed after they were last updated.
	CodeChanged int `json:"code_changed,omitempty"`
}

const overviewLimit = 1000

// Overview lists the documents under a folder (or the whole workspace) with
// their titles, summaries and lengths. Images and other files that are not
// text are left out.
func (c *Core) Overview(ctx context.Context, ws *store.Workspace, folder string, limit int) (*Overview, error) {
	folder = strings.Trim(folder, "/")
	if limit <= 0 || limit > overviewLimit {
		limit = overviewLimit
	}
	head, err := c.Head(ws)
	if err != nil {
		return nil, err
	}
	all, total, err := c.Store.Overview(ctx, ws.ID, folder, limit*4) // files that are not documents are dropped below
	if err != nil {
		return nil, err
	}
	out := &Overview{Workspace: ws.Slug, Name: ws.Name, Commit: head, Documents: []store.OverviewEntry{}}
	for _, e := range all {
		kind := KindByExt(e.Path)
		if (kind != "markdown" && kind != "text" && kind != "office" && kind != "pdf") || hidden(e.Path) {
			total--
			continue
		}
		if kind == "markdown" {
			if e.Summary == "" {
				out.Missing++
			} else if e.SummaryStale {
				out.Stale++
			}
		}
		if e.CodeChanged {
			out.CodeChanged++
		}
		if len(out.Documents) < limit {
			out.Documents = append(out.Documents, e)
		}
	}
	out.Total = max(total, len(out.Documents))
	return out, nil
}

// hidden: a file or folder whose name starts with a dot, like .gitkeep or .seealso/reviewers.
func hidden(p string) bool {
	return strings.HasPrefix(p, ".") || strings.Contains(p, "/.")
}

// Section returns one heading's part of a Markdown document.
func (c *Core) Section(ctx context.Context, ws *store.Workspace, ref, p, heading string) (section, commit string, err error) {
	f, err := c.File(ctx, ws, ref, p)
	if err != nil {
		return "", "", err
	}
	if f.Kind != "markdown" || f.Content == nil {
		return "", "", invalid("%s is not a Markdown document; read it whole", f.Path)
	}
	sec, _, ok := markdown.Section([]byte(*f.Content), heading)
	if !ok {
		names := make([]string, 0, len(f.Headings))
		for _, h := range f.Headings {
			names = append(names, strings.Repeat("#", h.Level)+" "+h.Text)
		}
		return "", "", invalid("%s has no heading %q. Its headings are: %s", f.Path, heading, strings.Join(names, "; "))
	}
	return sec, f.Commit, nil
}

// CheckSummary validates a summary an agent gives.
func CheckSummary(summary string) (string, error) {
	summary = markdown.CleanSummary(summary)
	switch {
	case summary == "":
		return "", invalid("give a summary: two to four sentences on what the document covers, so that others can tell whether to read it")
	case len([]rune(summary)) > markdown.MaxSummary:
		return "", invalid("the summary is %d characters; keep it under %d (two to four sentences)", len([]rune(summary)), markdown.MaxSummary)
	}
	return summary, nil
}

// ConfirmSummary marks the summary of p as describing its current text.
func (c *Core) ConfirmSummary(ctx context.Context, ws *store.Workspace, p string) {
	if err := c.Store.ConfirmSummary(ctx, ws.ID, p); err != nil {
		slog.Error("confirming a summary failed", "workspace", ws.Slug, "path", p, "error", err)
	}
}

// SummaryResult is what setting a summary did: a new version, a proposal
// where the folder is reviewed, or nothing to save because the summary was
// already this, which then counts as confirming it.
type SummaryResult struct {
	Commit    string          `json:"commit,omitempty"`
	Proposal  *ProposalDetail `json:"proposal,omitempty"`
	Confirmed bool            `json:"confirmed,omitempty"`
}

// SetSummary writes a page's summary into its front matter, for a person in
// the browser. base is the version they read; an empty summary removes it.
func (c *Core) SetSummary(ctx context.Context, ws *store.Workspace, actor Actor, p, summary, base string) (*SummaryResult, error) {
	f, err := c.File(ctx, ws, "", p)
	if err != nil {
		return nil, err
	}
	if f.Kind != "markdown" || f.Content == nil {
		return nil, invalid("only Markdown pages have a summary")
	}
	if f.Google != nil {
		return nil, invalid("%s is a copy of a Google Doc and is replaced whenever the doc changes, so it cannot keep a summary", f.Path)
	}
	summary = markdown.CleanSummary(summary)
	if len([]rune(summary)) > markdown.MaxSummary {
		return nil, invalid("the summary is %d characters; keep it under %d", len([]rune(summary)), markdown.MaxSummary)
	}
	content := string(markdown.SetSummary([]byte(*f.Content), summary))
	if content == *f.Content {
		c.ConfirmSummary(ctx, ws, f.Path)
		return &SummaryResult{Commit: f.Commit, Confirmed: summary != ""}, nil
	}
	message := "Update the summary of " + f.Path
	if summary == "" {
		message = "Remove the summary of " + f.Path
	}
	return c.saveFrontMatter(ctx, ws, actor, f, base, content, message, "Only the summary changes.")
}
