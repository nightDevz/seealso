package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"see-also/internal/gitstore"
	"see-also/internal/markdown"
	"see-also/internal/media"
	"see-also/internal/store"
)

const (
	maxInlineText = 2 << 20  // largest text file returned inline or indexed
	maxFileSize   = 50 << 20 // largest file accepted in a save
)

var kindByExt = map[string]string{
	".md": "markdown", ".markdown": "markdown", ".mdx": "markdown",
	".png": "image", ".jpg": "image", ".jpeg": "image", ".gif": "image", ".webp": "image", ".svg": "image", ".avif": "image",
	".mp4": "video", ".webm": "video", ".mov": "video",
	".pdf":  "pdf",
	".docx": "office", ".xlsx": "office", ".pptx": "office", ".doc": "office", ".xls": "office", ".ppt": "office",
	".zip": "binary", ".gz": "binary", ".tar": "binary", ".ico": "binary", ".woff": "binary", ".woff2": "binary",
}

// KindByExt classifies a file by its name alone. Unknown extensions count as text.
func KindByExt(p string) string {
	if kind, ok := kindByExt[strings.ToLower(path.Ext(p))]; ok {
		return kind
	}
	return "text"
}

func looksBinary(b []byte) bool {
	sample := b
	if len(sample) > 8000 {
		sample = sample[:8000]
	}
	return bytes.IndexByte(sample, 0) >= 0 || !utf8.Valid(b)
}

// CleanPath validates a path inside a workspace and returns it normalised.
func CleanPath(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return "", invalid("a path is required")
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return "", invalid("%q is not a valid path", p)
		}
	}
	if strings.ContainsAny(p, "\x00\n\r\\") {
		return "", invalid("%q is not a valid path", p)
	}
	return p, nil
}

type TreeEntry struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Size     int64  `json:"size"`
	Title    string `json:"title"`
	NavOrder *int   `json:"nav_order,omitempty"`
	Media    bool   `json:"media,omitempty"`  // kept in the media store; git holds a pointer
	Google   bool   `json:"google,omitempty"` // a copy of a Google Doc
	// Summary is a Markdown page's summary; SummaryStale: its text changed since.
	Summary      string `json:"summary,omitempty"`
	SummaryStale bool   `json:"summary_stale,omitempty"`
	// CodeChanged: the code the page covers changed after the page was last updated.
	CodeChanged bool `json:"code_changed,omitempty"`
}

type Tree struct {
	Commit  string      `json:"commit"`
	Entries []TreeEntry `json:"entries"`
}

func (c *Core) resolve(ws *store.Workspace, ref string) (*gitstore.Repo, string, error) {
	repo := c.Repo(ws)
	if ref == "" {
		ref = MainBranch
	}
	commit, err := repo.Resolve(ref)
	if err != nil {
		return nil, "", err
	}
	if commit == "" {
		return nil, "", fmt.Errorf("%w: version %q", ErrNotFound, ref)
	}
	return repo, commit, nil
}

// Tree lists every file at ref with the title used for navigation.
func (c *Core) Tree(ctx context.Context, ws *store.Workspace, ref string) (*Tree, error) {
	repo, commit, err := c.resolve(ws, ref)
	if err != nil {
		return nil, err
	}
	entries, err := repo.Tree(commit)
	if err != nil {
		return nil, err
	}
	titles, err := c.Store.DocTitles(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	tree := &Tree{Commit: commit, Entries: make([]TreeEntry, 0, len(entries))}
	for _, e := range entries {
		te := TreeEntry{Path: e.Path, Kind: KindByExt(e.Path), Size: e.Size, Title: path.Base(e.Path)}
		if e.Size <= media.MaxPointerSize && mediaKind(te.Kind) {
			if ptr, ok := media.ParsePointer(repo.ReadFileOrEmpty(commit, e.Path)); ok {
				te.Size, te.Media = ptr.Size, true
			}
		}
		if doc, ok := titles[e.Path]; ok {
			te.Title, te.NavOrder, te.Google = doc.Title, doc.NavOrder, doc.GoogleDoc != ""
			te.Summary, te.SummaryStale, te.CodeChanged = doc.Summary, doc.SummaryStale, doc.CodeChanged
		} else if te.Kind == "markdown" {
			te.Title = markdown.TitleFromPath(e.Path)
		}
		tree.Entries = append(tree.Entries, te)
	}
	return tree, nil
}

type File struct {
	Path       string            `json:"path"`
	Commit     string            `json:"commit"`
	Kind       string            `json:"kind"`
	Size       int64             `json:"size"`
	Title      string            `json:"title"`
	Content    *string           `json:"content"`
	Headings   []store.Heading   `json:"headings"`
	LastChange *gitstore.Version `json:"last_change"`
	Created    *gitstore.Version `json:"created"` // the version that made the file, following renames
	Media      bool              `json:"media,omitempty"`
	// Google is set for a copy of a Google Doc: where it comes from and how its last refresh went.
	Google *store.GoogleLink `json:"google,omitempty"`
	// Summary is a Markdown document's summary, from its front matter.
	// SummaryStale: the text changed since the summary was written (known
	// for the current version only).
	Summary      string `json:"summary,omitempty"`
	SummaryStale bool   `json:"summary_stale,omitempty"`
	// Covers is the code a Markdown page describes, from its front matter.
	// CodeChanges: changes to that code made after the page was last updated
	// (known for the current version only).
	Covers      []string           `json:"covers,omitempty"`
	CodeChanges []store.CodeChange `json:"code_changes,omitempty"`
	// Provides and Consumes: the interfaces the page's service provides and
	// depends on, each with the pages on the other side.
	Provides []InterfaceLink `json:"provides,omitempty"`
	Consumes []InterfaceLink `json:"consumes,omitempty"`
}

// File returns a file's metadata and, for text, its content.
func (c *Core) File(ctx context.Context, ws *store.Workspace, ref, p string) (*File, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	repo, commit, err := c.resolve(ws, ref)
	if err != nil {
		return nil, err
	}
	if !repo.Exists(commit, p) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
	}
	data, err := repo.ReadFile(commit, p)
	if err != nil {
		return nil, err
	}
	f := &File{Path: p, Commit: commit, Kind: KindByExt(p), Size: int64(len(data)), Title: path.Base(p), Headings: []store.Heading{}}
	if ptr, ok := media.ParsePointer(data); ok && mediaKind(f.Kind) {
		f.Size, f.Media = ptr.Size, true
		f.LastChange, _ = repo.LastChange(commit, p)
		f.Created, _ = repo.FirstChange(commit, p)
		return f, nil
	}
	if (f.Kind == "markdown" || f.Kind == "text") && looksBinary(data) {
		f.Kind = "binary"
	}
	if (f.Kind == "markdown" || f.Kind == "text" || strings.HasSuffix(strings.ToLower(p), ".svg")) && len(data) <= maxInlineText && !looksBinary(data) {
		s := string(data)
		f.Content = &s
	}
	if f.Kind == "markdown" && f.Content != nil {
		o := markdown.Parse(p, data)
		f.Title, f.Summary, f.Covers = o.Title, o.Summary, o.Covers
		if len(o.Covers) > 0 && (ref == "" || ref == MainBranch) {
			f.CodeChanges = c.codeChangesOf(ctx, ws, p)
		}
		f.Provides, f.Consumes = c.interfacesOf(ctx, ws, p, o.Provides, o.Consumes)
		if o.Summary != "" {
			if doc, err := c.Store.GetDoc(ctx, ws.ID, p); err == nil && doc.BodyHash == o.BodyHash {
				f.SummaryStale = doc.SummaryStale
			}
		}
		if o.GoogleDoc != "" {
			f.Google = &store.GoogleLink{FileID: o.GoogleDoc, Path: p}
			if link, err := c.Store.GoogleLink(ctx, ws.ID, o.GoogleDoc); err == nil {
				f.Google = link
				f.Google.Path = p
			} else {
				f.Google.Error = "Nobody has linked this Google Doc on this server, so this copy is not being refreshed."
			}
		}
		for _, h := range o.Headings {
			f.Headings = append(f.Headings, store.Heading{Level: h.Level, Text: h.Text, ID: h.ID})
		}
	}
	f.LastChange, _ = repo.LastChange(commit, p)
	f.Created, _ = repo.FirstChange(commit, p)
	return f, nil
}

// Raw returns a file's bytes at ref.
func (c *Core) Raw(ws *store.Workspace, ref, p string) ([]byte, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	repo, commit, err := c.resolve(ws, ref)
	if err != nil {
		return nil, err
	}
	if !repo.Exists(commit, p) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
	}
	return repo.ReadFile(commit, p)
}

// Change is one file to write, move or delete in a save.
type Change struct {
	Path          string  `json:"path"`
	Content       *string `json:"content,omitempty"`
	ContentBase64 *string `json:"content_base64,omitempty"`
	Delete        bool    `json:"delete,omitempty"`
}

type SaveRequest struct {
	Base    string   `json:"base_commit"` // the commit the editor started from
	Message string   `json:"message"`
	Changes []Change `json:"changes"`
	Branch  string   `json:"-"` // a proposal's branch; empty means the workspace itself
	// KeepDrafts leaves unsaved drafts of the changed files alone. A save from
	// the editor replaces its draft; a change from elsewhere must not throw
	// away what someone has typed and not saved. Such a draft is merged with
	// the change the next time it is stored.
	KeepDrafts bool `json:"-"`
	// ReviewPaths, when set, are the paths whose reviewers decide whether this
	// save may go to the main branch, instead of every changed path. A move
	// sets the moved files: the links it rewrites in other pages follow from
	// the move and are not a change of their own.
	ReviewPaths []string `json:"-"`
	// SkipReview is for changes whose source is reviewed elsewhere: a Google
	// Doc's copy following the Doc.
	SkipReview bool `json:"-"`
}

// ConflictError reports that a save touched the same lines as a newer version.
type ConflictError struct {
	Head  string   `json:"head"`
	Paths []string `json:"paths"`
}

func (e *ConflictError) Error() string {
	return "these files changed since you started editing: " + strings.Join(e.Paths, ", ")
}

// Save commits changes on top of the version the editor started from. If the
// workspace moved on, the changes are merged with what is there; edits to the
// same lines are refused with a *ConflictError.
func (c *Core) Save(ctx context.Context, ws *store.Workspace, actor Actor, req SaveRequest) (string, error) {
	if len(req.Changes) == 0 {
		return "", invalid("nothing to save")
	}
	repo := c.Repo(ws)
	branch := req.Branch
	if branch == "" {
		branch = MainBranch
	}
	head, err := repo.Head(branch)
	if err != nil {
		return "", err
	}
	if head == "" {
		return "", fmt.Errorf("%w: branch %s", ErrNotFound, branch)
	}
	base := req.Base
	if base == "" {
		base = head
	} else if resolved, _ := repo.Resolve(base); resolved == "" || !repo.IsAncestor(resolved, head) {
		return "", invalid("the version this save is based on (%s) is not part of the workspace's history", base)
	} else {
		base = resolved
	}

	changes := make([]gitstore.Change, 0, len(req.Changes))
	paths := make([]string, 0, len(req.Changes))
	for _, ch := range req.Changes {
		p, err := CleanPath(ch.Path)
		if err != nil {
			return "", err
		}
		gc := gitstore.Change{Path: p, Delete: ch.Delete}
		switch {
		case ch.Delete:
		case ch.ContentBase64 != nil:
			if gc.Content, err = base64.StdEncoding.DecodeString(*ch.ContentBase64); err != nil {
				return "", invalid("content_base64 of %s is not valid base64", p)
			}
		case ch.Content != nil:
			gc.Content = []byte(*ch.Content)
		default:
			return "", invalid("%s has neither content nor delete", p)
		}
		if len(gc.Content) > maxFileSize {
			return "", invalid("%s is larger than %d MB", p, maxFileSize>>20)
		}
		changes = append(changes, gc)
		paths = append(paths, p)
	}
	if branch == MainBranch && !req.SkipReview {
		check := paths
		if req.ReviewPaths != nil {
			check = req.ReviewPaths
		}
		if err := c.checkReview(ctx, ws, actor, check); err != nil {
			return "", err
		}
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		message = defaultMessage(req.Changes)
	}

	commit, err := repo.Save(branch, base, changes, actor.author(), message)
	if err != nil {
		var conflict *gitstore.ConflictError
		if errors.As(err, &conflict) {
			return "", &ConflictError{Head: conflict.Head, Paths: conflict.Paths}
		}
		return "", err
	}
	if branch != MainBranch {
		if commit != head {
			c.emit(Event{WorkspaceID: ws.ID, Type: "proposal", Commit: commit, Paths: paths, Via: actor.Via})
		}
		return commit, nil
	}
	if !req.KeepDrafts {
		for _, p := range paths {
			c.Store.DeleteDraft(ctx, ws.ID, p)
		}
	}
	if commit != head {
		c.HeadChanged(ctx, ws, actor, "save", strings.Join(paths, ", "))
	}
	return commit, nil
}

func defaultMessage(changes []Change) string {
	verb := "Update"
	if changes[0].Delete {
		verb = "Delete"
	}
	if len(changes) == 1 {
		return verb + " " + changes[0].Path
	}
	return fmt.Sprintf("%s %s and %d more", verb, changes[0].Path, len(changes)-1)
}

// under returns the files at or below p: the file itself, or everything in the folder.
func under(entries []gitstore.Entry, p string) []gitstore.Entry {
	var out []gitstore.Entry
	for _, e := range entries {
		if e.Path == p || strings.HasPrefix(e.Path, p+"/") {
			out = append(out, e)
		}
	}
	return out
}

// keepFile is the empty file that keeps a folder in git when nothing else is in it.
const keepFile = ".gitkeep"

// keepFolder returns the change that keeps the folder of p in existence once
// everything under p has left it, or nil if the folder is the top level or
// still holds something. arriving lists paths the same save adds.
func keepFolder(entries []gitstore.Entry, p string, arriving []string) *Change {
	parent := path.Dir(p)
	if parent == "." {
		return nil
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Path, parent+"/") && e.Path != p && !strings.HasPrefix(e.Path, p+"/") {
			return nil
		}
	}
	for _, a := range arriving {
		if strings.HasPrefix(a, parent+"/") {
			return nil
		}
	}
	empty := ""
	return &Change{Path: parent + "/" + keepFile, Content: &empty}
}

// Delete removes a file or a whole folder. The folder it was in stays, even
// if this was the last thing in it.
func (c *Core) Delete(ctx context.Context, ws *store.Workspace, actor Actor, branch, p, message string) (string, error) {
	p, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	repo, head, err := c.resolve(ws, branch)
	if err != nil {
		return "", err
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return "", err
	}
	targets := under(entries, p)
	if len(targets) == 0 {
		return "", fmt.Errorf("%w: %s", ErrNotFound, p)
	}
	req := SaveRequest{Base: head, Message: message, Branch: branch}
	if req.Message == "" {
		req.Message = "Delete " + p
	}
	for _, e := range targets {
		req.Changes = append(req.Changes, Change{Path: e.Path, Delete: true})
	}
	if keep := keepFolder(entries, p, nil); keep != nil {
		req.Changes = append(req.Changes, *keep)
	}
	return c.Save(ctx, ws, actor, req)
}

// BusyError means a page cannot be moved now because someone is writing in it.
type BusyError struct {
	Path   string
	Editor Editor
	Self   bool // the person asking is the one writing
}

func (e *BusyError) Error() string {
	if e.Self {
		return fmt.Sprintf("You are editing %s. Save or close it first, then move it.", e.Path)
	}
	return fmt.Sprintf("%s is editing %s. It can be moved when they are done.", e.Editor.Name, e.Path)
}

// MoveResult says what a move did.
type MoveResult struct {
	Commit string `json:"commit"`
	// The files whose links were rewritten so that they still point at the
	// same pages and images: the moved pages themselves, and pages elsewhere
	// that link to something that moved.
	LinksUpdated []string `json:"links_updated"`
}

// Move renames a file or a whole folder, in one version.
//
// Links keep working: relative links and images inside the moved pages, and
// links to them from other pages, are rewritten for the new place. An unsaved
// draft moves with its page. The folder the file came from stays, even if
// this was the last thing in it. A page someone is writing in right now is
// not moved; that gives a *BusyError.
func (c *Core) Move(ctx context.Context, ws *store.Workspace, actor Actor, branch, from, to, message string) (*MoveResult, error) {
	from, err := CleanPath(from)
	if err != nil {
		return nil, err
	}
	if to, err = CleanPath(to); err != nil {
		return nil, err
	}
	if from == to || strings.HasPrefix(to, from+"/") {
		return nil, invalid("cannot move %s into itself", from)
	}
	repo, head, err := c.resolve(ws, branch)
	if err != nil {
		return nil, err
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return nil, err
	}
	sources := under(entries, from)
	if len(sources) == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, from)
	}
	if len(under(entries, to)) > 0 {
		return nil, invalid("%s already exists", to)
	}
	moved := func(p string) string {
		if p == from || strings.HasPrefix(p, from+"/") {
			return to + p[len(from):]
		}
		return p
	}

	// Drafts exist for the workspace itself, not for proposals.
	var drafts []*store.Draft
	if branch == "" || branch == MainBranch {
		all, err := c.Store.ListDrafts(ctx, ws.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range all {
			if moved(d.Path) == d.Path {
				continue
			}
			if ed := activeEditor(d); ed != nil {
				return nil, &BusyError{Path: d.Path, Editor: *ed, Self: actor.User != nil && ed.ID == actor.User.ID}
			}
			drafts = append(drafts, d)
		}
	}

	files := map[string]bool{}
	dirs := map[string]bool{}
	for _, e := range entries {
		files[e.Path] = true
		for d := path.Dir(e.Path); d != "." && d != "/"; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	// relink rewrites the links in a file that is at `at` now, so that after
	// the move they point at the same files as before.
	relink := func(at string, data []byte) []byte {
		if !markdown.IsMarkdown(at) || len(data) > maxInlineText || looksBinary(data) {
			return data
		}
		after := moved(at)
		return markdown.RewriteLinks(data, func(dest string) (string, bool) {
			file, rest := dest, ""
			if i := strings.IndexAny(dest, "?#"); i >= 0 {
				file, rest = dest[:i], dest[i:]
			}
			target, _, external := resolveLink(at, dest)
			if external || file == "" || target == "" || !files[target] && !dirs[target] {
				return "", false // another site, a heading of this page, or a link that was already broken
			}
			if still, _, outside := resolveLink(after, dest); !outside && still == moved(target) {
				return "", false // still right as written
			}
			next := relativeLink(after, moved(target))
			if strings.HasPrefix(file, "/") {
				next = "/" + moved(target)
			}
			if strings.HasSuffix(file, "/") {
				next += "/"
			}
			return encodeLink(next) + rest, true
		})
	}

	res := &MoveResult{LinksUpdated: []string{}}
	req := SaveRequest{Base: head, Message: message, Branch: branch, KeepDrafts: true}
	if req.Message == "" {
		req.Message = fmt.Sprintf("Move %s to %s", from, to)
	}
	arriving := make([]string, 0, len(sources))
	for _, e := range sources {
		data, err := repo.ReadFile(head, e.Path)
		if err != nil {
			return nil, err
		}
		relinked := relink(e.Path, data)
		if !bytes.Equal(relinked, data) {
			res.LinksUpdated = append(res.LinksUpdated, moved(e.Path))
		}
		encoded := base64.StdEncoding.EncodeToString(relinked)
		req.Changes = append(req.Changes,
			Change{Path: moved(e.Path), ContentBase64: &encoded},
			Change{Path: e.Path, Delete: true})
		arriving = append(arriving, moved(e.Path))
		req.ReviewPaths = append(req.ReviewPaths, e.Path, moved(e.Path))
	}
	// Pages elsewhere that link to something that is moving. The index knows which.
	linking, err := c.Store.DocLinks(ctx, ws.ID, "")
	if err != nil {
		return nil, err
	}
	var others []string
	for p, links := range linking {
		if moved(p) != p || !files[p] {
			continue
		}
		for _, l := range links {
			if target, _, external := resolveLink(p, l.Href); !external && target != "" && moved(target) != target {
				others = append(others, p)
				break
			}
		}
	}
	sort.Strings(others)
	for _, p := range others {
		data, err := repo.ReadFile(head, p)
		if err != nil {
			return nil, err
		}
		if relinked := relink(p, data); !bytes.Equal(relinked, data) {
			text := string(relinked)
			req.Changes = append(req.Changes, Change{Path: p, Content: &text})
			res.LinksUpdated = append(res.LinksUpdated, p)
		}
	}
	if keep := keepFolder(entries, from, arriving); keep != nil {
		req.Changes = append(req.Changes, *keep)
	}

	if res.Commit, err = c.Save(ctx, ws, actor, req); err != nil {
		return nil, err
	}
	if branch == "" || branch == MainBranch {
		if err := c.Store.MoveThreads(ctx, ws.ID, from, to); err != nil {
			slog.Error("moving comment threads", "workspace", ws.Slug, "from", from, "error", err)
		}
	}

	// Unsaved drafts follow their pages, with the same links rewritten, so
	// that saving one later does not put the old links back.
	for _, d := range drafts {
		content, conflicts := []byte(d.Content), d.Conflicts
		if d.BaseCommit != head {
			// First bring in what was saved since the draft was last stored.
			atBase, atHead := repo.ReadFileOrEmpty(d.BaseCommit, d.Path), repo.ReadFileOrEmpty(head, d.Path)
			if !bytes.Equal(atBase, atHead) {
				if merged, n, err := gitstore.MergeFile(atBase, content, atHead); err == nil {
					content, conflicts = merged, n
				}
			}
		}
		if err := c.Store.MoveDraft(ctx, ws.ID, d.Path, moved(d.Path), res.Commit, string(relink(d.Path, content)), conflicts); err != nil {
			return nil, err
		}
	}
	if len(drafts) > 0 {
		c.emit(Event{WorkspaceID: ws.ID, Type: "draft"})
	}
	return res, nil
}

// relativeLink is the path to write in the file `from` to reach target.
func relativeLink(from, target string) string {
	var here []string
	if dir := path.Dir(from); dir != "." {
		here = strings.Split(dir, "/")
	}
	there := strings.Split(target, "/")
	i := 0
	for i < len(here) && i < len(there)-1 && here[i] == there[i] {
		i++
	}
	parts := make([]string, 0, len(here)-i+len(there)-i)
	for range here[i:] {
		parts = append(parts, "..")
	}
	return strings.Join(append(parts, there[i:]...), "/")
}

// encodeLink percent-encodes what cannot stand in a Markdown link as it is,
// and nothing else: "Q3 plans/café.md" becomes "Q3%20plans/café.md".
func encodeLink(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		switch c := p[i]; {
		case c <= ' ' || c == 0x7f || strings.IndexByte(`%()<>"\#?`, c) >= 0:
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Recent lists the files under a folder by their latest change, newest first.
func (c *Core) Recent(ws *store.Workspace, prefix string, limit int) ([]gitstore.RecentChange, error) {
	repo, head, err := c.resolve(ws, "")
	if err != nil {
		return nil, err
	}
	prefix = strings.Trim(prefix, "/")
	if prefix != "" {
		if prefix, err = CleanPath(prefix); err != nil {
			return nil, err
		}
	}
	if limit <= 0 || limit > 100 {
		limit = 10
	}
	changes, err := repo.RecentChanges(head, prefix, limit)
	if changes == nil {
		changes = []gitstore.RecentChange{}
	}
	return changes, err
}

// History lists the versions of a file, or of the whole workspace if path is "".
func (c *Core) History(ws *store.Workspace, ref, p string, limit int) ([]gitstore.Version, error) {
	repo, commit, err := c.resolve(ws, ref)
	if err != nil {
		return nil, err
	}
	if p != "" {
		if p, err = CleanPath(p); err != nil {
			return nil, err
		}
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	versions, err := repo.History(commit, p, limit)
	if versions == nil {
		versions = []gitstore.Version{}
	}
	return versions, err
}

type DiffResult struct {
	Path   string  `json:"path"`
	From   string  `json:"from"`
	To     string  `json:"to"`
	Old    *string `json:"old"` // nil when the file did not exist or is not text
	New    *string `json:"new"`
	Binary bool    `json:"binary"`
	Patch  string  `json:"patch"`
}

// Diff compares one file between two versions. An empty from means "the
// version before to".
func (c *Core) Diff(ws *store.Workspace, from, to, p string) (*DiffResult, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	repo, toCommit, err := c.resolve(ws, to)
	if err != nil {
		return nil, err
	}
	fromCommit := ""
	if from == "" {
		fromCommit = repo.Parent(toCommit)
	} else if fromCommit, err = repo.Resolve(from); err != nil || fromCommit == "" {
		return nil, fmt.Errorf("%w: version %q", ErrNotFound, from)
	}
	res := &DiffResult{Path: p, From: fromCommit, To: toCommit}
	text := func(commit string) *string {
		if commit == "" || !repo.Exists(commit, p) {
			return nil
		}
		data, err := repo.ReadFile(commit, p)
		if err != nil {
			return nil
		}
		if looksBinary(data) || len(data) > maxInlineText {
			res.Binary = true
			return nil
		}
		s := string(data)
		return &s
	}
	res.Old, res.New = text(fromCommit), text(toCommit)
	if fromCommit != "" && !res.Binary {
		res.Patch, _ = repo.Diff(fromCommit, toCommit, p)
	}
	return res, nil
}

// Restore brings a file back to how it was at an earlier version, as a new version.
func (c *Core) Restore(ctx context.Context, ws *store.Workspace, actor Actor, p, commit string) (string, error) {
	p, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	repo, old, err := c.resolve(ws, commit)
	if err != nil {
		return "", err
	}
	head, err := repo.Head(MainBranch)
	if err != nil {
		return "", err
	}
	if !repo.IsAncestor(old, head) {
		return "", invalid("version %s is not part of this workspace's history", commit)
	}
	req := SaveRequest{Base: head, Message: fmt.Sprintf("Restore %s to version %.8s", p, old)}
	if repo.Exists(old, p) {
		data, err := repo.ReadFile(old, p)
		if err != nil {
			return "", err
		}
		encoded := base64.StdEncoding.EncodeToString(data)
		req.Changes = []Change{{Path: p, ContentBase64: &encoded}}
	} else if repo.Exists(head, p) {
		req.Changes = []Change{{Path: p, Delete: true}}
	} else {
		return "", fmt.Errorf("%w: %s did not exist at version %.8s", ErrNotFound, p, old)
	}
	return c.Save(ctx, ws, actor, req)
}
