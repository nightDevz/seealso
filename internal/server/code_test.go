package server_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPagesLinkedToCode(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.commit("", 201,
		obj{"path": "guides/billing.md", "content": "---\nsummary: How invoices are made.\ncovers:\n  - billing-api:services/billing/\n---\n\n# Billing\n\nInvoices are made nightly.\n"},
		obj{"path": "guides/checkout.md", "content": "---\ncovers: web:src/checkout/**/*.tsx\n---\n\n# Checkout\n"},
		obj{"path": "guides/other.md", "content": "# Other\n"})

	// Only administrators add code repositories; the secret is shown once.
	ben := a.signIn("ben@example.com", "Ben")
	ana.call("PUT", "/api/workspaces/docs/members", obj{"email": "ben@example.com", "role": "editor"}, 200, nil)
	ben.call("POST", "/api/workspaces/docs/code-repos", obj{"name": "billing-api"}, 403, nil)
	var added struct {
		Repo    struct{ ID, Name, Branch string }
		Secret  string
		HookURL string `json:"hook_url"`
	}
	ana.call("POST", "/api/workspaces/docs/code-repos", obj{"name": "acme/billing-api"}, 201, &added)
	if added.Repo.Name != "billing-api" || added.Repo.Branch != "main" || added.Secret == "" || !strings.HasSuffix(added.HookURL, "/api/hooks/code/"+added.Repo.ID) {
		t.Fatalf("added = %+v", added)
	}
	ana.call("POST", "/api/workspaces/docs/code-repos", obj{"name": "billing-api"}, 400, nil)
	var listed struct{ Repos []obj }
	ben.call("GET", "/api/workspaces/docs/code-repos", nil, 200, &listed)
	if len(listed.Repos) != 1 || listed.Repos[0]["secret"] != nil {
		t.Errorf("listed = %v", listed)
	}

	send := func(body string, headers map[string]string) (int, obj) {
		req, _ := http.NewRequest("POST", added.HookURL, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		var out obj
		json.Unmarshal(data, &out)
		return res.StatusCode, out
	}
	sign := func(body string) string {
		mac := hmac.New(sha256.New, []byte(added.Secret))
		mac.Write([]byte(body))
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	later := time.Now().Add(time.Minute).Format(time.RFC3339)
	earlier := time.Now().Add(-time.Hour).Format(time.RFC3339)
	push := `{"ref":"refs/heads/main","commits":[
		{"id":"c0ffee1","message":"Old work\n\ndetails","timestamp":"` + earlier + `","url":"https://example.com/c0ffee1","author":{"name":"Sam"},"added":[],"modified":["services/billing/old.go"],"removed":[]},
		{"id":"c0ffee2","message":"Round invoice totals","timestamp":"` + later + `","url":"https://example.com/c0ffee2","author":{"name":"Sam"},"added":["services/billing/round.go"],"modified":["services/billing/invoice.go","README.md"],"removed":[]}]}`

	// GitHub signs pushes with the secret.
	if status, _ := send(push, map[string]string{"X-GitHub-Event": "push", "X-Hub-Signature-256": sign(push + " ")}); status != 401 {
		t.Errorf("a forged push: status %d", status)
	}
	if status, _ := send(`{}`, map[string]string{"X-GitHub-Event": "ping", "X-Hub-Signature-256": sign(`{}`)}); status != 200 {
		t.Errorf("ping: status %d", status)
	}
	other := strings.Replace(push, "refs/heads/main", "refs/heads/feature", 1)
	if _, out := send(other, map[string]string{"X-GitHub-Event": "push", "X-Hub-Signature-256": sign(other)}); out["ignored"] == nil {
		t.Errorf("a push to another branch was used: %v", out)
	}
	status, out := send(push, map[string]string{"X-GitHub-Event": "push", "X-Hub-Signature-256": sign(push)})
	if status != 200 || len(out["flagged"].([]any)) != 1 || out["flagged"].([]any)[0] != "guides/billing.md" {
		t.Fatalf("push: %d %v", status, out)
	}

	// The page says what changed: only the commit made after the page was written.
	type change struct {
		Repo, Commit, Author, Message, URL string
		Paths                              []string
	}
	var file struct {
		Covers      []string
		CodeChanges []change `json:"code_changes"`
	}
	ana.call("GET", "/api/workspaces/docs/files/guides/billing.md", nil, 200, &file)
	if len(file.Covers) != 1 || file.Covers[0] != "billing-api:services/billing/" {
		t.Errorf("covers = %v", file.Covers)
	}
	if len(file.CodeChanges) != 1 {
		t.Fatalf("code changes = %+v", file.CodeChanges)
	}
	if c := file.CodeChanges[0]; c.Commit != "c0ffee2" || c.Author != "Sam" || c.Message != "Round invoice totals" || strings.Join(c.Paths, ",") != "services/billing/round.go,services/billing/invoice.go" {
		t.Errorf("change = %+v", c)
	}
	var tree struct{ Entries []obj }
	ana.call("GET", "/api/workspaces/docs/tree", nil, 200, &tree)
	for _, e := range tree.Entries {
		if (e["code_changed"] == true) != (e["path"] == "guides/billing.md") {
			t.Errorf("tree entry %v", e)
		}
	}

	// An agent asks which pages describe the files it will change.
	reader := agent(t, a, ana.token("read"))
	res, errText := reader("docs_for_paths", obj{"workspace": "docs", "repo": "acme/billing-api", "paths": []string{"services/billing/invoice.go", "./cmd/main.go"}})
	if errText != "" {
		t.Fatal(errText)
	}
	docs := res["documents"].([]any)
	if len(docs) != 1 || docs[0].(obj)["path"] != "guides/billing.md" || docs[0].(obj)["summary"] != "How invoices are made." || docs[0].(obj)["code_changes"] == nil {
		t.Errorf("documents = %v", docs)
	}
	if u := res["uncovered"].([]any); len(u) != 1 || u[0] != "cmd/main.go" {
		t.Errorf("uncovered = %v", res["uncovered"])
	}
	if r := res["repositories"].([]any); len(r) != 1 || r[0] != "billing-api" {
		t.Errorf("repositories = %v", r)
	}
	res, _ = reader("docs_for_paths", obj{"workspace": "docs", "paths": []string{"src/checkout/steps/Card.tsx"}})
	if docs := res["documents"].([]any); len(docs) != 1 || docs[0].(obj)["path"] != "guides/checkout.md" {
		t.Errorf("any repository: %v", res)
	}
	res, _ = reader("read_document", obj{"workspace": "docs", "path": "guides/billing.md"})
	if res["code_changes"] == nil || res["covers"] == nil {
		t.Errorf("read_document = %v", res)
	}
	res, _ = reader("get_overview", obj{"workspace": "docs"})
	if res["code_changed"] != 1.0 {
		t.Errorf("overview code_changed = %v", res["code_changed"])
	}
	if _, errText := reader("mark_doc_current", obj{"workspace": "docs", "path": "guides/billing.md"}); errText == "" {
		t.Error("a read-only token marked a page as current")
	}

	// Changing the page's text answers the change.
	var current struct{ Commit, Content string }
	ana.call("GET", "/api/workspaces/docs/files/guides/billing.md", nil, 200, &current)
	ana.commit(current.Commit, 201, obj{"path": "guides/billing.md", "content": current.Content + "\nTotals are rounded.\n"})
	file.CodeChanges = nil
	ana.call("GET", "/api/workspaces/docs/files/guides/billing.md", nil, 200, &file)
	if len(file.CodeChanges) != 0 {
		t.Errorf("still marked after the text changed: %+v", file.CodeChanges)
	}

	// A plain report, as a CI job sends it, needs the secret as a Bearer token.
	plain := `{"branch":"main","commit":"abc123","author":"CI","message":"Change totals","paths":["services/billing/total.go"],"timestamp":"` + time.Now().Add(time.Hour).Format(time.RFC3339) + `"}`
	if status, _ := send(plain, nil); status != 401 {
		t.Errorf("a report without the secret: %d", status)
	}
	if status, out := send(plain, map[string]string{"Authorization": "Bearer " + added.Secret}); status != 200 || len(out["flagged"].([]any)) != 1 {
		t.Fatalf("plain report: %d %v", status, out)
	}
	// GitLab sends the secret as a header.
	gitlab := strings.Replace(push, `"c0ffee2"`, `"c0ffee3"`, 1)
	gitlab = strings.Replace(gitlab, later, time.Now().Add(time.Hour).Format(time.RFC3339), 1)
	if status, _ := send(gitlab, map[string]string{"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": "wrong"}); status != 401 {
		t.Errorf("GitLab with a wrong token: %d", status)
	}
	if status, _ := send(gitlab, map[string]string{"X-Gitlab-Event": "Push Hook", "X-Gitlab-Token": added.Secret}); status != 200 {
		t.Errorf("GitLab: %d", status)
	}
	ana.call("GET", "/api/workspaces/docs/files/guides/billing.md", nil, 200, &file)
	if len(file.CodeChanges) != 2 || file.CodeChanges[0].Commit != "c0ffee3" {
		t.Errorf("changes after two more pushes: %+v", file.CodeChanges)
	}

	// Someone checks the page and says it still holds.
	writer := agent(t, a, ana.token("write"))
	if _, errText := writer("mark_doc_current", obj{"workspace": "docs", "path": "guides/billing.md"}); errText != "" {
		t.Fatal(errText)
	}
	file.CodeChanges = nil
	ana.call("GET", "/api/workspaces/docs/files/guides/billing.md", nil, 200, &file)
	if len(file.CodeChanges) != 0 {
		t.Errorf("still marked after it was confirmed: %+v", file.CodeChanges)
	}

	// Covers are edited from the page; a bad entry is refused.
	ana.call("PUT", "/api/workspaces/docs/covers", obj{"path": "guides/other.md", "covers": []string{"../etc"}}, 400, nil)
	ben.call("PUT", "/api/workspaces/docs/covers", obj{"path": "guides/other.md", "covers": []string{"billing-api:cmd/", "billing-api:cmd/"}}, 200, nil)
	ana.call("GET", "/api/workspaces/docs/files/guides/other.md", nil, 200, &current)
	if current.Content != "---\ncovers:\n  - billing-api:cmd/\n---\n\n# Other\n" {
		t.Errorf("covers written as %q", current.Content)
	}
	res, _ = reader("docs_for_paths", obj{"workspace": "docs", "repo": "billing-api", "paths": []string{"cmd/main.go"}})
	if docs := res["documents"].([]any); len(docs) != 1 || docs[0].(obj)["path"] != "guides/other.md" {
		t.Errorf("after linking: %v", res)
	}
	ana.call("DELETE", "/api/workspaces/docs/code-repos/"+added.Repo.ID, nil, 204, nil)
	if status, _ := send(plain, map[string]string{"Authorization": "Bearer " + added.Secret}); status != 404 {
		t.Errorf("a removed repository still reports: %d", status)
	}
}

func TestServicesAndPullRequestCheck(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.commit("", 201,
		obj{"path": "services/billing.md", "content": "---\nsummary: 'The billing service: invoices and payments.'\ncovers:\n  - billing-api:services/billing/\nprovides:\n  - event:invoice.created billing-api:services/billing/events/\n  - api:billing/invoices\n---\n\n# Billing service\n"},
		obj{"path": "services/orders.md", "content": "---\ncovers:\n  - orders:src/\nconsumes:\n  - Event:Invoice.Created\n---\n\n# Orders service\n"},
		obj{"path": "qa/invoice tests.md", "content": "---\nconsumes: event:invoice.created\n---\n\n# Invoice test plan\n"},
		obj{"path": "decisions/pricing.md", "content": "# We round prices to the cent\n\nA product decision, about no code.\n"})
	var added struct {
		Repo    struct{ ID string }
		Secret  string
		HookURL string `json:"hook_url"`
	}
	ana.call("POST", "/api/workspaces/docs/code-repos", obj{"name": "billing-api"}, 201, &added)

	check := func(secret string, paths ...string) (int, obj) {
		body, _ := json.Marshal(obj{"paths": paths})
		req, _ := http.NewRequest("POST", added.HookURL+"/check", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+secret)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out obj
		json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	if status, _ := check("wrong", "a.go"); status != 401 {
		t.Errorf("a check with a wrong secret: %d", status)
	}

	status, out := check(added.Secret, "services/billing/events/created.go", "docs/README.md")
	if status != 200 || out["matched"] != true {
		t.Fatalf("check: %d %v", status, out)
	}
	if docs := out["documents"].([]any); len(docs) != 1 || docs[0].(obj)["path"] != "services/billing.md" {
		t.Errorf("documents = %v", docs)
	}
	ifaces := out["interfaces"].([]any)
	first := ifaces[0].(obj)
	if len(ifaces) != 2 || first["name"] != "event:invoice.created" {
		t.Fatalf("interfaces = %v", ifaces)
	}
	consumers := map[string]obj{}
	for _, c := range first["consumed_by"].([]any) {
		consumers[c.(obj)["path"].(string)] = c.(obj)
	}
	if len(consumers) != 2 || consumers["services/orders.md"] == nil || consumers["qa/invoice tests.md"] == nil {
		t.Errorf("consumers = %v", first["consumed_by"])
	}
	if s := consumers["services/orders.md"]["services"].([]any); len(s) != 1 || s[0] != "orders" {
		t.Errorf("the consumer's service = %v", s)
	}
	comment := out["comment"].(string)
	for _, want := range []string{
		"<!-- seealso-docs-check -->",
		"**1 page describes code this pull request changes.**",
		"[Billing service](" + a.url + "/w/docs/doc/services/billing.md): The billing service: invoices and payments.",
		"- `event:invoice.created`, implemented in `services/billing/events/created.go`",
		"  - used by [Orders service](" + a.url + "/w/docs/doc/services/orders.md) (orders)",
		"  - used by [Invoice test plan](" + a.url + "/w/docs/doc/qa/invoice%20tests.md)",
		"- `api:billing/invoices`, implemented in `services/billing/events/created.go`\n  - no page records depending on it",
		"1 changed file no page describes",
	} {
		if !strings.Contains(comment, want) {
			t.Errorf("the comment lacks %q:\n%s", want, comment)
		}
	}

	// An interface with its own code is affected only by that code.
	_, out = check(added.Secret, "services/billing/http/invoices.go")
	if ifaces := out["interfaces"].([]any); len(ifaces) != 1 || ifaces[0].(obj)["name"] != "api:billing/invoices" {
		t.Errorf("only the API: %v", out["interfaces"])
	}
	_, out = check(added.Secret, "unrelated/main.go")
	if out["matched"] != false || !strings.Contains(out["comment"].(string), "No page in SeeAlso describes the files") {
		t.Errorf("nothing affected: %v", out)
	}

	// Each page shows the other side.
	type link struct {
		Name  string
		Pages []struct{ Path string }
	}
	var file struct {
		Provides, Consumes []link
		Covers             []string
	}
	ana.call("GET", "/api/workspaces/docs/files/services/billing.md", nil, 200, &file)
	if len(file.Provides) != 2 || len(file.Provides[0].Pages) != 2 {
		t.Errorf("billing provides = %+v", file.Provides)
	}
	file.Provides = nil
	ana.call("GET", "/api/workspaces/docs/files/qa/invoice%20tests.md", nil, 200, &file)
	if len(file.Consumes) != 1 || len(file.Consumes[0].Pages) != 1 || file.Consumes[0].Pages[0].Path != "services/billing.md" {
		t.Errorf("the QA plan consumes = %+v", file.Consumes)
	}
	// A page about no code has none of it.
	var plain obj
	ana.call("GET", "/api/workspaces/docs/files/decisions/pricing.md", nil, 200, &plain)
	for _, key := range []string{"covers", "provides", "consumes", "code_changes"} {
		if plain[key] != nil {
			t.Errorf("a page about no code has %s: %v", key, plain[key])
		}
	}

	// Agents see the same.
	reader := agent(t, a, ana.token("read"))
	res, errText := reader("docs_for_paths", obj{"workspace": "docs", "repo": "billing-api", "paths": []string{"services/billing/events/created.go"}})
	if errText != "" || len(res["interfaces"].([]any)) != 2 {
		t.Errorf("docs_for_paths = %v %s", res, errText)
	}
	res, _ = reader("read_document", obj{"workspace": "docs", "path": "services/orders.md"})
	if res["consumes"] == nil {
		t.Errorf("read_document = %v", res)
	}

	// The links are edited from the page.
	ana.call("PUT", "/api/workspaces/docs/covers", obj{"path": "decisions/pricing.md", "consumes": []string{"event:a event:b"}}, 400, nil)
	ana.call("PUT", "/api/workspaces/docs/covers", obj{"path": "decisions/pricing.md", "consumes": []string{"api:billing/invoices"}}, 200, nil)
	var current struct{ Content string }
	ana.call("GET", "/api/workspaces/docs/files/decisions/pricing.md", nil, 200, &current)
	if current.Content != "---\nconsumes:\n  - api:billing/invoices\n---\n\n# We round prices to the cent\n\nA product decision, about no code.\n" {
		t.Errorf("written as %q", current.Content)
	}
	_, out = check(added.Secret, "services/billing/http/invoices.go")
	if c := out["interfaces"].([]any)[0].(obj)["consumed_by"].([]any); len(c) != 1 || c[0].(obj)["path"] != "decisions/pricing.md" {
		t.Errorf("a decision that depends on the API: %v", c)
	}
}

func TestMakerCreditSetting(t *testing.T) {
	a := start(t) // the test server leaves the credit off
	res, err := http.Get(a.url + "/api/auth/config")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var cfg map[string]any
	json.NewDecoder(res.Body).Decode(&cfg)
	if v, ok := cfg["maker_credit"]; !ok || v != false {
		t.Errorf("maker_credit = %v (present %v); signed-out pages need it to decide", v, ok)
	}
}
