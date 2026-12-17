// Package mcpserver lets AI agents read, search and change documentation
// over the Model Context Protocol. Agents sign in with an API token; what
// they may do follows from the token's scope and its owner's role.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"path"
	"runtime/debug"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"see-also/internal/core"
	"see-also/internal/gitstore"
	"see-also/internal/markdown"
	"see-also/internal/store"
)

type identityKey struct{}

type identity struct {
	user  *store.User
	token *store.APIToken
}

// Handler serves MCP over HTTP at whatever path it is mounted on. hosts are
// the names the server is reached by besides localhost, such as the host of
// its public URL behind a proxy like Tailscale.
func Handler(c *core.Core, hosts ...string) http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		id, _ := r.Context().Value(identityKey{}).(*identity)
		if id == nil {
			return nil
		}
		return build(&session{core: c, identity: id})
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true,
		// The SDK refuses any non-localhost Host on a loopback listener, which
		// also refuses a proxy on the same machine; hostAllowed does that check
		// with the server's own names allowed.
		DisableLocalhostProtection: true})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r, hosts) {
			http.Error(w, fmt.Sprintf("Forbidden: invalid Host header %q", r.Host), http.StatusForbidden)
			return
		}
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="SeeAlso"`)
			http.Error(w, "send an API token as a Bearer token", http.StatusUnauthorized)
			return
		}
		user, token, err := c.Store.UserByToken(r.Context(), secret)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="SeeAlso", error="invalid_token"`)
			http.Error(w, "unknown API token", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, &identity{user, token})))
	})
}

// hostAllowed guards against DNS rebinding: a request that reached a
// loopback address must be addressed to localhost or one of hosts.
func hostAllowed(r *http.Request, hosts []string) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || local == nil || !isLoopback(local.String()) || isLoopback(r.Host) {
		return true
	}
	name := hostname(r.Host)
	for _, h := range hosts {
		if h != "" && strings.EqualFold(hostname(h), name) {
			return true
		}
	}
	return false
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

func isLoopback(hostport string) bool {
	h := hostname(hostport)
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

type session struct {
	core *core.Core
	*identity
}

var rank = map[string]int{"viewer": 1, "editor": 2, "admin": 3}

// workspace finds a workspace the token's owner may read.
func (s *session) workspace(ctx context.Context, slug string) (*store.Workspace, string, error) {
	ws, err := s.core.Store.WorkspaceBySlug(ctx, slug)
	if err != nil {
		return nil, "", fmt.Errorf("no workspace %q; call list_workspaces to see the ones you can use", slug)
	}
	role, err := s.core.Store.Role(ctx, s.user, ws)
	if err != nil || rank[role] == 0 {
		return nil, "", fmt.Errorf("no workspace %q; call list_workspaces to see the ones you can use", slug)
	}
	return ws, role, nil
}

// target decides where a write goes: into a proposal, or straight into the
// workspace if the token allows that. It returns the branch to write to.
func (s *session) target(ctx context.Context, slug, proposal string) (*store.Workspace, string, error) {
	ws, role, err := s.workspace(ctx, slug)
	if err != nil {
		return nil, "", err
	}
	if s.token.Scope == "read" {
		return nil, "", errors.New("this token is read-only; ask for one with the scope \"propose\" or \"write\"")
	}
	if rank[role] < rank["editor"] {
		return nil, "", fmt.Errorf("the token's owner is a %s in this workspace and may not change it", role)
	}
	if proposal != "" {
		branch, err := s.core.OpenProposalBranch(ctx, ws, s.user, proposal)
		return ws, branch, plain(err)
	}
	if s.token.Scope != "write" {
		return nil, "", errors.New("this token cannot change the workspace directly: call create_proposal first, then pass its number as \"proposal\" so a person can review the change")
	}
	return ws, "", nil
}

func (s *session) actor() core.Actor { return core.Actor{User: s.user, Via: "mcp"} }

// label marks a commit message as coming from an agent.
func (s *session) label(message, fallback string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		message = fallback
	}
	return message + "\n\nVia: MCP agent (token \"" + s.token.Name + "\")"
}

// plain turns internal errors into messages an agent can act on.
func plain(err error) error {
	if err == nil {
		return nil
	}
	var conflict *core.ConflictError
	if errors.As(err, &conflict) {
		return fmt.Errorf("conflict: %s changed in the workspace since the version you based this on. Read the current version again and redo the change on top of it", strings.Join(conflict.Paths, ", "))
	}
	return errors.New(strings.TrimPrefix(err.Error(), core.ErrInvalid.Error()+": "))
}

func readOnly(title string) *mcp.ToolAnnotations {
	closed := false
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, OpenWorldHint: &closed}
}

func writes(title string, destructive bool) *mcp.ToolAnnotations {
	closed := false
	return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destructive, OpenWorldHint: &closed}
}

// ---- tool inputs and outputs --------------------------------------------------------

type wsIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address, as returned by list_workspaces"`
}

type workspaceOut struct {
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	CanWrite  string `json:"can_write" jsonschema:"no, proposals_only or directly"`
}

type treeIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"only list files inside this folder"`
	Ref       string `json:"ref,omitempty" jsonschema:"a commit id or proposal branch to list instead of the current version"`
}

type treeOut struct {
	Commit string           `json:"commit"`
	Files  []core.TreeEntry `json:"files"`
}

type searchIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Query     string `json:"query" jsonschema:"words to look for; quote a phrase to match it exactly"`
	Path      string `json:"path,omitempty" jsonschema:"only search inside this folder"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum number of results, 20 by default"`
}

type readIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the file, for example guides/setup.md"`
	Ref       string `json:"ref,omitempty" jsonschema:"a commit id or proposal branch to read instead of the current version"`
}

type readOut struct {
	Path    string `json:"path"`
	Commit  string `json:"commit" jsonschema:"the version this content is from; pass it as base_commit when writing the file back"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Summary string `json:"summary,omitempty"`
	// SummaryStale: the text changed after the summary was written.
	SummaryStale bool                 `json:"summary_stale,omitempty" jsonschema:"true when the text changed after the summary was written; then give a new summary when you next write the document, or call update_summary"`
	Covers       []string             `json:"covers,omitempty" jsonschema:"the code this document describes, from its front matter, as repository:path entries"`
	CodeChanges  []store.CodeChange   `json:"code_changes,omitempty" jsonschema:"commits to the covered code made after the document was last updated: check the document against them, then update it or call mark_doc_current"`
	Provides     []core.InterfaceLink `json:"provides,omitempty" jsonschema:"the interfaces (APIs, events) this document's service provides, with the pages that consume each"`
	Consumes     []core.InterfaceLink `json:"consumes,omitempty" jsonschema:"the interfaces it depends on, with the pages that provide each"`
	Content      string               `json:"content"`
}

type historyIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"file or folder to get the history of; empty for the whole workspace"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum number of versions, 30 by default"`
}

type diffIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the file"`
	From      string `json:"from,omitempty" jsonschema:"older commit id; empty means the version just before 'to'"`
	To        string `json:"to,omitempty" jsonschema:"newer commit id or proposal branch; empty means the current version"`
}

type linksIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"only check files inside this folder"`
}

type proposalIn struct {
	Workspace   string `json:"workspace" jsonschema:"the workspace address"`
	Title       string `json:"title" jsonschema:"one line saying what the change is"`
	Description string `json:"description,omitempty" jsonschema:"why the change is needed and what a reviewer should check"`
}

type writeIn struct {
	Workspace  string `json:"workspace" jsonschema:"the workspace address"`
	Path       string `json:"path" jsonschema:"path of the file to create or replace"`
	Content    string `json:"content" jsonschema:"the complete new content of the file"`
	Summary    string `json:"summary" jsonschema:"two to four sentences on what the document covers and the key facts or decisions in it, written so another agent can tell from it alone whether to read the document. Required for Markdown documents, ignored for other files. When editing, pass the existing summary if it still fits, or an updated one. It is stored in the document's front matter for you"`
	BaseCommit string `json:"base_commit,omitempty" jsonschema:"the commit returned by read_document; required when replacing an existing file"`
	Message    string `json:"message,omitempty" jsonschema:"one line describing the change"`
	Proposal   string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly, which only tokens with the scope 'write' may do"`
}

type edit struct {
	OldText string `json:"old_text" jsonschema:"text to find; must occur exactly once in the file"`
	NewText string `json:"new_text" jsonschema:"text to put in its place"`
}

type editIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the file to change"`
	Edits     []edit `json:"edits" jsonschema:"replacements, applied in order"`
	Summary   string `json:"summary" jsonschema:"two to four sentences on what the document covers and the key facts or decisions in it, written so another agent can tell from it alone whether to read the document. Required for Markdown documents, ignored for other files. When editing, pass the existing summary if it still fits, or an updated one"`
	Message   string `json:"message,omitempty" jsonschema:"one line describing the change"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly"`
}

type moveIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	From      string `json:"from" jsonschema:"current path of the file or folder"`
	To        string `json:"to" jsonschema:"new path"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly"`
}

type deleteIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"file or folder to delete"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly"`
}

type validateIn struct {
	Workspace string  `json:"workspace" jsonschema:"the workspace address"`
	Path      string  `json:"path" jsonschema:"the document's path; links are resolved from here"`
	Content   *string `json:"content,omitempty" jsonschema:"text to check instead of the saved document"`
}

type uploadIn struct {
	Workspace     string `json:"workspace" jsonschema:"the workspace address"`
	Path          string `json:"path" jsonschema:"where to store the file, for example guides/img/flow.png"`
	ContentBase64 string `json:"content_base64" jsonschema:"the file's bytes, base64-encoded"`
	Proposal      string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly"`
}

type savedOut struct {
	Commit   string   `json:"commit"`
	Location string   `json:"location" jsonschema:"where the change went: the workspace, or a proposal waiting for review"`
	Warnings []string `json:"warnings,omitempty" jsonschema:"mistakes or missing details in the saved text, such as a decision tree's options leading nowhere or changes without ratings: fix them with edit_document"`
	direct   bool     // saved in the workspace itself, not in a proposal
}

type overviewIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"only list documents inside this folder"`
	Limit     int    `json:"limit,omitempty" jsonschema:"maximum number of documents, 1000 by default"`
}

type sectionIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the Markdown document"`
	Heading   string `json:"heading" jsonschema:"the heading's text, or its id from get_outline; returns the heading and everything under it up to the next heading of the same or a higher level"`
	Ref       string `json:"ref,omitempty" jsonschema:"a commit id or proposal branch to read instead of the current version"`
}

type docsForPathsIn struct {
	Workspace string   `json:"workspace" jsonschema:"the workspace address"`
	Paths     []string `json:"paths" jsonschema:"the files you will change or need to understand, relative to the code repository's root, for example services/billing/invoice.go"`
	Repo      string   `json:"repo,omitempty" jsonschema:"the code repository's name, for example billing-api (owner/name works too); omit to match pages that cover these paths in any repository"`
}

type markCurrentIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the document you checked"`
}

type summaryIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path" jsonschema:"path of the Markdown document"`
	Summary   string `json:"summary" jsonschema:"two to four sentences on what the document covers and the key facts or decisions in it, written so another agent can tell from it alone whether to read the document. Read the document first"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"number of the proposal to write to; omit to write directly"`
}

func (s *session) saved(commit, proposal string) savedOut {
	if proposal == "" {
		return savedOut{Commit: commit, Location: "saved in the workspace", direct: true}
	}
	return savedOut{Commit: commit, Location: "added to proposal #" + strings.TrimPrefix(proposal, "#") + ", waiting for a person to review and merge it"}
}

// write makes a change with do. A direct change to a folder that needs
// review goes into a new proposal instead, which a reviewer approves: an
// agent cannot skip review any more than a person can.
func (s *session) write(ctx context.Context, ws *store.Workspace, branch, proposal, title string, do func(branch string) (string, error)) (savedOut, error) {
	commit, err := do(branch)
	var needsReview *core.ReviewError
	if errors.As(err, &needsReview) && branch == "" {
		p, perr := s.core.CreateProposal(ctx, ws, s.actor(), title, "Opened by an agent: the change touches a folder that needs review.")
		if perr != nil {
			return savedOut{}, plain(perr)
		}
		if commit, err = do(p.Branch); err != nil {
			s.core.DiscardProposal(ctx, ws, s.actor(), p.ID)
			return savedOut{}, plain(err)
		}
		return savedOut{Commit: commit, Location: fmt.Sprintf("this needs review (%s), so it was put in a new proposal #%d, waiting for a reviewer; pass proposal %d to further writes that belong with it",
			needsReview.Unmet[0].Describe(), p.Number, p.Number)}, nil
	}
	if err != nil {
		return savedOut{}, plain(err)
	}
	return s.saved(commit, proposal), nil
}

// withSummary puts the agent's summary into a Markdown document's front
// matter. Other files carry no summary.
func withSummary(p, content, summary string) (string, error) {
	if !markdown.IsMarkdown(p) {
		return content, nil
	}
	summary, err := core.CheckSummary(summary)
	if err != nil {
		return "", plain(err)
	}
	return string(markdown.SetSummary([]byte(content), summary)), nil
}

// confirm records, after a direct save, that the document's summary was given
// with its current text: a summary repeated unchanged is fresh again.
func (s *session) confirm(ctx context.Context, ws *store.Workspace, p string, out savedOut, err error) {
	if err == nil && out.direct && markdown.IsMarkdown(p) {
		s.core.ConfirmSummary(ctx, ws, p)
	}
}

// recoverPanics turns a panic in a tool into an error for that call. The MCP
// library runs each request in its own goroutine, out of reach of net/http's
// recovery, so without this one bad document would stop the whole server.
func recoverPanics(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
		defer func() {
			if p := recover(); p != nil {
				slog.Error("MCP request failed with a panic", "method", method, "panic", p, "stack", string(debug.Stack()))
				res, err = nil, fmt.Errorf("the server failed while handling %s; the error is in its log", method)
			}
		}()
		return next(ctx, method, req)
	}
}

// ---- the tools ---------------------------------------------------------------------

func build(s *session) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "seealso", Title: "SeeAlso documentation", Version: "0.1.0"}, &mcp.ServerOptions{
		Instructions: "SeeAlso holds a team's documentation as versioned files. Pages and Scratchpad notes are Markdown and may hold special fenced blocks: decision trees (```decision-tree), artifacts (```artifact-react, ```artifact-html) and pinned designs (```figma-pin). " +
			"Before writing one, call block_formats for its exact format and, for decision trees, the guide to writing a good one (changes and bugs rated by difficulty and impact). Start with list_workspaces, then get_overview: it lists every document with a short summary, " +
			"so you can choose what to read without opening everything. Use search for specific terms, get_outline to see a long document's headings, read_section to read one part, and read_document for the whole text. " +
			"A summary marked summary_stale may no longer match its document: read the document itself before relying on it. " +
			"To change something, prefer edit_document for small changes. Every write of a Markdown document needs a summary of the document as it will be after your change: two to four sentences another agent could choose by. " +
			"Unless list_workspaces says you can write directly, call create_proposal once and pass its number to every write, so a person can review the change. " +
			"When you work on code, call docs_for_paths with the files you are about to change, before changing them: it returns the documents that describe that code. Read them first, and after your change update the ones it made wrong, in the same piece of work. " +
			"A document lists the code it describes in its front matter, as `covers:` entries of the form repository:path (a file, a folder ending in /, or a pattern with * and **); add or extend that list when you write a document about code. " +
			"A document about a service also lists, in its front matter, the interfaces the service offers (`provides:`, each a name such as event:invoice.created or api:billing/invoices, optionally followed by the repository:path of the code that implements it) and the ones it depends on (`consumes:`, names only). " +
			"docs_for_paths reports which of those interfaces your change touches and which pages consume them: those services, tests or decisions may break, so check them before you change an interface, and say so in your change. " +
			"Many documents describe no code at all (product decisions, QA plans, how the team works): they need none of these keys, though they may list in `consumes:` an interface they depend on. " +
			"A document with code_changes was written before its code last changed: check it against those commits, then update it, or call mark_doc_current if it still holds. " +
			"A ```figma-pin block in a document is a pinned design: the version of a Figma design agreed for that work (title, version, link, frames with pictures stored next to the page, out_of_scope, notes). " +
			"Build what its frames' pictures show, look at the pictures with read_image (their paths are relative to the document's folder), and do not build anything listed in out_of_scope, even if the design in Figma now shows it. People change pins in the app; leave the blocks as they are. " +
			"When you document a decision with alternatives, write a decision tree. People may paste you a \"Decision path\" copied from one: it names the page or Scratchpad note it came from; read that for the whole tree. " +
			"The Scratchpad holds notes still being planned, outside the pages and their reviews: list_scratch_notes, read_scratch_note, create_scratch_note and edit_scratch_note work on it. " +
			"Artifacts are prototypes people run in a sandbox in the app: a .html file, a .jsx or .tsx file with one React component, or an artifact block in a page or note (block_formats has the details).",
	})
	server.AddReceivingMiddleware(recoverPanics)
	addScratchTools(server, s)
	addFormatTool(server)
	ctxUser := s

	mcp.AddTool(server, &mcp.Tool{Name: "list_workspaces", Description: "List the documentation workspaces this token can use, and whether it may change them.", Annotations: readOnly("List workspaces")},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, struct {
			Workspaces []workspaceOut `json:"workspaces"`
		}, error) {
			out := struct {
				Workspaces []workspaceOut `json:"workspaces"`
			}{Workspaces: []workspaceOut{}}
			all, err := ctxUser.core.Store.ListWorkspaces(ctx)
			if err != nil {
				return nil, out, err
			}
			for i := range all {
				role, _ := ctxUser.core.Store.Role(ctx, ctxUser.user, &all[i])
				if rank[role] == 0 {
					continue
				}
				can := "no"
				if rank[role] >= rank["editor"] && ctxUser.token.Scope == "propose" {
					can = "proposals_only"
				} else if rank[role] >= rank["editor"] && ctxUser.token.Scope == "write" {
					can = "directly"
				}
				out.Workspaces = append(out.Workspaces, workspaceOut{Workspace: all[i].Slug, Name: all[i].Name, Role: role, CanWrite: can})
			}
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "get_overview", Description: "Start here. Lists the documents of a workspace (or of one folder) with their titles, summaries and lengths in words, so you can decide which to read without opening them. " +
		"A document whose summary is marked summary_stale changed after its summary was written: read it before relying on the summary. Documents without a summary have none yet.", Annotations: readOnly("Overview of the documents")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in overviewIn) (*mcp.CallToolResult, *core.Overview, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, nil, err
			}
			out, err := s.core.Overview(ctx, ws, in.Path, in.Limit)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "read_section", Description: "Read one part of a Markdown document: a heading and everything under it. Cheaper than read_document for a long document when you know which part you need; get_outline lists the headings.", Annotations: readOnly("Read a section")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in sectionIn) (*mcp.CallToolResult, struct {
			Path    string `json:"path"`
			Commit  string `json:"commit"`
			Section string `json:"section"`
		}, error) {
			var out struct {
				Path    string `json:"path"`
				Commit  string `json:"commit"`
				Section string `json:"section"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.Section, out.Commit, err = s.core.Section(ctx, ws, in.Ref, in.Path, in.Heading)
			out.Path = in.Path
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "update_summary", Description: "Write or replace the summary of a Markdown document without changing its text, for a document whose summary is missing or marked summary_stale. Read the document first.", Annotations: writes("Update a summary", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in summaryIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			f, err := s.core.File(ctx, ws, branch, in.Path)
			if err != nil {
				return nil, savedOut{}, plain(err)
			}
			if f.Kind != "markdown" || f.Content == nil {
				return nil, savedOut{}, fmt.Errorf("%s is not a Markdown document; only Markdown documents have a summary", f.Path)
			}
			if f.Google != nil {
				return nil, savedOut{}, fmt.Errorf("%s is a copy of a Google Doc and is replaced whenever the doc changes, so it cannot keep a summary", f.Path)
			}
			content, err := withSummary(f.Path, *f.Content, in.Summary)
			if err != nil {
				return nil, savedOut{}, err
			}
			if content == *f.Content {
				// The same summary again: nothing to save, but it now counts as describing the text.
				if branch == "" {
					s.core.ConfirmSummary(ctx, ws, f.Path)
				}
				return nil, savedOut{Commit: f.Commit, Location: "the summary was already this; it is now marked as up to date"}, nil
			}
			title := "Update the summary of " + f.Path
			out, err := s.write(ctx, ws, branch, in.Proposal, title, func(branch string) (string, error) {
				return s.core.Save(ctx, ws, s.actor(), core.SaveRequest{Base: f.Commit, Branch: branch, KeepDrafts: true,
					Message: s.label("", title), Changes: []core.Change{{Path: f.Path, Content: &content}}})
			})
			s.confirm(ctx, ws, f.Path, out, err)
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "docs_for_paths", Description: "Before you change code, ask which documents describe it: pass the files (paths relative to the code repository's root) and, if you know it, the repository's name. " +
		"Returns the documents whose front matter covers any of the files, most relevant first, with their summaries, which files each covers, and code_changes: commits to that code made after the document was last updated. " +
		"Also returns 'interfaces': the APIs and events those files implement, with the pages that consume each (other services, QA plans, decisions). A change to one of those can break the consumers: check their pages and keep the interface compatible, or change them together. " +
		"Read the documents before changing the code, and update them after if your change makes them wrong. 'uncovered' lists files no document covers yet.", Annotations: readOnly("Find documents for code")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in docsForPathsIn) (*mcp.CallToolResult, *core.DocsForPathsResult, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, nil, err
			}
			out, err := s.core.DocsForPaths(ctx, ws, in.Repo, in.Paths)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "mark_doc_current", Description: "Clear a document's code_changes after you checked it against them and it still describes the code correctly. If it does not, change the document instead: changing its text clears them too.", Annotations: writes("Mark a document as current", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in markCurrentIn) (*mcp.CallToolResult, struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		}, error) {
			var out struct {
				Path   string `json:"path"`
				Status string `json:"status"`
			}
			ws, role, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			if s.token.Scope == "read" || rank[role] < rank["editor"] {
				return nil, out, errors.New("this token cannot mark documents as current: it needs the scope \"propose\" or \"write\", and its owner must be an editor")
			}
			if err := s.core.ConfirmCode(ctx, ws, s.actor(), in.Path); err != nil {
				return nil, out, plain(err)
			}
			out.Path, out.Status = in.Path, "the document is marked as matching its code"
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "get_tree", Description: "List the files of a workspace with their titles, to see how the documentation is organised.", Annotations: readOnly("List files")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in treeIn) (*mcp.CallToolResult, treeOut, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, treeOut{}, err
			}
			tree, err := s.core.Tree(ctx, ws, in.Ref)
			if err != nil {
				return nil, treeOut{}, plain(err)
			}
			out := treeOut{Commit: tree.Commit, Files: []core.TreeEntry{}}
			prefix := strings.Trim(in.Path, "/")
			for _, e := range tree.Entries {
				if prefix == "" || e.Path == prefix || strings.HasPrefix(e.Path, prefix+"/") {
					out.Files = append(out.Files, e)
				}
			}
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "search", Description: "Full-text search over a workspace. Returns matching files with a snippet; matches are marked with « ».", Annotations: readOnly("Search")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, struct {
			Hits []store.SearchHit `json:"hits"`
		}, error) {
			var out struct {
				Hits []store.SearchHit `json:"hits"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.Hits, err = s.core.Search(ctx, ws, in.Query, in.Path, in.Limit)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "read_document", Description: "Read a text file (Markdown, diagram source, API spec, ...). Returns its content and the commit it is from.", Annotations: readOnly("Read a document")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, readOut, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, readOut{}, err
			}
			f, err := s.core.File(ctx, ws, in.Ref, in.Path)
			if err != nil {
				return nil, readOut{}, plain(err)
			}
			if f.Content == nil {
				return nil, readOut{}, fmt.Errorf("%s is a %s file of %d bytes and cannot be read as text", f.Path, f.Kind, f.Size)
			}
			return nil, readOut{Path: f.Path, Commit: f.Commit, Title: f.Title, Kind: f.Kind, Summary: f.Summary, SummaryStale: f.SummaryStale, Covers: f.Covers, CodeChanges: f.CodeChanges, Provides: f.Provides, Consumes: f.Consumes, Content: *f.Content}, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "read_image", Description: "Look at a picture in the workspace (PNG, JPEG, WebP, GIF; SVG comes back as its source), such as a frame of a pinned design or a screenshot a document shows. Up to 5 MB.", Annotations: readOnly("Read an image")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, any, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, nil, err
			}
			types := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".webp": "image/webp", ".gif": "image/gif", ".svg": "svg"}
			mimeType, ok := types[strings.ToLower(path.Ext(in.Path))]
			if !ok {
				return nil, nil, fmt.Errorf("%s is not a picture this tool can show: PNG, JPEG, WebP, GIF or SVG", in.Path)
			}
			file, err := s.core.Open(ctx, ws, in.Ref, in.Path)
			if err != nil {
				return nil, nil, plain(err)
			}
			defer file.Close()
			const maxImage = 5 << 20
			if file.Size > maxImage {
				return nil, nil, fmt.Errorf("%s is %d MB, more than this tool shows (5 MB)", in.Path, file.Size>>20)
			}
			data, err := io.ReadAll(io.LimitReader(file, maxImage))
			if err != nil {
				return nil, nil, err
			}
			if mimeType == "svg" {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: data, MIMEType: mimeType}}}, nil, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "get_outline", Description: "Get a Markdown file's title, summary, headings and links without its text, and its length in words. Cheaper than read_document for finding your way around a long file; read_section then reads one part.", Annotations: readOnly("Get outline")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in readIn) (*mcp.CallToolResult, *store.Doc, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, nil, err
			}
			doc, err := s.core.Outline(ctx, ws, in.Path)
			if err != nil {
				return nil, nil, plain(err)
			}
			return nil, doc, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "get_history", Description: "List the versions of a file, or of the whole workspace: who changed it, when, and why.", Annotations: readOnly("Get history")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in historyIn) (*mcp.CallToolResult, struct {
			Versions []gitstore.Version `json:"versions"`
		}, error) {
			var out struct {
				Versions []gitstore.Version `json:"versions"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			if in.Limit <= 0 {
				in.Limit = 30
			}
			out.Versions, err = s.core.History(ws, "", in.Path, in.Limit)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "get_diff", Description: "Show what changed in a file between two versions, as a unified diff.", Annotations: readOnly("Get diff")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in diffIn) (*mcp.CallToolResult, struct {
			From  string `json:"from"`
			To    string `json:"to"`
			Patch string `json:"patch"`
		}, error) {
			var out struct {
				From  string `json:"from"`
				To    string `json:"to"`
				Patch string `json:"patch"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			d, err := s.core.Diff(ws, in.From, in.To, in.Path)
			if err != nil {
				return nil, out, plain(err)
			}
			out.From, out.To, out.Patch = d.From, d.To, d.Patch
			if d.Binary {
				out.Patch = "(binary file; no text diff)"
			} else if d.Old == nil && d.New != nil && out.Patch == "" {
				out.Patch = "(file was added in this version)\n" + *d.New
			}
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "check_links", Description: "Find links between files that point at a file or heading that does not exist.", Annotations: readOnly("Check links")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in linksIn) (*mcp.CallToolResult, struct {
			Broken []core.BrokenLink `json:"broken"`
		}, error) {
			var out struct {
				Broken []core.BrokenLink `json:"broken"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.Broken, err = s.core.CheckLinks(ctx, ws, in.Path)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "validate_document", Description: "Check a Markdown document before or after saving it: links to files or headings that do not exist, diagrams (PlantUML, DBML, Graphviz, D2 and others) that do not draw, and decision trees (options leading nowhere, changes and bugs without difficulty and impact ratings). Pass content to check text that is not saved yet, such as a Scratchpad note's.", Annotations: readOnly("Validate a document")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in validateIn) (*mcp.CallToolResult, *core.ValidateResult, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, nil, err
			}
			res, err := s.core.ValidateDocument(ctx, ws, in.Path, in.Content)
			return nil, res, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "list_proposals", Description: "List the open proposals of a workspace: sets of changes waiting for a person to review.", Annotations: readOnly("List proposals")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in wsIn) (*mcp.CallToolResult, struct {
			Proposals []*core.ProposalDetail `json:"proposals"`
		}, error) {
			var out struct {
				Proposals []*core.ProposalDetail `json:"proposals"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.Proposals, err = s.core.Proposals(ctx, ws, "open")
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "create_proposal", Description: "Open a proposal: a place to collect changes for a person to review before they become part of the workspace. Pass the returned number as 'proposal' to the write tools.", Annotations: writes("Create a proposal", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in proposalIn) (*mcp.CallToolResult, struct {
			Proposal string `json:"proposal" jsonschema:"the proposal's number; pass it to the write tools"`
			Branch   string `json:"branch" jsonschema:"pass this as 'ref' to read files as they are in the proposal"`
		}, error) {
			var out struct {
				Proposal string `json:"proposal" jsonschema:"the proposal's number; pass it to the write tools"`
				Branch   string `json:"branch" jsonschema:"pass this as 'ref' to read files as they are in the proposal"`
			}
			ws, role, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			if s.token.Scope == "read" || rank[role] < rank["editor"] {
				return nil, out, errors.New("this token may not propose changes in this workspace")
			}
			p, err := s.core.CreateProposal(ctx, ws, s.actor(), in.Title, in.Description)
			if err != nil {
				return nil, out, plain(err)
			}
			out.Proposal, out.Branch = fmt.Sprint(p.Number), p.Branch
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "write_document", Description: "Create a file, or replace a whole file. To replace, pass the commit you read it at as base_commit. For a small change to an existing file use edit_document instead. " +
		"For decision trees, artifacts and pinned designs in Markdown, call block_formats first. The answer's warnings list mistakes found in the saved text.", Annotations: writes("Write a document", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in writeIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			if f, err := s.core.File(ctx, ws, branch, in.Path); err == nil && f.Google != nil {
				return nil, savedOut{}, fmt.Errorf("%s is a copy of a Google Doc and is replaced whenever the doc changes; edit the doc in Google Docs instead", f.Path)
			}
			if in.BaseCommit == "" {
				if _, err := s.core.File(ctx, ws, branch, in.Path); err == nil {
					return nil, savedOut{}, fmt.Errorf("%s already exists. Read it with read_document and pass the returned commit as base_commit, or use edit_document", in.Path)
				}
			}
			content, err := withSummary(in.Path, in.Content, in.Summary)
			if err != nil {
				return nil, savedOut{}, err
			}
			out, err := s.write(ctx, ws, branch, in.Proposal, "Update "+in.Path, func(branch string) (string, error) {
				return s.core.Save(ctx, ws, s.actor(), core.SaveRequest{Base: in.BaseCommit, Branch: branch, KeepDrafts: true,
					Message: s.label(in.Message, "Update "+in.Path), Changes: []core.Change{{Path: in.Path, Content: &content}}})
			})
			s.confirm(ctx, ws, in.Path, out, err)
			if err == nil && markdown.IsMarkdown(in.Path) {
				out.Warnings = markdown.TreeWarnings(in.Path, []byte(content))
			}
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "edit_document", Description: "Change part of a text file by replacing exact pieces of text. Each old_text must occur exactly once in the file. The answer's warnings list mistakes found in the saved text, such as in decision trees.", Annotations: writes("Edit a document", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in editIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			if len(in.Edits) == 0 {
				return nil, savedOut{}, errors.New("give at least one edit")
			}
			f, err := s.core.File(ctx, ws, branch, in.Path)
			if err != nil {
				return nil, savedOut{}, plain(err)
			}
			if f.Google != nil {
				return nil, savedOut{}, fmt.Errorf("%s is a copy of a Google Doc and is replaced whenever the doc changes; edit the doc in Google Docs instead", f.Path)
			}
			if f.Content == nil {
				return nil, savedOut{}, fmt.Errorf("%s is a %s file and cannot be edited as text", f.Path, f.Kind)
			}
			content := *f.Content
			for i, e := range in.Edits {
				switch n := strings.Count(content, e.OldText); {
				case e.OldText == "":
					return nil, savedOut{}, fmt.Errorf("edit %d: old_text is empty", i+1)
				case n == 0:
					return nil, savedOut{}, fmt.Errorf("edit %d: old_text was not found in %s. Nothing was changed; read the file again and copy the text exactly", i+1, f.Path)
				case n > 1:
					return nil, savedOut{}, fmt.Errorf("edit %d: old_text occurs %d times in %s. Nothing was changed; include more surrounding text so it is unique", i+1, n, f.Path)
				}
				content = strings.Replace(content, e.OldText, e.NewText, 1)
			}
			if content, err = withSummary(f.Path, content, in.Summary); err != nil {
				return nil, savedOut{}, err
			}
			out, err := s.write(ctx, ws, branch, in.Proposal, "Update "+f.Path, func(branch string) (string, error) {
				return s.core.Save(ctx, ws, s.actor(), core.SaveRequest{Base: f.Commit, Branch: branch, KeepDrafts: true,
					Message: s.label(in.Message, "Update "+f.Path), Changes: []core.Change{{Path: f.Path, Content: &content}}})
			})
			s.confirm(ctx, ws, f.Path, out, err)
			if err == nil && markdown.IsMarkdown(f.Path) {
				out.Warnings = markdown.TreeWarnings(f.Path, []byte(content))
			}
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "move_document", Description: "Move or rename a file or a whole folder. Links to it from other documents, and its own relative links, are rewritten for the new place.", Annotations: writes("Move a document", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in moveIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			title := fmt.Sprintf("Move %s to %s", in.From, in.To)
			out, err := s.write(ctx, ws, branch, in.Proposal, title, func(branch string) (string, error) {
				moved, err := s.core.Move(ctx, ws, s.actor(), branch, in.From, in.To, s.label("", title))
				if err != nil {
					return "", err
				}
				return moved.Commit, nil
			})
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "delete_document", Description: "Delete a file or a whole folder. Earlier versions stay in the history and can be restored.", Annotations: writes("Delete a document", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in deleteIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			out, err := s.write(ctx, ws, branch, in.Proposal, "Delete "+in.Path, func(branch string) (string, error) {
				return s.core.Delete(ctx, ws, s.actor(), branch, in.Path, s.label("", "Delete "+in.Path))
			})
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "upload_asset", Description: "Store a binary file such as an image, so documents can link to it.", Annotations: writes("Upload a file", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in uploadIn) (*mcp.CallToolResult, savedOut, error) {
			ws, branch, err := s.target(ctx, in.Workspace, in.Proposal)
			if err != nil {
				return nil, savedOut{}, err
			}
			out, err := s.write(ctx, ws, branch, in.Proposal, "Add "+in.Path, func(branch string) (string, error) {
				return s.core.Save(ctx, ws, s.actor(), core.SaveRequest{Branch: branch, KeepDrafts: true,
					Message: s.label("", "Add "+in.Path), Changes: []core.Change{{Path: in.Path, ContentBase64: &in.ContentBase64}}})
			})
			return nil, out, err
		})

	mcp.AddTool(server, &mcp.Tool{Name: "list_comments", Description: "List the comment threads on a document, or on a proposal: what people said about which passage, and whether it is resolved. Read them before changing a document people are discussing.", Annotations: readOnly("List comments")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in commentsIn) (*mcp.CallToolResult, struct {
			Threads []*store.Thread `json:"threads"`
		}, error) {
			var out struct {
				Threads []*store.Thread `json:"threads"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.Threads, err = s.core.Threads(ctx, ws, s.user, in.Path, in.Proposal)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "list_people", Description: "List the people who can open a workspace, with their email addresses: who a comment can mention (write @ and their email in add_comment's body).", Annotations: readOnly("List people")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in wsIn) (*mcp.CallToolResult, struct {
			People []store.Mentionable `json:"people"`
		}, error) {
			var out struct {
				People []store.Mentionable `json:"people"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			out.People, err = s.core.Mentionable(ctx, ws)
			return nil, out, plain(err)
		})

	mcp.AddTool(server, &mcp.Tool{Name: "add_comment", Description: "Comment on a passage of a document (pass path, quote and body), or on a proposal (pass proposal and body), or reply to a thread (pass thread_id and body). People see it next to the passage. Use it to ask a question or explain a change, not to make the change. To mention someone, so it shows in their inbox, write @ and their email address in the body (e.g. @ana@example.com); list_people gives who can be mentioned.", Annotations: writes("Add a comment", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in addCommentIn) (*mcp.CallToolResult, struct {
			Thread *store.Thread `json:"thread"`
		}, error) {
			var out struct {
				Thread *store.Thread `json:"thread"`
			}
			ws, role, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			if s.token.Scope == "read" {
				return nil, out, errors.New("this token is read-only; commenting needs the scope \"propose\" or \"write\"")
			}
			who := core.Commenter{User: s.user, Role: role}
			body := strings.TrimSpace(in.Body) + "\n\n(written by an agent)"
			if in.ThreadID != "" {
				out.Thread, err = s.core.Reply(ctx, ws, who, in.ThreadID, body)
				return nil, out, plain(err)
			}
			nt := core.NewThread{Path: in.Path, Proposal: in.Proposal, Quote: in.Quote, Body: body}
			if in.Path != "" && in.Quote != "" {
				f, err := s.core.File(ctx, ws, "", in.Path)
				if err != nil {
					return nil, out, plain(err)
				}
				if f.Content == nil || !strings.Contains(*f.Content, in.Quote) {
					return nil, out, fmt.Errorf("the quote was not found in %s; copy a passage from the document exactly, or leave quote out to comment on the whole document", in.Path)
				}
				nt.Commit = f.Commit
			}
			out.Thread, err = s.core.CreateThread(ctx, ws, who, nt)
			return nil, out, plain(err)
		})

	return server
}

type commentsIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"the document; or give proposal"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"the proposal's number; or give path"`
}

type addCommentIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Path      string `json:"path,omitempty" jsonschema:"the document to comment on"`
	Quote     string `json:"quote,omitempty" jsonschema:"the passage the comment is about, copied exactly from the document"`
	Proposal  string `json:"proposal,omitempty" jsonschema:"the proposal's number, to comment on a proposal instead"`
	ThreadID  string `json:"thread_id,omitempty" jsonschema:"a thread's id from list_comments, to reply to it"`
	Body      string `json:"body" jsonschema:"the comment, as plain text; @email mentions someone"`
}
