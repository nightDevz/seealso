package core

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"see-also/internal/gitstore"
	"see-also/internal/store"
)

func urlUnescape(s string) (string, error) { return url.PathUnescape(s) }

// How long an edit lock survives without a sign of life from its holder.
const lockTTL = 45 * time.Second

// Editor is the person currently holding a draft's edit lock.
type Editor struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DraftState struct {
	Path       string    `json:"path"`
	BaseCommit string    `json:"base_commit"`
	Content    string    `json:"content"`
	Conflicts  int       `json:"conflicts"` // regions marked <<<<<<< that need resolving
	Merged     bool      `json:"merged"`    // an outside change was just folded in; reload the content
	Changed    bool      `json:"changed"`   // the draft differs from the saved document
	Editor     *Editor   `json:"editor"`    // who wrote it last and is still here, if anyone
	Exclusive  bool      `json:"exclusive"` // the editor holds it alone: no one else may write it
	UpdatedAt  time.Time `json:"updated_at"`
}

// PutDraftOptions says how the writer wants to hold the draft.
type PutDraftOptions struct {
	// TakeOver writes the draft although someone else is editing it, which
	// ends their editing.
	TakeOver bool
	// Shared writes the draft as one of possibly several people editing the
	// page together, in the live document. Without it the writer holds the
	// draft alone (the Markdown source editor, settling clashes), and others
	// are kept out until they let go.
	Shared bool
}

// LockedError means someone else is editing the document right now.
type LockedError struct{ Editor Editor }

func (e *LockedError) Error() string {
	return fmt.Sprintf("%s is editing this document", e.Editor.Name)
}

func activeEditor(d *store.Draft) *Editor {
	if d.EditorID == nil || d.EditorSeenAt == nil || time.Since(*d.EditorSeenAt) > lockTTL {
		return nil
	}
	name := ""
	if d.EditorName != nil {
		name = *d.EditorName
	}
	return &Editor{ID: *d.EditorID, Name: name}
}

func draftState(d *store.Draft) *DraftState {
	ed := activeEditor(d)
	return &DraftState{Path: d.Path, BaseCommit: d.BaseCommit, Content: d.Content, Conflicts: d.Conflicts,
		Editor: ed, Exclusive: ed != nil && d.Exclusive, UpdatedAt: d.UpdatedAt}
}

// HeldByAnother reports who holds the draft alone, if it is not the user.
func (c *Core) HeldByAnother(ctx context.Context, wsID, p, userID string) *Editor {
	d, err := c.Store.GetDraft(ctx, wsID, p)
	if err != nil {
		return nil
	}
	if ed := activeEditor(d); ed != nil && ed.ID != userID && d.Exclusive {
		return ed
	}
	return nil
}

// GetDraft returns the unsaved draft of a document, or ErrNotFound.
func (c *Core) GetDraft(ctx context.Context, ws *store.Workspace, p string) (*DraftState, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	d, err := c.Store.GetDraft(ctx, ws.ID, p)
	if err == store.ErrNotFound {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	st := draftState(d)
	st.Changed = c.draftChanged(ws, d)
	return st, nil
}

// draftChanged reports whether a draft differs from the saved document. A
// draft that does not is only someone having the document open for editing.
func (c *Core) draftChanged(ws *store.Workspace, d *store.Draft) bool {
	repo := c.Repo(ws)
	head, err := repo.Head(MainBranch)
	if err != nil {
		return true
	}
	return d.Content != string(repo.ReadFileOrEmpty(head, d.Path))
}

// ListDrafts returns every unsaved draft in the workspace, without content.
func (c *Core) ListDrafts(ctx context.Context, ws *store.Workspace) ([]*DraftState, error) {
	drafts, err := c.Store.ListDrafts(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	out := make([]*DraftState, 0, len(drafts))
	for _, d := range drafts {
		st := draftState(d)
		st.Changed = c.draftChanged(ws, d)
		st.Content = ""
		out = append(out, st)
	}
	return out, nil
}

// PutDraft stores the editor's current text. base is the commit that text
// started from. If the file has changed in the workspace since then (a pull,
// an agent, a save from elsewhere), the change is merged into the draft and
// the merged text is returned with Merged set, so the editor can reload it.
//
// Several people may write a shared draft; one who holds it alone keeps the
// others out, and a writer who wants it alone must wait for the others, or
// take over. Either gives a *LockedError.
func (c *Core) PutDraft(ctx context.Context, ws *store.Workspace, user *store.User, p, content, base string, opts PutDraftOptions) (*DraftState, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	if len(content) > maxInlineText {
		return nil, invalid("the document is larger than %d MB", maxInlineText>>20)
	}
	existing, err := c.Store.GetDraft(ctx, ws.ID, p)
	if err != nil && err != store.ErrNotFound {
		return nil, err
	}
	if err == nil {
		if ed := activeEditor(existing); ed != nil && ed.ID != user.ID && !opts.TakeOver && (existing.Exclusive || !opts.Shared) {
			return nil, &LockedError{Editor: *ed}
		}
	}

	repo := c.Repo(ws)
	head, err := repo.Head(MainBranch)
	if err != nil {
		return nil, err
	}
	if base != "" {
		if resolved, _ := repo.Resolve(base); resolved == "" || !repo.IsAncestor(resolved, head) {
			return nil, invalid("the version this draft is based on (%s) is not part of the workspace's history", base)
		} else {
			base = resolved
		}
	}

	state := &DraftState{Path: p, BaseCommit: head, Content: content, Editor: &Editor{ID: user.ID, Name: user.Name}, Exclusive: !opts.Shared}
	if base != head {
		atBase := repo.ReadFileOrEmpty(base, p)
		atHead := repo.ReadFileOrEmpty(head, p)
		if string(atBase) != string(atHead) {
			merged, conflicts, err := gitstore.MergeFile(atBase, []byte(content), atHead)
			if err != nil {
				return nil, err
			}
			state.Content, state.Conflicts = string(merged), conflicts
			state.Merged = state.Content != content
		}
	}
	if err := c.Store.PutDraft(ctx, ws.ID, p, state.BaseCommit, state.Content, state.Conflicts, user.ID, state.Exclusive); err != nil {
		return nil, err
	}
	state.UpdatedAt = time.Now()
	saved := string(repo.ReadFileOrEmpty(head, p))
	state.Changed = state.Content != saved
	// Tell the others when someone starts editing, and when a draft first
	// differs from the saved page (or no longer does). Not on every keystroke.
	wasChanged := existing != nil && existing.Content != saved
	if existing == nil || activeEditor(existing) == nil || activeEditor(existing).ID != user.ID || wasChanged != state.Changed {
		c.emit(Event{WorkspaceID: ws.ID, Type: "draft", Path: p, Actor: user.Name, ActorID: user.ID})
	}
	return state, nil
}

// DiscardDraft throws the unsaved draft away.
func (c *Core) DiscardDraft(ctx context.Context, ws *store.Workspace, user *store.User, p string) error {
	p, err := CleanPath(p)
	if err != nil {
		return err
	}
	if existing, err := c.Store.GetDraft(ctx, ws.ID, p); err == nil {
		if ed := activeEditor(existing); ed != nil && ed.ID != user.ID && existing.Exclusive {
			return &LockedError{Editor: *ed}
		}
	}
	if err := c.Store.DeleteDraft(ctx, ws.ID, p); err != nil {
		return err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "draft", Path: p, Actor: user.Name, ActorID: user.ID, Gone: true})
	return nil
}

// TouchDraft keeps userID's edit lock on a document alive.
func (c *Core) TouchDraft(ctx context.Context, wsID, p, userID string) {
	c.Store.TouchDraft(ctx, wsID, p, userID)
}

// ReleaseDrafts drops every edit lock the user holds, for example when they
// close the tab. Drafts with changes in them are kept.
func (c *Core) ReleaseDrafts(ctx context.Context, wsID, userID string) {
	// A draft that says the same as the saved page was only holding the lock.
	if ws, err := c.Store.WorkspaceByID(ctx, wsID); err == nil {
		if drafts, err := c.Store.ListDrafts(ctx, wsID); err == nil {
			for _, d := range drafts {
				if d.EditorID != nil && *d.EditorID == userID && !c.draftChanged(ws, d) {
					c.Store.DeleteDraft(ctx, wsID, d.Path)
				}
			}
		}
	}
	c.Store.ReleaseDrafts(ctx, wsID, userID)
	c.emit(Event{WorkspaceID: wsID, Type: "draft"})
}
