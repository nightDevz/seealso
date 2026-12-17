package core

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"see-also/internal/gitstore"
)

func TestRemoteURLs(t *testing.T) {
	gitstore.RemoteProtocols = "https"
	defer func() { gitstore.RemoteProtocols = "https:file" }()
	c := &Core{}
	for _, bad := range []string{
		"/data/repos/other.git", "../other.git", "file:///data/repos/other.git", "http://github.com/a/b.git",
		"ext::sh -c touch% /tmp/x", "-uploadpack=x", "ssh://git@github.com/a/b.git", "git@github.com:a/b.git",
		"https://user:pass@github.com/a/b.git", "https://127.0.0.1/a.git", "https://169.254.169.254/latest",
		"https://10.0.0.5/a.git", "https://[::1]/a.git", "https://100.100.100.100/a.git", "https://localhost/a.git",
	} {
		if err := c.checkRemoteURL(context.Background(), bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := c.checkRemoteURL(context.Background(), "https://140.82.112.3/a/b.git"); err != nil {
		t.Errorf("a public address was refused: %v", err)
	}
	c.AllowPrivateRemotes = true
	if err := c.checkRemoteURL(context.Background(), "https://10.0.0.5/a.git"); err != nil {
		t.Errorf("a private address was refused although allowed: %v", err)
	}
	if err := c.checkRemoteURL(context.Background(), "/data/repos/other.git"); err == nil {
		t.Error("a local path was accepted with private remotes allowed")
	}
}

// Even if a local path got into the database, git itself must refuse it.
func TestFetchRefusesLocalPaths(t *testing.T) {
	gitstore.RemoteProtocols = "https"
	defer func() { gitstore.RemoteProtocols = "https:file" }()
	dir := t.TempDir()
	other, err := gitstore.Init(filepath.Join(dir, "other.git"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Save("main", "", []gitstore.Change{{Path: "secret.md", Content: []byte("secret")}}, gitstore.Author{Name: "a", Email: "a@x"}, "x"); err != nil {
		t.Fatal(err)
	}
	mine, err := gitstore.Init(filepath.Join(dir, "mine.git"))
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{other.Dir, "file://" + other.Dir} {
		if commit, err := mine.Fetch(u, "main", nil); err == nil || commit != "" {
			t.Errorf("fetching %q worked: %q, %v", u, commit, err)
		}
		if err := mine.Push(u, "main", "main", nil); err == nil {
			t.Errorf("pushing to %q worked", u)
		}
	}
	if ref, _ := mine.Resolve("refs/seealso/fetch/main"); ref != "" {
		t.Error("a fetched ref can be read through Resolve")
	}
	if !strings.Contains(gitstore.RemoteProtocols, "https") {
		t.Fatal("unexpected protocols")
	}
}
