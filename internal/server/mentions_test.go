package server_test

import (
	"strings"
	"testing"
)

func TestMentions(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	cleo := a.signIn("cleo@example.com", "Cleo")
	dan := a.signIn("dan@example.com", "Dan")
	ana.commit("", 201, obj{"path": "guide.md", "content": "# Guide\n\nThe deploy runs at noon.\n"})

	type person struct{ ID, Name, Email string }
	var people struct{ People []person }
	ben.call("GET", W+"/mentionable", nil, 200, &people)
	ids := map[string]string{}
	for _, p := range people.People {
		ids[p.Email] = p.ID
	}
	if ids["cleo@example.com"] == "" || ids["dan@example.com"] == "" || ids["ana@example.com"] == "" {
		t.Fatalf("mentionable: %+v", people)
	}

	// Dan is removed from the workspace: he can no longer be mentioned.
	ana.call("DELETE", W+"/members/"+ids["dan@example.com"], nil, 200, nil)
	ben.call("GET", W+"/mentionable", nil, 200, &people)
	for _, p := range people.People {
		if p.Email == "dan@example.com" {
			t.Errorf("a removed person is mentionable")
		}
	}

	type inbox struct {
		Threads []struct {
			ID          string
			Mentioned   bool
			MentionedBy string `json:"mentioned_by"`
		}
	}
	type thread struct {
		ID       string
		Comments []struct{ ID, Body string }
	}

	// Ben mentions Cleo by picking her (the token) and Dan (no longer here), and a stranger by email.
	body := "Is it UTC? @[C](" + ids["cleo@example.com"] + ") @[Dan](" + ids["dan@example.com"] + ") @nobody@example.com"
	var created struct{ Thread thread }
	ben.call("POST", W+"/threads", obj{"path": "guide.md", "body": body}, 201, &created)
	got := created.Thread.Comments[0].Body
	if !strings.Contains(got, "@[Cleo]("+ids["cleo@example.com"]+")") || strings.Contains(got, ids["dan@example.com"]) || !strings.Contains(got, "@Dan") || !strings.Contains(got, "@nobody@example.com") {
		t.Errorf("stored body: %q", got)
	}

	// Cleo never wrote in the thread, but it is in her inbox, saying who mentioned her.
	var in inbox
	cleo.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 1 || in.Threads[0].ID != created.Thread.ID || !in.Threads[0].Mentioned || in.Threads[0].MentionedBy != "Ben" {
		t.Fatalf("cleo's inbox: %+v", in)
	}
	dan.call("GET", W+"/inbox", nil, 404, nil)
	ana.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 0 {
		t.Errorf("ana was not mentioned: %+v", in)
	}

	// Reading the thread clears it; a later reply in it reaches her, as someone in the thread.
	cleo.call("GET", W+"/threads?path=guide.md", nil, 200, nil)
	cleo.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 0 {
		t.Errorf("read mention stays: %+v", in)
	}
	ben.call("POST", W+"/threads/"+created.Thread.ID+"/comments", obj{"body": "Anyone?"}, 201, nil)
	cleo.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 1 || in.Threads[0].Mentioned {
		t.Errorf("a reply after a mention: %+v", in)
	}
	cleo.call("GET", W+"/threads?path=guide.md", nil, 200, nil)

	// Ben edits his first comment to mention Ana by email: only she is told, not Cleo again.
	var edited struct{ Thread thread }
	ben.call("PATCH", W+"/comments/"+created.Thread.Comments[0].ID, obj{"body": body + " cc @ANA@example.com."}, 200, &edited)
	if !strings.Contains(edited.Thread.Comments[0].Body, "cc @[Ana]("+ids["ana@example.com"]+").") {
		t.Errorf("email mention: %q", edited.Thread.Comments[0].Body)
	}
	ana.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 1 || !in.Threads[0].Mentioned {
		t.Errorf("ana mentioned in an edit: %+v", in)
	}
	cleo.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 0 {
		t.Errorf("an edit tells cleo again: %+v", in)
	}

	// Mentioning yourself tells no one.
	ben.call("POST", W+"/threads", obj{"path": "guide.md", "body": "note to self @ben@example.com"}, 201, nil)
	ben.call("GET", W+"/inbox", nil, 200, &in)
	if len(in.Threads) != 0 {
		t.Errorf("self mention: %+v", in)
	}
}
