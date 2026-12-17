package gitstore

import (
	"fmt"
	"strconv"
	"strings"
)

// Open returns a handle for an existing bare repository.
func Open(dir string) *Repo { return &Repo{Dir: dir} }

// Entry is one file in a tree.
type Entry struct {
	Path string
	OID  string
	Size int64
}

// Resolve turns a branch name or commit id into a commit id. It returns ""
// if ref does not exist.
func (r *Repo) Resolve(ref string) (string, error) {
	// The server's own refs (fetched remote branches) are not for reading through the app.
	if strings.HasPrefix(ref, "refs/seealso/") {
		return "", nil
	}
	return r.resolve(ref)
}

func (r *Repo) resolve(ref string) (string, error) {
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, " \t\n:^~?*[\\") {
		return "", nil
	}
	out, err := r.git(nil, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		if exitCode(err) == 1 {
			return "", nil
		}
		return "", err
	}
	return out, nil
}

// Tree lists every file at ref with its size.
func (r *Repo) Tree(ref string) ([]Entry, error) {
	out, err := r.git(nil, nil, "ls-tree", "-r", "-l", "-z", ref)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, rec := range strings.Split(out, "\x00") {
		// <mode> SP <type> SP <oid> SP+ <size> TAB <path>
		meta, path, ok := strings.Cut(rec, "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 4 || f[1] != "blob" {
			continue
		}
		size, _ := strconv.ParseInt(f[3], 10, 64)
		entries = append(entries, Entry{Path: path, OID: f[2], Size: size})
	}
	return entries, nil
}

// Exists reports whether path is a file at ref.
func (r *Repo) Exists(ref, path string) bool {
	out, err := r.git(nil, nil, "cat-file", "-t", ref+":"+path)
	return err == nil && out == "blob"
}

// ReadFileOrEmpty returns the file at ref, or nil if ref is "" or the file is not there.
func (r *Repo) ReadFileOrEmpty(ref, path string) []byte {
	if ref == "" || !r.Exists(ref, path) {
		return nil
	}
	b, err := r.ReadFile(ref, path)
	if err != nil {
		return nil
	}
	return b
}

// PathChange is one file that differs between two commits.
type PathChange struct {
	Status string `json:"status"` // A added, M modified, D deleted
	Path   string `json:"path"`
}

// ChangedPaths lists the files that differ between two commits. With from ""
// every file at to counts as added.
func (r *Repo) ChangedPaths(from, to string) ([]PathChange, error) {
	if from == "" {
		entries, err := r.Tree(to)
		if err != nil {
			return nil, err
		}
		changes := make([]PathChange, len(entries))
		for i, e := range entries {
			changes[i] = PathChange{Status: "A", Path: e.Path}
		}
		return changes, nil
	}
	out, err := r.git(nil, nil, "diff", "--name-status", "--no-renames", "-z", from, to)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(out, "\x00")
	var changes []PathChange
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] == "" {
			continue
		}
		changes = append(changes, PathChange{Status: parts[i][:1], Path: parts[i+1]})
	}
	return changes, nil
}

// Diff returns a unified diff of one file between two commits.
func (r *Repo) Diff(from, to, path string) (string, error) {
	b, err := r.gitBytes("diff", "--no-color", from, to, "--", path)
	return string(b), err
}

// IsAncestor reports whether commit a is an ancestor of (or equal to) commit b.
func (r *Repo) IsAncestor(a, b string) bool {
	_, err := r.git(nil, nil, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// LastChange returns the newest commit that touched path at ref.
func (r *Repo) LastChange(ref, path string) (*Version, error) {
	versions, err := r.History(ref, path, 1)
	if err != nil || len(versions) == 0 {
		return nil, err
	}
	return &versions[0], nil
}

// FirstChange returns the version that created path, following renames, or
// nil if path is not in the history of ref.
func (r *Repo) FirstChange(ref, path string) (*Version, error) {
	out, err := r.git(nil, nil, "log", "--follow", "--diff-filter=A", "--format=%H%x1f%an%x1f%ae%x1f%aI%x1f%s", ref, "--", path)
	if err != nil || out == "" {
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	f := strings.SplitN(lines[len(lines)-1], "\x1f", 5) // the oldest: a file deleted and added again was created first then
	if len(f) != 5 {
		return nil, nil
	}
	return &Version{Commit: f[0], Author: f[1], Email: f[2], Date: f[3], Message: f[4]}, nil
}

// SetHead moves branch to commit only if it still points at expected ("" for
// a branch that must not exist yet).
func (r *Repo) SetHead(branch, commit, expected string) error {
	if expected == "" {
		expected = zeroOID
	}
	_, err := r.git(nil, nil, "update-ref", "refs/heads/"+branch, commit, expected)
	return err
}

// MergeInto merges commit theirs into branch without a checkout. A branch
// that is behind is fast-forwarded; diverged histories get a merge commit.
// It returns the new head, which equals the old one when there was nothing to
// merge, or a *ConflictError.
func (r *Repo) MergeInto(branch, theirs string, a Author, message string) (string, error) {
	for attempt := 0; attempt < 20; attempt++ {
		head, err := r.Head(branch)
		if err != nil {
			return "", err
		}
		var next string
		switch {
		case head == "":
			next = theirs
		case head == theirs || r.IsAncestor(theirs, head):
			return head, nil
		case r.IsAncestor(head, theirs):
			next = theirs
		default:
			tree, conflicts, err := r.mergeTrees(head, theirs)
			if err != nil {
				return "", err
			}
			if len(conflicts) > 0 {
				return "", &ConflictError{Head: head, Paths: conflicts}
			}
			env := []string{
				"GIT_AUTHOR_NAME=" + a.Name, "GIT_AUTHOR_EMAIL=" + a.Email,
				"GIT_COMMITTER_NAME=" + a.Name, "GIT_COMMITTER_EMAIL=" + a.Email,
			}
			if next, err = r.git(env, nil, "commit-tree", tree, "-p", head, "-p", theirs, "-m", message); err != nil {
				return "", err
			}
		}
		if err := r.SetHead(branch, next, head); err == nil {
			return next, nil
		}
	}
	return "", fmt.Errorf("could not move %q after repeated attempts", branch)
}

// Credential authenticates against an HTTPS remote with a token. It is passed
// to git through the environment so that it never shows up in a process list.
type Credential struct {
	Username string
	Token    string
}

// RemoteProtocols are the transports Fetch and Push may use, as for
// GIT_ALLOW_PROTOCOL. Only https: a remote address that is a local path or
// file:// would reach other workspaces' repositories on this server. Tests
// that sync with a repository on disk add "file".
var RemoteProtocols = "https"

// remoteEnv is the environment for talking to a remote: only the allowed
// transports, no redirects to another host (which could be an internal one),
// and the token, if there is one, as a header.
func (c *Credential) remoteEnv() []string {
	config := [][2]string{{"http.followRedirects", "false"}, {"protocol.file.allow", fileAllowed()}}
	if c != nil && c.Token != "" {
		user := c.Username
		if user == "" {
			user = "x-access-token"
		}
		config = append(config, [2]string{"http.extraHeader", "Authorization: Basic " + basicAuth(user, c.Token)})
	}
	env := []string{"GIT_ALLOW_PROTOCOL=" + RemoteProtocols, "GIT_PROTOCOL_FROM_USER=0", fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(config))}
	for i, kv := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, kv[1]))
	}
	return env
}

func fileAllowed() string {
	for _, p := range strings.Split(RemoteProtocols, ":") {
		if p == "file" {
			return "always"
		}
	}
	return "never"
}

// Fetch downloads branch from a remote URL and returns the commit it points
// at there, or "" if the remote has no such branch yet.
func (r *Repo) Fetch(url, branch string, cred *Credential) (string, error) {
	ref := "refs/seealso/fetch/" + branch
	_, err := r.git(cred.remoteEnv(), nil, "fetch", "--quiet", "--no-tags", "--end-of-options", url, "+refs/heads/"+branch+":"+ref)
	if err != nil {
		if strings.Contains(err.Error(), "couldn't find remote ref") {
			return "", nil
		}
		return "", err
	}
	return r.resolve(ref)
}

// Push uploads a local branch to a branch at a remote URL. It fails if the
// remote has commits the local branch does not, so nothing there is ever
// overwritten.
func (r *Repo) Push(url, localBranch, remoteBranch string, cred *Credential) error {
	_, err := r.git(cred.remoteEnv(), nil, "push", "--quiet", "--end-of-options", url, "refs/heads/"+localBranch+":refs/heads/"+remoteBranch)
	return err
}

// MergeBase returns the newest commit two commits have in common, or "".
func (r *Repo) MergeBase(a, b string) string {
	out, err := r.git(nil, nil, "merge-base", a, b)
	if err != nil {
		return ""
	}
	return out
}

// DeleteBranch removes a branch.
func (r *Repo) DeleteBranch(branch string) error {
	_, err := r.git(nil, nil, "update-ref", "-d", "refs/heads/"+branch)
	return err
}

// Parent returns the first parent of a commit, or "" if it has none.
func (r *Repo) Parent(commit string) string {
	resolved, _ := r.Resolve(commit)
	if resolved == "" {
		return ""
	}
	out, err := r.git(nil, nil, "rev-parse", "--verify", "--quiet", resolved+"^")
	if err != nil {
		return ""
	}
	return out
}
