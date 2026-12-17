package markdown

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// A document's `covers:` front matter key lists the code it describes, so
// that a change to that code can mark the document as possibly out of date,
// and an agent about to change code can find the documents to read first.
//
//	covers:
//	  - billing-api:services/billing/        everything under a folder of one repository
//	  - billing-api:cmd/billing/main.go      one file
//	  - web:src/checkout/**/*.tsx            a pattern: * within a folder, ** across folders
//	  - proto/billing.proto                  this path in any repository

// MaxCovers is the most entries a document's covers may have.
const MaxCovers = 50

// Cover is one entry of a document's covers.
type Cover struct {
	Repo    string // the repository's name; "" matches any repository
	Pattern string // a path in the repository, a folder ending in /, or a pattern with * and **
	re      *regexp.Regexp
}

func (c Cover) String() string {
	if c.Repo == "" {
		return c.Pattern
	}
	return c.Repo + ":" + c.Pattern
}

var repoNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

// ParseCover reads one entry of covers.
func ParseCover(s string) (Cover, error) {
	s = strings.TrimSpace(s)
	var c Cover
	if repo, rest, ok := strings.Cut(s, ":"); ok && repoNameRe.MatchString(repo) && !strings.ContainsAny(repo, "*?") {
		c.Repo, s = repo, rest
	}
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "./")
	s = strings.TrimLeft(s, "/")
	if s == "" {
		if c.Repo != "" {
			c.Pattern = "**" // a whole repository
		} else {
			return Cover{}, fmt.Errorf("an entry of covers is empty")
		}
	} else {
		c.Pattern = s
	}
	if len(c.Pattern) > 300 {
		return Cover{}, fmt.Errorf("%q is too long for an entry of covers", s)
	}
	for _, part := range strings.Split(strings.TrimSuffix(c.Pattern, "/"), "/") {
		if part == ".." || part == "." {
			return Cover{}, fmt.Errorf("%q: covers are paths inside a repository, without . or ..", s)
		}
	}
	c.re = globRe(c.Pattern)
	return c, nil
}

// globRe turns a pattern into a regular expression for whole paths. A path
// without wildcards matches itself and everything under it.
func globRe(pattern string) *regexp.Regexp {
	if !strings.ContainsAny(pattern, "*?[") {
		p := regexp.QuoteMeta(strings.TrimSuffix(pattern, "/"))
		return regexp.MustCompile(`^` + p + `(?:/.*)?$`)
	}
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch {
		case strings.HasPrefix(pattern[i:], "**/"):
			b.WriteString(`(?:.*/)?`)
			i += 2
		case strings.HasPrefix(pattern[i:], "**"):
			b.WriteString(`.*`)
			i++
		case ch == '*':
			b.WriteString(`[^/]*`)
		case ch == '?':
			b.WriteString(`[^/]`)
		default:
			b.WriteString(regexp.QuoteMeta(string(ch)))
		}
	}
	if strings.HasSuffix(pattern, "/") {
		b.WriteString(`.*`)
	}
	b.WriteString(`$`)
	re, err := regexp.Compile(b.String())
	if err != nil {
		return regexp.MustCompile(`^` + regexp.QuoteMeta(pattern) + `$`)
	}
	return re
}

// SameRepo compares repository names loosely: case is ignored, and
// "acme/billing-api" is the same as "billing-api".
func SameRepo(a, b string) bool {
	short := func(s string) string {
		s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".git"))
		return path.Base(s)
	}
	return short(a) == short(b)
}

// Match tells whether a file of a repository is covered. An empty repo
// matches entries for any repository.
func (c Cover) Match(repo, file string) bool {
	if c.Repo != "" && repo != "" && !SameRepo(c.Repo, repo) {
		return false
	}
	file = strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(file), "./"), "/")
	return file != "" && c.re.MatchString(file)
}

// ParseCovers reads a document's covers, skipping entries that are not valid.
func ParseCovers(entries []string) []Cover {
	var out []Cover
	for _, e := range entries {
		if c, err := ParseCover(e); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// coversOf reads the covers key of parsed front matter: a list, or one string.
func coversOf(v any) []string {
	var out []string
	for _, s := range listOf(v) {
		if c, err := ParseCover(s); err == nil && len(out) < MaxCovers {
			out = append(out, c.String())
		}
	}
	return out
}

// CleanCovers checks the entries a person or an agent gives and returns them
// as they are stored.
func CleanCovers(entries []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		c, err := ParseCover(e)
		if err != nil {
			return nil, err
		}
		if !seen[c.String()] {
			seen[c.String()] = true
			out = append(out, c.String())
		}
	}
	if len(out) > MaxCovers {
		return nil, fmt.Errorf("a page can cover at most %d paths; cover folders instead of single files", MaxCovers)
	}
	return out, nil
}

// ---- services: what a page's service provides and consumes ---------------------------
//
// Pages can also say which interfaces (APIs, events, queues) their service
// provides and which it consumes, by name:
//
//	provides:
//	  - event:invoice.created billing-api:services/billing/events/
//	  - api:billing/invoices
//	consumes:
//	  - event:order.placed
//
// A provided interface may be followed by the code that implements it; a
// change to that code (or, without it, to any code the page covers) affects
// the pages that consume it. Any page can consume an interface: a service's
// page, but also a QA test plan or a product decision that depends on it.

// MaxContracts is the most entries a page's provides, or its consumes, may have.
const MaxContracts = 50

// Provide is one interface a page's service provides.
type Provide struct {
	Name string
	Code []Cover // the code that implements it; none means all the page covers
}

var contractNameRe = regexp.MustCompile(`^[^\s]{1,200}$`)

// ParseProvide reads one entry of provides: a name, then optionally code entries.
func ParseProvide(s string) (Provide, error) {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return Provide{}, fmt.Errorf("an entry of provides is empty")
	}
	if !contractNameRe.MatchString(fields[0]) {
		return Provide{}, fmt.Errorf("%q is too long for the name of an interface", fields[0])
	}
	p := Provide{Name: fields[0]}
	for _, f := range fields[1:] {
		c, err := ParseCover(f)
		if err != nil {
			return Provide{}, err
		}
		p.Code = append(p.Code, c)
	}
	return p, nil
}

func (p Provide) String() string {
	parts := []string{p.Name}
	for _, c := range p.Code {
		parts = append(parts, c.String())
	}
	return strings.Join(parts, " ")
}

// SameContract compares the names of interfaces; case is ignored.
func SameContract(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// ParseProvides reads a page's provides, skipping entries that are not valid.
func ParseProvides(entries []string) []Provide {
	var out []Provide
	for _, e := range entries {
		if p, err := ParseProvide(e); err == nil {
			out = append(out, p)
		}
	}
	return out
}

// listOf reads a front matter key that holds a list of strings, or one
// string. A map with a name (and code) is read as "name code...", for
// provides written that way.
func listOf(v any) []string {
	var raw []string
	add := func(e any) {
		switch e := e.(type) {
		case string:
			raw = append(raw, e)
		case map[string]any:
			name, _ := e["name"].(string)
			parts := []string{name}
			for _, c := range listOf(e["code"]) {
				parts = append(parts, c)
			}
			raw = append(raw, strings.Join(parts, " "))
		}
	}
	if list, ok := v.([]any); ok {
		for _, e := range list {
			add(e)
		}
	} else {
		add(v)
	}
	return raw
}

func providesOf(v any) []string {
	var out []string
	for _, s := range listOf(v) {
		if p, err := ParseProvide(s); err == nil && len(out) < MaxContracts {
			out = append(out, p.String())
		}
	}
	return out
}

func consumesOf(v any) []string {
	var out []string
	for _, s := range listOf(v) {
		if f := strings.Fields(s); len(f) > 0 && contractNameRe.MatchString(f[0]) && len(out) < MaxContracts {
			out = append(out, f[0])
		}
	}
	return out
}

// CleanProvides checks provides as a person or an agent gives them.
func CleanProvides(entries []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			continue
		}
		p, err := ParseProvide(e)
		if err != nil {
			return nil, err
		}
		if key := strings.ToLower(p.String()); !seen[key] {
			seen[key] = true
			out = append(out, p.String())
		}
	}
	if len(out) > MaxContracts {
		return nil, fmt.Errorf("a page can provide at most %d interfaces", MaxContracts)
	}
	return out, nil
}

// CleanConsumes checks consumes as a person or an agent gives them.
func CleanConsumes(entries []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, e := range entries {
		f := strings.Fields(e)
		if len(f) == 0 {
			continue
		}
		if len(f) > 1 {
			return nil, fmt.Errorf("%q: an entry of consumes is one name, without spaces, for example event:invoice.created", strings.TrimSpace(e))
		}
		if !contractNameRe.MatchString(f[0]) {
			return nil, fmt.Errorf("%q is too long for the name of an interface", f[0])
		}
		if key := strings.ToLower(f[0]); !seen[key] {
			seen[key] = true
			out = append(out, f[0])
		}
	}
	if len(out) > MaxContracts {
		return nil, fmt.Errorf("a page can consume at most %d interfaces", MaxContracts)
	}
	return out, nil
}

// SetList writes a list into a Markdown file's front matter under key,
// leaving every other byte as it was. An empty list removes the key.
func SetList(src []byte, key string, values []string) []byte {
	line := ""
	if len(values) > 0 {
		var b bytes.Buffer
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		enc.Encode(map[string][]string{key: values})
		enc.Close()
		line = strings.TrimRight(b.String(), "\n")
	}
	return setFrontMatterKey(src, regexp.MustCompile(`^`+regexp.QuoteMeta(key)+`[ \t]*:`), line)
}

// SetCovers writes the covers list into a Markdown file's front matter.
func SetCovers(src []byte, covers []string) []byte { return SetList(src, "covers", covers) }
