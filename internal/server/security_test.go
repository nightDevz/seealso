package server_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// A token of any scope cannot make tokens, create workspaces or change who administers.
func TestTokensCannotMakeTokens(t *testing.T) {
	a, ana := withWorkspace(t)
	anon := &person{app: a, http: http.DefaultClient}
	for _, scope := range []string{"read", "propose", "write"} {
		h := map[string]string{"Authorization": "Bearer " + ana.token(scope)}
		anon.do("POST", "/api/tokens", obj{"name": "x", "scope": "write"}, h, 403, nil)
		anon.do("POST", "/api/workspaces", obj{"slug": "other"}, h, 403, nil)
		anon.do("GET", "/api/tokens", nil, h, 200, nil)
		anon.do("GET", W, nil, h, 200, nil)
	}
	// A read token may not comment either, though viewers may.
	read := map[string]string{"Authorization": "Bearer " + ana.token("read")}
	ana.commit("", 201, obj{"path": "guide.md", "content": "# Guide\n\nText.\n"})
	anon.do("POST", W+"/threads", obj{"path": "guide.md", "body": "hi"}, read, 403, nil)
	propose := map[string]string{"Authorization": "Bearer " + ana.token("propose")}
	anon.do("POST", W+"/threads", obj{"path": "guide.md", "body": "hi"}, propose, 201, nil)
}

func TestDeactivatingAnAccount(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	token := ben.token("write")
	anon := &person{app: a, http: http.DefaultClient}
	h := map[string]string{"Authorization": "Bearer " + token}
	anon.do("GET", W, nil, h, 200, nil)

	var people struct {
		People []struct {
			ID, Email string
			Disabled  bool
		}
	}
	ana.call("GET", "/api/people", nil, 200, &people)
	ids := map[string]string{}
	for _, p := range people.People {
		ids[p.Email] = p.ID
	}
	ben.call("PUT", "/api/people/"+ids["ana@example.com"]+"/disabled", obj{"disabled": true}, 403, nil)
	ana.call("PUT", "/api/people/"+ids["ana@example.com"]+"/disabled", obj{"disabled": true}, 409, nil)
	ana.call("PUT", "/api/people/"+ids["ben@example.com"]+"/disabled", obj{"disabled": true}, 200, &people)

	// His session, his token and signing in again all stop working.
	ben.call("GET", "/api/me", nil, 401, nil)
	anon.do("GET", W, nil, h, 401, nil)
	ben.call("POST", "/api/auth/dev", obj{"email": "ben@example.com", "name": "Ben"}, 403, nil)

	// Let in again, he signs in afresh; the old token stays gone.
	ana.call("PUT", "/api/people/"+ids["ben@example.com"]+"/disabled", obj{"disabled": false}, 200, nil)
	again := a.signIn("ben@example.com", "Ben")
	again.call("GET", W, nil, 200, nil)
	anon.do("GET", W, nil, h, 401, nil)
}

// One connection cannot make the relay hold huge updates, and someone who
// loses access is put out of the live document at once.
func TestLiveDocumentLimitsAndAccess(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	ana.commit("", 201, obj{"path": "guide.md", "content": "# Guide\n"})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	dial := func(p *person) *websocket.Conn {
		u, _ := url.Parse(a.url)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+W+"/collab/guide.md",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {p.http.Jar.Cookies(u)[0].String()}}})
		if err != nil {
			t.Fatal(err)
		}
		conn.SetReadLimit(64 << 20)
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	closedWith := func(conn *websocket.Conn) websocket.StatusCode {
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return websocket.CloseStatus(err)
			}
		}
	}

	big := dial(ana)
	big.Write(ctx, websocket.MessageBinary, append([]byte{0}, make([]byte, 5<<20)...))
	if code := closedWith(big); code != 4413 {
		t.Errorf("a 5 MB update closed the connection with %v, want 4413", code)
	}

	conn := dial(ben)
	conn.Write(ctx, websocket.MessageBinary, []byte{0, 1, 2, 3})
	var members membersList
	ana.call("GET", W+"/members", nil, 200, &members)
	ana.call("PUT", W+"/members", obj{"email": "ben@example.com", "role": "viewer"}, 200, nil)
	if code := closedWith(conn); code != 4403 {
		t.Errorf("ben, now a viewer, left the live document with %v, want 4403", code)
	}
}
