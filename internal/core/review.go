package core

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"see-also/internal/review"
	"see-also/internal/store"
)

// Folders can need review: the workspace's reviewer rules (review.File) name
// who approves changes to them. A change to a reviewed path reaches the main
// branch only from one of its reviewers, or as a proposal they approve.

// ReviewError says that a change needs a reviewer's approval: the person
// making it may not make it alone. It should be proposed instead.
type ReviewError struct {
	Unmet []review.Requirement `json:"unmet"`
}

func (e *ReviewError) Error() string {
	parts := make([]string, 0, len(e.Unmet))
	for i, u := range e.Unmet {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(e.Unmet)-3))
			break
		}
		parts = append(parts, fmt.Sprintf("%s needs approval by %s", u.Path, u.Describe()))
	}
	return strings.Join(parts, "; ") + ". Propose the change instead, and a reviewer will be asked."
}

// Rules returns the workspace's reviewer rules, as they are on the main branch.
func (c *Core) Rules(ws *store.Workspace) (review.Rules, error) {
	repo := c.Repo(ws)
	head, err := repo.Head(MainBranch)
	if err != nil || head == "" {
		return review.Rules{}, err
	}
	c.mu.Lock()
	cached, ok := c.rules[ws.ID]
	c.mu.Unlock()
	if ok && cached.head == head {
		return cached.rules, nil
	}
	var rules review.Rules
	if repo.Exists(head, review.File) {
		src, err := repo.ReadFile(head, review.File)
		if err != nil {
			return review.Rules{}, err
		}
		rules = review.Parse(src)
	}
	c.mu.Lock()
	if c.rules == nil {
		c.rules = map[string]cachedRules{}
	}
	c.rules[ws.ID] = cachedRules{head, rules}
	c.mu.Unlock()
	return rules, nil
}

type cachedRules struct {
	head  string
	rules review.Rules
}

// Person describes a user for the reviewer rules.
func (c *Core) Person(ctx context.Context, ws *store.Workspace, u *store.User) review.Person {
	role, _ := c.Store.Role(ctx, u, ws)
	return review.Person{Email: u.Email, Admin: role == "admin"}
}

func (c *Core) checkReview(ctx context.Context, ws *store.Workspace, actor Actor, paths []string) error {
	if actor.User == nil || actor.Via == "sync" {
		return nil // a pull from GitHub: reviewed there, if anywhere
	}
	rules, err := c.Rules(ws)
	if err != nil {
		return err
	}
	if unmet := review.Unmet(rules.Required(paths), c.Person(ctx, ws, actor.User)); len(unmet) > 0 {
		return &ReviewError{Unmet: unmet}
	}
	return nil
}

// ReviewersOf says who reviews a path, and whether this user needs one of them.
func (c *Core) ReviewersOf(ctx context.Context, ws *store.Workspace, u *store.User, paths []string) ([]review.Requirement, bool, error) {
	rules, err := c.Rules(ws)
	if err != nil {
		return nil, false, err
	}
	reqs := rules.Required(paths)
	if reqs == nil {
		reqs = []review.Requirement{}
	}
	return reqs, len(review.Unmet(reqs, c.Person(ctx, ws, u))) > 0, nil
}

// SaveRules replaces the reviewer rules. Only administrators may; Save checks.
func (c *Core) SaveRules(ctx context.Context, ws *store.Workspace, actor Actor, content string) (string, review.Rules, error) {
	rules := review.Parse([]byte(content))
	if len(rules.Problems) > 0 {
		p := rules.Problems[0]
		return "", rules, invalid("line %d: %s", p.Line, p.Message)
	}
	commit, err := c.Save(ctx, ws, actor, SaveRequest{Message: "Update the reviewer rules", Changes: []Change{{Path: review.File, Content: &content}}})
	return commit, rules, err
}

// ---- reviewing proposals -------------------------------------------------------------

// PathReview is one reviewed path of a proposal and how its review stands.
type PathReview struct {
	review.Requirement
	ApprovedBy string `json:"approved_by"` // who approved it at the proposal's current version; "" if nobody yet
}

// ReviewState is how a proposal's review stands, seen by one person.
type ReviewState struct {
	Paths   []PathReview           `json:"paths"`   // the changed paths that need review
	Reviews []store.ProposalReview `json:"reviews"` // everyone's latest review
	Current map[string]bool        `json:"current"` // user id → their review is of the current version
	Ready   bool                   `json:"ready"`   // nothing is waiting: it may be merged
	Blocked string                 `json:"blocked"` // why it is not ready, for people
	// ChangesRequested: a reviewer asked for changes to the current version.
	ChangesRequested bool `json:"changes_requested"`
	CanApprove       bool `json:"can_approve"`
	IsReviewer       bool `json:"is_reviewer"` // reviews at least one of its paths
	IsAuthor         bool `json:"is_author"`
}

// Review works out how a proposal's review stands, for user.
func (c *Core) Review(ctx context.Context, ws *store.Workspace, p *ProposalDetail, user *store.User) (*ReviewState, error) {
	st := &ReviewState{Paths: []PathReview{}, Reviews: []store.ProposalReview{}, Current: map[string]bool{}}
	reviews, err := c.Store.Reviews(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if reviews != nil {
		st.Reviews = reviews
	}
	author, err := c.Store.ProposalAuthor(ctx, p.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	st.IsAuthor = author != nil && author.ID == user.ID
	if p.Status != "open" {
		return st, nil
	}
	rules, err := c.Rules(ws)
	if err != nil {
		return nil, err
	}
	paths := make([]string, len(p.Changes))
	for i, ch := range p.Changes {
		paths[i] = ch.Path
	}
	var authorPerson *review.Person
	if author != nil && author.ID != "" {
		ap := c.Person(ctx, ws, author)
		authorPerson = &ap
	}
	// Approvals that count: of the current version, by people who are still reviewers.
	type approver struct {
		name   string
		person review.Person
	}
	var approvers []approver
	changesRequested := ""
	for _, r := range st.Reviews {
		current := r.Commit == p.Head
		st.Current[r.UserID] = current
		if !current {
			continue
		}
		if r.State == "changes_requested" {
			changesRequested = r.Name
			continue
		}
		u, err := c.Store.UserByID(ctx, r.UserID)
		if err != nil {
			continue
		}
		approvers = append(approvers, approver{r.Name, c.Person(ctx, ws, u)})
	}
	me := c.Person(ctx, ws, user)
	var waiting []string
	for _, req := range rules.Required(paths) {
		pr := PathReview{Requirement: req}
		if req.Can(me) {
			st.IsReviewer = true
		}
		switch {
		case authorPerson != nil && req.Can(*authorPerson):
			pr.ApprovedBy = author.Name // a reviewer proposing in their own folder
		default:
			for _, a := range approvers {
				if req.Can(a.person) {
					pr.ApprovedBy = a.name
					break
				}
			}
		}
		if pr.ApprovedBy == "" {
			waiting = append(waiting, req.Describe())
			if req.Can(me) && !st.IsAuthor {
				st.CanApprove = true
			}
		}
		st.Paths = append(st.Paths, pr)
	}
	if !st.IsAuthor && len(st.Paths) == 0 {
		st.CanApprove = true // nothing requires it, but anyone may say it looks good
	}
	switch {
	case changesRequested != "":
		st.ChangesRequested = true
		st.Blocked = changesRequested + " asked for changes."
	case len(waiting) > 0:
		st.Blocked = "Waiting for approval by " + strings.Join(unique(waiting), ", and by ") + "."
	default:
		st.Ready = true
	}
	return st, nil
}

func unique(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ReviewProposal records an approval, or a request for changes, of the
// proposal as it is now.
func (c *Core) ReviewProposal(ctx context.Context, ws *store.Workspace, user *store.User, idOrNumber, state, seen string) (*ReviewState, error) {
	if state != "approved" && state != "changes_requested" {
		return nil, invalid("a review approves or asks for changes")
	}
	p, err := c.Proposal(ctx, ws, idOrNumber)
	if err != nil {
		return nil, err
	}
	if p.Status != "open" {
		return nil, invalid("proposal #%d is already %s", p.Number, p.Status)
	}
	if p.Head == "" || len(p.Changes) == 0 {
		return nil, invalid("proposal #%d has no changes to review", p.Number)
	}
	if err := checkSeen(p, seen); err != nil {
		return nil, err
	}
	if author, err := c.Store.ProposalAuthor(ctx, p.ID); err == nil && author.ID == user.ID {
		return nil, invalid("you cannot review your own proposal")
	}
	if err := c.Store.PutReview(ctx, p.ID, user.ID, state, p.Head); err != nil {
		return nil, err
	}
	c.emit(Event{WorkspaceID: ws.ID, Type: "proposal", Actor: user.Name, ActorID: user.ID})
	return c.Review(ctx, ws, p, user)
}

// Propose opens a proposal with these changes, for a person whose change
// needs review. The drafts of the changed pages are done with: what was in
// them is in the proposal now.
func (c *Core) Propose(ctx context.Context, ws *store.Workspace, actor Actor, title, description string, req SaveRequest) (*ProposalDetail, error) {
	if len(req.Changes) == 0 {
		return nil, invalid("nothing to propose")
	}
	if strings.TrimSpace(title) == "" {
		title = defaultMessage(req.Changes)
	}
	p, err := c.CreateProposal(ctx, ws, actor, title, description)
	if err != nil {
		return nil, err
	}
	req.Branch = p.Branch
	if req.Message == "" {
		req.Message = title
	}
	if _, err := c.Save(ctx, ws, actor, req); err != nil {
		c.Store.CloseProposal(ctx, p.ID, "discarded", actor.User.ID, "")
		c.Repo(ws).DeleteBranch(p.Branch)
		return nil, err
	}
	for _, ch := range req.Changes {
		if d, err := c.Store.GetDraft(ctx, ws.ID, ch.Path); err == nil && (d.EditorID == nil || *d.EditorID == actor.User.ID) {
			c.Store.DeleteDraft(ctx, ws.ID, ch.Path)
		}
	}
	return c.Proposal(ctx, ws, p.ID)
}

// SaveToProposal adds changes to an open proposal. Its author and
// administrators may; reviewers ask for changes instead.
func (c *Core) SaveToProposal(ctx context.Context, ws *store.Workspace, actor Actor, idOrNumber string, req SaveRequest) (string, error) {
	p, err := c.Proposal(ctx, ws, idOrNumber)
	if err != nil {
		return "", err
	}
	if p.Status != "open" {
		return "", invalid("proposal #%d is already %s", p.Number, p.Status)
	}
	if author, err := c.Store.ProposalAuthor(ctx, p.ID); err == nil && author.ID != actor.User.ID && !c.Person(ctx, ws, actor.User).Admin {
		return "", fmt.Errorf("%w: only %s, who opened proposal #%d, can change it", ErrForbidden, author.Name, p.Number)
	}
	req.Branch = p.Branch
	return c.Save(ctx, ws, actor, req)
}

// ProposalsToReview lists the open proposals waiting for this person's approval.
func (c *Core) ProposalsToReview(ctx context.Context, ws *store.Workspace, user *store.User) ([]*ProposalDetail, error) {
	open, err := c.Proposals(ctx, ws, "open")
	if err != nil {
		return nil, err
	}
	var out []*ProposalDetail
	for _, p := range open {
		if len(p.Changes) == 0 {
			continue
		}
		st, err := c.Review(ctx, ws, p, user)
		if err != nil {
			return nil, err
		}
		if st.CanApprove && len(st.Paths) > 0 {
			out = append(out, p)
		}
	}
	return out, nil
}

// ProposeBranches turns branches pushed under review.ProposeBranchPrefix into
// proposals: that is how a change that needs review comes in with git.
func (c *Core) ProposeBranches(ctx context.Context, ws *store.Workspace, actor Actor) ([]*ProposalDetail, error) {
	lock := c.wsLock(ws.ID)
	lock.Lock()
	defer lock.Unlock()
	repo := c.Repo(ws)
	branches, err := repo.Branches(review.ProposeBranchPrefix)
	if err != nil {
		return nil, err
	}
	var out []*ProposalDetail
	for name, commit := range branches {
		title := strings.TrimPrefix(name, review.ProposeBranchPrefix)
		if h, err := repo.History(commit, "", 1); err == nil && len(h) > 0 {
			if subject, _, _ := strings.Cut(strings.TrimSpace(h[0].Message), "\n"); subject != "" {
				title = subject
			}
		}
		p, err := c.Store.CreateProposal(ctx, ws.ID, title, "Pushed with git to the branch "+name+".", actor.User.ID, actor.Via)
		if err != nil {
			return out, err
		}
		if err := repo.SetHead(p.Branch, commit, ""); err != nil {
			return out, err
		}
		repo.DeleteBranch(name)
		c.emit(Event{WorkspaceID: ws.ID, Type: "proposal", Actor: actor.User.Name, ActorID: actor.User.ID, Via: actor.Via})
		out = append(out, c.proposalDetail(ws, p))
	}
	return out, nil
}
