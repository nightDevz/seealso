package gitstore

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

var (
	ana = Author{Name: "Ana", Email: "ana@example.com"}
	ben = Author{Name: "Ben", Email: "ben@example.com"}
)

func newRepo(t *testing.T) *Repo {
	t.Helper()
	r, err := Init(filepath.Join(t.TempDir(), "ws.git"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mustSave(t *testing.T, r *Repo, base string, a Author, msg string, changes ...Change) string {
	t.Helper()
	commit, err := r.Save("main", base, changes, a, msg)
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func read(t *testing.T, r *Repo, path string) string {
	t.Helper()
	b, err := r.ReadFile("main", path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func file(path, content string) Change { return Change{Path: path, Content: []byte(content)} }

const tenLines = "line 1\nline 2\nline 3\nline 4\nline 5\nline 6\nline 7\nline 8\nline 9\nline 10\n"

func TestSaveWithoutCheckout(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "first", file("README.md", "# Hello\n"), file("guides/setup.md", "Setup\n"))
	c2 := mustSave(t, r, c1, ana, "second", file("guides/setup.md", "Setup v2\n"), Change{Path: "README.md", Delete: true})

	if got := read(t, r, "guides/setup.md"); got != "Setup v2\n" {
		t.Errorf("content = %q", got)
	}
	files, err := r.List("main")
	if err != nil || !slices.Equal(files, []string{"guides/setup.md"}) {
		t.Errorf("files = %v, err = %v", files, err)
	}
	history, err := r.History("main", "guides/setup.md", 10)
	if err != nil || len(history) != 2 || history[0].Commit != c2 || history[1].Commit != c1 {
		t.Errorf("history = %+v, err = %v", history, err)
	}
	if old, _ := r.ReadFile(c1, "guides/setup.md"); string(old) != "Setup\n" {
		t.Errorf("old version = %q", old)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "guides")); !os.IsNotExist(err) {
		t.Errorf("a working copy appeared in the bare repository")
	}
}

func TestRejectsUnsafePaths(t *testing.T) {
	r := newRepo(t)
	for _, p := range []string{"../x.md", "/etc/x", ".git/config", "a//b.md", "docs/.GIT/x"} {
		if _, err := r.Save("main", "", []Change{file(p, "x")}, ana, "bad"); err == nil {
			t.Errorf("path %q was accepted", p)
		}
	}
}

func TestStaleSaveToAnotherFileIsMerged(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "first", file("a.md", "A\n"), file("b.md", "B\n"))
	c2 := mustSave(t, r, c1, ana, "ana edits a", file("a.md", "A by Ana\n"))
	c3 := mustSave(t, r, c1, ben, "ben edits b", file("b.md", "B by Ben\n")) // Ben started from c1

	if read(t, r, "a.md") != "A by Ana\n" || read(t, r, "b.md") != "B by Ben\n" {
		t.Errorf("an edit was lost: a=%q b=%q", read(t, r, "a.md"), read(t, r, "b.md"))
	}
	history, _ := r.History("main", "", 10)
	if len(history) != 3 || history[0].Commit != c3 || history[1].Commit != c2 {
		t.Errorf("history is not linear: %+v", history)
	}
}

func TestStaleSaveToAnotherPartOfTheSameFileIsMerged(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "first", file("doc.md", tenLines))
	mustSave(t, r, c1, ana, "ana edits the top", file("doc.md", strings.Replace(tenLines, "line 1\n", "line 1 by Ana\n", 1)))
	mustSave(t, r, c1, ben, "ben edits the bottom", file("doc.md", strings.Replace(tenLines, "line 10\n", "line 10 by Ben\n", 1)))

	got := read(t, r, "doc.md")
	if !strings.Contains(got, "line 1 by Ana\n") || !strings.Contains(got, "line 10 by Ben\n") {
		t.Errorf("an edit was lost:\n%s", got)
	}
}

func TestStaleSaveToTheSameLinesIsAConflict(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "first", file("doc.md", tenLines))
	c2 := mustSave(t, r, c1, ana, "ana", file("doc.md", strings.Replace(tenLines, "line 1\n", "line 1 by Ana\n", 1)))
	_, err := r.Save("main", c1, []Change{file("doc.md", strings.Replace(tenLines, "line 1\n", "line 1 by Ben\n", 1))}, ben, "ben")

	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want a conflict", err)
	}
	if conflict.Head != c2 || !slices.Equal(conflict.Paths, []string{"doc.md"}) {
		t.Errorf("conflict = %+v", conflict)
	}
	if head, _ := r.Head("main"); head != c2 {
		t.Errorf("the branch moved to %s despite the conflict", head)
	}
}

func TestManySavesAtOnceLoseNothing(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "first", file("README.md", "# Hello\n"))
	const writers = 12
	var wg sync.WaitGroup
	errs := make([]error, writers)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = r.Save("main", c1, []Change{file(fmt.Sprintf("notes/%02d.md", i), "note\n")}, ben, fmt.Sprintf("note %d", i))
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	files, _ := r.List("main")
	history, _ := r.History("main", "", 100)
	if len(files) != writers+1 || len(history) != writers+1 {
		t.Errorf("files = %d, commits = %d, want %d of each", len(files), len(history), writers+1)
	}
}

func TestMergeFile(t *testing.T) {
	base := []byte(tenLines)
	draft := []byte(strings.Replace(tenLines, "line 2\n", "line 2 in the draft\n", 1))
	incoming := []byte(strings.Replace(tenLines, "line 9\n", "line 9 from a pull\n", 1))

	merged, conflicts, err := MergeFile(base, draft, incoming)
	if err != nil || conflicts != 0 {
		t.Fatalf("conflicts = %d, err = %v", conflicts, err)
	}
	if !strings.Contains(string(merged), "line 2 in the draft\n") || !strings.Contains(string(merged), "line 9 from a pull\n") {
		t.Errorf("merged:\n%s", merged)
	}

	clash := []byte(strings.Replace(tenLines, "line 2\n", "line 2 from a pull\n", 1))
	merged, conflicts, err = MergeFile(base, draft, clash)
	if err != nil || conflicts != 1 || !strings.Contains(string(merged), "<<<<<<< your draft") {
		t.Errorf("conflicts = %d, err = %v, merged:\n%s", conflicts, err, merged)
	}
}

// localGit runs git the way a person would on their own machine.
func localGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv(
		"HOME="+t.TempDir(),
		"GIT_AUTHOR_NAME=Cleo", "GIT_AUTHOR_EMAIL=cleo@example.com",
		"GIT_COMMITTER_NAME=Cleo", "GIT_COMMITTER_EMAIL=cleo@example.com",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestCloneEditLocallyAndPushOverHTTP(t *testing.T) {
	r := newRepo(t)
	mustSave(t, r, "", ana, "written in the browser", file("README.md", "# Hello\n"))

	handler, err := HTTPHandler(filepath.Dir(r.Dir), "/git")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/git/", handler())
	server := httptest.NewServer(mux)
	defer server.Close()

	// Clone from the app and see the browser's edit.
	clone := filepath.Join(t.TempDir(), "clone")
	localGit(t, "", "clone", "--quiet", server.URL+"/git/ws.git", clone)
	if b, _ := os.ReadFile(filepath.Join(clone, "README.md")); string(b) != "# Hello\n" {
		t.Fatalf("cloned README = %q", b)
	}

	// Edit in a local editor, commit and push; the app sees it.
	if err := os.WriteFile(filepath.Join(clone, "local.md"), []byte("written locally\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	localGit(t, clone, "add", ".")
	localGit(t, clone, "commit", "--quiet", "-m", "written in a local editor")
	localGit(t, clone, "push", "--quiet", "origin", "main")
	pushed := localGit(t, clone, "rev-parse", "HEAD")
	if head, _ := r.Head("main"); head != pushed {
		t.Fatalf("server head = %s, pushed = %s", head, pushed)
	}
	if got := read(t, r, "local.md"); got != "written locally\n" {
		t.Errorf("server sees local.md = %q", got)
	}

	// Another browser edit; the local copy pulls it.
	mustSave(t, r, pushed, ana, "second browser edit", file("web.md", "written in the browser\n"))
	localGit(t, clone, "pull", "--quiet", "--ff-only")
	if b, _ := os.ReadFile(filepath.Join(clone, "web.md")); string(b) != "written in the browser\n" {
		t.Errorf("pulled web.md = %q", b)
	}
}

// The creator of a file is found through renames, and the last change is the newest.
func TestFirstChange(t *testing.T) {
	r := newRepo(t)
	c1 := mustSave(t, r, "", ana, "add", file("old.md", "# Plan\n\nA long enough text that a rename is detected as one.\n"))
	c2 := mustSave(t, r, c1, ben, "rename", Change{Path: "old.md", Delete: true}, file("new.md", "# Plan\n\nA long enough text that a rename is detected as one.\n"))
	c3 := mustSave(t, r, c2, ben, "edit", file("new.md", "# Plan\n\nA long enough text that a rename is detected as one. More.\n"))
	first, err := r.FirstChange(c3, "new.md")
	if err != nil || first == nil || first.Commit != c1 || first.Author != ana.Name {
		t.Fatalf("first change = %+v, %v", first, err)
	}
	last, _ := r.LastChange(c3, "new.md")
	if last.Commit != c3 || last.Author != ben.Name {
		t.Errorf("last change = %+v", last)
	}
	if none, err := r.FirstChange(c3, "missing.md"); none != nil || err != nil {
		t.Errorf("missing file: %+v %v", none, err)
	}
}
