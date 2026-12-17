package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"see-also/internal/gitstore"
	"see-also/internal/store"
)

// A proposal is a set of changes on its own branch that a person reviews and
// then merges or discards. Agents write to proposals unless their token
// allows writing directly.

type ProposalDetail struct {
	*store.Proposal
	Head    string                `json:"head"`    // newest commit of the proposal
	Base    string                `json:"base"`    // the workspace version it started from
	Changes []gitstore.PathChange `json:"changes"` // files it adds, modifies or deletes
}

func (c *Core) proposalDetail(ws *store.Workspace, p *store.Proposal) *ProposalDetail {
	d := &ProposalDetail{Proposal: p, Changes: []gitstore.PathChange{}}
	if p.Status != "open" {
		return d
	}
	repo := c.Repo(ws)
	d.Head, _ = repo.Head(p.Branch)
	main, _ := repo.Head(MainBranch)
	if d.Head == "" || main == "" {
		return d
	}
	d.Base = repo.MergeBase(main, d.Head)
	if d.Base != "" && d.Base != d.Head {
		if changes, err := repo.ChangedPaths(d.Base, d.Head); err == nil && changes != nil {
			d.Changes = changes
		}
	}
	return d
}

// CreateProposal opens a proposal starting from the current workspace version.
func (c *Core) CreateProposal(ctx context.Context, ws *store.Workspace, actor Actor, title, description string) (*ProposalDetail, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, invalid("a proposal needs a title")
	}
	repo := c.Repo(ws)
	head, err := repo.Head(MainBranch)
	if err != nil {
		return nil, err
	}
	p, err := c.Store.CreateProposal(ctx, ws.ID, title, strings.TrimSpace(description), actor.User.ID, actor.Via)
	if err != nil {
		return nil, err
	}
	if err := repo.SetHead(p.Branch, head, ""); err != nil {
		return nil, err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "proposal", Actor: actor.User.Name, ActorID: actor.User.ID, Via: actor.Via})
	return c.proposalDetail(ws, p), nil
}

// Proposal finds a proposal by id or number.
func (c *Core) Proposal(ctx context.Context, ws *store.Workspace, idOrNumber string) (*ProposalDetail, error) {
	p, err := c.Store.GetProposal(ctx, ws.ID, strings.TrimPrefix(strings.TrimSpace(idOrNumber), "#"))
	if err == store.ErrNotFound {
		return nil, fmt.Errorf("%w: proposal %s", ErrNotFound, idOrNumber)
	}
	if err != nil {
		return nil, err
	}
	return c.proposalDetail(ws, p), nil
}

// OpenProposalBranch returns the branch of an open proposal, for the person
// to write to. Only its author or a workspace administrator may: a proposal
// counts its author's approval, so changes added by anyone else would get
// past review on that approval.
func (c *Core) OpenProposalBranch(ctx context.Context, ws *store.Workspace, user *store.User, idOrNumber string) (string, error) {
	p, err := c.Proposal(ctx, ws, idOrNumber)
	if err != nil {
		return "", err
	}
	if p.Status != "open" {
		return "", invalid("proposal #%d is already %s", p.Number, p.Status)
	}
	if author, err := c.Store.ProposalAuthor(ctx, p.ID); err == nil && author.ID != user.ID && !c.Person(ctx, ws, user).Admin {
		return "", fmt.Errorf("%w: only %s, who opened proposal #%d, can change it; open a proposal of your own", ErrForbidden, author.Name, p.Number)
	}
	return p.Branch, nil
}

// OwnOpenProposalBranches lists the branches of the open proposals the person opened.
func (c *Core) OwnOpenProposalBranches(ctx context.Context, ws *store.Workspace, user *store.User) ([]string, error) {
	open, err := c.Store.ListProposals(ctx, ws.ID, "open")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range open {
		if author, err := c.Store.ProposalAuthor(ctx, p.ID); err == nil && author.ID == user.ID {
			out = append(out, p.Branch)
		}
	}
	return out, nil
}

// Proposals lists proposals; status "" means all of them.
func (c *Core) Proposals(ctx context.Context, ws *store.Workspace, status string) ([]*ProposalDetail, error) {
	proposals, err := c.Store.ListProposals(ctx, ws.ID, status)
	if err != nil {
		return nil, err
	}
	out := make([]*ProposalDetail, 0, len(proposals))
	for _, p := range proposals {
		out = append(out, c.proposalDetail(ws, p))
	}
	return out, nil
}

// MergeProposal makes the proposal's changes part of the workspace. Changes
// to the same lines as a newer workspace version give a *ConflictError.
func (c *Core) MergeProposal(ctx context.Context, ws *store.Workspace, actor Actor, idOrNumber, seen string) (string, error) {
	p, err := c.Proposal(ctx, ws, idOrNumber)
	if err != nil {
		return "", err
	}
	if p.Status != "open" {
		return "", invalid("proposal #%d is already %s", p.Number, p.Status)
	}
	if p.Head == "" || len(p.Changes) == 0 {
		return "", invalid("proposal #%d has no changes to merge", p.Number)
	}
	if err := checkSeen(p, seen); err != nil {
		return "", err
	}
	// Reviewed paths need their reviewers' approval. A reviewer who merges
	// approves by doing so.
	st, err := c.Review(ctx, ws, p, actor.User)
	if err != nil {
		return "", err
	}
	if !st.Ready && st.CanApprove && !st.ChangesRequested {
		if err := c.Store.PutReview(ctx, p.ID, actor.User.ID, "approved", p.Head); err != nil {
			return "", err
		}
		if st, err = c.Review(ctx, ws, p, actor.User); err != nil {
			return "", err
		}
	}
	if !st.Ready {
		return "", fmt.Errorf("%w: proposal #%d cannot be merged yet. %s", ErrForbidden, p.Number, st.Blocked)
	}
	repo := c.Repo(ws)
	commit, err := repo.MergeInto(MainBranch, p.Head, actor.author(), fmt.Sprintf("Merge proposal #%d: %s", p.Number, p.Title))
	if err != nil {
		var conflict *gitstore.ConflictError
		if errors.As(err, &conflict) {
			return "", &ConflictError{Head: conflict.Head, Paths: conflict.Paths}
		}
		return "", err
	}
	if err := c.Store.CloseProposal(ctx, p.ID, "merged", actor.User.ID, commit); err != nil {
		return "", err
	}
	repo.DeleteBranch(p.Branch)
	for _, ch := range p.Changes {
		c.Store.DeleteDraft(ctx, ws.ID, ch.Path)
	}
	c.HeadChanged(ctx, ws, actor, "merge proposal", fmt.Sprintf("#%d %s", p.Number, p.Title))
	c.emit(Event{WorkspaceID: ws.ID, Type: "proposal"})
	return commit, nil
}

// DiscardProposal closes the proposal without applying it.
func (c *Core) DiscardProposal(ctx context.Context, ws *store.Workspace, actor Actor, idOrNumber string) error {
	p, err := c.Proposal(ctx, ws, idOrNumber)
	if err != nil {
		return err
	}
	if p.Status != "open" {
		return invalid("proposal #%d is already %s", p.Number, p.Status)
	}
	// Its author, someone who reviews it, or an administrator.
	if st, err := c.Review(ctx, ws, p, actor.User); err != nil {
		return err
	} else if !st.IsAuthor && !st.CanApprove && !st.IsReviewer && !c.Person(ctx, ws, actor.User).Admin {
		return fmt.Errorf("%w: only whoever opened proposal #%d, its reviewers or an administrator can discard it", ErrForbidden, p.Number)
	}
	if err := c.Store.CloseProposal(ctx, p.ID, "discarded", actor.User.ID, ""); err != nil {
		return err
	}
	c.Repo(ws).DeleteBranch(p.Branch)
	c.emit(Event{WorkspaceID: ws.ID, Type: "proposal"})
	return nil
}
