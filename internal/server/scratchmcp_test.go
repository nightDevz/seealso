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

// Agents and the Scratchpad: they read it with any token, write in it with a
// "write" token, and leave alone a note someone is writing in.
func TestScratchOverMCP(t *testing.T) {
	a, ana := withWorkspace(t)
	writer := agent(t, a, ana.token("write"))
	proposer := agent(t, a, ana.token("propose"))

	block := "```artifact-react\nexport default function App() { return <p>Hi</p> }\n```"
	out, errText := writer("create_scratch_note", obj{"workspace": "docs", "title": "Mobile app POC", "folder": "Prototypes", "content": "A first try.\n\n" + block})
	if errText != "" {
		t.Fatalf("create_scratch_note: %s", errText)
	}
	id, _ := out["id"].(string)
	if out["folder"] != "Prototypes" || out["title"] != "Mobile app POC" || out["link"] != "/w/docs/scratch/"+id {
		t.Errorf("created = %v", out)
	}

	// People see it in the app, written by Ana's agent.
	var note struct{ Content, Folder string }
	ana.call("GET", "/api/workspaces/docs/scratch/"+id, nil, 200, &note)
	if note.Content != "# Mobile app POC\n\nA first try.\n\n"+block+"\n" {
		t.Errorf("content = %q", note.Content)
	}

	// Listing and reading; a propose token may read.
	out, errText = proposer("list_scratch_notes", obj{"workspace": "docs"})
	if errText != "" || len(out["notes"].([]any)) != 1 || out["folders"].([]any)[0] != "Prototypes" {
		t.Errorf("list = %v %s", out, errText)
	}
	if _, has := out["notes"].([]any)[0].(obj)["content"]; has {
		t.Errorf("the list carries the notes' text")
	}
	out, _ = proposer("read_scratch_note", obj{"workspace": "docs", "id": id})
	if !strings.Contains(out["content"].(string), "A first try.") {
		t.Errorf("read = %v", out)
	}

	// ...but not write, and is told why.
	if _, errText = proposer("create_scratch_note", obj{"workspace": "docs", "title": "Nope"}); !strings.Contains(errText, `scope "write"`) {
		t.Errorf("propose token created a note: %q", errText)
	}
	if _, errText = proposer("edit_scratch_note", obj{"workspace": "docs", "id": id, "content": "x"}); !strings.Contains(errText, `scope "write"`) {
		t.Errorf("propose token edited a note: %q", errText)
	}

	// Edits replace exact text; ambiguous or missing text changes nothing.
	if _, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id, "edits": []obj{{"old_text": "A first try.", "new_text": "A second try."}}}); errText != "" {
		t.Fatalf("edit: %s", errText)
	}
	if _, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id, "edits": []obj{{"old_text": "nowhere", "new_text": "x"}}}); !strings.Contains(errText, "not found") {
		t.Errorf("missing old_text: %q", errText)
	}
	if _, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id}); !strings.Contains(errText, "either content") {
		t.Errorf("no change given: %q", errText)
	}
	out, _ = writer("read_scratch_note", obj{"workspace": "docs", "id": id})
	if !strings.Contains(out["content"].(string), "A second try.") {
		t.Errorf("after edit = %v", out["content"])
	}

	// Into another folder, and an unknown note.
	if out, errText = writer("move_scratch_note_to_folder", obj{"workspace": "docs", "id": id, "folder": "Done/2026"}); errText != "" || out["folder"] != "Done/2026" {
		t.Errorf("move = %v %s", out, errText)
	}
	if _, errText = writer("read_scratch_note", obj{"workspace": "docs", "id": "00000000-0000-0000-0000-000000000000"}); errText == "" {
		t.Errorf("read an unknown note")
	}

	// While Ana writes in the note in the app, her agent may not change it.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	u, _ := url.Parse(a.url)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+"/api/workspaces/docs/scratch/"+id+"/collab",
		&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {ana.http.Jar.Cookies(u)[0].String()}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := conn.Read(ctx); err != nil { // hello: she is in the room
		t.Fatal(err)
	}
	if _, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id, "content": "# Replaced\n"}); !strings.Contains(errText, "writing in this note now") {
		t.Errorf("edited a note being written in: %q", errText)
	}
	conn.Close(websocket.StatusNormalClosure, "")
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id, "content": "# Replaced\n"})
		if errText == "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if errText != "" {
		t.Errorf("after she left: %q", errText)
	}
}
