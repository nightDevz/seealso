package core

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"see-also/internal/store"
)

// Comments are threads on a passage of a page, or on a proposal. They are
// kept in Postgres, not in git: they are a conversation about the content,
// not part of it. A thread on a page remembers the passage by its text and
// a little text on each side, so the web app can find it again after the
// page changes, and say so when it cannot.

const (
	maxCommentLength = 10_000
	maxQuoteLength   = 2_000
	maxContextLength = 200
)

// Commenter is who is commenting, and what their role lets them do.
type Commenter struct {
	User *store.User
	Role string // viewer, editor, admin
}

func (c Commenter) moderates() bool { return c.Role == "admin" }

func cleanBody(body string) (string, error) {
	body = strings.TrimSpace(body)
	switch {
	case body == "":
		return "", invalid("a comment needs some text")
	case utf8.RuneCountInString(body) > maxCommentLength:
		return "", invalid("a comment can be at most %d characters", maxCommentLength)
	}
	return body, nil
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Threads lists the threads on a page (path) or a proposal, and marks them
// read for the person asking.
func (c *Core) Threads(ctx context.Context, ws *store.Workspace, user *store.User, path, proposal string) ([]*store.Thread, error) {
	proposalID := ""
	if proposal != "" {
		p, err := c.Proposal(ctx, ws, proposal)
		if err != nil {
			return nil, err
		}
		proposalID = p.ID
	} else if path == "" {
		return nil, invalid("say which page or proposal")
	}
	threads, err := c.Store.Threads(ctx, ws.ID, user.ID, path, proposalID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(threads))
	for i, t := range threads {
		ids[i] = t.ID
	}
	c.Store.MarkThreadsRead(ctx, user.ID, ids)
	if threads == nil {
		threads = []*store.Thread{}
	}
	return threads, nil
}

// NewThread is a first comment and what it is about.
type NewThread struct {
	Path     string `json:"path"`
	Proposal string `json:"proposal"` // number, for a thread on a proposal
	Quote    string `json:"quote"`    // the passage, as text
	Prefix   string `json:"prefix"`   // text just before it
	Suffix   string `json:"suffix"`   // text just after it
	Commit   string `json:"commit"`   // the version the passage was read in
	Body     string `json:"body"`
}

func (c *Core) CreateThread(ctx context.Context, ws *store.Workspace, who Commenter, in NewThread) (*store.Thread, error) {
	body, err := cleanBody(in.Body)
	if err != nil {
		return nil, err
	}
	body, mentioned, err := c.resolveMentions(ctx, ws, body)
	if err != nil {
		return nil, err
	}
	t := store.NewThread{Quote: strings.TrimSpace(clip(in.Quote, maxQuoteLength)), Prefix: clip(in.Prefix, maxContextLength), Suffix: clip(in.Suffix, maxContextLength), Commit: in.Commit}
	event := Event{WorkspaceID: ws.ID, Type: "comments", Actor: who.User.Name, ActorID: who.User.ID}
	if in.Proposal != "" {
		p, err := c.Proposal(ctx, ws, in.Proposal)
		if err != nil {
			return nil, err
		}
		t.ProposalID, t.Quote, t.Prefix, t.Suffix = p.ID, "", "", ""
		event.Path = "proposal:" + p.ID
	} else {
		p, err := CleanPath(in.Path)
		if err != nil {
			return nil, err
		}
		repo := c.Repo(ws)
		head, _ := repo.Head(MainBranch)
		if head == "" || !repo.Exists(head, p) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
		}
		t.Path, event.Path = p, p
	}
	id, commentID, err := c.Store.CreateThread(ctx, ws.ID, who.User.ID, t, body)
	if err != nil {
		return nil, err
	}
	if err := c.Store.SetMentions(ctx, commentID, id, who.User.ID, mentioned); err != nil {
		return nil, err
	}
	c.emit(event)
	return c.thread(ctx, ws, who.User, id)
}

// thread returns one thread with its comments.
func (c *Core) thread(ctx context.Context, ws *store.Workspace, user *store.User, id string) (*store.Thread, error) {
	t, err := c.Store.Thread(ctx, ws.ID, id)
	if err == store.ErrNotFound {
		return nil, fmt.Errorf("%w: comment thread", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	all, err := c.Store.Threads(ctx, ws.ID, user.ID, t.Path, t.ProposalID)
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	return t, nil
}

func (c *Core) threadEvent(ws *store.Workspace, t *store.Thread, user *store.User) {
	e := Event{WorkspaceID: ws.ID, Type: "comments", Path: t.Path, Actor: user.Name, ActorID: user.ID}
	if t.ProposalID != "" {
		e.Path = "proposal:" + t.ProposalID
	}
	c.emit(e)
}

func (c *Core) Reply(ctx context.Context, ws *store.Workspace, who Commenter, threadID, body string) (*store.Thread, error) {
	body, err := cleanBody(body)
	if err != nil {
		return nil, err
	}
	t, err := c.thread(ctx, ws, who.User, threadID)
	if err != nil {
		return nil, err
	}
	body, mentioned, err := c.resolveMentions(ctx, ws, body)
	if err != nil {
		return nil, err
	}
	commentID, err := c.Store.AddComment(ctx, t.ID, who.User.ID, body)
	if err != nil {
		return nil, err
	}
	if err := c.Store.SetMentions(ctx, commentID, t.ID, who.User.ID, mentioned); err != nil {
		return nil, err
	}
	// Writing in a resolved thread opens it again: there is something to talk about.
	if t.Status == "resolved" {
		c.Store.SetThreadStatus(ctx, t.ID, who.User.ID, false)
	}
	c.threadEvent(ws, t, who.User)
	return c.thread(ctx, ws, who.User, t.ID)
}

// Resolve closes a thread, or opens it again. Whoever started it, and
// anyone who can edit, may.
func (c *Core) Resolve(ctx context.Context, ws *store.Workspace, who Commenter, threadID string, resolved bool) (*store.Thread, error) {
	t, err := c.thread(ctx, ws, who.User, threadID)
	if err != nil {
		return nil, err
	}
	if who.Role == "viewer" {
		if creator, _ := c.Store.ThreadCreator(ctx, t.ID); creator != who.User.ID {
			return nil, fmt.Errorf("%w: only whoever started this thread, or someone who can edit, can resolve it", ErrForbidden)
		}
	}
	if err := c.Store.SetThreadStatus(ctx, t.ID, who.User.ID, resolved); err != nil {
		return nil, err
	}
	c.threadEvent(ws, t, who.User)
	return c.thread(ctx, ws, who.User, t.ID)
}

// EditComment changes the text of one's own comment.
func (c *Core) EditComment(ctx context.Context, ws *store.Workspace, who Commenter, commentID, body string) (*store.Thread, error) {
	body, err := cleanBody(body)
	if err != nil {
		return nil, err
	}
	ci, err := c.commentIn(ctx, ws, commentID)
	if err != nil {
		return nil, err
	}
	if ci.AuthorID != who.User.ID {
		return nil, fmt.Errorf("%w: you can only edit your own comments", ErrForbidden)
	}
	body, mentioned, err := c.resolveMentions(ctx, ws, body)
	if err != nil {
		return nil, err
	}
	if err := c.Store.EditComment(ctx, commentID, body); err != nil {
		return nil, err
	}
	if err := c.Store.SetMentions(ctx, commentID, ci.ThreadID, who.User.ID, mentioned); err != nil {
		return nil, err
	}
	t, err := c.thread(ctx, ws, who.User, ci.ThreadID)
	if err == nil {
		c.threadEvent(ws, t, who.User)
	}
	return t, err
}

// DeleteComment removes a comment: one's own, or anyone's for an
// administrator. Deleting the first comment deletes the thread. Returns the
// thread, or nil if it is gone.
func (c *Core) DeleteComment(ctx context.Context, ws *store.Workspace, who Commenter, commentID string) (*store.Thread, error) {
	ci, err := c.commentIn(ctx, ws, commentID)
	if err != nil {
		return nil, err
	}
	if ci.AuthorID != who.User.ID && !who.moderates() {
		return nil, fmt.Errorf("%w: you can only delete your own comments", ErrForbidden)
	}
	t, err := c.thread(ctx, ws, who.User, ci.ThreadID)
	if err != nil {
		return nil, err
	}
	if ci.First {
		for _, cm := range t.Comments {
			if cm.AuthorID != who.User.ID && !who.moderates() {
				return nil, fmt.Errorf("%w: others have replied; resolve the thread instead, or delete only your own replies", ErrForbidden)
			}
		}
		if err := c.Store.DeleteThread(ctx, t.ID); err != nil {
			return nil, err
		}
		c.threadEvent(ws, t, who.User)
		return nil, nil
	}
	if err := c.Store.DeleteComment(ctx, commentID); err != nil {
		return nil, err
	}
	c.threadEvent(ws, t, who.User)
	return c.thread(ctx, ws, who.User, t.ID)
}

func (c *Core) commentIn(ctx context.Context, ws *store.Workspace, commentID string) (*store.CommentInfo, error) {
	ci, err := c.Store.CommentInfo(ctx, commentID)
	if err != nil || ci.WorkspaceID != ws.ID {
		return nil, fmt.Errorf("%w: comment", ErrNotFound)
	}
	return ci, nil
}

// Inbox is what is waiting for someone in a workspace.
type Inbox struct {
	Reviews []*ProposalDetail   `json:"reviews"` // proposals waiting for their approval
	Threads []store.InboxThread `json:"threads"` // threads they are in, with replies they have not read
}

func (c *Core) Inbox(ctx context.Context, ws *store.Workspace, user *store.User) (*Inbox, error) {
	reviews, err := c.ProposalsToReview(ctx, ws, user)
	if err != nil {
		return nil, err
	}
	threads, err := c.Store.UnreadThreads(ctx, ws.ID, user.ID)
	if err != nil {
		return nil, err
	}
	in := &Inbox{Reviews: reviews, Threads: threads}
	if in.Reviews == nil {
		in.Reviews = []*ProposalDetail{}
	}
	if in.Threads == nil {
		in.Threads = []store.InboxThread{}
	}
	return in, nil
}
