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

// The relay for editing together: whoever comes first loads the document,
// the others get what the room has, every update reaches everyone else, and
// taking the page alone sends the others away.
func TestEditingTogether(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	dial := func(p *person, path string) *websocket.Conn {
		u, _ := url.Parse(a.url)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+"/api/workspaces/docs/collab/"+path,
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {p.http.Jar.Cookies(u)[0].String()}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	text := func(conn *websocket.Conn, typ string) obj {
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %q: %v", typ, err)
			}
			if kind != websocket.MessageText {
				continue
			}
			var msg obj
			json.Unmarshal(data, &msg)
			if msg["type"] == typ {
				return msg
			}
		}
	}
	binary := func(conn *websocket.Conn) []byte {
		for {
			kind, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for a binary frame: %v", err)
			}
			if kind == websocket.MessageBinary {
				return data
			}
		}
	}
	send := func(conn *websocket.Conn, kind byte, payload string) {
		if err := conn.Write(ctx, websocket.MessageBinary, append([]byte{kind}, payload...)); err != nil {
			t.Fatal(err)
		}
	}

	// Ana comes first and is asked to load the document; Ben, arriving before she has, waits.
	anaConn := dial(ana, "README.md")
	if hello := text(anaConn, "hello"); hello["init"] != true || hello["leader"] != true {
		t.Fatalf("Ana's hello = %v", hello)
	}
	benConn := dial(ben, "README.md")
	if hello := text(benConn, "hello"); hello["init"] != false || hello["leader"] != false {
		t.Fatalf("Ben's hello = %v", hello)
	}
	send(anaConn, 0, "u1")
	if got := binary(benConn); string(got) != "\x00u1" {
		t.Errorf("Ben got %q, want the first update", got)
	}
	text(benConn, "synced")

	// From then on, each one's updates reach the other; cursors (awareness) too.
	send(benConn, 0, "u2")
	if got := binary(anaConn); string(got) != "\x00u2" {
		t.Errorf("Ana got %q, want Ben's update", got)
	}
	send(anaConn, 1, "cursor")
	if got := binary(benConn); string(got) != "\x01cursor" {
		t.Errorf("Ben got %q, want Ana's cursor", got)
	}

	// A third person gets everything the room knows, then is told it is complete.
	cara := a.signIn("cara@example.com", "Cara")
	caraConn := dial(cara, "README.md")
	text(caraConn, "hello")
	if got := binary(caraConn); string(got) != "\x00u1" {
		t.Errorf("Cara got %q first", got)
	}
	if got := binary(caraConn); string(got) != "\x00u2" {
		t.Errorf("Cara got %q second", got)
	}
	text(caraConn, "synced")

	// Ana leaves: Ben leads now.
	anaConn.Close(websocket.StatusNormalClosure, "")
	text(benConn, "leader")

	// Ben takes the page alone (the source editor): Cara is sent away and told who holds it.
	benConn.Write(ctx, websocket.MessageText, []byte(`{"type":"reset"}`))
	if locked := text(caraConn, "locked"); locked["editor"].(obj)["name"] != "Ben" {
		t.Errorf("Cara's locked = %v", locked)
	}
	if _, _, err := caraConn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusCode(4423) {
		t.Errorf("Cara's connection ended with %v, want %d", err, websocket.StatusCode(4423))
	}
	benConn.Close(websocket.StatusNormalClosure, "")
	ben.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "# Ben alone\n", "base_commit": ben.head(), "take_over": true}, 200, nil)

	// While he holds it, nobody can join; a shared draft is refused the same way.
	caraConn = dial(cara, "README.md")
	if locked := text(caraConn, "locked"); locked["editor"].(obj)["name"] != "Ben" {
		t.Errorf("Cara's locked = %v", locked)
	}
	cara.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "x", "base_commit": cara.head(), "shared": true}, 423, nil)

	// He lets go by writing the draft as shared again: the room starts afresh, and anyone may write the draft.
	ben.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "# Ben alone\n", "base_commit": ben.head(), "shared": true}, 200, nil)
	caraConn = dial(cara, "README.md")
	if hello := text(caraConn, "hello"); hello["init"] != true {
		t.Fatalf("Cara's hello after the reset = %v", hello)
	}
	send(caraConn, 0, "c1")
	cara.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "# Cara too\n", "base_commit": cara.head(), "shared": true}, 200, nil)

	// Discarding the draft ends the room, and everyone in it is told by whom.
	ben.call("DELETE", "/api/workspaces/docs/drafts/README.md", nil, 204, nil)
	if gone := text(caraConn, "gone"); gone["actor"] != "Ben" {
		t.Errorf("gone = %v", gone)
	}
	if _, _, err := caraConn.Read(ctx); websocket.CloseStatus(err) != websocket.StatusCode(4410) {
		t.Errorf("Cara's connection ended with %v, want %d", err, websocket.StatusCode(4410))
	}

	// A viewer cannot join at all.
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "viewer"}, 200, nil)
	dan := a.signIn("dan@example.com", "Dan")
	u, _ := url.Parse(a.url)
	_, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+"/api/workspaces/docs/collab/README.md",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {dan.http.Jar.Cookies(u)[0].String()}}})
	if err == nil || res == nil || res.StatusCode != http.StatusForbidden {
		t.Errorf("a viewer's connection: err = %v, status = %v", err, res)
	}
}
