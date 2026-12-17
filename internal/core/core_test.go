package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"see-also/internal/gitstore"
	"see-also/internal/store"
	"see-also/internal/testdb"
)

var ctx = context.Background()

type fixture struct {
	*Core
	ws       *store.Workspace
	ana, ben *store.User
	events   *[]Event
}

func setup(t *testing.T) fixture {
	t.Helper()
	gitstore.RemoteProtocols = "https:file" // the sync tests use a repository in a folder
	st := testdb.New(t)
	c, err := New(st, t.TempDir(), []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	events := &[]Event{}
	c.Listen(func(e Event) { mu.Lock(); *events = append(*events, e); mu.Unlock() })
	ana, _ := st.UpsertUser(ctx, "ana@example.com", "Ana")
	ben, _ := st.UpsertUser(ctx, "ben@example.com", "Ben")
	ws, err := c.CreateWorkspace(ctx, "handbook", "Team Handbook", ana)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Wait)
	return fixture{c, ws, ana, ben, events}
}

func str(s string) *string { return &s }

func (f fixture) save(t *testing.T, user *store.User, base string, changes ...Change) string {
	t.Helper()
	commit, err := f.Save(ctx, f.ws, Actor{User: user, Via: "web"}, SaveRequest{Base: base, Changes: changes})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func (f fixture) content(t *testing.T, p string) string {
	t.Helper()
	file, err := f.File(ctx, f.ws, "", p)
	if err != nil {
		t.Fatal(err)
	}
	return *file.Content
}

const tenLines = "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n"

func TestWorkspaceStartsWithAPageThatIsIndexed(t *testing.T) {
	f := setup(t)
	if !f.ana.IsAdmin || f.ben.IsAdmin {
		t.Errorf("first user should be the only admin: ana=%v ben=%v", f.ana.IsAdmin, f.ben.IsAdmin)
	}
	tree, err := f.Tree(ctx, f.ws, "")
	if err != nil || len(tree.Entries) != 1 || tree.Entries[0].Path != "README.md" || tree.Entries[0].Title != "Team Handbook" {
		t.Fatalf("tree = %+v, err = %v", tree, err)
	}
	hits, err := f.Search(ctx, f.ws, "first page", "", 10)
	if err != nil || len(hits) != 1 || !strings.Contains(hits[0].Snippet, "«first»") {
		t.Errorf("hits = %+v, err = %v", hits, err)
	}
	if len(*f.events) != 1 || (*f.events)[0].Type != "head" || !slices.Equal((*f.events)[0].Paths, []string{"README.md"}) {
		t.Errorf("events = %+v", *f.events)
	}
	if _, err := f.CreateWorkspace(ctx, "Bad Slug", "x", f.ana); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad slug: err = %v", err)
	}
}

func TestSaveHistoryDiffRestore(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	c1 := f.save(t, f.ana, head, Change{Path: "guides/setup.md", Content: str("---\ntitle: Setting up\norder: 1\n---\n\n# Setup\n\n## Install\n\nRun the installer.\n")})
	c2 := f.save(t, f.ben, c1, Change{Path: "guides/setup.md", Content: str("---\ntitle: Setting up\norder: 1\n---\n\n# Setup\n\n## Install\n\nRun the new installer.\n")})

	file, err := f.File(ctx, f.ws, "", "guides/setup.md")
	if err != nil || file.Title != "Setting up" || len(file.Headings) != 2 || file.Headings[1].ID != "install" {
		t.Fatalf("file = %+v, err = %v", file, err)
	}
	if file.LastChange == nil || file.LastChange.Commit != c2 || file.LastChange.Author != "Ben" {
		t.Errorf("last change = %+v", file.LastChange)
	}
	tree, _ := f.Tree(ctx, f.ws, "")
	var entry *TreeEntry
	for i := range tree.Entries {
		if tree.Entries[i].Path == "guides/setup.md" {
			entry = &tree.Entries[i]
		}
	}
	if entry == nil || entry.Title != "Setting up" || entry.NavOrder == nil || *entry.NavOrder != 1 {
		t.Errorf("tree entry = %+v", entry)
	}

	history, err := f.History(f.ws, "", "guides/setup.md", 0)
	if err != nil || len(history) != 2 || history[0].Commit != c2 || history[1].Author != "Ana" {
		t.Errorf("history = %+v, err = %v", history, err)
	}
	diff, err := f.Diff(f.ws, "", c2, "guides/setup.md")
	if err != nil || diff.From != c1 || !strings.Contains(diff.Patch, "+Run the new installer.") || !strings.Contains(*diff.Old, "Run the installer.") {
		t.Errorf("diff = %+v, err = %v", diff, err)
	}

	c3, err := f.Restore(ctx, f.ws, Actor{User: f.ana, Via: "web"}, "guides/setup.md", c1)
	if err != nil || c3 == c2 {
		t.Fatalf("restore: commit = %s, err = %v", c3, err)
	}
	if got := f.content(t, "guides/setup.md"); !strings.Contains(got, "Run the installer.") {
		t.Errorf("restored content = %q", got)
	}
	// Restoring to what is already there adds no version.
	if again, _ := f.Restore(ctx, f.ws, Actor{User: f.ana, Via: "web"}, "guides/setup.md", c1); again != c3 {
		t.Errorf("no-op restore made a new commit %s", again)
	}
	hits, _ := f.Search(ctx, f.ws, "installer", "guides", 10)
	if len(hits) != 1 || hits[0].Title != "Setting up" {
		t.Errorf("hits = %+v", hits)
	}
}

func TestStaleSavesMergeOrConflict(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	base := f.save(t, f.ana, head, Change{Path: "doc.md", Content: str(tenLines)})
	f.save(t, f.ana, base, Change{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 1\n", "line 1 by Ana\n", 1))})
	f.save(t, f.ben, base, Change{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 10\n", "line 10 by Ben\n", 1))})
	if got := f.content(t, "doc.md"); !strings.Contains(got, "line 1 by Ana") || !strings.Contains(got, "line 10 by Ben") {
		t.Errorf("an edit was lost:\n%s", got)
	}

	_, err := f.Save(ctx, f.ws, Actor{User: f.ben, Via: "web"}, SaveRequest{Base: base,
		Changes: []Change{{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 1\n", "line 1 by Ben\n", 1))}}})
	var conflict *ConflictError
	if !errors.As(err, &conflict) || !slices.Equal(conflict.Paths, []string{"doc.md"}) {
		t.Errorf("err = %v, want a conflict on doc.md", err)
	}
	if _, err := f.Save(ctx, f.ws, Actor{User: f.ben, Via: "web"}, SaveRequest{Changes: []Change{{Path: "../escape.md", Content: str("x")}}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unsafe path: err = %v", err)
	}
}

func TestMoveAndDeleteFolders(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	f.save(t, f.ana, head, Change{Path: "old/a.md", Content: str("# A\n")}, Change{Path: "old/deep/b.md", Content: str("# B\n")})
	actor := Actor{User: f.ana, Via: "web"}
	if _, err := f.Move(ctx, f.ws, actor, "", "old", "new", ""); err != nil {
		t.Fatal(err)
	}
	paths := func() []string {
		tree, _ := f.Tree(ctx, f.ws, "")
		var out []string
		for _, e := range tree.Entries {
			out = append(out, e.Path)
		}
		return out
	}
	if got := paths(); !slices.Equal(got, []string{"README.md", "new/a.md", "new/deep/b.md"}) {
		t.Errorf("after move: %v", got)
	}
	if hits, _ := f.Search(ctx, f.ws, "B", "old", 10); len(hits) != 0 {
		t.Errorf("the index still has the old folder: %+v", hits)
	}
	if _, err := f.Delete(ctx, f.ws, actor, "", "new/deep", ""); err != nil {
		t.Fatal(err)
	}
	if got := paths(); !slices.Equal(got, []string{"README.md", "new/a.md"}) {
		t.Errorf("after delete: %v", got)
	}
}

func TestDraftLockAndMergeOfOutsideChanges(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	base := f.save(t, f.ana, head, Change{Path: "doc.md", Content: str(tenLines)})

	anaText := strings.Replace(tenLines, "line 2\n", "line 2 in Ana's draft\n", 1)
	d, err := f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{})
	if err != nil || d.Merged || d.BaseCommit != base || d.Editor.Name != "Ana" {
		t.Fatalf("draft = %+v, err = %v", d, err)
	}

	// Ana holds the draft alone (she is in the source editor): Ben cannot write it, unless he takes over.
	var locked *LockedError
	if _, err := f.PutDraft(ctx, f.ws, f.ben, "doc.md", "ben", base, PutDraftOptions{Shared: true}); !errors.As(err, &locked) || locked.Editor.Name != "Ana" {
		t.Fatalf("err = %v, want locked by Ana", err)
	}
	// Shared, both may write it; one who then wants it alone must take over.
	if _, err := f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{Shared: true}); err != nil {
		t.Fatal(err)
	}
	if d, err := f.PutDraft(ctx, f.ws, f.ben, "doc.md", anaText, base, PutDraftOptions{Shared: true}); err != nil || d.Exclusive {
		t.Fatalf("shared write by Ben: %+v, %v", d, err)
	}
	if _, err := f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{}); !errors.As(err, &locked) || locked.Editor.Name != "Ben" {
		t.Fatalf("err = %v, want locked by Ben", err)
	}
	if d, err := f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{TakeOver: true}); err != nil || !d.Exclusive {
		t.Fatalf("take over: %+v, %v", d, err)
	}
	if _, err := f.PutDraft(ctx, f.ws, f.ben, "doc.md", anaText, base, PutDraftOptions{Shared: true}); !errors.As(err, &locked) {
		t.Fatalf("err = %v, want locked by Ana", err)
	}
	// When Ana closes the tab the lock goes, the text stays.
	f.ReleaseDrafts(ctx, f.ws.ID, f.ana.ID)
	got, _ := f.GetDraft(ctx, f.ws, "doc.md")
	if got.Editor != nil || got.Content != anaText {
		t.Errorf("after release: %+v", got)
	}

	// Someone pushes a change to another part of the file; Ana's next autosave folds it in.
	pushed := f.save(t, f.ben, base, Change{Path: "other.md", Content: str("x\n")}, Change{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 9\n", "line 9 from a push\n", 1))})
	// (saving doc.md discarded the draft, as a save does; Ana's editor still has her text)
	d, err = f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{})
	if err != nil || !d.Merged || d.Conflicts != 0 || d.BaseCommit != pushed {
		t.Fatalf("draft = %+v, err = %v", d, err)
	}
	if !strings.Contains(d.Content, "line 2 in Ana's draft") || !strings.Contains(d.Content, "line 9 from a push") {
		t.Errorf("merged draft:\n%s", d.Content)
	}

	// A change to the same line is marked as a conflict in the draft.
	f.save(t, f.ben, "", Change{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 2\n", "line 2 by Ben\n", 1))})
	d, err = f.PutDraft(ctx, f.ws, f.ana, "doc.md", anaText, base, PutDraftOptions{})
	if err != nil || d.Conflicts != 1 || !strings.Contains(d.Content, "<<<<<<< your draft") {
		t.Errorf("draft = %+v, err = %v", d, err)
	}
}

func TestCheckLinks(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	f.save(t, f.ana, head,
		Change{Path: "guides/setup.md", Content: str("# Setup\n\n## Install\n")},
		Change{Path: "guides/img/flow.png", ContentBase64: str("iVBORw0KGgo=")},
		Change{Path: "guides/index.md", Content: str(strings.Join([]string{
			"# Guides", "",
			"[ok](setup.md) [ok anchor](setup.md#install) [ok self](#guides) [ok folder](../guides) ![ok](img/flow.png)",
			"[ok root](/README.md) [ok site](https://example.com/x.md) [ok mail](mailto:a@b.c)",
			"[missing file](nope.md) [missing heading](setup.md#uninstall) [missing self](#nowhere) ![missing](img/none.png)",
		}, "\n"))})

	broken, err := f.CheckLinks(ctx, f.ws, "")
	if err != nil {
		t.Fatal(err)
	}
	var hrefs []string
	for _, b := range broken {
		if b.Path != "guides/index.md" {
			t.Errorf("unexpected file %s", b.Path)
		}
		hrefs = append(hrefs, b.Href)
	}
	want := []string{"#nowhere", "img/none.png", "nope.md", "setup.md#uninstall"}
	if !slices.Equal(hrefs, want) {
		t.Errorf("broken = %v, want %v", hrefs, want)
	}
}

func TestTwoWaySyncWithARemote(t *testing.T) {
	f := setup(t)
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	remoteRepo, err := gitstore.Init(remoteDir)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := f.AddRemote(ctx, f.ws, NewRemote{Name: "origin", URL: remoteDir, Token: "secret-token"})
	if err != nil || !remote.HasToken || strings.Contains(string(remote.TokenEncrypted), "secret-token") {
		t.Fatalf("remote = %+v, err = %v", remote, err)
	}
	if token, _ := f.decrypt(remote.TokenEncrypted); token != "secret-token" {
		t.Errorf("token did not survive encryption: %q", token)
	}

	// A save in the app reaches the remote without anyone asking.
	head, _ := f.Head(f.ws)
	c1 := f.save(t, f.ana, head, Change{Path: "doc.md", Content: str(tenLines)})
	f.Wait()
	if remoteHead, _ := remoteRepo.Head("main"); remoteHead != c1 {
		t.Fatalf("remote head = %s, want %s", remoteHead, c1)
	}

	// A commit made on the remote arrives in the app, indexed and announced.
	outside := gitstore.Author{Name: "Dev", Email: "dev@example.com"}
	c2, err := remoteRepo.Save("main", c1, []gitstore.Change{{Path: "from-github.md", Content: []byte("# Written on GitHub\n")}}, outside, "edit on github")
	if err != nil {
		t.Fatal(err)
	}
	if status, detail := f.SyncRemote(ctx, f.ws, remote); status != "ok" {
		t.Fatalf("sync: %s %s", status, detail)
	}
	if head, _ := f.Head(f.ws); head != c2 {
		t.Errorf("local head = %s, want %s", head, c2)
	}
	if hits, _ := f.Search(ctx, f.ws, "github", "", 10); len(hits) != 1 {
		t.Errorf("the pulled file is not searchable: %+v", hits)
	}
	last := (*f.events)[len(*f.events)-1]
	if last.Via != "sync" || !slices.Equal(last.Paths, []string{"from-github.md"}) {
		t.Errorf("last event = %+v", last)
	}

	// Both sides change different files: merged, and both end up equal.
	remoteRepo.Save("main", c2, []gitstore.Change{{Path: "remote-only.md", Content: []byte("r\n")}}, outside, "remote edit")
	f.save(t, f.ben, c2, Change{Path: "local-only.md", Content: str("l\n")})
	f.Wait()
	localHead, _ := f.Head(f.ws)
	if remoteHead, _ := remoteRepo.Head("main"); remoteHead != localHead {
		t.Errorf("after two-sided edits: remote %s, local %s", remoteHead, localHead)
	}
	if !f.Repo(f.ws).Exists("main", "remote-only.md") || !remoteRepo.Exists("main", "local-only.md") {
		t.Errorf("an edit did not reach the other side")
	}

	// Both sides change the same line: the sync stops and overwrites nothing.
	remoteRepo.Save("main", localHead, []gitstore.Change{{Path: "doc.md", Content: []byte(strings.Replace(tenLines, "line 1\n", "line 1 remote\n", 1))}}, outside, "remote edit")
	f.save(t, f.ben, localHead, Change{Path: "doc.md", Content: str(strings.Replace(tenLines, "line 1\n", "line 1 local\n", 1))})
	f.Wait()
	remotes, _ := f.Store.ListRemotes(ctx, f.ws.ID)
	if remotes[0].LastStatus != "conflict" || !strings.Contains(remotes[0].LastDetail, "doc.md") {
		t.Errorf("status = %s (%s)", remotes[0].LastStatus, remotes[0].LastDetail)
	}
	if got := f.content(t, "doc.md"); !strings.Contains(got, "line 1 local") {
		t.Errorf("local content was overwritten:\n%s", got)
	}
}

func TestMoveKeepsLinksDraftsAndFolders(t *testing.T) {
	f := setup(t)
	head, _ := f.Head(f.ws)
	setupPage := "# Setup\n\nSee [intro](intro.md), [home](../README.md) and ![shot](images/shot.png).\n\n" +
		"<img src=\"images/shot.png\" width=\"200\">\n\n```md\n[intro](intro.md)\n```\n"
	saved := f.save(t, f.ana, head,
		Change{Path: "README.md", Content: str("# Handbook\n\nStart with [Setup](guides/setup.md) or the [guides](guides/).\n")},
		Change{Path: "guides/setup.md", Content: str(setupPage)},
		Change{Path: "guides/intro.md", Content: str("# Intro\n\nNext: [setup](setup.md#setup).\n")},
		Change{Path: "guides/images/shot.png", Content: str("not really a picture")},
		Change{Path: "ops/README.md", Content: str("# Ops\n")},
		Change{Path: "solo/only.md", Content: str("# Only\n")})
	ana, ben := Actor{User: f.ana, Via: "web"}, Actor{User: f.ben, Via: "web"}
	paths := func() []string {
		tree, _ := f.Tree(ctx, f.ws, "")
		var out []string
		for _, e := range tree.Entries {
			out = append(out, e.Path)
		}
		return out
	}
	noBrokenLinks := func(when string) {
		t.Helper()
		if broken, err := f.CheckLinks(ctx, f.ws, ""); err != nil || len(broken) != 0 {
			t.Errorf("%s: broken links %+v, err = %v", when, broken, err)
		}
	}

	// Ana has typed something in the page and left without saving.
	draft, err := f.PutDraft(ctx, f.ws, f.ana, "guides/setup.md", setupPage+"\nA line Ana has not saved.\n", saved, PutDraftOptions{})
	if err != nil {
		t.Fatal(err)
	}
	f.ReleaseDrafts(ctx, f.ws.ID, f.ana.ID)

	// A page moves to another folder: its own links and the links to it follow.
	res, err := f.Move(ctx, f.ws, ben, "", "guides/setup.md", "ops/setup.md", "")
	if err != nil {
		t.Fatal(err)
	}
	want := "# Setup\n\nSee [intro](../guides/intro.md), [home](../README.md) and ![shot](../guides/images/shot.png).\n\n" +
		"<img src=\"../guides/images/shot.png\" width=\"200\">\n\n```md\n[intro](intro.md)\n```\n"
	if got := f.content(t, "ops/setup.md"); got != want {
		t.Errorf("the moved page:\n got  %q\n want %q", got, want)
	}
	if got := f.content(t, "guides/intro.md"); got != "# Intro\n\nNext: [setup](../ops/setup.md#setup).\n" {
		t.Errorf("a page that links to it: %q", got)
	}
	if got := f.content(t, "README.md"); got != "# Handbook\n\nStart with [Setup](ops/setup.md) or the [guides](guides/).\n" {
		t.Errorf("the front page: %q", got)
	}
	if !slices.Equal(res.LinksUpdated, []string{"ops/setup.md", "README.md", "guides/intro.md"}) {
		t.Errorf("links updated in %v", res.LinksUpdated)
	}
	noBrokenLinks("after moving a page")

	// The draft went with the page, links rewritten, Ana's line still there.
	if _, err := f.GetDraft(ctx, f.ws, "guides/setup.md"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the draft is still at the old path: %v", err)
	}
	moved, err := f.GetDraft(ctx, f.ws, "ops/setup.md")
	if err != nil {
		t.Fatal(err)
	}
	if moved.Content != want+"\nA line Ana has not saved.\n" || !moved.Changed || moved.BaseCommit != res.Commit || moved.BaseCommit == draft.BaseCommit {
		t.Errorf("the moved draft = %+v", moved)
	}

	// A folder with a page someone is writing in does not move.
	if _, err := f.PutDraft(ctx, f.ws, f.ben, "guides/intro.md", "# Intro\n", res.Commit, PutDraftOptions{}); err != nil {
		t.Fatal(err)
	}
	var busy *BusyError
	if _, err := f.Move(ctx, f.ws, ana, "", "guides", "handbook/guides", ""); !errors.As(err, &busy) || busy.Self || busy.Editor.Name != "Ben" || busy.Path != "guides/intro.md" {
		t.Errorf("moving a folder Ben is writing in: %v", err)
	}
	if _, err := f.Move(ctx, f.ws, ben, "", "guides", "handbook/guides", ""); !errors.As(err, &busy) || !busy.Self {
		t.Errorf("moving a page you are writing in yourself: %v", err)
	}
	f.ReleaseDrafts(ctx, f.ws.ID, f.ben.ID)

	// A folder moves: links inside it stay as they are, links across its edge follow.
	if res, err = f.Move(ctx, f.ws, ana, "", "guides", "handbook/Team guides", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.content(t, "handbook/Team guides/intro.md"); got != "# Intro\n\nNext: [setup](../../ops/setup.md#setup).\n" {
		t.Errorf("a page in the moved folder: %q", got)
	}
	if got := f.content(t, "ops/setup.md"); !strings.Contains(got, "[intro](../handbook/Team%20guides/intro.md)") ||
		!strings.Contains(got, `<img src="../handbook/Team%20guides/images/shot.png" width="200">`) || !strings.Contains(got, "```md\n[intro](intro.md)\n```") {
		t.Errorf("a page that links into the moved folder: %q", got)
	}
	if got := f.content(t, "README.md"); !strings.Contains(got, "the [guides](handbook/Team%20guides/)") {
		t.Errorf("a link to the folder itself: %q", got)
	}
	noBrokenLinks("after moving a folder")
	// Ana's draft of ops/setup.md was not thrown away by the change to its links.
	if d, err := f.GetDraft(ctx, f.ws, "ops/setup.md"); err != nil || !strings.Contains(d.Content, "A line Ana has not saved.") {
		t.Errorf("the draft of a page whose links were rewritten: %+v, %v", d, err)
	}

	// A folder stays when the last thing in it leaves, by moving or by deleting.
	if _, err := f.Move(ctx, f.ws, ana, "", "solo/only.md", "solo/renamed.md", ""); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paths(), "solo/.gitkeep") {
		t.Errorf("renaming inside a folder left a placeholder: %v", paths())
	}
	if _, err := f.Move(ctx, f.ws, ana, "", "solo/renamed.md", "only.md", ""); err != nil {
		t.Fatal(err)
	}
	if got := paths(); !slices.Contains(got, "solo/.gitkeep") || !slices.Contains(got, "only.md") {
		t.Errorf("after moving the last page out: %v", got)
	}
	if _, err := f.Move(ctx, f.ws, ana, "", "only.md", "solo/deep/only.md", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delete(ctx, f.ws, ana, "", "solo/deep/only.md", ""); err != nil {
		t.Fatal(err)
	}
	if got := paths(); !slices.Contains(got, "solo/deep/.gitkeep") {
		t.Errorf("after deleting the last page: %v", got)
	}
	// An empty folder can be moved and deleted like any other.
	if _, err := f.Move(ctx, f.ws, ana, "", "solo/deep", "deep", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Delete(ctx, f.ws, ana, "", "deep", ""); err != nil {
		t.Fatal(err)
	}
	if got := paths(); slices.Contains(got, "deep/.gitkeep") || slices.Contains(got, "solo/deep/.gitkeep") || !slices.Contains(got, "solo/.gitkeep") {
		t.Errorf("after moving and deleting an empty folder: %v", got)
	}
}

func TestValidateDocumentAndRender(t *testing.T) {
	f := setup(t)
	calls := 0
	kroki := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "broken") {
			w.WriteHeader(400)
			io.WriteString(w, "Error 400: Syntax Error? (Assumed diagram type: sequence) (line: 2)\n\tat net.sourceforge.plantuml.Foo\n")
			return
		}
		io.WriteString(w, "<svg>"+r.URL.Path+"</svg>")
	}))
	defer kroki.Close()

	head, _ := f.Head(f.ws)
	f.save(t, f.ana, head, Change{Path: "guides/setup.md", Content: str("# Setup\n\n## Install\n")})
	doc := "---\ntitle: Check\n---\n# Check\n\nSee [install](setup.md#install), [missing](nope.md), [bad heading](setup.md#run) and [here](#check).\n\n" +
		"```plantuml\n@startuml\nA -> B\n@enduml\n```\n\n```puml\n@startuml\nbroken\n@enduml\n```\n\n```mermaid\ngraph TD; A-->B\n```\n"

	// Without a renderer the diagrams are reported as not checked, links still are.
	res, err := f.ValidateDocument(ctx, f.ws, "guides/check.md", &doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 2 || len(res.Unchecked) != 3 {
		t.Errorf("without a renderer: %+v", res)
	}

	f.Kroki = kroki.URL
	res, err = f.ValidateDocument(ctx, f.ws, "guides/check.md", &doc)
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, p := range res.Problems {
		messages = append(messages, fmt.Sprintf("%d %s: %s", p.Line, p.Kind, p.Message))
	}
	want := []string{
		`0 link: "nope.md" points at guides/nope.md, which does not exist`,
		`0 link: "setup.md#run" points at #run, which is not a heading in guides/setup.md`,
		"14 diagram: the puml diagram does not draw: Syntax Error? (Assumed diagram type: sequence) (line: 2)",
	}
	if !slices.Equal(messages, want) {
		t.Errorf("problems:\n%s", strings.Join(messages, "\n"))
	}
	if len(res.Unchecked) != 1 || !strings.Contains(res.Unchecked[0], "line 20: Mermaid") {
		t.Errorf("unchecked = %v", res.Unchecked)
	}

	// Drawing is cached by content.
	before := calls
	svg, err := f.Render(ctx, "plantuml", "@startuml\nA -> B\n@enduml\n")
	if err != nil || string(svg) != "<svg>/plantuml/svg</svg>" || calls != before {
		t.Errorf("render = %q, %v, calls %d → %d", svg, err, before, calls)
	}
	if _, err := f.Render(ctx, "javascript", "alert(1)"); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown kind: %v", err)
	}
}

func TestGoogleDocs(t *testing.T) {
	f := setup(t)
	const id = "1AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
	pixel := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	doc := struct {
		modified, markdown, mime string
		grantOK                  bool
		calls                    []string
	}{modified: "2026-12-01T10:00:00Z", mime: "application/vnd.google-apps.document", grantOK: true,
		markdown: "# Q3 plan\n\nGrow the **team**.\n\n![][image1]\n\n[image1]: <data:image/png;base64," + pixel + ">\n"}
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		doc.calls = append(doc.calls, r.Method+" "+r.URL.Path)
		switch {
		case r.URL.Path == "/token":
			r.ParseForm()
			if !doc.grantOK || r.Form.Get("refresh_token") != "refresh-ana" {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"invalid_grant"}`)
				return
			}
			io.WriteString(w, `{"access_token":"access-ana","expires_in":3600}`)
		case r.Header.Get("Authorization") != "Bearer access-ana":
			w.WriteHeader(401)
		case r.URL.Path == "/drive/v3/files/"+id:
			fmt.Fprintf(w, `{"id":%q,"name":"Q3 Plan (draft)","mimeType":%q,"modifiedTime":%q}`, id, doc.mime, doc.modified)
		case r.URL.Path == "/drive/v3/files/"+id+"/export" && r.URL.Query().Get("mimeType") == "text/markdown":
			io.WriteString(w, doc.markdown)
		default:
			w.WriteHeader(404)
			io.WriteString(w, `{"error":{"message":"File not found"}}`)
		}
	}))
	defer google.Close()

	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ana, "plans", id); !errors.Is(err, ErrGoogleOff) {
		t.Errorf("without Google configured: %v", err)
	}
	f.Google = &GoogleConfig{ClientID: "client", ClientSecret: "secret", TokenURL: google.URL + "/token", APIBase: google.URL}
	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ana, "plans", id); !errors.Is(err, ErrGoogleGrant) {
		t.Errorf("before Ana gave access: %v", err)
	}
	if err := f.SaveGoogleGrant(ctx, f.ana, "ana@example.com", "refresh-ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ana, "plans", "https://example.com/not-google"); !errors.Is(err, ErrInvalid) {
		t.Errorf("not a Google address: %v", err)
	}

	p, err := f.LinkGoogleDoc(ctx, f.ws, f.ana, "plans", "https://docs.google.com/document/d/"+id+"/edit?tab=t.0")
	if err != nil {
		t.Fatal(err)
	}
	if p != "plans/q3-plan-draft.md" {
		t.Errorf("path = %q", p)
	}
	want := "---\n# A copy of a Google Doc, refreshed when the doc changes. Edit it in Google Docs:\n# changes made to this file are replaced by the next copy.\n" +
		"title: \"Q3 Plan (draft)\"\ngoogle_doc: " + id + "\nsource: https://docs.google.com/document/d/" + id + "/edit\n---\n\n" +
		"# Q3 plan\n\nGrow the **team**.\n\n![][image1]\n\n[image1]: q3-plan-draft-images/image1.png\n"
	if got := f.content(t, p); got != want {
		t.Errorf("the copy:\n%s", got)
	}
	tree, _ := f.Tree(ctx, f.ws, "")
	var google_, picture bool
	for _, e := range tree.Entries {
		google_ = google_ || e.Path == p && e.Google && e.Title == "Q3 Plan (draft)"
		picture = picture || e.Path == "plans/q3-plan-draft-images/image1.png" && e.Size == 70
	}
	if !google_ || !picture {
		t.Errorf("tree = %+v", tree.Entries)
	}
	if broken, _ := f.CheckLinks(ctx, f.ws, ""); len(broken) != 0 {
		t.Errorf("broken links in the copy: %+v", broken)
	}
	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ana, "", id); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), p) {
		t.Errorf("linking the same doc twice: %v", err)
	}

	// Nothing changed in Google: nothing is saved.
	head, _ := f.Head(f.ws)
	if changed, err := f.RefreshGoogleDoc(ctx, f.ws, id, false); err != nil || changed {
		t.Errorf("refresh without a change: %v %v", changed, err)
	}
	if now, _ := f.Head(f.ws); now != head {
		t.Error("a refresh without a change made a version")
	}

	// The doc changed and lost its picture; the page was moved meanwhile.
	if _, err := f.Move(ctx, f.ws, Actor{User: f.ben, Via: "web"}, "", "plans/q3-plan-draft.md", "q3.md", ""); err != nil {
		t.Fatal(err)
	}
	doc.modified, doc.markdown = "2026-12-02T09:00:00Z", "# Q3 plan\n\nGrow the team to 12.\n"
	f.RefreshGoogleDocs(ctx)
	if got := f.content(t, "q3.md"); !strings.HasSuffix(got, "---\n\n# Q3 plan\n\nGrow the team to 12.\n") {
		t.Errorf("after the doc changed:\n%s", got)
	}
	versions, _ := f.History(f.ws, "", "q3.md", 1)
	if len(versions) != 1 || versions[0].Author != "Ana" || versions[0].Message != "Update q3.md from Google Docs" {
		t.Errorf("the refresh is saved as Ana: %+v", versions)
	}
	link, _ := f.Store.GoogleLink(ctx, f.ws.ID, id)
	if link.ModifiedTime != "2026-12-02T09:00:00Z" || link.Error != "" || link.Path != "q3.md" || link.LinkedByName != "Ana" {
		t.Errorf("link = %+v", link)
	}

	// Ana takes her permission back in Google.
	doc.grantOK = false
	f.forgetGoogleToken(f.ana.ID)
	if _, err := f.RefreshGoogleDoc(ctx, f.ws, id, true); !errors.Is(err, ErrGoogleGrant) {
		t.Errorf("after the grant was revoked: %v", err)
	}
	link, _ = f.Store.GoogleLink(ctx, f.ws.ID, id)
	if !strings.Contains(link.Error, "Ana’s Google access is no longer valid") || f.HasGoogleGrant(ctx, f.ana) {
		t.Errorf("link = %+v, grant kept = %v", link, f.HasGoogleGrant(ctx, f.ana))
	}

	// Only Docs, for now.
	doc.grantOK = true
	f.SaveGoogleGrant(ctx, f.ben, "ben@example.com", "refresh-ana")
	doc.mime = "application/vnd.google-apps.spreadsheet"
	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ben, "", "1ZZZZZZZZZZZZZZZZZZZZZZZZZZZZ"); err == nil {
		t.Error("a missing file was linked")
	}
	if _, err := f.Delete(ctx, f.ws, Actor{User: f.ben, Via: "web"}, "", "q3.md", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.LinkGoogleDoc(ctx, f.ws, f.ben, "", id); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "spreadsheet") {
		t.Errorf("a spreadsheet: %v", err)
	}
}
