package server_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"see-also/internal/core"
	"see-also/internal/gitstore"
	"see-also/internal/mcpserver"
	"see-also/internal/server"
	"see-also/internal/store"
	"see-also/internal/testdb"
)

type app struct {
	t    *testing.T
	url  string
	core *core.Core
}

// person is one signed-in browser.
type person struct {
	*app
	http *http.Client
}

func start(t *testing.T) *app {
	t.Helper()
	return startWithAdmins(t)
}

// startWithAdmins starts the app with SEEALSO_ADMIN_EMAILS set to these.
func startWithAdmins(t *testing.T, admins ...string) *app {
	t.Helper()
	st := testdb.New(t)
	st.AdminEmails = admins
	if err := st.EnsureAdmins(context.Background()); err != nil {
		t.Fatal(err)
	}
	c, err := core.New(st, t.TempDir(), []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(c, server.Config{DevLogin: true})
	if err != nil {
		t.Fatal(err)
	}
	srv.MCP = mcpserver.Handler(c)
	ts := httptest.NewServer(srv.Handler())
	srv.Cfg.PublicURL = ts.URL
	t.Cleanup(func() { ts.Close(); c.Wait() })
	return &app{t: t, url: ts.URL, core: c}
}

func (a *app) signIn(email, name string) *person {
	a.t.Helper()
	jar, _ := cookiejar.New(nil)
	p := &person{app: a, http: &http.Client{Jar: jar}}
	p.call("POST", "/api/auth/dev", map[string]string{"email": email, "name": name}, 200, nil)
	return p
}

// call makes a JSON request, checks the status, and decodes the answer into out.
func (p *person) call(method, path string, body any, wantStatus int, out any) {
	p.t.Helper()
	p.do(method, path, body, nil, wantStatus, out)
}

func (p *person) do(method, path string, body any, headers map[string]string, wantStatus int, out any) {
	p.t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, p.url+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := p.http.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		p.t.Fatalf("%s %s: status %d, want %d\n%s", method, path, res.StatusCode, wantStatus, data)
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			p.t.Fatalf("%s %s: %v\n%s", method, path, err, data)
		}
	}
}

type obj = map[string]any

func (p *person) commit(base string, wantStatus int, changes ...obj) obj {
	p.t.Helper()
	var out obj
	p.call("POST", "/api/workspaces/docs/commits", obj{"base_commit": base, "changes": changes}, wantStatus, &out)
	return out
}

func (p *person) head() string {
	p.t.Helper()
	var out struct{ Head string }
	p.call("GET", "/api/workspaces/docs", nil, 200, &out)
	return out.Head
}

func (p *person) token(scope string) string {
	p.t.Helper()
	var out struct{ Secret string }
	p.call("POST", "/api/tokens", obj{"name": scope + " token", "scope": scope}, 201, &out)
	return out.Secret
}

// withWorkspace signs Ana in (the first user, so the admin) and creates "docs".
func withWorkspace(t *testing.T) (*app, *person) {
	a := start(t)
	ana := a.signIn("ana@example.com", "Ana")
	ana.call("POST", "/api/workspaces", obj{"slug": "docs", "name": "Docs"}, 201, nil)
	// New workspaces let everyone read; most tests want everyone to edit.
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "editor"}, 200, nil)
	return a, ana
}

const tenLines = "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n"

func TestSignInAndWorkspaces(t *testing.T) {
	a := start(t)
	anonymous := &person{app: a, http: http.DefaultClient}
	anonymous.call("GET", "/api/me", nil, 401, nil)
	anonymous.call("GET", "/api/workspaces", nil, 401, nil)

	ana := a.signIn("ana@example.com", "Ana")
	var me struct {
		User struct {
			Name    string
			IsAdmin bool `json:"is_admin"`
		}
	}
	ana.call("GET", "/api/me", nil, 200, &me)
	if me.User.Name != "Ana" || !me.User.IsAdmin {
		t.Errorf("me = %+v", me)
	}
	ana.call("POST", "/api/workspaces", obj{"slug": "docs", "name": "Docs"}, 201, nil)
	ana.call("POST", "/api/workspaces", obj{"slug": "docs", "name": "Again"}, 400, nil)

	ben := a.signIn("ben@example.com", "Ben")
	ben.call("POST", "/api/workspaces", obj{"slug": "bens", "name": "Ben's"}, 403, nil)
	var list struct{ Workspaces []struct{ Slug, Role string } }
	// Everyone who signs in can read a new workspace, but not change it.
	ben.call("GET", "/api/workspaces", nil, 200, &list)
	if len(list.Workspaces) != 1 || list.Workspaces[0].Role != "viewer" {
		t.Errorf("ben sees %+v, want docs as a viewer", list)
	}
	ben.commit("", 403, obj{"path": "x.md", "content": "x\n"})
	ana.call("PATCH", "/api/workspaces/docs", obj{"default_role": "editor"}, 200, nil)
	ben.call("GET", "/api/workspaces", nil, 200, &list)
	if len(list.Workspaces) != 1 || list.Workspaces[0].Role != "editor" {
		t.Errorf("ben sees %+v", list)
	}
	ben.call("GET", "/api/workspaces/docs/remotes", nil, 403, nil)
	ben.call("GET", "/api/workspaces/nope/tree", nil, 404, nil)

	// A request that a page on another site makes with Ana's cookie is refused.
	ana.do("POST", "/api/workspaces", obj{"slug": "evil", "name": "x"}, map[string]string{"Origin": "https://evil.example"}, 403, nil)

	ana.call("POST", "/api/auth/logout", nil, 204, nil)
	ana.call("GET", "/api/me", nil, 401, nil)
}

func TestEditingOverTheAPI(t *testing.T) {
	_, ana := withWorkspace(t)
	base := ana.head()
	c1 := ana.commit(base, 201, obj{"path": "guides/setup.md", "content": "# Setup\n\n" + tenLines})["commit"].(string)

	var tree struct {
		Entries []struct{ Path, Title, Kind string }
	}
	ana.call("GET", "/api/workspaces/docs/tree", nil, 200, &tree)
	if len(tree.Entries) != 2 || tree.Entries[1].Path != "guides/setup.md" || tree.Entries[1].Title != "Setup" || tree.Entries[1].Kind != "markdown" {
		t.Errorf("tree = %+v", tree)
	}
	var file struct {
		Content  string
		Commit   string
		Headings []struct{ ID string }
	}
	ana.call("GET", "/api/workspaces/docs/files/guides/setup.md", nil, 200, &file)
	if !strings.HasPrefix(file.Content, "# Setup") || file.Commit != c1 || file.Headings[0].ID != "setup" {
		t.Errorf("file = %+v", file)
	}
	ana.call("GET", "/api/workspaces/docs/files/guides/missing.md", nil, 404, nil)

	// Ben saves a change to the first line; Ana, still on c1, saves the last line: merged.
	ben := ana.signIn("ben@example.com", "Ben")
	ben.commit(c1, 201, obj{"path": "guides/setup.md", "content": "# Setup\n\n" + strings.Replace(tenLines, "line 1\n", "line 1 by Ben\n", 1)})
	ana.commit(c1, 201, obj{"path": "guides/setup.md", "content": "# Setup\n\n" + strings.Replace(tenLines, "line 10\n", "line 10 by Ana\n", 1)})
	ana.call("GET", "/api/workspaces/docs/files/guides/setup.md", nil, 200, &file)
	if !strings.Contains(file.Content, "line 1 by Ben") || !strings.Contains(file.Content, "line 10 by Ana") {
		t.Errorf("merged content:\n%s", file.Content)
	}
	// Ana, still on c1, changes the line Ben changed: refused, with the file named.
	out := ana.commit(c1, 409, obj{"path": "guides/setup.md", "content": "# Setup\n\n" + strings.Replace(tenLines, "line 1\n", "line 1 by Ana\n", 1)})
	if paths := out["conflict"].(obj)["paths"].([]any); len(paths) != 1 || paths[0] != "guides/setup.md" {
		t.Errorf("conflict = %v", out)
	}

	var history struct {
		Versions []struct{ Commit, Author string }
	}
	ana.call("GET", "/api/workspaces/docs/history?path=guides/setup.md", nil, 200, &history)
	if len(history.Versions) != 3 || history.Versions[0].Author != "Ana" || history.Versions[2].Commit != c1 {
		t.Errorf("history = %+v", history)
	}
	var diff struct{ Patch, Old, New string }
	ana.call("GET", "/api/workspaces/docs/diff?path=guides/setup.md&to="+history.Versions[1].Commit, nil, 200, &diff)
	if !strings.Contains(diff.Patch, "+line 1 by Ben") {
		t.Errorf("diff = %+v", diff)
	}
	ana.call("POST", "/api/workspaces/docs/restore", obj{"path": "guides/setup.md", "commit": c1}, 201, nil)
	ana.call("GET", "/api/workspaces/docs/files/guides/setup.md", nil, 200, &file)
	if strings.Contains(file.Content, "by Ben") {
		t.Errorf("restore did not bring back the first version:\n%s", file.Content)
	}

	var search struct {
		Hits []struct{ Path, Snippet string }
	}
	ana.call("GET", "/api/workspaces/docs/search?q=setup", nil, 200, &search)
	if len(search.Hits) != 1 || search.Hits[0].Path != "guides/setup.md" {
		t.Errorf("search = %+v", search)
	}
	// A move says which files had their links rewritten: here the front page, which links into the folder.
	ana.commit(ana.head(), 201, obj{"path": "README.md", "content": "# Docs\n\nStart with the [setup](guides/setup.md).\n"})
	var moved struct {
		Commit       string
		LinksUpdated []string `json:"links_updated"`
	}
	ana.call("POST", "/api/workspaces/docs/move", obj{"from": "guides", "to": "handbook"}, 201, &moved)
	if moved.Commit == "" || len(moved.LinksUpdated) != 1 || moved.LinksUpdated[0] != "README.md" {
		t.Errorf("move = %+v", moved)
	}
	ana.call("GET", "/api/workspaces/docs/files/README.md", nil, 200, &file)
	if !strings.Contains(file.Content, "[setup](handbook/setup.md)") {
		t.Errorf("the link to the moved page was not rewritten:\n%s", file.Content)
	}
	ana.call("GET", "/api/workspaces/docs/files/handbook/setup.md", nil, 200, nil)
	ana.call("POST", "/api/workspaces/docs/delete", obj{"path": "handbook"}, 201, nil)
	ana.call("GET", "/api/workspaces/docs/files/handbook/setup.md", nil, 404, nil)
}

func TestDraftsAreSharedAndLocked(t *testing.T) {
	_, ana := withWorkspace(t)
	ben := ana.signIn("ben@example.com", "Ben")
	head := ana.head()

	ana.call("GET", "/api/workspaces/docs/drafts/README.md", nil, 404, nil)
	ana.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "# Ana is typing\n", "base_commit": head}, 200, nil)
	var draft struct {
		Content string
		Editor  struct{ Name string }
	}
	ben.call("GET", "/api/workspaces/docs/drafts/README.md", nil, 200, &draft) // Ben can watch
	if draft.Content != "# Ana is typing\n" || draft.Editor.Name != "Ana" {
		t.Errorf("draft = %+v", draft)
	}
	var locked struct{ Editor struct{ Name string } }
	ben.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "ben", "base_commit": head}, 423, &locked)
	if locked.Editor.Name != "Ana" {
		t.Errorf("locked = %+v", locked)
	}
	ben.call("DELETE", "/api/workspaces/docs/drafts/README.md", nil, 423, nil)
	ben.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "# Ben took over\n", "base_commit": head, "take_over": true}, 200, nil)
	ana.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "ana", "base_commit": head}, 423, nil)

	// A page someone is writing in cannot be moved from under them.
	var busy struct {
		Error struct{ Code, Message string }
	}
	ana.call("POST", "/api/workspaces/docs/move", obj{"from": "README.md", "to": "start.md"}, 409, &busy)
	if busy.Error.Code != "busy" || !strings.Contains(busy.Error.Message, "Ben is editing README.md") {
		t.Errorf("busy = %+v", busy)
	}

	// Saving the document clears its draft.
	ben.commit(head, 201, obj{"path": "README.md", "content": "# Ben took over\n"})
	ben.call("GET", "/api/workspaces/docs/drafts/README.md", nil, 404, nil)
}

func upload(p *person, dir, name string, data []byte) (path string) {
	p.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("dir", dir)
	part, _ := form.CreateFormFile("file", name)
	part.Write(data)
	form.Close()
	req, _ := http.NewRequest("POST", p.url+"/api/workspaces/docs/uploads", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := p.http.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct{ Path string }
	if res.StatusCode != 201 || json.NewDecoder(res.Body).Decode(&out) != nil {
		p.t.Fatalf("upload: status %d", res.StatusCode)
	}
	return out.Path
}

func TestUploadsAndRawFiles(t *testing.T) {
	_, ana := withWorkspace(t)
	png := []byte("\x89PNG\r\n\x1a\n\x00fake")
	if got := upload(ana, "guides/img", "My Flow (v2).png", png); got != "guides/img/My-Flow-v2-.png" {
		t.Errorf("path = %q", got)
	}
	if got := upload(ana, "guides/img", "My Flow (v2).png", png); got != "guides/img/My-Flow-v2--1.png" {
		t.Errorf("second upload path = %q", got)
	}
	get := func(path string) *http.Response {
		res, err := ana.http.Get(ana.url + path)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := get("/api/workspaces/docs/raw/guides/img/My-Flow-v2-.png")
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, png) {
		t.Errorf("raw png: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("raw files must be sandboxed, got %q", res.Header.Get("Content-Security-Policy"))
	}
	// A stored HTML page is handed over as a download, never shown as a page of this site.
	ana.commit("", 201, obj{"path": "page.html", "content": "<script>alert(1)</script>"})
	res = get("/api/workspaces/docs/raw/page.html")
	if ct := res.Header.Get("Content-Type"); strings.Contains(ct, "html") || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment") {
		t.Errorf("html served as %q, disposition %q", ct, res.Header.Get("Content-Disposition"))
	}
}

func git(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=Cleo", "GIT_AUTHOR_EMAIL=cleo@example.com", "GIT_COMMITTER_NAME=Cleo", "GIT_COMMITTER_EMAIL=cleo@example.com"}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func mustGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := git(t, dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func TestCloneAndPushWithAToken(t *testing.T) {
	a, ana := withWorkspace(t)
	withToken := func(token string) string {
		u, _ := url.Parse(a.url + "/git/docs.git")
		u.User = url.UserPassword("ana", token)
		return u.String()
	}
	if out, err := git(t, "", "clone", "--quiet", a.url+"/git/docs.git", filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatalf("clone without a token worked: %s", out)
	}
	if out, err := git(t, "", "clone", "--quiet", withToken("sa_wrong"), filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatalf("clone with a wrong token worked: %s", out)
	}

	clone := filepath.Join(t.TempDir(), "clone")
	mustGit(t, "", "clone", "--quiet", withToken(ana.token("write")), clone)
	os.WriteFile(filepath.Join(clone, "local.md"), []byte("# Written in a local editor\n\nzebra crossing\n"), 0o644)
	mustGit(t, clone, "add", ".")
	mustGit(t, clone, "commit", "--quiet", "-m", "local edit")
	mustGit(t, clone, "push", "--quiet", "origin", "main")

	// The pushed file is there, searchable, and titled for navigation.
	if pushed := mustGit(t, clone, "rev-parse", "HEAD"); ana.head() != pushed {
		t.Errorf("server head %s, pushed %s", ana.head(), pushed)
	}
	var search struct {
		Hits []struct{ Path, Title string }
	}
	ana.call("GET", "/api/workspaces/docs/search?q=zebra", nil, 200, &search)
	if len(search.Hits) != 1 || search.Hits[0].Title != "Written in a local editor" {
		t.Errorf("search = %+v", search)
	}

	// History cannot be rewritten from outside.
	mustGit(t, clone, "commit", "--quiet", "--amend", "-m", "rewritten")
	if out, err := git(t, clone, "push", "--quiet", "--force", "origin", "main"); err == nil {
		t.Errorf("a force push was accepted: %s", out)
	}

	// A token that may only propose can clone but not push.
	readClone := filepath.Join(t.TempDir(), "read")
	mustGit(t, "", "clone", "--quiet", withToken(ana.token("propose")), readClone)
	os.WriteFile(filepath.Join(readClone, "nope.md"), []byte("x\n"), 0o644)
	mustGit(t, readClone, "add", ".")
	mustGit(t, readClone, "commit", "--quiet", "-m", "should not land")
	if out, err := git(t, readClone, "push", "--quiet", "origin", "main"); err == nil {
		t.Errorf("a propose-only token pushed: %s", out)
	}
}

func TestLiveChannel(t *testing.T) {
	a, ana := withWorkspace(t)
	ben := a.signIn("ben@example.com", "Ben")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	dial := func(p *person) *websocket.Conn {
		u, _ := url.Parse(a.url)
		conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(a.url, "http")+"/api/workspaces/docs/live",
			&websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {p.http.Jar.Cookies(u)[0].String()}}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.CloseNow() })
		return conn
	}
	// next reads messages until one of the wanted type arrives.
	next := func(conn *websocket.Conn, typ string, ok func(obj) bool) obj {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Fatalf("waiting for %q: %v", typ, err)
			}
			var msg obj
			json.Unmarshal(data, &msg)
			if msg["type"] == typ && (ok == nil || ok(msg)) {
				return msg
			}
		}
	}

	anaConn := dial(ana)
	benConn := dial(ben)
	next(anaConn, "presence", func(m obj) bool { return len(m["users"].([]any)) == 2 })

	// Ben opens a document for editing; Ana sees it.
	benConn.Write(ctx, websocket.MessageText, []byte(`{"type":"presence","path":"README.md","editing":true}`))
	next(anaConn, "presence", func(m obj) bool {
		for _, u := range m["users"].([]any) {
			if u := u.(obj); u["name"] == "Ben" && u["path"] == "README.md" && u["editing"] == true {
				return true
			}
		}
		return false
	})

	// Ben saves; Ana is told which files changed.
	ben.commit(ben.head(), 201, obj{"path": "new.md", "content": "# New\n"})
	msg := next(anaConn, "head", nil)
	if paths := msg["paths"].([]any); len(paths) != 1 || paths[0] != "new.md" || msg["actor"] != "Ben" {
		t.Errorf("head event = %v", msg)
	}

	// Ben holds a draft and closes his tab: the lock is released for Ana.
	ben.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "draft", "base_commit": ben.head()}, 200, nil)
	ana.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "ana", "base_commit": ana.head()}, 423, nil)
	benConn.Close(websocket.StatusNormalClosure, "")
	next(anaConn, "presence", func(m obj) bool { return len(m["users"].([]any)) == 1 })
	ana.call("PUT", "/api/workspaces/docs/drafts/README.md", obj{"content": "ana", "base_commit": ana.head()}, 200, nil)
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

// agent connects an MCP client with the given token.
func agent(t *testing.T, a *app, token string) func(tool string, args obj) (obj, string) {
	t.Helper()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: a.url + "/mcp", HTTPClient: &http.Client{Transport: bearer{token}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return func(tool string, args obj) (obj, string) {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		text := ""
		for _, c := range res.Content {
			if tc, ok := c.(*mcp.TextContent); ok {
				text += tc.Text
			}
		}
		if res.IsError {
			return nil, text
		}
		var out obj
		json.Unmarshal([]byte(text), &out)
		return out, ""
	}
}

func TestAgentsOverMCP(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.commit("", 201, obj{"path": "guides/setup.md", "content": "# Setup\n\nRun the installer.\n\nRun the tests.\n"})

	// Without a token there is no MCP.
	res, _ := http.Post(a.url+"/mcp", "application/json", strings.NewReader("{}"))
	if res.StatusCode != 401 {
		t.Errorf("mcp without a token: status %d", res.StatusCode)
	}

	proposer := agent(t, a, ana.token("propose"))
	out, errText := proposer("list_workspaces", obj{})
	if errText != "" || out["workspaces"].([]any)[0].(obj)["can_write"] != "proposals_only" {
		t.Fatalf("list_workspaces = %v %s", out, errText)
	}
	out, _ = proposer("search", obj{"workspace": "docs", "query": "installer"})
	if hits := out["hits"].([]any); len(hits) != 1 || hits[0].(obj)["path"] != "guides/setup.md" {
		t.Errorf("search = %v", out)
	}
	out, _ = proposer("read_document", obj{"workspace": "docs", "path": "guides/setup.md"})
	if !strings.Contains(out["content"].(string), "Run the installer.") || out["commit"] == "" {
		t.Errorf("read_document = %v", out)
	}
	out, _ = proposer("get_outline", obj{"workspace": "docs", "path": "guides/setup.md"})
	if out["title"] != "Setup" {
		t.Errorf("get_outline = %v", out)
	}

	// A propose-only token cannot touch the workspace directly, and is told what to do instead.
	edits := []obj{{"old_text": "Run the installer.", "new_text": "Run `make install`."}}
	if _, errText = proposer("edit_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/setup.md", "edits": edits}); !strings.Contains(errText, "create_proposal") {
		t.Fatalf("direct edit: %q", errText)
	}
	out, errText = proposer("create_proposal", obj{"workspace": "docs", "title": "Use make install", "description": "The installer was replaced."})
	if errText != "" || out["proposal"] != "1" {
		t.Fatalf("create_proposal = %v %s", out, errText)
	}
	if _, errText = proposer("edit_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/setup.md", "proposal": "1",
		"edits": []obj{{"old_text": "Run the", "new_text": "x"}}}); !strings.Contains(errText, "occurs 2 times") {
		t.Errorf("ambiguous edit: %q", errText)
	}
	out, errText = proposer("edit_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/setup.md", "proposal": "1", "edits": edits, "message": "Use make install"})
	if errText != "" || !strings.Contains(out["location"].(string), "proposal #1") {
		t.Fatalf("edit_document = %v %s", out, errText)
	}
	proposer("write_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/faq.md", "content": "# FAQ\n", "proposal": "1"})

	// Nothing has changed for readers yet; the proposal shows what would.
	var file struct{ Content string }
	ana.call("GET", "/api/workspaces/docs/files/guides/setup.md", nil, 200, &file)
	if strings.Contains(file.Content, "make install") {
		t.Errorf("the proposal leaked into the workspace:\n%s", file.Content)
	}
	var proposals struct {
		Proposals []struct {
			Number  int
			Title   string
			Base    string
			Head    string
			Author  string
			Changes []struct{ Status, Path string }
		}
	}
	ana.call("GET", "/api/workspaces/docs/proposals", nil, 200, &proposals)
	p := proposals.Proposals[0]
	if len(proposals.Proposals) != 1 || p.Title != "Use make install" || len(p.Changes) != 2 || p.Changes[0].Path != "guides/faq.md" || p.Changes[0].Status != "A" {
		t.Fatalf("proposals = %+v", proposals)
	}
	var diff struct{ Patch string }
	ana.call("GET", fmt.Sprintf("/api/workspaces/docs/diff?path=guides/setup.md&from=%s&to=%s", p.Base, p.Head), nil, 200, &diff)
	if !strings.Contains(diff.Patch, "+Run `make install`.") {
		t.Errorf("proposal diff = %q", diff.Patch)
	}

	// Ana merges it; now it is in the workspace, attributed and labelled.
	ana.call("POST", "/api/workspaces/docs/proposals/1/merge", nil, 200, nil)
	ana.call("GET", "/api/workspaces/docs/files/guides/setup.md", nil, 200, &file)
	if !strings.Contains(file.Content, "make install") {
		t.Errorf("merge did not apply the change:\n%s", file.Content)
	}
	ana.call("GET", "/api/workspaces/docs/proposals", nil, 200, &proposals)
	if len(proposals.Proposals) != 0 {
		t.Errorf("merged proposal is still open: %+v", proposals)
	}
	ana.call("POST", "/api/workspaces/docs/proposals/1/merge", nil, 400, nil)

	// A token with the scope "write" may change the workspace directly, but not blindly overwrite.
	writer := agent(t, a, ana.token("write"))
	if _, errText = writer("write_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/faq.md", "content": "overwritten"}); !strings.Contains(errText, "already exists") {
		t.Errorf("blind overwrite: %q", errText)
	}
	out, errText = writer("write_document", obj{"workspace": "docs", "summary": "How to set things up.", "path": "guides/new.md", "content": "# New\n"})
	if errText != "" || out["location"] != "saved in the workspace" {
		t.Errorf("direct write = %v %s", out, errText)
	}
	out, _ = writer("get_history", obj{"workspace": "docs", "path": "guides/new.md"})
	if v := out["versions"].([]any)[0].(obj); v["author"] != "Ana" {
		t.Errorf("history = %v", out)
	}
	if out, _ = writer("check_links", obj{"workspace": "docs"}); len(out["broken"].([]any)) != 0 {
		t.Errorf("check_links = %v", out)
	}

	// A read-only token cannot write at all.
	reader := agent(t, a, ana.token("read"))
	if _, errText = reader("create_proposal", obj{"workspace": "docs", "title": "x"}); errText == "" {
		t.Errorf("a read-only token created a proposal")
	}
	if _, errText = reader("delete_document", obj{"workspace": "docs", "path": "guides/new.md"}); !strings.Contains(errText, "read-only") {
		t.Errorf("read-only delete: %q", errText)
	}
	// ...and the same token is limited over the plain API too.
	req, _ := http.NewRequest("POST", a.url+"/api/workspaces/docs/delete", strings.NewReader(`{"path":"guides/new.md"}`))
	req.Header.Set("Authorization", "Bearer "+ana.token("read"))
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 403 {
		t.Errorf("read-only token deleted over the API: status %d", res.StatusCode)
	}
}

func TestGitHubWebhookTriggersASync(t *testing.T) {
	a, ana := withWorkspace(t)
	remoteDir := filepath.Join(t.TempDir(), "github.git")
	remote, err := gitstore.Init(remoteDir)
	if err != nil {
		t.Fatal(err)
	}
	var added struct {
		Remote struct {
			ID         string
			LastStatus string `json:"last_status"`
		}
	}
	ana.do("POST", "/api/workspaces/docs/remotes", obj{"name": "github", "url": remoteDir, "webhook_secret": "s3cret"}, nil, 201, &added)
	if added.Remote.LastStatus != "ok" {
		t.Fatalf("first sync: %+v", added)
	}
	head, _ := remote.Head("main")
	if head == "" || head != ana.head() {
		t.Fatalf("remote head %q, app head %q", head, ana.head())
	}
	// Someone edits on GitHub.
	if _, err := remote.Save("main", head, []gitstore.Change{{Path: "from-github.md", Content: []byte("# Edited on GitHub\n")}},
		gitstore.Author{Name: "Dev", Email: "dev@example.com"}, "edit"); err != nil {
		t.Fatal(err)
	}

	hook := func(signature string) int {
		req, _ := http.NewRequest("POST", a.url+"/api/hooks/github/"+added.Remote.ID, strings.NewReader(`{"ref":"refs/heads/main"}`))
		req.Header.Set("X-Hub-Signature-256", signature)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	if status := hook("sha256=" + strings.Repeat("0", 64)); status != 401 {
		t.Errorf("forged webhook: status %d", status)
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write([]byte(`{"ref":"refs/heads/main"}`))
	if status := hook("sha256=" + hex.EncodeToString(mac.Sum(nil))); status != 202 {
		t.Fatalf("signed webhook: status %d", status)
	}
	a.core.Wait()
	ana.call("GET", "/api/workspaces/docs/files/from-github.md", nil, 200, nil)
}

func TestLargeFilesGoToTheMediaStore(t *testing.T) {
	a, ana := withWorkspace(t)
	video := bytes.Repeat([]byte("frame "), 200_000) // 1.2 MB, but a video, so not in git
	p := upload(ana, "media", "demo.mp4", video)
	if p != "media/demo.mp4" {
		t.Fatalf("path = %q", p)
	}

	// Git holds a Git LFS pointer, and .gitattributes says so.
	repo := a.core.Repo(a.ws(t, "docs"))
	head, _ := repo.Head("main")
	pointer, _ := repo.ReadFile(head, "media/demo.mp4")
	sum := sha256.Sum256(video)
	oid := hex.EncodeToString(sum[:])
	if want := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(video)); string(pointer) != want {
		t.Errorf("pointer =\n%s", pointer)
	}
	if attrs, _ := repo.ReadFile(head, ".gitattributes"); string(attrs) != "*.mp4 filter=lfs diff=lfs merge=lfs -text\n" {
		t.Errorf(".gitattributes = %q", attrs)
	}

	// The browser sees the real size and gets the real bytes, in pieces when it asks.
	var tree struct {
		Entries []struct {
			Path  string
			Size  int64
			Media bool
		}
	}
	ana.call("GET", "/api/workspaces/docs/tree", nil, 200, &tree)
	found := false
	for _, e := range tree.Entries {
		if e.Path == "media/demo.mp4" {
			found = e.Size == int64(len(video)) && e.Media
		}
	}
	if !found {
		t.Errorf("tree = %+v", tree.Entries)
	}
	req, _ := http.NewRequest("GET", ana.url+"/api/workspaces/docs/raw/media/demo.mp4", nil)
	req.Header.Set("Range", "bytes=6-11")
	res, err := ana.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 206 || string(body) != "frame " || res.Header.Get("Content-Type") != "video/mp4" {
		t.Errorf("range request: %d %q %s", res.StatusCode, body, res.Header.Get("Content-Type"))
	}

	// A small picture still goes into git as it is.
	upload(ana, "media", "dot.png", []byte("\x89PNG small"))
	if b, _ := repo.ReadFile(func() string { h, _ := repo.Head("main"); return h }(), "media/dot.png"); string(b) != "\x89PNG small" {
		t.Errorf("small file = %q", b)
	}
	// A second video adds no second rule to .gitattributes.
	upload(ana, "media", "other.mp4", []byte("short video"))
	head, _ = repo.Head("main")
	if attrs, _ := repo.ReadFile(head, ".gitattributes"); strings.Count(string(attrs), "*.mp4") != 1 {
		t.Errorf(".gitattributes = %q", attrs)
	}
}

func TestGitLFSAPI(t *testing.T) {
	_, ana := withWorkspace(t)
	token := ana.token("write")
	reader := ana.token("read")
	lfs := func(tok, method, path string, body []byte, wantStatus int) []byte {
		t.Helper()
		req, _ := http.NewRequest(method, ana.url+"/git/docs.git/info/lfs/"+path, bytes.NewReader(body))
		req.SetBasicAuth("me", tok)
		req.Header.Set("Accept", "application/vnd.git-lfs+json")
		req.Header.Set("Content-Type", "application/vnd.git-lfs+json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := io.ReadAll(res.Body)
		if res.StatusCode != wantStatus {
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, res.StatusCode, wantStatus, out)
		}
		return out
	}
	content := []byte("a recording pushed with git lfs")
	sum := sha256.Sum256(content)
	oid := hex.EncodeToString(sum[:])
	batch := func(tok, op string, wantStatus int) map[string]any {
		var out map[string]any
		json.Unmarshal(lfs(tok, "POST", "objects/batch", []byte(fmt.Sprintf(`{"operation":%q,"objects":[{"oid":%q,"size":%d}]}`, op, oid, len(content))), wantStatus), &out)
		return out
	}
	first := func(out map[string]any) map[string]any { return out["objects"].([]any)[0].(map[string]any) }

	if obj := first(batch(token, "download", 200)); obj["error"] == nil {
		t.Errorf("download of a missing object: %v", obj)
	}
	batch(reader, "upload", 403)
	up := first(batch(token, "upload", 200))
	action := up["actions"].(map[string]any)["upload"].(map[string]any)
	if !strings.HasSuffix(action["href"].(string), "/git/docs.git/info/lfs/objects/"+oid) {
		t.Errorf("upload action = %v", action)
	}
	lfs(token, "PUT", "objects/"+oid, []byte("not the right content!!!!!!!!!!"), 422)
	lfs(token, "PUT", "objects/"+oid, content, 200)
	if obj := first(batch(token, "upload", 200)); obj["actions"] != nil {
		t.Errorf("an object already there should not be uploaded again: %v", obj)
	}
	if obj := first(batch(reader, "download", 200)); obj["actions"] == nil {
		t.Errorf("download: %v", obj)
	}
	if got := lfs(reader, "GET", "objects/"+oid, nil, 200); !bytes.Equal(got, content) {
		t.Errorf("downloaded %q", got)
	}

	// A pointer pushed with git then shows the content in the browser.
	pointer := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(content))
	ana.commit("", 201, obj{"path": "talks/recording.mp4", "content": pointer})
	res, _ := ana.http.Get(ana.url + "/api/workspaces/docs/raw/talks/recording.mp4")
	if body, _ := io.ReadAll(res.Body); !bytes.Equal(body, content) {
		t.Errorf("raw of a pushed pointer = %q", body)
	}
	// A pointer whose content never arrived says so.
	ana.commit("", 201, obj{"path": "talks/lost.mp4", "content": strings.Replace(pointer, oid[:8], "00000000", 1)})
	var missing struct{ Error struct{ Message string } }
	ana.call("GET", "/api/workspaces/docs/raw/talks/lost.mp4", nil, 404, &missing)
	if !strings.Contains(missing.Error.Message, "git lfs") {
		t.Errorf("missing content: %+v", missing)
	}
}

func (a *app) ws(t *testing.T, slug string) *store.Workspace {
	t.Helper()
	ws, err := a.core.Store.WorkspaceBySlug(context.Background(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// Summaries: agents give one with every write of a Markdown document, find
// them in the overview first, and learn when a person changed the text since.
func TestSummaries(t *testing.T) {
	a, ana := withWorkspace(t)
	writer := agent(t, a, ana.token("write"))
	guide := "# Install\n\nIntro.\n\n## Linux\n\nUse apt.\n\n## macOS\n\nUse brew.\n"

	if _, errText := writer("write_document", obj{"workspace": "docs", "path": "guides/install.md", "content": guide, "summary": " "}); !strings.Contains(errText, "give a summary") {
		t.Errorf("a write without a summary: %q", errText)
	}
	if _, errText := writer("write_document", obj{"workspace": "docs", "path": "guides/install.md", "content": guide, "summary": strings.Repeat("x", 1001)}); !strings.Contains(errText, "keep it under") {
		t.Errorf("a long summary: %q", errText)
	}
	out, errText := writer("write_document", obj{"workspace": "docs", "path": "guides/install.md", "content": guide, "summary": "How to install on Linux (apt)\nand macOS (brew)."})
	if errText != "" {
		t.Fatal(errText)
	}
	var file struct {
		Content      string
		Summary      string
		SummaryStale bool `json:"summary_stale"`
	}
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	if !strings.HasPrefix(file.Content, "---\nsummary: How to install on Linux (apt) and macOS (brew).\n---\n\n# Install\n") || file.Summary != "How to install on Linux (apt) and macOS (brew)." {
		t.Fatalf("the summary is not in the front matter: %+v", file)
	}
	// Other files carry none.
	if _, errText := writer("write_document", obj{"workspace": "docs", "path": "diagrams/flow.mmd", "content": "graph LR\n a-->b\n", "summary": ""}); errText != "" {
		t.Errorf("a diagram needed a summary: %s", errText)
	}

	// The overview lists documents with their summaries, and leaves out files that are not documents.
	out, _ = writer("get_overview", obj{"workspace": "docs"})
	docs := map[string]obj{}
	for _, d := range out["documents"].([]any) {
		docs[d.(obj)["path"].(string)] = d.(obj)
	}
	if docs["guides/install.md"]["summary"] != "How to install on Linux (apt) and macOS (brew)." || docs["guides/install.md"]["words"] == nil {
		t.Errorf("overview entry = %v", docs["guides/install.md"])
	}
	if docs["README.md"] == nil || docs["README.md"]["summary"] != nil || out["missing_summaries"].(float64) < 1 {
		t.Errorf("a document without a summary: %v, missing = %v", docs["README.md"], out["missing_summaries"])
	}
	out, _ = writer("get_overview", obj{"workspace": "docs", "path": "guides"})
	if n := len(out["documents"].([]any)); n != 1 {
		t.Errorf("overview of one folder has %d documents", n)
	}
	out, _ = writer("search", obj{"workspace": "docs", "query": "brew"})
	if hits := out["hits"].([]any); len(hits) != 1 || hits[0].(obj)["summary"] == nil {
		t.Errorf("search hit without its summary: %v", out)
	}

	// One part of a long document.
	out, errText = writer("read_section", obj{"workspace": "docs", "path": "guides/install.md", "heading": "linux"})
	if errText != "" || out["section"] != "## Linux\n\nUse apt.\n" {
		t.Errorf("read_section = %v %s", out, errText)
	}
	if _, errText = writer("read_section", obj{"workspace": "docs", "path": "guides/install.md", "heading": "Windows"}); !strings.Contains(errText, "## macOS") {
		t.Errorf("missing section: %q", errText)
	}

	// A person changes the text in the browser and not the summary: it is marked stale.
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	changed := strings.Replace(file.Content, "Use brew.", "Use brew, or the installer.", 1)
	ana.commit("", 201, obj{"path": "guides/install.md", "content": changed})
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	if !file.SummaryStale {
		t.Error("the summary is not marked stale after the text changed")
	}
	out, _ = writer("read_document", obj{"workspace": "docs", "path": "guides/install.md"})
	if out["summary_stale"] != true {
		t.Errorf("read_document does not say the summary is stale: %v", out)
	}
	out, _ = writer("get_overview", obj{"workspace": "docs"})
	if out["stale_summaries"].(float64) != 1 {
		t.Errorf("stale count = %v", out["stale_summaries"])
	}

	// An agent that edits the text and repeats the summary vouches for it: fresh again.
	if _, errText = writer("edit_document", obj{"workspace": "docs", "path": "guides/install.md", "summary": "How to install on Linux (apt) and macOS (brew).",
		"edits": []obj{{"old_text": "Intro.", "new_text": "Pick your system."}}}); errText != "" {
		t.Fatal(errText)
	}
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	if file.SummaryStale || strings.Count(file.Content, "summary:") != 1 {
		t.Errorf("after an agent's edit with its summary: %+v", file)
	}

	// update_summary changes only the summary.
	before := file.Content
	if _, errText = writer("update_summary", obj{"workspace": "docs", "path": "guides/install.md", "summary": "Installing on Linux and macOS."}); errText != "" {
		t.Fatal(errText)
	}
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	if file.Summary != "Installing on Linux and macOS." || strings.SplitN(file.Content, "---\n", 3)[2] != strings.SplitN(before, "---\n", 3)[2] {
		t.Errorf("update_summary changed more than the summary:\n%s", file.Content)
	}
	if _, errText = writer("update_summary", obj{"workspace": "docs", "path": "diagrams/flow.mmd", "summary": "A flow."}); !strings.Contains(errText, "not a Markdown document") {
		t.Errorf("summary on a diagram: %q", errText)
	}

	// The tree carries each page's summary and whether it is stale, for the sidebar.
	var tree struct {
		Entries []struct {
			Path         string
			Summary      string
			SummaryStale bool `json:"summary_stale"`
		}
	}
	ana.call("GET", "/api/workspaces/docs/tree", nil, 200, &tree)
	for _, e := range tree.Entries {
		if e.Path == "guides/install.md" && (e.Summary != "Installing on Linux and macOS." || e.SummaryStale) {
			t.Errorf("tree entry = %+v", e)
		}
		if e.Path == "README.md" && e.Summary != "" {
			t.Errorf("README has a summary in the tree: %+v", e)
		}
	}

	// A person sets a summary in the browser, confirms a stale one by saving it unchanged, or removes it.
	var set struct {
		Commit    string
		Confirmed bool
		Proposal  *struct{ Number int }
	}
	ana.call("PUT", "/api/workspaces/docs/summary", obj{"path": "README.md", "summary": "What this workspace is for."}, 200, &set)
	ana.call("GET", "/api/workspaces/docs/files/README.md", nil, 200, &file)
	if set.Commit == "" || file.Summary != "What this workspace is for." {
		t.Errorf("set summary = %+v, file = %+v", set, file)
	}
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	ana.commit("", 201, obj{"path": "guides/install.md", "content": strings.Replace(file.Content, "Use apt.", "Use apt or snap.", 1)})
	set.Commit = ""
	ana.call("PUT", "/api/workspaces/docs/summary", obj{"path": "guides/install.md", "summary": "Installing on Linux and macOS."}, 200, &set)
	file.SummaryStale = false
	ana.call("GET", "/api/workspaces/docs/files/guides/install.md", nil, 200, &file)
	if !set.Confirmed || file.SummaryStale {
		t.Errorf("confirming an unchanged summary: %+v, stale = %v", set, file.SummaryStale)
	}
	ana.call("PUT", "/api/workspaces/docs/summary", obj{"path": "diagrams/flow.mmd", "summary": "x"}, 400, nil)
	// In a reviewed folder, it is proposed.
	ana.commit("", 201, obj{"path": "policies/leave.md", "content": "# Leave\n"})
	ana.call("PUT", "/api/workspaces/docs/reviewers", obj{"content": "policies/ ana@example.com\n"}, 200, nil)
	ben := a.signIn("ben@example.com", "Ben")
	ana.call("PUT", "/api/workspaces/docs/members", obj{"email": "ben@example.com", "role": "editor"}, 200, nil)
	set = struct {
		Commit    string
		Confirmed bool
		Proposal  *struct{ Number int }
	}{}
	ben.call("PUT", "/api/workspaces/docs/summary", obj{"path": "policies/leave.md", "summary": "How leave works."}, 200, &set)
	if set.Proposal == nil || set.Commit != "" {
		t.Errorf("summary in a reviewed folder = %+v", set)
	}

	// The same, as llms.txt.
	res, err := ana.http.Get(a.url + "/api/workspaces/docs/llms.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	text := string(body)
	if !strings.HasPrefix(text, "# ") || !strings.Contains(text, "\n## guides\n\n- [Install]("+a.url+"/api/workspaces/docs/raw/guides/install.md): Installing on Linux and macOS.\n") {
		t.Errorf("llms.txt =\n%s", text)
	}
}
