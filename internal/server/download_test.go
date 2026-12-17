package server_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"sort"
	"strings"
	"testing"
)

// Downloads: a folder or the whole workspace as a zip, a page, a Scratchpad
// note, and a Scratchpad folder; readers may download, strangers may not.
func TestDownloads(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.commit("", 201,
		obj{"path": "guides/setup.md", "content": "# Setup\n"},
		obj{"path": "guides/api/auth.md", "content": "# Auth\n"},
		obj{"path": "guides/api/demo.jsx", "content": "export default function App() { return null }\n"},
		obj{"path": "other.md", "content": "# Other\n"})
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "viewer"}, 200, nil)
	vic := a.signIn("vic@example.com", "Vic") // a reader

	get := func(p *person, path string, want int) (*http.Response, []byte) {
		t.Helper()
		res, err := p.http.Get(a.url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != want {
			t.Fatalf("GET %s: status %d, want %d: %s", path, res.StatusCode, want, body)
		}
		return res, body
	}
	unzip := func(body []byte) map[string]string {
		t.Helper()
		zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
		if err != nil {
			t.Fatalf("not a zip: %v", err)
		}
		files := map[string]string{}
		for _, f := range zr.File {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			files[f.Name] = string(b)
		}
		return files
	}
	names := func(m map[string]string) string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	W := "/api/workspaces/docs"

	// A folder: everything below it, in a folder of its name.
	res, body := get(vic, W+"/archive?path=guides", 200)
	if cd := res.Header.Get("Content-Disposition"); !strings.Contains(cd, `filename=guides.zip`) {
		t.Errorf("Content-Disposition = %q", cd)
	}
	files := unzip(body)
	if got := names(files); got != "guides/api/auth.md guides/api/demo.jsx guides/setup.md" {
		t.Errorf("folder zip = %s", got)
	}
	if files["guides/setup.md"] != "# Setup\n" {
		t.Errorf("setup.md = %q", files["guides/setup.md"])
	}
	// A folder inside a folder starts at its own name.
	_, body = get(vic, W+"/archive?path=guides/api", 200)
	if got := names(unzip(body)); got != "api/auth.md api/demo.jsx" {
		t.Errorf("inner folder zip = %s", got)
	}
	// The whole workspace, in a folder named after it.
	_, body = get(vic, W+"/archive", 200)
	if got := names(unzip(body)); !strings.Contains(got, "docs/other.md") || !strings.Contains(got, "docs/guides/api/auth.md") {
		t.Errorf("workspace zip = %s", got)
	}
	get(vic, W+"/archive?path=nowhere", 404)
	get(vic, W+"/archive?path=../etc", 400)

	// A page is its Markdown.
	res, body = get(vic, W+"/raw/guides/setup.md?download=1", 200)
	if string(body) != "# Setup\n" || !strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("page download = %q %v", body, res.Header)
	}

	// Scratchpad: a note, a folder, and all of it. Folder names are made safe in the zip.
	type note struct{ ID string }
	var plan, idea, weird note
	vic.call("POST", W+"/scratch", obj{"title": "Plan: Q3/Q4?", "folder": "Plans"}, 201, &plan)
	vic.call("PUT", W+"/scratch/"+plan.ID, obj{"content": "# Plan: Q3/Q4?\n\nShip it.\n"}, 200, nil)
	vic.call("POST", W+"/scratch", obj{"title": "Idea", "folder": "Plans/Later"}, 201, &idea)
	vic.call("POST", W+"/scratch", obj{"title": "Idea", "folder": ".."}, 201, &weird)

	res, body = get(vic, W+"/scratch/"+plan.ID+"/download", 200)
	if string(body) != "# Plan: Q3/Q4?\n\nShip it.\n" || !strings.Contains(res.Header.Get("Content-Disposition"), "Plan- Q3-Q4-.md") {
		t.Errorf("note download = %q %q", body, res.Header.Get("Content-Disposition"))
	}
	_, body = get(vic, W+"/scratch-archive?folder=Plans", 200)
	if got := names(unzip(body)); got != "Plans/Later/Idea.md Plans/Plan- Q3-Q4-.md" {
		t.Errorf("scratch folder zip = %s", got)
	}
	_, body = get(vic, W+"/scratch-archive", 200)
	all := unzip(body)
	for name := range all {
		if strings.Contains(name, "..") {
			t.Errorf("a name in the zip leaves its folder: %s", name)
		}
	}
	if len(all) != 3 {
		t.Errorf("whole Scratchpad zip = %s", names(all))
	}
	get(vic, W+"/scratch-archive?folder=Nowhere", 404)

	// Someone who cannot open the workspace gets nothing.
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "none"}, 200, nil)
	eve := a.signIn("eve@example.com", "Eve")
	get(eve, W+"/archive", 404)
	get(eve, W+"/scratch/"+plan.ID+"/download", 404)
	get(eve, W+"/scratch-archive", 404)
}
