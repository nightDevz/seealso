package server_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const W = "/api/workspaces/docs"

type reviewState struct {
	Ready            bool
	CanApprove       bool `json:"can_approve"`
	IsAuthor         bool `json:"is_author"`
	ChangesRequested bool `json:"changes_requested"`
	Blocked          string
	Paths            []struct {
		Path       string
		Reviewers  []string
		ApprovedBy string `json:"approved_by"`
	}
}

func (p *person) proposal(n string) (obj, reviewState) {
	p.t.Helper()
	var out struct {
		Proposal obj
		Review   reviewState
	}
	p.call("GET", W+"/proposals/"+n, nil, 200, &out)
	return out.Proposal, out.Review
}

func (p *person) fileText(path string) string {
	p.t.Helper()
	var f struct{ Content string }
	p.call("GET", W+"/files/"+path, nil, 200, &f)
	return f.Content
}

func TestReviewedFolders(t *testing.T) {
	a, ana := withWorkspace(t) // Ana administers everything
	ben := a.signIn("ben@example.com", "Ben")
	cleo := a.signIn("cleo@example.com", "Cleo")
	dan := a.signIn("dan@example.com", "Dan")

	// Ana writes a policy, then the rules: policies are Cleo's to approve.
	ana.commit("", 201, obj{"path": "policies/leave.md", "content": "# Leave\n\nTwenty days.\n"}, obj{"path": "notes.md", "content": "# Notes\n"})
	rules := "# Who approves what\n/policies/  cleo@example.com\n"
	ben.call("PUT", W+"/reviewers", obj{"content": rules}, 403, nil)
	var bad struct{ Error struct{ Message string } }
	ana.call("PUT", W+"/reviewers", obj{"content": "/policies/ not-an-email\n"}, 400, &bad)
	if !strings.Contains(bad.Error.Message, "line 1") {
		t.Errorf("a rules file with a mistake is refused, with the line: %+v", bad)
	}
	ana.call("PUT", W+"/reviewers", obj{"content": rules}, 200, nil)
	var shown struct {
		Content string
		Rules   []struct{ Pattern string }
	}
	ben.call("GET", W+"/reviewers", nil, 200, &shown)
	if shown.Content != rules || len(shown.Rules) != 1 {
		t.Errorf("rules = %+v", shown)
	}

	// Who needs a reviewer where.
	var who struct {
		NeedsReview bool `json:"needs_review"`
		Required    []struct{ Reviewers []string }
	}
	ben.call("GET", W+"/reviewers?path=policies/leave.md", nil, 200, &who)
	if !who.NeedsReview || len(who.Required) != 1 || who.Required[0].Reviewers[0] != "cleo@example.com" {
		t.Errorf("ben in policies: %+v", who)
	}
	cleo.call("GET", W+"/reviewers?path=policies/leave.md", nil, 200, &who)
	if who.NeedsReview {
		t.Error("cleo reviews policies, so she can save there")
	}
	ben.call("GET", W+"/reviewers?path=notes.md", nil, 200, &who)
	if who.NeedsReview || len(who.Required) != 0 {
		t.Errorf("notes are not reviewed: %+v", who)
	}

	// Ben cannot save, move or delete in policies, nor change the rules; elsewhere he can.
	var refused struct {
		Error struct{ Code, Message string }
		Unmet []struct{ Path string }
	}
	ben.call("POST", W+"/commits", obj{"changes": []obj{{"path": "policies/leave.md", "content": "# Leave\n\nThirty days.\n"}}}, 403, &refused)
	if refused.Error.Code != "review_required" || !strings.Contains(refused.Error.Message, "cleo@example.com") || len(refused.Unmet) != 1 {
		t.Errorf("refused = %+v", refused)
	}
	ben.call("POST", W+"/move", obj{"from": "policies/leave.md", "to": "leave.md"}, 403, nil)
	ben.call("POST", W+"/delete", obj{"path": "policies"}, 403, nil)
	ben.commit("", 403, obj{"path": ".seealso/reviewers", "content": "\n"})
	ben.commit("", 201, obj{"path": "notes.md", "content": "# Notes\n\nBen was here.\n"})
	cleo.commit("", 201, obj{"path": "policies/holidays.md", "content": "# Holidays\n"})

	// So Ben proposes.
	var proposed struct{ Proposal struct{ Number float64 } }
	ben.call("POST", W+"/propose", obj{"title": "More leave", "base_commit": ben.head(), "changes": []obj{{"path": "policies/leave.md", "content": "# Leave\n\nThirty days.\n"}}}, 201, &proposed)
	n := "1"
	if proposed.Proposal.Number != 1 {
		t.Fatalf("proposed %+v", proposed)
	}
	_, st := ben.proposal(n)
	if st.Ready || !st.IsAuthor || len(st.Paths) != 1 || st.Paths[0].ApprovedBy != "" || !strings.Contains(st.Blocked, "cleo@example.com") {
		t.Errorf("waiting for cleo: %+v", st)
	}
	ben.call("POST", W+"/proposals/1/merge", nil, 403, nil)
	ben.call("POST", W+"/proposals/1/reviews", obj{"state": "approved"}, 400, nil)

	// Cleo has it in her inbox; Dan does not.
	var inbox struct{ Reviews []struct{ Number float64 } }
	cleo.call("GET", W+"/inbox", nil, 200, &inbox)
	if len(inbox.Reviews) != 1 {
		t.Errorf("cleo's inbox: %+v", inbox)
	}
	dan.call("GET", W+"/inbox", nil, 200, &inbox)
	if len(inbox.Reviews) != 0 {
		t.Errorf("dan's inbox: %+v", inbox)
	}

	// Dan's approval does not count: he is not a reviewer of policies. Nor may he change or discard Ben's proposal.
	dan.call("POST", W+"/proposals/1/reviews", obj{"state": "approved"}, 200, nil)
	dan.call("POST", W+"/proposals/1/merge", nil, 403, nil)
	dan.call("POST", W+"/proposals/1/commits", obj{"changes": []obj{{"path": "policies/leave.md", "content": "x\n"}}}, 403, nil)
	dan.call("POST", W+"/proposals/1/discard", nil, 403, nil)

	// Cleo asks for changes; Ben makes them, which needs a new review.
	seen, _ := cleo.proposal(n)
	cleo.call("POST", W+"/proposals/1/reviews", obj{"state": "changes_requested", "commit": seen["head"]}, 200, nil)
	if _, st = ben.proposal(n); st.Ready || !st.ChangesRequested {
		t.Errorf("changes requested: %+v", st)
	}
	ben.call("POST", W+"/proposals/1/commits", obj{"changes": []obj{{"path": "policies/leave.md", "content": "# Leave\n\nTwenty-five days.\n"}}}, 201, nil)
	if _, st = cleo.proposal(n); st.ChangesRequested || !st.CanApprove {
		t.Errorf("after a new change, cleo is asked again: %+v", st)
	}

	// What Cleo looked at before is not what she would approve or accept now.
	var changed struct{ Error struct{ Code string } }
	cleo.call("POST", W+"/proposals/1/reviews", obj{"state": "approved", "commit": seen["head"]}, 409, &changed)
	if changed.Error.Code != "proposal_changed" {
		t.Errorf("approving an earlier version: %+v", changed)
	}
	cleo.call("POST", W+"/proposals/1/merge", obj{"commit": seen["head"]}, 409, nil)

	// Cleo merges the version she sees, which approves it.
	now, _ := cleo.proposal(n)
	cleo.call("POST", W+"/proposals/1/merge", obj{"commit": now["head"]}, 200, nil)
	if got := ana.fileText("policies/leave.md"); !strings.Contains(got, "Twenty-five") {
		t.Errorf("after merging: %q", got)
	}

	// A reviewer's own proposal needs nobody else.
	cleo.call("POST", W+"/propose", obj{"title": "Holidays", "changes": []obj{{"path": "policies/holidays.md", "content": "# Holidays\n\nTen.\n"}}}, 201, nil)
	if _, st = cleo.proposal("2"); !st.Ready {
		t.Errorf("cleo's own proposal in her folder: %+v", st)
	}

	// An agent with a write token: its direct change to policies becomes a proposal.
	call := agent(t, a, ben.token("write"))
	out, errText := call("edit_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "policies/leave.md", "edits": []obj{{"old_text": "Twenty-five", "new_text": "Twenty-six"}}})
	if errText != "" || !strings.Contains(out["location"].(string), "new proposal #3") {
		t.Errorf("agent edit: %v %s", out, errText)
	}
	if strings.Contains(ana.fileText("policies/leave.md"), "Twenty-six") {
		t.Error("the agent's change reached the workspace without review")
	}
}

func TestReviewOnGitPush(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	ana.commit("", 201, obj{"path": "policies/leave.md", "content": "# Leave\n"})
	ana.call("PUT", W+"/reviewers", obj{"content": "/policies/ cleo@example.com\n"}, 200, nil)

	u, _ := url.Parse(a.url + "/git/docs.git")
	u.User = url.UserPassword("ben", ben.token("write"))
	clone := filepath.Join(t.TempDir(), "clone")
	mustGit(t, "", "clone", "--quiet", u.String(), clone)
	mustGit(t, clone, "config", "user.email", "ben@example.com")
	mustGit(t, clone, "config", "user.name", "Ben")

	// A push that only touches other folders goes through.
	os.WriteFile(filepath.Join(clone, "notes.md"), []byte("# Notes\n"), 0o644)
	mustGit(t, clone, "add", ".")
	mustGit(t, clone, "commit", "--quiet", "-m", "notes")
	mustGit(t, clone, "push", "--quiet", "origin", "main")

	// One that changes a policy is refused, and says how to propose it.
	os.WriteFile(filepath.Join(clone, "policies", "leave.md"), []byte("# Leave\n\nMore.\n"), 0o644)
	mustGit(t, clone, "commit", "--quiet", "-am", "More leave")
	out, err := git(t, clone, "push", "origin", "main")
	if err == nil || !strings.Contains(out, "policies/leave.md: cleo@example.com") || !strings.Contains(out, "git push origin HEAD:propose/") {
		t.Fatalf("push to a reviewed folder: %v\n%s", err, out)
	}
	if strings.Contains(ana.fileText("policies/leave.md"), "More") {
		t.Fatal("the refused push changed the workspace")
	}

	// Pushed to propose/..., it becomes a proposal titled by the commit.
	mustGit(t, clone, "push", "--quiet", "origin", "HEAD:propose/more-leave")
	var list struct {
		Proposals []struct {
			Title   string
			Changes []struct{ Path string }
		}
	}
	ana.call("GET", W+"/proposals", nil, 200, &list)
	if len(list.Proposals) != 1 || list.Proposals[0].Title != "More leave" || len(list.Proposals[0].Changes) != 1 {
		t.Errorf("proposals after the push: %+v", list)
	}
	if out := mustGit(t, clone, "ls-remote", "origin", "refs/heads/propose/*"); out != "" {
		t.Errorf("the propose branch is left behind: %s", out)
	}

	// Ben may add to his own proposal...
	mustGit(t, clone, "fetch", "--quiet", "origin")
	mustGit(t, clone, "checkout", "--quiet", "-b", "mine", "origin/proposals/1")
	os.WriteFile(filepath.Join(clone, "policies", "leave.md"), []byte("# Leave\n\nMore, and more.\n"), 0o644)
	mustGit(t, clone, "commit", "--quiet", "-am", "Even more leave")
	mustGit(t, clone, "push", "--quiet", "origin", "HEAD:proposals/1")

	// ...but not to one Cleo, a reviewer, opened: her approval would carry his change.
	cleo := a.signIn("cleo@example.com", "Cleo")
	cleo.call("POST", W+"/propose", obj{"title": "Holidays", "changes": []obj{{"path": "policies/holidays.md", "content": "# Holidays\n"}}}, 201, nil)
	mustGit(t, clone, "fetch", "--quiet", "origin")
	mustGit(t, clone, "checkout", "--quiet", "-b", "theirs", "origin/proposals/2")
	os.WriteFile(filepath.Join(clone, "policies", "leave.md"), []byte("# Leave\n\nSlipped in.\n"), 0o644)
	mustGit(t, clone, "commit", "--quiet", "-am", "Slip it in")
	if out, err := git(t, clone, "push", "origin", "HEAD:proposals/2"); err == nil || !strings.Contains(out, "only they can push") {
		t.Fatalf("push to someone else's proposal: %v\n%s", err, out)
	}
	// Nor through an agent.
	call := agent(t, a, ben.token("propose"))
	if _, errText := call("write_document", obj{"workspace": "docs", "proposal": "2", "summary": "Leave policy.", "path": "policies/leave.md", "content": "# Leave\n\nSlipped in.\n"}); !strings.Contains(errText, "only Cleo") {
		t.Errorf("an agent wrote into someone else's proposal: %q", errText)
	}
	if _, errText := call("edit_document", obj{"workspace": "docs", "proposal": "1", "summary": "Leave policy.", "path": "policies/leave.md", "edits": []obj{{"old_text": "More, and more.", "new_text": "Mine."}}}); errText != "" {
		t.Errorf("an agent could not write into its owner's proposal: %q", errText)
	}
}

func TestComments(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	cleo := a.signIn("cleo@example.com", "Cleo")
	ana.commit("", 201, obj{"path": "guide.md", "content": "# Guide\n\nThe deploy runs at noon.\n"})

	type thread struct {
		ID, Path, Quote, Status string
		Unread                  bool
		Comments                []struct{ ID, Author, Body string }
	}
	var created struct{ Thread thread }
	ben.call("POST", W+"/threads", obj{"path": "guide.md", "quote": "runs at noon", "prefix": "The deploy ", "suffix": ".", "commit": ben.head(), "body": "Is it UTC?"}, 201, &created)
	ben.call("POST", W+"/threads", obj{"path": "missing.md", "body": "x"}, 404, nil)
	ben.call("POST", W+"/threads", obj{"path": "guide.md", "body": "  "}, 400, nil)
	id := created.Thread.ID

	var replied struct{ Thread thread }
	cleo.call("POST", W+"/threads/"+id+"/comments", obj{"body": "Yes, UTC."}, 201, &replied)
	if len(replied.Thread.Comments) != 2 {
		t.Fatalf("after a reply: %+v", replied)
	}

	// Ben has something new; reading the page's threads clears it.
	var inbox struct {
		Threads []struct{ ID, LastAuthor string }
	}
	ben.call("GET", W+"/inbox", nil, 200, &inbox)
	if len(inbox.Threads) != 1 || inbox.Threads[0].ID != id {
		t.Errorf("ben's inbox: %+v", inbox)
	}
	var list struct{ Threads []thread }
	ben.call("GET", W+"/threads?path=guide.md", nil, 200, &list)
	if len(list.Threads) != 1 || !list.Threads[0].Unread || list.Threads[0].Quote != "runs at noon" {
		t.Errorf("threads: %+v", list)
	}
	ben.call("GET", W+"/inbox", nil, 200, &inbox)
	if len(inbox.Threads) != 0 {
		t.Errorf("read threads stay in the inbox: %+v", inbox)
	}

	// Resolve, and a reply opens it again.
	var resolved struct{ Thread thread }
	cleo.call("POST", W+"/threads/"+id+"/resolve", obj{"resolved": true}, 200, &resolved)
	if resolved.Thread.Status != "resolved" {
		t.Errorf("resolve: %+v", resolved)
	}
	ben.call("POST", W+"/threads/"+id+"/comments", obj{"body": "Then let's say so."}, 201, &replied)
	if replied.Thread.Status != "open" {
		t.Errorf("a reply reopens: %+v", replied)
	}

	// Only one's own comments can be edited; the first comment, with others' replies, only by an administrator.
	first := replied.Thread.Comments[0].ID
	cleo.call("PATCH", W+"/comments/"+first, obj{"body": "changed"}, 403, nil)
	ben.call("PATCH", W+"/comments/"+first, obj{"body": "Is it UTC or local time?"}, 200, nil)
	ben.call("DELETE", W+"/comments/"+first, nil, 403, nil)

	// The thread follows its page when it moves.
	ana.call("POST", W+"/move", obj{"from": "guide.md", "to": "guides/deploy.md"}, 201, nil)
	ben.call("GET", W+"/threads?path=guides/deploy.md", nil, 200, &list)
	if len(list.Threads) != 1 || list.Threads[0].Comments[0].Body != "Is it UTC or local time?" {
		t.Errorf("after the move: %+v", list)
	}

	ana.call("DELETE", W+"/comments/"+first, nil, 200, nil)
	ben.call("GET", W+"/threads?path=guides/deploy.md", nil, 200, &list)
	if len(list.Threads) != 0 {
		t.Errorf("deleting the first comment deletes the thread: %+v", list)
	}

	// A thread on a proposal.
	ben.call("POST", W+"/propose", obj{"title": "Typo", "changes": []obj{{"path": "notes.md", "content": "# Notes\n"}}}, 201, nil)
	ben.call("POST", W+"/threads", obj{"proposal": "1", "body": "Small one."}, 201, nil)
	cleo.call("GET", W+"/threads?proposal=1", nil, 200, &list)
	if len(list.Threads) != 1 || list.Threads[0].Path != "" {
		t.Errorf("proposal threads: %+v", list)
	}
}
