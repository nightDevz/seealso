package review

import (
	"slices"
	"testing"
)

func TestPatterns(t *testing.T) {
	cases := []struct {
		pattern string
		yes, no []string
	}{
		{"/policies/", []string{"policies/leave.md", "policies/a/b.md"}, []string{"policies", "other/policies/x.md", "policies.md"}},
		{"policies", []string{"policies/leave.md", "a/policies/x.md", "policies"}, []string{"policies.md", "my-policies/x"}},
		{"/docs/*.md", []string{"docs/a.md"}, []string{"docs/sub/a.md", "a.md"}},
		{"docs/**/spec.yaml", []string{"docs/spec.yaml", "docs/a/b/spec.yaml"}, []string{"spec.yaml", "x/docs/spec.yaml"}},
		{"*.proto", []string{"a.proto", "api/v1/b.proto"}, []string{"a.protox"}},
		{"*", []string{"a.md", "x/y/z"}, nil},
		{"/hr/**", []string{"hr/a.md", "hr/x/y.md"}, []string{"hrx/a.md"}},
	}
	for _, c := range cases {
		re, err := compile(c.pattern)
		if err != nil {
			t.Fatalf("%s: %v", c.pattern, err)
		}
		for _, p := range c.yes {
			if !re.MatchString(p) {
				t.Errorf("%s should match %s", c.pattern, p)
			}
		}
		for _, p := range c.no {
			if re.MatchString(p) {
				t.Errorf("%s should not match %s", c.pattern, p)
			}
		}
	}
}

func TestRules(t *testing.T) {
	rs := Parse([]byte(`# who reviews what
/policies/            HR-Lead@example.com ana@example.com
/policies/drafts/
/legal/               not-an-email
*.proto               @platform@example.com   # by email, an @ in front is fine
/bad[ab]/             ana@example.com
`))
	if len(rs.Rules) != 4 || len(rs.Problems) != 2 {
		t.Fatalf("rules %+v, problems %+v", rs.Rules, rs.Problems)
	}
	reqs := rs.Required([]string{"policies/leave.md", "policies/drafts/new.md", "legal/terms.md", "api/a.proto", "readme.md", File})
	got := map[string]Requirement{}
	for _, r := range reqs {
		got[r.Path] = r
	}
	if len(got) != 4 {
		t.Fatalf("required: %+v", reqs)
	}
	if !slices.Equal(got["policies/leave.md"].Reviewers, []string{"hr-lead@example.com", "ana@example.com"}) {
		t.Errorf("policies: %+v", got["policies/leave.md"])
	}
	if !got["legal/terms.md"].AdminOnly || !got[File].AdminOnly {
		t.Errorf("a rule with nobody valid, and the rules file, are for administrators: %+v", got)
	}
	ana := Person{Email: "Ana@Example.com"}
	unmet := Unmet(reqs, ana)
	if len(unmet) != 3 || slices.ContainsFunc(unmet, func(r Requirement) bool { return r.Path == "policies/leave.md" }) {
		t.Errorf("ana can approve policies only: %+v", unmet)
	}
	if len(Unmet(reqs, Person{Email: "x@example.com", Admin: true})) != 0 {
		t.Error("an administrator can approve everything")
	}
}
