// Package core is the one path every change goes through, whether it comes
// from the web app, a git push, an agent or a sync with a remote.
package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"see-also/internal/gitstore"
	"see-also/internal/media"
	"see-also/internal/store"
)

const MainBranch = "main"

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid request")
	// ErrForbidden: the person may do this kind of thing, but not to this.
	ErrForbidden = errors.New("not allowed")
	// ErrProposalChanged: a review or a merge was for a version of the
	// proposal that is no longer its newest, so the person has not seen
	// what they would approve.
	ErrProposalChanged = errors.New("the proposal changed")
)

// checkSeen refuses when seen names a version of the proposal other than
// its head. An empty seen is not checked (git and API clients without it).
func checkSeen(p *ProposalDetail, seen string) error {
	if seen != "" && seen != p.Head {
		return fmt.Errorf("%w: proposal #%d has a newer version than the one you were looking at. Look at it again first", ErrProposalChanged, p.Number)
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

// Actor is who is making a change and through which door.
type Actor struct {
	User *store.User
	Via  string // web, git, mcp, sync
}

func (a Actor) author() gitstore.Author {
	return gitstore.Author{Name: a.User.Name, Email: a.User.Email}
}

// Event is sent to listeners when something changes in a workspace.
type Event struct {
	WorkspaceID string   `json:"-"`
	Type        string   `json:"type"` // head, draft, proposal, comments, access, scratch, code (pages whose code changed, or was confirmed)
	Commit      string   `json:"commit,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Path        string   `json:"path,omitempty"`
	Actor       string   `json:"actor,omitempty"`
	ActorID     string   `json:"actor_id,omitempty"`
	Via         string   `json:"via,omitempty"`
	Gone        bool     `json:"gone,omitempty"` // for a draft: it was discarded
	// TextOnly: a Scratchpad note's text changed and nothing else (not its
	// title), so lists of notes need not load again; readers of it do.
	TextOnly bool `json:"text_only,omitempty"`
}

type Core struct {
	Store    *store.Store
	ReposDir string
	Secret   []byte        // 32 bytes; encrypts remote credentials
	Media    media.Store   // large files; git holds pointers to them
	Kroki    string        // base URL of a Kroki server that draws diagrams; "" if there is none
	Google   *GoogleConfig // linking Google Docs; nil if Google is not configured
	// AllowPrivateRemotes lets a remote be on a private, loopback or link-local
	// address, such as a git server inside the same network. Off by default, so
	// a workspace admin cannot make the server reach internal services.
	AllowPrivateRemotes bool
	// NoteEditors names who is writing in a Scratchpad note in the live
	// editor now; the server sets it. Their shared document would overwrite a
	// change made from outside it, so agents are refused while it is open.
	NoteEditors func(wsID, noteID string) []string

	gtokens googleTokens
	rules   map[string]cachedRules // reviewer rules by workspace, for the main branch's head

	mu         sync.Mutex
	listeners  []func(Event)
	wsLocks    map[string]*sync.Mutex
	background sync.WaitGroup
}

func New(st *store.Store, dataDir string, secret []byte) (*Core, error) {
	reposDir := filepath.Join(dataDir, "repos")
	if err := os.MkdirAll(reposDir, 0o750); err != nil {
		return nil, err
	}
	// Large files go to a folder on disk unless an S3 store is set afterwards.
	disk := media.Disk{Dir: filepath.Join(dataDir, "media")}
	return &Core{Store: st, ReposDir: reposDir, Secret: secret, Media: disk, wsLocks: map[string]*sync.Mutex{},
		gtokens: googleTokens{byUser: map[string]googleToken{}}}, nil
}

// Listen registers a function that receives every event.
func (c *Core) Listen(fn func(Event)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.listeners = append(c.listeners, fn)
}

func (c *Core) emit(e Event) {
	c.mu.Lock()
	listeners := append([]func(Event){}, c.listeners...)
	c.mu.Unlock()
	for _, fn := range listeners {
		fn(e)
	}
}

func (c *Core) wsLock(id string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.wsLocks[id] == nil {
		c.wsLocks[id] = &sync.Mutex{}
	}
	return c.wsLocks[id]
}

// Wait blocks until background work (pushes to remotes) has finished.
func (c *Core) Wait() { c.background.Wait() }

// Repo returns the bare repository of a workspace.
func (c *Core) Repo(ws *store.Workspace) *gitstore.Repo {
	return gitstore.Open(filepath.Join(c.ReposDir, ws.Slug+".git"))
}

var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

const welcome = `# %s

This is the first page of your workspace.

- Select a file on the left to read it, and **Edit** to change it.
- **Save** records a new version. **History** shows every version and lets you restore one.
- Everything here is a file in a git repository, so you can also clone it and edit with your own tools.
`

// CreateWorkspace creates the workspace, its repository and a first page.
func (c *Core) CreateWorkspace(ctx context.Context, slug, name string, by *store.User) (*store.Workspace, error) {
	if !slugRe.MatchString(slug) {
		return nil, invalid("the workspace address may only contain lower-case letters, digits and hyphens")
	}
	if name == "" {
		name = slug
	}
	if _, err := c.Store.WorkspaceBySlug(ctx, slug); err == nil {
		return nil, invalid("a workspace with the address %q already exists", slug)
	}
	dir := filepath.Join(c.ReposDir, slug+".git")
	if _, err := os.Stat(dir); err == nil {
		return nil, invalid("a repository for %q already exists on disk", slug)
	}
	repo, err := gitstore.Init(dir)
	if err != nil {
		return nil, err
	}
	ws, err := c.Store.CreateWorkspace(ctx, slug, name)
	if err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	readme := gitstore.Change{Path: "README.md", Content: []byte(fmt.Sprintf(welcome, name))}
	if _, err := repo.Save(MainBranch, "", []gitstore.Change{readme}, gitstore.Author{Name: by.Name, Email: by.Email}, "Create workspace"); err != nil {
		return nil, err
	}
	c.HeadChanged(ctx, ws, Actor{User: by, Via: "web"}, "create workspace", "")
	return ws, nil
}

// Head returns the commit the workspace's main branch points at.
func (c *Core) Head(ws *store.Workspace) (string, error) {
	return c.Repo(ws).Head(MainBranch)
}

// HeadChanged must be called after the main branch moved, however it moved.
// It brings the search index up to date, tells listeners, records the change
// and, unless the change came from a sync, pushes it to the remotes.
func (c *Core) HeadChanged(ctx context.Context, ws *store.Workspace, actor Actor, action, detail string) {
	// The version exists in git by now. Whoever asked for it may have gone
	// away (a closed tab, a dropped connection); the index must follow anyway.
	ctx = context.WithoutCancel(ctx)
	changed, head, err := c.reindex(ctx, ws)
	if err != nil {
		slog.Error("reindex failed", "workspace", ws.Slug, "error", err)
	}
	var userID *string
	e := Event{WorkspaceID: ws.ID, Type: "head", Commit: head, Paths: changed, Via: actor.Via}
	if actor.User != nil {
		userID = &actor.User.ID
		e.Actor, e.ActorID = actor.User.Name, actor.User.ID
	}
	c.Store.Audit(ctx, ws.ID, userID, actor.Via, action, detail, head)
	c.emit(e)
	if actor.Via != "sync" {
		c.pushInBackground(ws)
	}
}

func forbidden(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrForbidden, fmt.Sprintf(format, args...))
}
