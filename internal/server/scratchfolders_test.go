package server_test

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Folders in the Scratchpad: anyone who can write in it organizes it.
func TestScratchFolders(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "viewer"}, 200, nil)
	vic := a.signIn("vic@example.com", "Vic") // a viewer
	const S = "/api/workspaces/docs/scratch"
	const F = "/api/workspaces/docs/scratch-folders"

	type note struct{ ID, Title, Folder string }
	type list struct {
		Notes   []note
		Folders []string
	}
	folders := func() []string {
		var l list
		vic.call("GET", S, nil, 200, &l)
		return l.Folders
	}

	// A note made in a nested folder makes the folders it is in; names are tidied.
	var n note
	vic.call("POST", S, obj{"title": "Launch", "folder": " Planning /  Q3  launch "}, 201, &n)
	if n.Folder != "Planning/Q3 launch" {
		t.Fatalf("folder = %q", n.Folder)
	}
	if got := folders(); !reflect.DeepEqual(got, []string{"Planning", "Planning/Q3 launch"}) {
		t.Errorf("folders = %v", got)
	}

	// An empty folder stays; the same name twice, or a bad name, is refused.
	vic.call("POST", F, obj{"path": "Ideas"}, 201, nil)
	vic.call("POST", F, obj{"path": "ideas"}, 201, nil) // a different name
	vic.call("POST", F, obj{"path": "Ideas"}, 400, nil)
	vic.call("POST", F, obj{"path": "a//b"}, 400, nil)
	vic.call("POST", F, obj{"path": " "}, 400, nil)
	vic.call("POST", F, obj{"path": "a/b/c/d/e/f/g"}, 400, nil)

	// Moving a note between folders, and to the top.
	vic.call("PATCH", S+"/"+n.ID, obj{"folder": "Ideas"}, 200, &n)
	if n.Folder != "Ideas" {
		t.Errorf("moved to %q", n.Folder)
	}
	vic.call("PATCH", S+"/"+n.ID, obj{"folder": ""}, 200, &n)
	if n.Folder != "" {
		t.Errorf("moved to the top: %q", n.Folder)
	}
	vic.call("PATCH", S+"/"+n.ID, obj{"folder": "Planning/Q3 launch"}, 200, &n)

	// Renaming a folder takes its notes and folders with it; not into itself, not onto another.
	vic.call("PATCH", F, obj{"from": "Planning", "to": "Planning/Inner"}, 400, nil)
	vic.call("PATCH", F, obj{"from": "Planning", "to": "Ideas"}, 400, nil)
	vic.call("PATCH", F, obj{"from": "Nope", "to": "Other"}, 404, nil)
	vic.call("PATCH", F, obj{"from": "Planning", "to": "Plans/2026"}, 200, nil)
	vic.call("GET", S+"/"+n.ID, nil, 200, &n)
	if n.Folder != "Plans/2026/Q3 launch" {
		t.Errorf("after the rename the note is in %q", n.Folder)
	}
	if got := folders(); !reflect.DeepEqual(got, []string{"Ideas", "ideas", "Plans", "Plans/2026", "Plans/2026/Q3 launch"}) {
		t.Errorf("folders after rename = %v", got)
	}

	// A folder with notes in it cannot be deleted; an empty one can.
	vic.call("DELETE", F+"?path=Plans", nil, 400, nil)
	vic.call("DELETE", F+"?path=ideas", nil, 204, nil)
	vic.call("DELETE", F+"?path=ideas", nil, 404, nil)
	vic.call("PATCH", S+"/"+n.ID, obj{"folder": ""}, 200, nil)
	vic.call("DELETE", F+"?path=Plans", nil, 204, nil)
	if got := folders(); !reflect.DeepEqual(got, []string{"Ideas"}) {
		t.Errorf("folders after deleting = %v", got)
	}

	// A token that may only read or propose cannot organize the Scratchpad.
	secret := vic.token("propose")
	for _, c := range []struct{ method, path, body string }{
		{"POST", F, `{"path":"Agents"}`},
		{"PATCH", S + "/" + n.ID, `{"folder":"Ideas"}`},
	} {
		req, _ := http.NewRequest(c.method, a.url+c.path, strings.NewReader(c.body))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 403 {
			t.Errorf("%s %s with a propose token: %d", c.method, c.path, res.StatusCode)
		}
	}
}
