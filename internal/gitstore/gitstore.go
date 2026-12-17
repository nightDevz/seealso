// Package gitstore drives a bare git repository through the git binary:
// saving files as commits without a checkout, merging saves that raced each
// other, and serving clone and push over HTTP.
package gitstore

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/cgi"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const zeroOID = "0000000000000000000000000000000000000000"

// Repo is one bare repository on disk.
type Repo struct {
	Dir string
}

type Author struct {
	Name, Email string
}

// Change is one file to write or delete in a save.
type Change struct {
	Path    string
	Content []byte
	Delete  bool
}

// ConflictError is returned by Save when the branch moved on and the changes
// touch the same lines as what is there now.
type ConflictError struct {
	Head  string   // the commit the branch points at
	Paths []string // files that could not be merged automatically
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("conflict with %s in %s", e.Head, strings.Join(e.Paths, ", "))
}

type gitError struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *gitError) Error() string {
	return fmt.Sprintf("git %s: exit %d: %s", strings.Join(e.Args, " "), e.Code, strings.TrimSpace(e.Stderr))
}

// gitEnv keeps the server's git independent of the machine's own git settings.
func gitEnv(extra ...string) []string {
	return append([]string{
		"PATH=" + os.Getenv("PATH"),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0",
	}, extra...)
}

func runGit(env []string, stdin []byte, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Env = gitEnv(env...)
	cmd.Stdin = bytes.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	out := strings.TrimRight(stdout.String(), "\n")
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out, &gitError{Args: args, Code: exit.ExitCode(), Stderr: stderr.String()}
		}
		return out, err
	}
	return out, nil
}

func (r *Repo) git(env []string, stdin []byte, args ...string) (string, error) {
	return runGit(env, stdin, append([]string{"--git-dir=" + r.Dir}, args...)...)
}

func basicAuth(user, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + password))
}

func exitCode(err error) int {
	var ge *gitError
	if errors.As(err, &ge) {
		return ge.Code
	}
	return -1
}

// Init creates a bare repository whose default branch is main and which
// accepts pushes over HTTP. Who may push is decided in front of the handler.
func Init(dir string) (*Repo, error) {
	if _, err := runGit(nil, nil, "init", "--quiet", "--bare", "--initial-branch=main", dir); err != nil {
		return nil, err
	}
	r := &Repo{Dir: dir}
	// Accept pushes over HTTP, but never ones that rewrite or delete history.
	for _, kv := range [][2]string{
		{"http.receivepack", "true"},
		{"receive.denyNonFastForwards", "true"},
		{"receive.denyDeletes", "true"},
		{"receive.fsckObjects", "true"},
	} {
		if _, err := r.git(nil, nil, "config", kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// Head returns the commit a branch points at, or "" if the branch does not exist.
func (r *Repo) Head(branch string) (string, error) {
	out, err := r.git(nil, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		if exitCode(err) == 1 {
			return "", nil
		}
		return "", err
	}
	return out, nil
}

func validPath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// writeTree applies changes to the tree of base and returns the new tree,
// using a throwaway index file instead of a working copy.
func (r *Repo) writeTree(base string, changes []Change) (string, error) {
	tmp, err := os.MkdirTemp("", "gitstore-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(tmp, "index")}

	if base != "" {
		if _, err := r.git(env, nil, "read-tree", base); err != nil {
			return "", err
		}
	}
	for _, c := range changes {
		if !validPath(c.Path) {
			return "", fmt.Errorf("invalid path %q", c.Path)
		}
		if c.Delete {
			// Mode 0 removes the entry. (--force-remove insists on a working copy.)
			entry := []byte("0 " + zeroOID + "\t" + c.Path + "\x00")
			if _, err := r.git(env, entry, "update-index", "-z", "--index-info"); err != nil {
				return "", err
			}
			continue
		}
		blob, err := r.git(nil, c.Content, "hash-object", "-w", "--stdin")
		if err != nil {
			return "", err
		}
		if _, err := r.git(env, nil, "update-index", "--add", "--cacheinfo", "100644,"+blob+","+c.Path); err != nil {
			return "", err
		}
	}
	return r.git(env, nil, "write-tree")
}

func (r *Repo) commitTree(tree, parent string, a Author, message string) (string, error) {
	args := []string{"commit-tree", tree, "-m", message}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	env := []string{
		"GIT_AUTHOR_NAME=" + a.Name, "GIT_AUTHOR_EMAIL=" + a.Email,
		"GIT_COMMITTER_NAME=" + a.Name, "GIT_COMMITTER_EMAIL=" + a.Email,
	}
	return r.git(env, nil, args...)
}

// mergeTrees merges two commits without a checkout. It returns the merged
// tree, or the paths that conflict.
func (r *Repo) mergeTrees(head, ours string) (tree string, conflicts []string, err error) {
	out, err := r.git(nil, nil, "merge-tree", "--write-tree", "--name-only", "--no-messages", head, ours)
	lines := strings.Split(out, "\n")
	switch {
	case err == nil:
		return lines[0], nil, nil
	case exitCode(err) == 1:
		for _, l := range lines[1:] {
			if l != "" {
				conflicts = append(conflicts, l)
			}
		}
		return "", conflicts, nil
	default:
		return "", nil, err
	}
}

// Save commits changes made on top of base and moves branch to the result.
// base is the commit the editor started from ("" for a new branch).
//
// If the branch still points at base, the new commit simply follows it. If
// someone else saved in the meantime, the changes are merged with theirs and
// committed on top; only edits to the same lines fail, with a *ConflictError.
// The branch is moved with a compare-and-swap, so two saves can never
// overwrite each other.
func (r *Repo) Save(branch, base string, changes []Change, a Author, message string) (string, error) {
	tree, err := r.writeTree(base, changes)
	if err != nil {
		return "", err
	}
	if base != "" {
		// Nothing actually changed: do not add an empty commit.
		if baseTree, err := r.git(nil, nil, "rev-parse", base+"^{tree}"); err == nil && baseTree == tree {
			return r.Head(branch)
		}
	}
	ours, err := r.commitTree(tree, base, a, message)
	if err != nil {
		return "", err
	}

	var lastErr error
	for attempt := 0; attempt < 50; attempt++ {
		head, err := r.Head(branch)
		if err != nil {
			return "", err
		}
		candidate := ours
		if head != base {
			if head == "" || base == "" {
				return "", fmt.Errorf("branch %q is at %q but the save was based on %q", branch, head, base)
			}
			merged, conflicts, err := r.mergeTrees(head, ours)
			if err != nil {
				return "", err
			}
			if len(conflicts) > 0 {
				return "", &ConflictError{Head: head, Paths: conflicts}
			}
			if candidate, err = r.commitTree(merged, head, a, message); err != nil {
				return "", err
			}
		}
		expected := head
		if expected == "" {
			expected = zeroOID
		}
		if _, lastErr = r.git(nil, nil, "update-ref", "refs/heads/"+branch, candidate, expected); lastErr == nil {
			return candidate, nil
		}
		// Another save moved the branch first: look again and merge with it.
	}
	return "", fmt.Errorf("could not move %q after repeated attempts: %w", branch, lastErr)
}

// ReadFile returns a file as it is at ref (a branch or commit).
func (r *Repo) ReadFile(ref, path string) ([]byte, error) {
	out, err := r.gitBytes("cat-file", "blob", ref+":"+path)
	return out, err
}

func (r *Repo) gitBytes(args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + r.Dir}, args...)...)
	cmd.Env = gitEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// List returns every file path at ref.
func (r *Repo) List(ref string) ([]string, error) {
	out, err := r.git(nil, nil, "ls-tree", "-r", "--name-only", "-z", ref)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(out, func(c rune) bool { return c == 0 }), nil
}

// Version is one entry in a file's or branch's history.
type Version struct {
	Commit  string `json:"commit"`
	Author  string `json:"author"`
	Email   string `json:"email"`
	Date    string `json:"date"`
	Message string `json:"message"`
}

// History returns the commits that changed path (or all commits if path is ""), newest first.
func (r *Repo) History(ref, path string, limit int) ([]Version, error) {
	args := []string{"log", "--format=%H%x1f%an%x1f%ae%x1f%aI%x1f%s", fmt.Sprintf("-n%d", limit), ref}
	if path != "" {
		args = append(args, "--", path)
	}
	out, err := r.git(nil, nil, args...)
	if err != nil || out == "" {
		return nil, err
	}
	var versions []Version
	for _, line := range strings.Split(out, "\n") {
		f := strings.SplitN(line, "\x1f", 5)
		if len(f) == 5 {
			versions = append(versions, Version{Commit: f[0], Author: f[1], Email: f[2], Date: f[3], Message: f[4]})
		}
	}
	return versions, nil
}

// RecentChange is a file's latest change: the version that made it, and how.
type RecentChange struct {
	Version
	Path   string `json:"path"`
	Status string `json:"status"` // added, changed, removed
}

// RecentChanges lists the files under prefix (all files if "") by their
// latest change, newest first: each file once, up to limit of them. Files
// kept only to hold a folder are left out. Removed files are listed as such
// so that a page that vanished can still be found in the history.
func (r *Repo) RecentChanges(ref, prefix string, limit int) ([]RecentChange, error) {
	args := []string{"log", "--format=%H%x1f%an%x1f%ae%x1f%aI%x1f%s", "--name-status", "-n300", ref}
	if prefix != "" {
		args = append(args, "--", prefix)
	}
	out, err := r.git(nil, nil, args...)
	if err != nil || out == "" {
		return nil, err
	}
	seen := map[string]bool{}
	var changes []RecentChange
	var current Version
	for _, line := range strings.Split(out, "\n") {
		if f := strings.SplitN(line, "\x1f", 5); len(f) == 5 {
			current = Version{Commit: f[0], Author: f[1], Email: f[2], Date: f[3], Message: f[4]}
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 || current.Commit == "" {
			continue
		}
		p := f[len(f)-1] // for a rename, the new name
		if seen[p] || filepath.Base(p) == ".gitkeep" || strings.HasPrefix(p, ".seealso/") {
			continue
		}
		seen[p] = true
		status := "changed"
		switch f[0][0] {
		case 'A':
			status = "added"
		case 'D':
			status = "removed"
		}
		changes = append(changes, RecentChange{Version: current, Path: p, Status: status})
		if len(changes) >= limit {
			break
		}
	}
	return changes, nil
}

// MergeFile merges two edits of the same file that both started from base.
// It is the building block for folding an outside change (a pull, an agent
// edit) into a draft someone has open. conflicts is the number of regions
// that could not be merged; they are marked in the result.
func MergeFile(base, ours, theirs []byte) (merged []byte, conflicts int, err error) {
	tmp, err := os.MkdirTemp("", "gitstore-merge-")
	if err != nil {
		return nil, 0, err
	}
	defer os.RemoveAll(tmp)
	paths := make([]string, 3)
	for i, content := range [][]byte{ours, base, theirs} {
		paths[i] = filepath.Join(tmp, []string{"ours", "base", "theirs"}[i])
		if err := os.WriteFile(paths[i], content, 0o600); err != nil {
			return nil, 0, err
		}
	}
	// Two-sided markers, without the common ancestor: the people resolving
	// these are not all used to git, and two versions are easier to read than three.
	cmd := exec.Command("git", "merge-file", "-p", "-L", "your draft", "-L", "base", "-L", "saved elsewhere", paths[0], paths[1], paths[2])
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return out, 0, nil
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		return out, exit.ExitCode(), nil
	default:
		return nil, 0, err
	}
}

// HTTPHandler serves every bare repository under root with git's own HTTP
// backend, so `git clone http://host<prefix>/<name>.git` and `git push` work
// against the app. Put authentication in front of it. The handler it returns
// is made for each request, with that request's environment for git.
func HTTPHandler(root, prefix string) (func(env ...string) http.Handler, error) {
	execPath, err := runGit(nil, nil, "--exec-path")
	if err != nil {
		return nil, err
	}
	backend := filepath.Join(execPath, "git-http-backend")
	// Some distributions package it separately (Alpine: git-daemon). Better to
	// stop at startup than to fail the first clone.
	if _, err := os.Stat(backend); err != nil {
		return nil, fmt.Errorf("git over HTTP needs %s, which is not installed (on Alpine it is in the git-daemon package)", backend)
	}
	// env reaches git and its hooks: who is pushing, and where the hooks are.
	return func(env ...string) http.Handler {
		return &cgi.Handler{
			Path: backend,
			Root: prefix,
			Env:  gitEnv(append([]string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1"}, env...)...),
		}
	}, nil
}

// Branches lists the branches whose names start with prefix, with their commits.
func (r *Repo) Branches(prefix string) (map[string]string, error) {
	out, err := r.git(nil, nil, "for-each-ref", "--format=%(refname:strip=2) %(objectname)", "refs/heads/"+prefix)
	if err != nil {
		return nil, err
	}
	branches := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if name, commit, ok := strings.Cut(line, " "); ok {
			branches[name] = commit
		}
	}
	return branches, nil
}
