// Package review reads a workspace's reviewer rules: which folders need a
// reviewer's approval before a change reaches the workspace, and who those
// reviewers are.
//
// The rules are a file in the workspace, .seealso/reviewers, written like
// GitHub's CODEOWNERS: one rule per line, a path pattern and the email
// addresses of the people who review it. The last rule that matches a path
// decides. A pattern with no one after it takes a path out of review again.
//
//	# Policies are approved by HR.
//	/policies/          hr-lead@example.com ana@example.com
//	/policies/drafts/
//	*.proto             platform@example.com
//
// Workspace administrators count as reviewers everywhere, so nothing waits
// for someone who has left. Only administrators may change the rules file.
package review

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// File is where the rules are kept in a workspace.
const File = ".seealso/reviewers"

// Rule is one line of the file.
type Rule struct {
	Pattern   string   `json:"pattern"`
	Reviewers []string `json:"reviewers"` // lower-case emails; empty takes paths out of review
	Line      int      `json:"line"`
	re        *regexp.Regexp
}

// Problem is a line that could not be read completely.
type Problem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
}

type Rules struct {
	Rules    []Rule    `json:"rules"`
	Problems []Problem `json:"problems"`
}

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// Parse reads a rules file. Lines it cannot read are reported, not fatal: an
// address that is not an email is left out, and a rule left with nobody
// still needs review, by an administrator, rather than none.
func Parse(src []byte) Rules {
	var out Rules
	sc := bufio.NewScanner(bytes.NewReader(src))
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, " #"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		fields := strings.Fields(line)
		re, err := compile(fields[0])
		if err != nil {
			out.Problems = append(out.Problems, Problem{n, fmt.Sprintf("%q is not a pattern this file understands: %v", fields[0], err)})
			continue
		}
		rule := Rule{Pattern: fields[0], Line: n, re: re, Reviewers: []string{}}
		for _, who := range fields[1:] {
			who = strings.ToLower(strings.TrimPrefix(who, "@"))
			if !emailRe.MatchString(who) {
				out.Problems = append(out.Problems, Problem{n, fmt.Sprintf("%q is not an email address; reviewers are named by the email they sign in with", who)})
				continue
			}
			if !slices.Contains(rule.Reviewers, who) {
				rule.Reviewers = append(rule.Reviewers, who)
			}
		}
		if len(fields) > 1 && len(rule.Reviewers) == 0 {
			rule.Reviewers = nil // named someone, but no one valid: administrators only
		}
		out.Rules = append(out.Rules, rule)
	}
	return out
}

// compile turns a CODEOWNERS pattern into a regular expression over paths.
// A pattern names a file or a folder; a folder includes everything in it.
// A leading slash, or a slash inside, ties it to the top of the workspace;
// otherwise it matches at any depth. * and ? stay within one folder, **
// spans any number of them.
func compile(pattern string) (*regexp.Regexp, error) {
	if strings.ContainsAny(pattern, "[]\\!") {
		return nil, fmt.Errorf("character classes, escapes and negation are not supported")
	}
	dirOnly := strings.HasSuffix(pattern, "/")
	core := strings.Trim(pattern, "/")
	anchored := strings.HasPrefix(pattern, "/") || strings.Contains(core, "/")
	if core == "" {
		core = "**"
	}
	var b strings.Builder
	b.WriteString("^")
	if !anchored {
		b.WriteString("(?:.*/)?")
	}
	for i := 0; i < len(core); i++ {
		switch {
		case strings.HasPrefix(core[i:], "**/"):
			b.WriteString("(?:.*/)?")
			i += 2
		case strings.HasPrefix(core[i:], "/**") && i+3 == len(core):
			b.WriteString("(?:/.*)?")
			i += 2
		case strings.HasPrefix(core[i:], "**"):
			b.WriteString(".*")
			i++
		case core[i] == '*':
			b.WriteString("[^/]*")
		case core[i] == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(core[i : i+1]))
		}
	}
	if dirOnly {
		b.WriteString("/.+$")
	} else {
		b.WriteString("(?:/.*)?$")
	}
	return regexp.Compile(b.String())
}

// For returns the rule that decides a path, or nil if no rule matches.
func (rs Rules) For(path string) *Rule {
	for i := len(rs.Rules) - 1; i >= 0; i-- {
		if rs.Rules[i].re.MatchString(path) {
			return &rs.Rules[i]
		}
	}
	return nil
}

// Requirement says who must approve a change to a path.
type Requirement struct {
	Path      string   `json:"path"`
	Reviewers []string `json:"reviewers"`  // any one of them; empty with AdminOnly
	AdminOnly bool     `json:"admin_only"` // only a workspace administrator
}

// Required lists the paths among these that need review, and by whom.
func (rs Rules) Required(paths []string) []Requirement {
	var out []Requirement
	for _, p := range paths {
		if p == File {
			out = append(out, Requirement{Path: p, Reviewers: []string{}, AdminOnly: true})
			continue
		}
		r := rs.For(p)
		switch {
		case r == nil, r.Reviewers != nil && len(r.Reviewers) == 0:
		case r.Reviewers == nil:
			out = append(out, Requirement{Path: p, Reviewers: []string{}, AdminOnly: true})
		default:
			out = append(out, Requirement{Path: p, Reviewers: r.Reviewers})
		}
	}
	return out
}

// Person is someone who might approve a change.
type Person struct {
	Email string
	Admin bool
}

// Can says whether this person may approve the change to this path, which
// also means they may make it without asking anyone.
func (req Requirement) Can(p Person) bool {
	if p.Admin {
		return true
	}
	return !req.AdminOnly && slices.Contains(req.Reviewers, strings.ToLower(p.Email))
}

// Unmet returns the requirements this person cannot meet themselves.
func Unmet(reqs []Requirement, p Person) []Requirement {
	var out []Requirement
	for _, r := range reqs {
		if !r.Can(p) {
			out = append(out, r)
		}
	}
	return out
}

// Describe says, for people, who has to approve: "ana@example.com or ben@example.com".
func (req Requirement) Describe() string {
	if req.AdminOnly || len(req.Reviewers) == 0 {
		return "a workspace administrator"
	}
	return strings.Join(req.Reviewers, " or ")
}
