package server_test

import (
	"strings"
	"testing"
)

// The Scratchpad: anyone who can open the workspace writes notes together;
// an editor moves one into the pages, as a page or, in a reviewed folder, a proposal.
func TestScratchpad(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "viewer"}, 200, nil)
	vic := a.signIn("vic@example.com", "Vic") // a viewer

	type note struct {
		ID, Title, Content string
		CreatedByName      string  `json:"created_by_name"`
		UpdatedByName      string  `json:"updated_by_name"`
		MovedTo            *string `json:"moved_to"`
		MovedProposal      *int    `json:"moved_proposal"`
	}
	var n note
	vic.call("POST", "/api/workspaces/docs/scratch", obj{"title": "  Q3   launch plan "}, 201, &n)
	if n.Title != "Q3 launch plan" || n.Content != "# Q3 launch plan\n\n" || n.CreatedByName != "Vic" {
		t.Fatalf("new note = %+v", n)
	}
	ana.call("POST", "/api/workspaces/docs/scratch", obj{"title": " "}, 400, nil)

	// Anyone may write in it; the title follows the first heading.
	text := "# Launch plan\n\nSee [setup](guides/setup.md#install) and [the site](https://example.com).\n"
	ana.call("PUT", "/api/workspaces/docs/scratch/"+n.ID, obj{"content": text}, 200, &n)
	if n.Title != "Launch plan" || n.UpdatedByName != "Ana" {
		t.Errorf("after Ana's edit = %+v", n)
	}
	var list struct{ Notes []note }
	vic.call("GET", "/api/workspaces/docs/scratch", nil, 200, &list)
	if len(list.Notes) != 1 || list.Notes[0].Title != "Launch plan" || list.Notes[0].Content != "" {
		t.Errorf("list = %+v", list.Notes)
	}
	vic.call("GET", "/api/workspaces/docs/scratch/not-a-uuid", nil, 404, nil)

	// A read-only token cannot write, although viewers can.
	ana.do("PUT", "/api/workspaces/docs/scratch/"+n.ID, obj{"content": "x"}, map[string]string{"Authorization": "Bearer " + ana.token("read")}, 403, nil)

	// Only an editor makes a page of it. The links, written from the top of the workspace, are rewritten for where it goes.
	vic.call("POST", "/api/workspaces/docs/scratch/"+n.ID+"/move", obj{"path": "plans/launch.md"}, 403, nil)
	ana.call("POST", "/api/workspaces/docs/scratch/"+n.ID+"/move", obj{"path": "README.md"}, 400, nil) // taken
	ana.call("POST", "/api/workspaces/docs/scratch/"+n.ID+"/move", obj{"path": "plans/launch.txt"}, 400, nil)
	var moved struct {
		Path, Commit string
		Proposal     *struct{ Number int }
	}
	ana.call("POST", "/api/workspaces/docs/scratch/"+n.ID+"/move", obj{"path": "plans/launch.md"}, 201, &moved)
	if moved.Commit == "" || moved.Proposal != nil {
		t.Fatalf("moved = %+v", moved)
	}
	var file struct{ Content string }
	ana.call("GET", "/api/workspaces/docs/files/plans/launch.md", nil, 200, &file)
	if !strings.Contains(file.Content, "[setup](../guides/setup.md#install)") || !strings.Contains(file.Content, "(https://example.com)") {
		t.Errorf("page = %q", file.Content)
	}
	// The note stays, read only, pointing at the page.
	ana.call("GET", "/api/workspaces/docs/scratch/"+n.ID, nil, 200, &n)
	if n.MovedTo == nil || *n.MovedTo != "plans/launch.md" {
		t.Errorf("moved note = %+v", n)
	}
	ana.call("PUT", "/api/workspaces/docs/scratch/"+n.ID, obj{"content": "more"}, 400, nil)
	ana.call("POST", "/api/workspaces/docs/scratch/"+n.ID+"/move", obj{"path": "plans/again.md"}, 400, nil)

	// In a reviewed folder, it becomes a proposal.
	ana.call("PUT", "/api/workspaces/docs/reviewers", obj{"content": "policies/ ana@example.com\n"}, 200, nil)
	ben := a.signIn("ben@example.com", "Ben")
	ana.call("PUT", "/api/workspaces/docs/members", obj{"email": "ben@example.com", "role": "editor"}, 200, nil)
	var second note
	ben.call("POST", "/api/workspaces/docs/scratch", obj{"title": "Leave policy"}, 201, &second)
	moved.Commit, moved.Proposal = "", nil
	ben.call("POST", "/api/workspaces/docs/scratch/"+second.ID+"/move", obj{"path": "policies/leave.md"}, 201, &moved)
	if moved.Proposal == nil || moved.Commit != "" {
		t.Fatalf("moved into a reviewed folder = %+v", moved)
	}
	ben.call("GET", "/api/workspaces/docs/files/policies/leave.md", nil, 404, nil)
	ben.call("GET", "/api/workspaces/docs/scratch/"+second.ID, nil, 200, &second)
	if second.MovedProposal == nil || *second.MovedProposal != moved.Proposal.Number {
		t.Errorf("proposed note = %+v", second)
	}

	// Its author or an administrator may delete a note; others may not.
	var third note
	ben.call("POST", "/api/workspaces/docs/scratch", obj{"title": "Ideas"}, 201, &third)
	vic.call("DELETE", "/api/workspaces/docs/scratch/"+third.ID, nil, 403, nil)
	ben.call("DELETE", "/api/workspaces/docs/scratch/"+third.ID, nil, 204, nil)
	ben.call("GET", "/api/workspaces/docs/scratch/"+third.ID, nil, 404, nil)
}
