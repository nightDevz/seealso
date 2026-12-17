package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"see-also/internal/markdown"
	"see-also/internal/store"
)

// The Scratchpad: documents still being planned. Anyone who can open the
// workspace may read and write them, together, in the live editor. They are
// kept in Postgres, not git, because they are not the official record yet;
// "Move to pages" makes one a page (or, in a reviewed folder, a proposal),
// and the note then stays, read only, pointing at what it became.
//
// A note is written as if it sat at the top of the workspace, so a link to
// a page reads "guides/setup.md". Moving it rewrites such links to work from
// the place it goes to.

const maxScratchTitle = 200

// scratchTitle is what a note is called: its first heading, or its first line.
func scratchTitle(content string) string {
	title := markdown.Parse("note.md", []byte(content)).Title
	if title == "" || title == "note" {
		for _, line := range strings.Split(content, "\n") {
			if line = strings.TrimSpace(strings.TrimLeft(line, "#>-* ")); line != "" {
				title = line
				break
			}
		}
	}
	if title == "" || title == "note" {
		title = "Untitled note"
	}
	if len(title) > maxScratchTitle {
		title = title[:maxScratchTitle]
	}
	return title
}

func (c *Core) ScratchNotes(ctx context.Context, ws *store.Workspace) ([]*store.ScratchNote, error) {
	notes, err := c.Store.ScratchNotes(ctx, ws.ID)
	if notes == nil {
		notes = []*store.ScratchNote{}
	}
	return notes, err
}

func (c *Core) ScratchNote(ctx context.Context, ws *store.Workspace, id string) (*store.ScratchNote, error) {
	n, err := c.Store.ScratchNote(ctx, ws.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrNotFound
	}
	return n, err
}

// CreateScratchNote starts a note with a title as its heading, in folder ("" for the top).
func (c *Core) CreateScratchNote(ctx context.Context, ws *store.Workspace, user *store.User, folder, title string) (*store.ScratchNote, error) {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return nil, invalid("a note needs a title")
	}
	folder, err := cleanScratchFolder(folder, true)
	if err != nil {
		return nil, err
	}
	if folder != "" {
		if err := c.Store.AddScratchFolders(ctx, ws.ID, user.ID, withParents(folder)); err != nil {
			return nil, err
		}
	}
	content := "# " + title + "\n\n"
	id, err := c.Store.CreateScratchNote(ctx, ws.ID, user.ID, folder, scratchTitle(content), content)
	if err != nil {
		return nil, err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "scratch", Path: id, Actor: user.Name, ActorID: user.ID})
	return c.ScratchNote(ctx, ws, id)
}

// SaveScratchNote stores a note's text, as typed. The others in the
// Scratchpad hear of it only when its title changes.
func (c *Core) SaveScratchNote(ctx context.Context, ws *store.Workspace, user *store.User, id, content string) (*store.ScratchNote, error) {
	if len(content) > maxInlineText {
		return nil, invalid("the note is larger than %d MB", maxInlineText>>20)
	}
	before, err := c.ScratchNote(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if before.MovedAt != nil {
		return nil, invalid("this note was moved to the pages and can no longer be changed here")
	}
	title := scratchTitle(content)
	if err := c.Store.UpdateScratchNote(ctx, ws.ID, id, user.ID, title, content); err != nil {
		return nil, err
	}
	// Everyone reading the note follows its text; lists of notes only its title.
	c.emit(Event{WorkspaceID: ws.ID, Type: "scratch", Path: id, Actor: user.Name, ActorID: user.ID, TextOnly: title == before.Title})
	return c.ScratchNote(ctx, ws, id)
}

// DeleteScratchNote throws a note away: its author or a workspace administrator may.
func (c *Core) DeleteScratchNote(ctx context.Context, ws *store.Workspace, user *store.User, id string) error {
	n, err := c.ScratchNote(ctx, ws, id)
	if err != nil {
		return err
	}
	if ws.Role != "admin" && (n.CreatedBy == nil || *n.CreatedBy != user.ID) {
		return forbidden("only %s, who started this note, or a workspace administrator can delete it", nameOr(n.CreatedByName, "the person"))
	}
	if err := c.Store.DeleteScratchNote(ctx, ws.ID, id); err != nil {
		return err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "scratch", Path: id, Actor: user.Name, ActorID: user.ID, Gone: true})
	return nil
}

func nameOr(name, fallback string) string {
	if name == "" {
		return fallback
	}
	return name
}

// ScratchMoveResult is what a note became.
type ScratchMoveResult struct {
	Path     string          `json:"path"`
	Commit   string          `json:"commit,omitempty"`   // saved as a page
	Proposal *ProposalDetail `json:"proposal,omitempty"` // or proposed, in a reviewed folder
}

// MoveScratchNote makes a note a page at target. Where the folder's
// reviewers must approve changes (or when asked to), it becomes a proposal
// instead. The note stays, read only, pointing at the result.
func (c *Core) MoveScratchNote(ctx context.Context, ws *store.Workspace, actor Actor, id, target, message string, propose bool) (*ScratchMoveResult, error) {
	target, err := CleanPath(target)
	if err != nil {
		return nil, err
	}
	if !markdown.IsMarkdown(target) {
		return nil, invalid("a note becomes a Markdown page: the name must end in .md")
	}
	n, err := c.ScratchNote(ctx, ws, id)
	if err != nil {
		return nil, err
	}
	if n.MovedAt != nil {
		return nil, invalid("this note was already moved to %s", *n.MovedTo)
	}
	repo := c.Repo(ws)
	head, err := repo.Head(MainBranch)
	if err != nil {
		return nil, err
	}
	if repo.Exists(head, target) {
		return nil, invalid("%s already exists. Choose another name or folder.", target)
	}
	content := string(relinkFromTop(target, []byte(n.Content)))
	if strings.TrimSpace(message) == "" {
		message = "Add " + target + " from the Scratchpad"
	}
	req := SaveRequest{Base: head, Message: message, Changes: []Change{{Path: target, Content: &content}}}

	res := &ScratchMoveResult{Path: target}
	if !propose {
		res.Commit, err = c.Save(ctx, ws, actor, req)
		var needsReview *ReviewError
		if errors.As(err, &needsReview) {
			propose = true // the folder is reviewed: propose it instead
			res.Commit = ""
		} else if err != nil {
			return nil, err
		}
	}
	if propose {
		p, err := c.Propose(ctx, ws, actor, n.Title, "Moved from the Scratchpad.", req)
		if err != nil {
			return nil, err
		}
		res.Proposal = p
	}
	var number *int
	if res.Proposal != nil {
		number = &res.Proposal.Number
	}
	if err := c.Store.MarkScratchNoteMoved(ctx, ws.ID, id, actor.User.ID, target, number); err != nil {
		return nil, err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "scratch", Path: id, Actor: actor.User.Name, ActorID: actor.User.ID})
	return res, nil
}

// relinkFromTop rewrites the relative links of a note, written as if it sat
// at the top of the workspace, to work from target.
func relinkFromTop(target string, content []byte) []byte {
	if path.Dir(target) == "." {
		return content
	}
	return markdown.RewriteLinks(content, func(dest string) (string, bool) {
		linked, fragment, external := resolveLink("note.md", dest)
		if external || linked == "" || strings.HasPrefix(dest, "/") || strings.HasPrefix(dest, "#") {
			return "", false
		}
		out := encodeLink(relativeLink(target, linked))
		if fragment != "" {
			out += "#" + fragment
		}
		return out, true
	})
}

// ---- folders ----------------------------------------------------------------------

const (
	maxScratchFolderName  = 100
	maxScratchFolderDepth = 6
)

// cleanScratchFolder tidies a folder path ("Planning / Q1" becomes
// "Planning/Q1") and checks it. "" is the top, if top is allowed.
func cleanScratchFolder(p string, top bool) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		if top {
			return "", nil
		}
		return "", invalid("a folder needs a name")
	}
	parts := strings.Split(p, "/")
	if len(parts) > maxScratchFolderDepth {
		return "", invalid("folders can be at most %d deep", maxScratchFolderDepth)
	}
	for i, part := range parts {
		part = strings.Join(strings.Fields(part), " ")
		switch {
		case part == "":
			return "", invalid("a folder name cannot be empty")
		case len([]rune(part)) > maxScratchFolderName:
			return "", invalid("a folder name can be at most %d characters", maxScratchFolderName)
		case strings.IndexFunc(part, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0:
			return "", invalid("a folder name cannot hold control characters")
		}
		parts[i] = part
	}
	return strings.Join(parts, "/"), nil
}

// withParents is a folder and the folders it is in, outermost first.
func withParents(folder string) []string {
	var out []string
	for i, r := range folder {
		if r == '/' {
			out = append(out, folder[:i])
		}
	}
	return append(out, folder)
}

// ScratchFolders lists every folder in the Scratchpad: those kept, and
// those notes are in, with the folders they are in, sorted.
func (c *Core) ScratchFolders(ctx context.Context, ws *store.Workspace, notes []*store.ScratchNote) ([]string, error) {
	kept, err := c.Store.ScratchFolders(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, f := range kept {
		for _, p := range withParents(f) {
			seen[p] = true
		}
	}
	for _, n := range notes {
		if n.Folder != "" {
			for _, p := range withParents(n.Folder) {
				seen[p] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	// Case does not count, except to keep "Ideas" and "ideas" in the same order every time.
	sort.Slice(out, func(i, j int) bool {
		if a, b := strings.ToLower(out[i]), strings.ToLower(out[j]); a != b {
			return a < b
		}
		return out[i] < out[j]
	})
	return out, nil
}

func (c *Core) scratchChanged(ws *store.Workspace, user *store.User) {
	c.emit(Event{WorkspaceID: ws.ID, Type: "scratch", Actor: user.Name, ActorID: user.ID})
}

// MoveScratchNoteToFolder puts a note in another folder ("" for the top).
func (c *Core) MoveScratchNoteToFolder(ctx context.Context, ws *store.Workspace, user *store.User, id, folder string) (*store.ScratchNote, error) {
	folder, err := cleanScratchFolder(folder, true)
	if err != nil {
		return nil, err
	}
	if _, err := c.ScratchNote(ctx, ws, id); err != nil {
		return nil, err
	}
	if folder != "" {
		if err := c.Store.AddScratchFolders(ctx, ws.ID, user.ID, withParents(folder)); err != nil {
			return nil, err
		}
	}
	if err := c.Store.SetScratchNoteFolder(ctx, ws.ID, id, folder); err != nil {
		return nil, err
	}
	c.scratchChanged(ws, user)
	return c.ScratchNote(ctx, ws, id)
}

// CreateScratchFolder makes a folder, and the folders it is in.
func (c *Core) CreateScratchFolder(ctx context.Context, ws *store.Workspace, user *store.User, folder string) (string, error) {
	folder, err := cleanScratchFolder(folder, false)
	if err != nil {
		return "", err
	}
	if exists, _, err := c.Store.ScratchFolderUsed(ctx, ws.ID, folder); err != nil {
		return "", err
	} else if exists {
		return "", invalid("there is already a folder %q", folder)
	}
	if err := c.Store.AddScratchFolders(ctx, ws.ID, user.ID, withParents(folder)); err != nil {
		return "", err
	}
	c.scratchChanged(ws, user)
	return folder, nil
}

// RenameScratchFolder renames or moves a folder, with its notes and folders.
func (c *Core) RenameScratchFolder(ctx context.Context, ws *store.Workspace, user *store.User, from, to string) (string, error) {
	from, err := cleanScratchFolder(from, false)
	if err != nil {
		return "", err
	}
	if to, err = cleanScratchFolder(to, false); err != nil {
		return "", err
	}
	if to == from {
		return to, nil
	}
	if strings.HasPrefix(to, from+"/") {
		return "", invalid("a folder cannot go into itself")
	}
	if exists, _, err := c.Store.ScratchFolderUsed(ctx, ws.ID, from); err != nil {
		return "", err
	} else if !exists {
		return "", fmt.Errorf("%w: folder %s", ErrNotFound, from)
	}
	// A different case of the same name is a rename, not a clash.
	if !strings.EqualFold(to, from) {
		if exists, _, err := c.Store.ScratchFolderUsed(ctx, ws.ID, to); err != nil {
			return "", err
		} else if exists {
			return "", invalid("there is already a folder %q", to)
		}
	}
	if err := c.Store.RenameScratchFolder(ctx, ws.ID, from, to); err != nil {
		return "", err
	}
	if err := c.Store.AddScratchFolders(ctx, ws.ID, user.ID, withParents(to)); err != nil {
		return "", err
	}
	c.scratchChanged(ws, user)
	return to, nil
}

// DeleteScratchFolder removes an empty folder: one with no notes still being written in it.
func (c *Core) DeleteScratchFolder(ctx context.Context, ws *store.Workspace, user *store.User, folder string) error {
	folder, err := cleanScratchFolder(folder, false)
	if err != nil {
		return err
	}
	exists, open, err := c.Store.ScratchFolderUsed(ctx, ws.ID, folder)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: folder %s", ErrNotFound, folder)
	}
	if open > 0 {
		return invalid("%s still has %d note%s; move or delete them first", folder, open, map[bool]string{true: "", false: "s"}[open == 1])
	}
	if err := c.Store.DeleteScratchFolder(ctx, ws.ID, folder); err != nil {
		return err
	}
	c.scratchChanged(ws, user)
	return nil
}
