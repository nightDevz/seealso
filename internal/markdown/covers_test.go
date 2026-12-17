package markdown

import (
	"reflect"
	"testing"
)

func TestCoverMatch(t *testing.T) {
	cases := []struct {
		cover, repo, file string
		want              bool
	}{
		{"billing-api:services/billing/", "billing-api", "services/billing/invoice.go", true},
		{"billing-api:services/billing", "billing-api", "services/billing/sub/x.go", true},
		{"billing-api:services/billing", "billing-api", "services/billing-old/x.go", false},
		{"billing-api:services/billing/", "web", "services/billing/invoice.go", false},
		{"billing-api:services/billing/", "acme/Billing-API", "services/billing/invoice.go", true},
		{"billing-api:cmd/main.go", "billing-api", "cmd/main.go", true},
		{"billing-api:cmd/main.go", "billing-api", "cmd/main.go.orig", false},
		{"web:src/checkout/**/*.tsx", "web", "src/checkout/Pay.tsx", true},
		{"web:src/checkout/**/*.tsx", "web", "src/checkout/steps/Card.tsx", true},
		{"web:src/checkout/**/*.tsx", "web", "src/checkout/steps/card.ts", false},
		{"web:src/*.ts", "web", "src/a/b.ts", false},
		{"proto/billing.proto", "anything", "proto/billing.proto", true},
		{"./proto/", "x", "/proto/a.proto", true},
		{"billing-api:", "billing-api", "any/file.go", true},
		{"billing-api:services/billing/", "", "services/billing/a.go", true},
	}
	for _, c := range cases {
		cv, err := ParseCover(c.cover)
		if err != nil {
			t.Fatalf("%s: %v", c.cover, err)
		}
		if got := cv.Match(c.repo, c.file); got != c.want {
			t.Errorf("%s on %s:%s = %v, want %v", c.cover, c.repo, c.file, got, c.want)
		}
	}
	for _, bad := range []string{"", "  ", "../secrets", "a/../../b"} {
		if _, err := ParseCover(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestCoversFrontMatter(t *testing.T) {
	src := []byte("---\ntitle: Billing\ncovers:\n- billing-api:services/billing/\n- ../bad\nsummary: S.\n---\n# Billing\n")
	if got := Parse("a.md", src).Covers; !reflect.DeepEqual(got, []string{"billing-api:services/billing/"}) {
		t.Errorf("parsed %q", got)
	}
	if got := Parse("a.md", []byte("---\ncovers: web:src/\n---\n# A\n")).Covers; !reflect.DeepEqual(got, []string{"web:src/"}) {
		t.Errorf("one string: %q", got)
	}
	out := string(SetCovers(src, []string{"web:src/", "proto/"}))
	want := "---\ntitle: Billing\ncovers:\n  - web:src/\n  - proto/\nsummary: S.\n---\n# Billing\n"
	if out != want {
		t.Errorf("replaced:\ngot  %q\nwant %q", out, want)
	}
	if out := string(SetCovers([]byte(want), nil)); out != "---\ntitle: Billing\nsummary: S.\n---\n# Billing\n" {
		t.Errorf("removed: %q", out)
	}
	if out := string(SetCovers([]byte("# A\n"), []string{"web:src/"})); out != "---\ncovers:\n  - web:src/\n---\n\n# A\n" {
		t.Errorf("added: %q", out)
	}
	if _, err := CleanCovers([]string{"ok/", "../no"}); err == nil {
		t.Error("a bad entry was accepted")
	}
}

func TestServicesFrontMatter(t *testing.T) {
	src := []byte("---\nprovides:\n  - event:invoice.created billing-api:services/billing/events/\n  - name: api:billing/invoices\n    code: billing-api:services/billing/http/\n  - api:billing/health\nconsumes: event:order.placed\n---\n# Billing\n")
	o := Parse("a.md", src)
	want := []string{"event:invoice.created billing-api:services/billing/events/", "api:billing/invoices billing-api:services/billing/http/", "api:billing/health"}
	if !reflect.DeepEqual(o.Provides, want) {
		t.Errorf("provides = %q", o.Provides)
	}
	if !reflect.DeepEqual(o.Consumes, []string{"event:order.placed"}) {
		t.Errorf("consumes = %q", o.Consumes)
	}
	p := ParseProvides(o.Provides)
	if len(p) != 3 || len(p[0].Code) != 1 || !p[0].Code[0].Match("billing-api", "services/billing/events/created.go") || len(p[2].Code) != 0 {
		t.Errorf("parsed provides = %+v", p)
	}
	if _, err := CleanConsumes([]string{"event:a event:b"}); err == nil {
		t.Error("two names on one consumes line were accepted")
	}
	if _, err := CleanProvides([]string{"event:a ../x"}); err == nil {
		t.Error("bad code in provides was accepted")
	}
	out := string(SetList([]byte("# A\n"), "consumes", []string{"event:order.placed"}))
	if out != "---\nconsumes:\n  - event:order.placed\n---\n\n# A\n" {
		t.Errorf("SetList = %q", out)
	}
}
