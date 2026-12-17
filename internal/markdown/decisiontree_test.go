package markdown

import (
	"strings"
	"testing"
)

func TestCheckTree(t *testing.T) {
	good := `title: Retry
start: when
steps:
  when:
    title: What first?
    options:
      - label: Retry
        to: auto
  auto:
    title: Retry 3 times
    changes:
      - code: api:retry.go
        difficulty: medium
        impact: hard
    bugs:
      - title: Pays twice
        severity: high
        difficulty: low
`
	if p, a := CheckTree(good); len(p) != 0 || len(a) != 0 {
		t.Errorf("a good tree: %q %q", p, a)
	}

	p, a := CheckTree(`start: nowhere
steps:
  - id: q
    title: Ship?
    options:
      - { label: Yes, to: done }
      - { label: Later, to: someday }
      - label: No
    changes:
      - api:x.go
      - { title: Docs, difficulty: huge, impact: low }
  - id: done
    title: Shipped
    bugs:
      - { title: Crash, severity: critical }
  - id: lost
    title: Never reached
`)
	want := []string{`start names a step "nowhere"`, `the option "Later" in step "q" leads to a step "someday"`, `an option in step "q" needs both a label and a to`, `"Docs" in step "q" has difficulty "huge"`}
	for _, w := range want {
		if !strings.Contains(strings.Join(p, "\n"), w) {
			t.Errorf("problems %q lack %q", p, w)
		}
	}
	if len(p) != len(want) {
		t.Errorf("problems = %q", p)
	}
	advice := strings.Join(a, "\n")
	if !strings.Contains(advice, `no option leads to the step "lost"`) || !strings.Contains(advice, "3 of 3 changes and bugs have no difficulty and impact rating") || !strings.Contains(advice, "bare strings cannot carry one") {
		t.Errorf("advice = %q", a)
	}

	if p, _ := CheckTree("title: [oops"); len(p) != 1 || !strings.Contains(p[0], "cannot be read") {
		t.Errorf("bad YAML: %q", p)
	}
	if p, _ := CheckTree("title: No steps"); len(p) != 1 || !strings.Contains(p[0], "needs steps") {
		t.Errorf("no steps: %q", p)
	}

	w := TreeWarnings("a.md", []byte("# A\n\n```decision-tree\nsteps:\n  a:\n    title: A\n    options: [{ label: Go, to: b }]\n```\n"))
	if len(w) != 1 || !strings.HasPrefix(w[0], "line 3: ") {
		t.Errorf("warnings = %q", w)
	}
	if TreeLevel("Hard") != "high" || TreeLevel(2) != "medium" || TreeLevel("trivial") != "low" || TreeLevel("soon") != "" {
		t.Errorf("levels")
	}
}
