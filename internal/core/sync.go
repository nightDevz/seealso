package core

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"see-also/internal/gitstore"
	"see-also/internal/store"
)

func (c *Core) aead() (cipher.AEAD, error) {
	block, err := aes.NewCipher(c.Secret)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *Core) encrypt(plain string) ([]byte, error) {
	if plain == "" {
		return nil, nil
	}
	aead, err := c.aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return aead.Seal(nonce, nonce, []byte(plain), nil), nil
}

func (c *Core) decrypt(sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	aead, err := c.aead()
	if err != nil {
		return "", err
	}
	if len(sealed) < aead.NonceSize() {
		return "", errors.New("stored credential is damaged")
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], nil)
	return string(plain), err
}

type NewRemote struct {
	Name          string `json:"name"`
	URL           string `json:"url"`
	Branch        string `json:"branch"`
	Username      string `json:"username"`
	Token         string `json:"token"`
	WebhookSecret string `json:"webhook_secret"`
}

// AddRemote connects the workspace to a git repository elsewhere (GitHub,
// CodeCommit, GitLab, any git server). The access token is stored encrypted.
func (c *Core) AddRemote(ctx context.Context, ws *store.Workspace, in NewRemote) (*store.Remote, error) {
	in.Name, in.URL = strings.TrimSpace(in.Name), strings.TrimSpace(in.URL)
	if in.Name == "" || in.URL == "" {
		return nil, invalid("a remote needs a name and a URL")
	}
	if err := c.checkRemoteURL(ctx, in.URL); err != nil {
		return nil, err
	}
	if in.Branch == "" {
		in.Branch = MainBranch
	}
	sealed, err := c.encrypt(in.Token)
	if err != nil {
		return nil, err
	}
	return c.Store.CreateRemote(ctx, &store.Remote{WorkspaceID: ws.ID, Name: in.Name, URL: in.URL, Branch: in.Branch,
		Username: in.Username, TokenEncrypted: sealed, WebhookSecret: in.WebhookSecret})
}

var syncUser = &store.User{Name: "SeeAlso sync", Email: "sync@seealso.invalid"}

// SyncRemote brings the workspace and one remote to the same state: it
// fetches the remote's branch, merges it into the workspace, and pushes the
// result back. Edits to the same lines on both sides stop the sync with the
// status "conflict"; nothing is overwritten on either side.
func (c *Core) SyncRemote(ctx context.Context, ws *store.Workspace, remote *store.Remote) (status, detail string) {
	status, detail, commit := c.syncRemote(ctx, ws, remote)
	if err := c.Store.SetRemoteStatus(ctx, remote.ID, status, detail, commit); err != nil {
		slog.Error("recording sync status failed", "remote", remote.Name, "error", err)
	}
	return status, detail
}

func (c *Core) syncRemote(ctx context.Context, ws *store.Workspace, remote *store.Remote) (status, detail, commit string) {
	// Checked again on every sync: the address's host may now resolve elsewhere.
	if err := c.checkRemoteURL(ctx, remote.URL); err != nil {
		return "error", err.Error(), ""
	}
	token, err := c.decrypt(remote.TokenEncrypted)
	if err != nil {
		return "error", "the stored access token could not be read: " + err.Error(), ""
	}
	var cred *gitstore.Credential
	if token != "" {
		cred = &gitstore.Credential{Username: remote.Username, Token: token}
	}
	repo := c.Repo(ws)

	// A push can lose a race with someone pushing to the remote; fetch and merge again.
	for attempt := 0; attempt < 3; attempt++ {
		before, err := repo.Head(MainBranch)
		if err != nil {
			return "error", err.Error(), ""
		}
		theirs, err := repo.Fetch(remote.URL, remote.Branch, cred)
		if err != nil {
			return "error", "fetch failed: " + cleanGitError(err), ""
		}
		head := before
		if theirs != "" {
			head, err = repo.MergeInto(MainBranch, theirs, gitstore.Author{Name: syncUser.Name, Email: syncUser.Email},
				fmt.Sprintf("Merge %s from %s", remote.Branch, remote.Name))
			var conflict *gitstore.ConflictError
			if errors.As(err, &conflict) {
				return "conflict", "changed on both sides: " + strings.Join(conflict.Paths, ", "), ""
			}
			if err != nil {
				return "error", "merge failed: " + cleanGitError(err), ""
			}
		}
		if head != before {
			c.HeadChanged(ctx, ws, Actor{User: syncUser, Via: "sync"}, "sync from "+remote.Name, "")
		}
		if head == "" || head == theirs {
			return "ok", "up to date", head
		}
		if err = repo.Push(remote.URL, MainBranch, remote.Branch, cred); err == nil {
			return "ok", "synced", head
		}
		detail = "push failed: " + cleanGitError(err)
	}
	return "error", detail, ""
}

func cleanGitError(err error) string {
	msg := err.Error()
	if i := strings.Index(msg, ": exit "); i >= 0 {
		msg = msg[i+2:]
	}
	if len(msg) > 400 {
		msg = msg[:400] + "…"
	}
	return msg
}

// SyncAll syncs every remote of the workspace.
func (c *Core) SyncAll(ctx context.Context, ws *store.Workspace) {
	remotes, err := c.Store.ListRemotes(ctx, ws.ID)
	if err != nil {
		slog.Error("listing remotes failed", "workspace", ws.Slug, "error", err)
		return
	}
	for _, r := range remotes {
		c.SyncRemote(ctx, ws, r)
	}
}

// pushInBackground sends a new version on to the remotes without making the
// person who saved wait for it.
func (c *Core) pushInBackground(ws *store.Workspace) {
	c.background.Add(1)
	go func() {
		defer c.background.Done()
		defer LogPanic("pushing to remotes")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		remotes, err := c.Store.ListRemotes(ctx, ws.ID)
		if err != nil || len(remotes) == 0 {
			return
		}
		lock := c.wsLock("sync:" + ws.ID)
		lock.Lock()
		defer lock.Unlock()
		for _, r := range remotes {
			c.SyncRemote(ctx, ws, r)
		}
	}()
}

// SyncInBackground syncs one remote without making the caller wait, for
// example when a webhook says the remote has new commits.
func (c *Core) SyncInBackground(ws *store.Workspace, remote *store.Remote) {
	c.background.Add(1)
	go func() {
		defer c.background.Done()
		defer LogPanic("syncing a remote")
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		lock := c.wsLock("sync:" + ws.ID)
		lock.Lock()
		defer lock.Unlock()
		c.SyncRemote(ctx, ws, remote)
	}()
}

// checkRemoteURL accepts only https addresses of a public host. A local path
// or file:// address would let a workspace admin read and write the other
// workspaces' repositories on this server, and an internal host (the cloud
// metadata service, other services in the network) must not be reachable
// through a sync either. Tests that sync with a folder set
// gitstore.RemoteProtocols to allow "file".
func (c *Core) checkRemoteURL(ctx context.Context, raw string) error {
	if strings.Contains(gitstore.RemoteProtocols, "file") && !strings.Contains(raw, "://") && !strings.HasPrefix(raw, "-") {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" {
		return invalid("the repository address must start with https://, like https://github.com/your-org/docs.git")
	}
	if u.User != nil {
		return invalid("put the user name and token in their own fields, not in the address")
	}
	if c.AllowPrivateRemotes {
		return nil
	}
	host := u.Hostname()
	ips := []net.IP{net.ParseIP(host)}
	if ips[0] == nil {
		lctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		addrs, err := net.DefaultResolver.LookupIPAddr(lctx, host)
		if err != nil || len(addrs) == 0 {
			return invalid("the host %q could not be found", host)
		}
		ips = ips[:0]
		for _, a := range addrs {
			ips = append(ips, a.IP)
		}
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return invalid("%q is on a private or internal address, which this server does not sync with (set SEEALSO_ALLOW_PRIVATE_REMOTES=true to allow it)", host)
		}
	}
	return nil
}

var sharedAddressSpace = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)} // carrier-grade NAT, Tailscale

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() || sharedAddressSpace.Contains(ip))
}

// LogPanic, deferred at the top of a background goroutine, logs a panic
// instead of letting it stop the server. Requests are protected by net/http;
// work done outside a request is not.
func LogPanic(what string) {
	if p := recover(); p != nil {
		slog.Error("failed with a panic", "while", what, "panic", p, "stack", string(debug.Stack()))
	}
}
