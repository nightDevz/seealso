package server_test

import "testing"

// What is around a page: the files changed most recently in a folder, and the pages that link to one.
func TestRecentChangesAndBacklinks(t *testing.T) {
	_, ana := withWorkspace(t)
	ben := ana.signIn("ben@example.com", "Ben")
	ana.commit(ana.head(), 201,
		obj{"path": "guides/a.md", "content": "# Alpha\n\nSee [the other one](b.md) and [the root](../README.md).\n"},
		obj{"path": "guides/b.md", "content": "# Beta\n"},
		obj{"path": "guides/.gitkeep", "content": ""})
	ben.commit(ben.head(), 201, obj{"path": "guides/b.md", "content": "# Beta\n\nMore.\n"})
	ben.commit(ben.head(), 201, obj{"path": "other/c.md", "content": "# Gamma\n\n[Alpha](/guides/a.md)\n"})

	var recent struct {
		Changes []struct{ Path, Status, Author, Message string }
	}
	ana.call("GET", "/api/workspaces/docs/recent?path=guides", nil, 200, &recent)
	if len(recent.Changes) != 2 || recent.Changes[0].Path != "guides/b.md" || recent.Changes[0].Status != "changed" || recent.Changes[0].Author != "Ben" ||
		recent.Changes[1].Path != "guides/a.md" || recent.Changes[1].Status != "added" {
		t.Errorf("recent in guides = %+v", recent.Changes)
	}
	ana.call("GET", "/api/workspaces/docs/recent?limit=1", nil, 200, &recent)
	if len(recent.Changes) != 1 || recent.Changes[0].Path != "other/c.md" {
		t.Errorf("recent, newest only = %+v", recent.Changes)
	}

	var back struct {
		Pages []struct{ Path, Title string }
	}
	ana.call("GET", "/api/workspaces/docs/backlinks?path=guides/b.md", nil, 200, &back)
	if len(back.Pages) != 1 || back.Pages[0].Path != "guides/a.md" || back.Pages[0].Title != "Alpha" {
		t.Errorf("backlinks of b = %+v", back.Pages)
	}
	ana.call("GET", "/api/workspaces/docs/backlinks?path=guides/a.md", nil, 200, &back)
	if len(back.Pages) != 1 || back.Pages[0].Title != "Gamma" {
		t.Errorf("backlinks of a (an absolute link) = %+v", back.Pages)
	}
	ana.call("GET", "/api/workspaces/docs/backlinks?path=README.md", nil, 200, &back)
	if len(back.Pages) != 1 || back.Pages[0].Title != "Alpha" {
		t.Errorf("backlinks of the root page = %+v", back.Pages)
	}
}
