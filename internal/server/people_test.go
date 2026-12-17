package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type membersList struct {
	DefaultRole string `json:"default_role"`
	Members     []struct {
		ID         string
		Email      string
		Name       string
		Role       string
		Instance   bool
		SignedInAt *time.Time `json:"signed_in_at"`
	}
}

func TestRolesAndPeople(t *testing.T) {
	a, ana := withWorkspace(t) // Ana is the installation's administrator
	ben := a.signIn("ben@example.com", "Ben")

	// Only administrators see and change roles.
	ben.call("GET", W+"/members", nil, 403, nil)
	ben.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "admin"}, 403, nil)
	ben.call("GET", "/api/people", nil, 403, nil)

	// Nobody can read the workspace unless given a role.
	ana.call("PATCH", W, obj{"default_role": "bogus"}, 400, nil)
	ana.call("PATCH", W, obj{"default_role": "none"}, 200, nil)
	ben.call("GET", W, nil, 404, nil)
	var list struct{ Workspaces []any }
	ben.call("GET", "/api/workspaces", nil, 200, &list)
	if len(list.Workspaces) != 0 {
		t.Errorf("ben sees a workspace he has no role in: %+v", list)
	}

	// Ana adds Ben as a viewer, and someone who has not signed in yet as an editor.
	ana.call("PUT", W+"/members", obj{"email": "not an email", "role": "viewer"}, 400, nil)
	ana.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "owner"}, 400, nil)
	ana.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "viewer"}, 200, nil)
	var m membersList
	ana.call("PUT", W+"/members", obj{"email": " Cleo@Example.com ", "role": "editor"}, 200, &m)
	byEmail := map[string]int{}
	for i, x := range m.Members {
		byEmail[x.Email] = i
	}
	if len(m.Members) != 3 || m.DefaultRole != "none" {
		t.Fatalf("members = %+v", m)
	}
	if x := m.Members[byEmail["ana@example.com"]]; x.Role != "admin" || !x.Instance {
		t.Errorf("ana = %+v", x)
	}
	if x := m.Members[byEmail["cleo@example.com"]]; x.Role != "editor" || x.SignedInAt != nil {
		t.Errorf("cleo, added before signing in = %+v", x)
	}
	ana.call("PUT", W+"/members", obj{"email": "ana@example.com", "role": "viewer"}, 400, nil)

	ben.call("GET", W, nil, 200, nil)
	ben.commit("", 403, obj{"path": "x.md", "content": "x\n"})
	// Cleo signs in for the first time and has the role she was given, under her own name.
	cleo := a.signIn("cleo@example.com", "Cleo")
	cleo.commit("", 201, obj{"path": "cleo.md", "content": "# Cleo\n"})
	ana.call("GET", W+"/members", nil, 200, &m)
	if x := m.Members[byEmail["cleo@example.com"]]; x.Name != "Cleo" || x.SignedInAt == nil {
		t.Errorf("cleo after signing in = %+v", x)
	}

	// A role change reaches pages already open; losing access closes the live channel.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u, _ := url.Parse(a.url)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+W+"/live",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {ben.http.Jar.Cookies(u)[0].String()}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	benID := m.Members[byEmail["ben@example.com"]].ID
	ana.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "editor"}, 200, nil)
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var msg obj
		json.Unmarshal(data, &msg)
		if msg["type"] == "access" {
			break
		}
	}
	ben.commit("", 201, obj{"path": "ben.md", "content": "# Ben\n"})
	ana.call("DELETE", W+"/members/"+benID, nil, 200, nil)
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			if websocket.CloseStatus(err) != 4403 {
				t.Errorf("ben's connection ended with %v, want 4403", err)
			}
			break
		}
	}
	ben.call("GET", W, nil, 404, nil)

	// Everyone who signs in can read again, except Ben, who was removed.
	ana.call("PATCH", W, obj{"default_role": "viewer", "name": "Docs"}, 200, nil)
	ben.call("GET", W, nil, 404, nil)
	ben.commit("", 404, obj{"path": "ben2.md", "content": "# Ben\n"})
	dan := a.signIn("dan@example.com", "Dan")
	dan.call("GET", W, nil, 200, nil)
	ana.call("GET", W+"/members", nil, 200, &m)
	for _, x := range m.Members {
		if x.Email == "ben@example.com" {
			t.Errorf("a removed person is listed as a member: %+v", x)
		}
	}
	// Added again, he is back.
	ana.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "viewer"}, 200, nil)
	ben.call("GET", W, nil, 200, nil)

	// Administrators of the installation: there is always at least one.
	var people struct {
		People []struct {
			ID      string
			Email   string
			IsAdmin bool `json:"is_admin"`
		}
	}
	ana.call("GET", "/api/people", nil, 200, &people)
	ids := map[string]string{}
	for _, p := range people.People {
		ids[p.Email] = p.ID
	}
	if len(people.People) != 4 {
		t.Fatalf("people = %+v", people)
	}
	var last struct{ Error struct{ Code string } }
	ana.call("PUT", "/api/people/"+ids["ana@example.com"]+"/admin", obj{"admin": false}, 409, &last)
	if last.Error.Code != "last_admin" {
		t.Errorf("removing the last administrator: %+v", last)
	}
	ana.call("PUT", "/api/people/"+ids["ben@example.com"]+"/admin", obj{"admin": true}, 200, nil)
	ben.call("GET", W+"/members", nil, 200, nil)
	ben.call("PUT", "/api/people/"+ids["ana@example.com"]+"/admin", obj{"admin": false}, 200, nil)
	ana.call("GET", "/api/people", nil, 403, nil)
	tok := ben.token("read")
	ben.do("PUT", "/api/people/"+ids["ana@example.com"]+"/admin", obj{"admin": true}, map[string]string{"Authorization": "Bearer " + tok, "Cookie": ""}, 403, nil)
}

// SEEALSO_ADMIN_EMAILS names the installation's administrators before anyone
// signs in: signing in first no longer makes someone one, and the named ones
// cannot be removed in the app.
func TestConfiguredAdmins(t *testing.T) {
	a := startWithAdmins(t, "boss@example.com")

	// Someone else signs in first, and is not an administrator.
	eve := a.signIn("eve@example.com", "Eve")
	var me struct {
		User struct {
			IsAdmin bool `json:"is_admin"`
		}
	}
	eve.call("GET", "/api/me", nil, 200, &me)
	if me.User.IsAdmin {
		t.Fatal("the first to sign in became an administrator although administrators are configured")
	}
	eve.call("POST", "/api/workspaces", obj{"slug": "docs", "name": "Docs"}, 403, nil)

	// The named administrator signs in later, with any capitalisation, and is one.
	boss := a.signIn("Boss@Example.com", "The Boss")
	boss.call("GET", "/api/me", nil, 200, &me)
	if !me.User.IsAdmin {
		t.Fatal("the configured administrator is not an administrator")
	}
	boss.call("POST", "/api/workspaces", obj{"slug": "docs", "name": "Docs"}, 201, nil)

	var people struct {
		People []struct {
			ID, Email, Name string
			IsAdmin         bool `json:"is_admin"`
			Configured      bool
		}
	}
	boss.call("GET", "/api/people", nil, 200, &people)
	ids := map[string]string{}
	for _, p := range people.People {
		ids[p.Email] = p.ID
		if p.Email == "boss@example.com" && (!p.Configured || p.Name != "The Boss") {
			t.Errorf("configured admin listed as %+v", p)
		}
		if p.Email == "eve@example.com" && (p.IsAdmin || p.Configured) {
			t.Errorf("eve listed as %+v", p)
		}
	}

	// Other administrators can be added and removed as before; the configured one cannot be removed.
	boss.call("PUT", "/api/people/"+ids["eve@example.com"]+"/admin", obj{"admin": true}, 200, nil)
	var refused struct{ Error struct{ Code string } }
	eve.call("PUT", "/api/people/"+ids["boss@example.com"]+"/admin", obj{"admin": false}, 409, &refused)
	if refused.Error.Code != "configured_admin" {
		t.Errorf("refusal = %+v", refused)
	}
	eve.call("PUT", "/api/people/"+ids["eve@example.com"]+"/admin", obj{"admin": false}, 200, nil)
}
