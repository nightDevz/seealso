// Package markdown extracts what navigation, search and agents need from a
// Markdown file: its title, headings, links and plain text.
package markdown

import (
	"bytes"
	"path"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"
)

type Heading struct {
	Level int
	Text  string
	ID    string
}

type Link struct {
	Href string
	Text string
}

// CodeBlock is a fenced code block: a diagram, if its language is one.
type CodeBlock struct {
	Lang string
	Text string
	Line int // where the block starts in the file, counting from 1
}

type Outline struct {
	Blocks    []CodeBlock
	GoogleDoc string // the Google file id, for a page that is a copy of a Google Doc
	Title     string
	Summary   string      // the front matter's summary, on one line
	Covers    []string    // the code the document describes; see covers.go
	Provides  []string    // the interfaces its service provides, each "name [code...]"
	Consumes  []string    // the interfaces it depends on
	Designs   []DesignRef // the Figma designs it pins; see designpin.go
	BodyHash  string      // identifies the text without its front matter; see BodyHash
	NavOrder  *int
	Headings  []Heading
	Links     []Link
	Text      string
}

var alertMarker = regexp.MustCompile(`\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*`)

var parser = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser()

var frontMatterRe = regexp.MustCompile(`(?s)\A---[ \t]*\r?\n(.*?)\r?\n(?:---|\.\.\.)[ \t]*(?:\r?\n|\z)`)

// SplitFrontMatter separates a leading YAML block from the body.
func SplitFrontMatter(src []byte) (meta map[string]any, body []byte) {
	m := frontMatterRe.FindSubmatchIndex(src)
	if m == nil {
		return nil, src
	}
	if err := yaml.Unmarshal(src[m[2]:m[3]], &meta); err != nil {
		return nil, src
	}
	return meta, src[m[1]:]
}

// Parse builds the outline of a Markdown file. filePath is used for the
// fallback title.
func Parse(filePath string, src []byte) Outline {
	meta, body := SplitFrontMatter(src)
	offset := bytes.Count(src[:len(src)-len(body)], []byte("\n")) // lines of front matter
	out := Outline{}
	if t, ok := meta["title"].(string); ok {
		out.Title = strings.TrimSpace(t)
	}
	if n, ok := meta["order"].(int); ok {
		out.NavOrder = &n
	}
	if id, ok := meta["google_doc"].(string); ok {
		out.GoogleDoc = strings.TrimSpace(id)
	}
	if sum, ok := meta["summary"].(string); ok {
		out.Summary = CleanSummary(sum)
	}
	out.Covers = coversOf(meta["covers"])
	out.Provides = providesOf(meta["provides"])
	out.Consumes = consumesOf(meta["consumes"])
	out.Designs = PinsOf(src)
	out.BodyHash = BodyHash(src)

	doc := parser.Parse(text.NewReader(body))
	slugs := newSlugger()
	var plain strings.Builder
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			if n.Type() == ast.TypeBlock {
				plain.WriteByte('\n')
			}
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Heading:
			t := inlineText(node, body)
			out.Headings = append(out.Headings, Heading{Level: node.Level, Text: t, ID: slugs.slug(t)})
		case *ast.Link:
			out.Links = append(out.Links, Link{Href: string(node.Destination), Text: inlineText(node, body)})
		case *ast.Image:
			out.Links = append(out.Links, Link{Href: string(node.Destination), Text: inlineText(node, body)})
		case *ast.AutoLink:
			out.Links = append(out.Links, Link{Href: string(node.URL(body)), Text: string(node.Label(body))})
		case *east.TableCell:
			// Cells read as separate things, not one run of words, in search snippets.
			if node.PreviousSibling() != nil {
				plain.WriteString(" · ")
			}
		case *ast.Text:
			plain.Write(node.Segment.Value(body))
			if node.SoftLineBreak() || node.HardLineBreak() {
				plain.WriteByte(' ')
			}
		case *ast.String:
			plain.Write(node.Value)
		case *ast.CodeSpan:
			plain.WriteByte(' ')
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			if fenced, ok := n.(*ast.FencedCodeBlock); ok {
				var text strings.Builder
				lines := fenced.Lines()
				for i := 0; i < lines.Len(); i++ {
					seg := lines.At(i)
					text.Write(seg.Value(body))
				}
				start := 0
				if lines.Len() > 0 {
					start = lines.At(0).Start
				}
				line := offset + bytes.Count(body[:start], []byte("\n")) // the fence is the line before the first line of code
				out.Blocks = append(out.Blocks, CodeBlock{Lang: strings.ToLower(string(fenced.Language(body))), Text: text.String(), Line: line})
			}
			lines := n.Lines()
			for i := 0; i < lines.Len(); i++ {
				seg := lines.At(i)
				plain.Write(seg.Value(body))
			}
		}
		return ast.WalkContinue, nil
	})
	// GitHub alerts (> [!NOTE]) are shown as labels, not as the marker.
	out.Text = strings.TrimSpace(alertMarker.ReplaceAllString(plain.String(), ""))

	if out.Title == "" {
		for _, h := range out.Headings {
			if h.Level == 1 {
				out.Title = h.Text
				break
			}
		}
	}
	if out.Title == "" {
		out.Title = TitleFromPath(filePath)
	}
	return out
}

// TitleFromPath turns "guides/getting-started.md" into "Getting started".
func TitleFromPath(filePath string) string {
	base := path.Base(filePath)
	name := strings.TrimSuffix(base, path.Ext(base))
	if strings.EqualFold(name, "README") || strings.EqualFold(name, "index") {
		if dir := path.Dir(filePath); dir != "." && dir != "/" {
			name = path.Base(dir)
		}
	}
	name = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(name))
	if name == "" {
		return base
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func inlineText(n ast.Node, src []byte) string {
	var b bytes.Buffer
	ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := c.(type) {
		case *ast.Text:
			b.Write(node.Segment.Value(src))
			if node.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(node.Value)
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// slugger makes heading ids the way GitHub does, so links written for GitHub
// keep working: lower case, punctuation dropped, spaces to hyphens, and a
// numeric suffix for repeats. The web app uses the same rules.
type slugger struct{ seen map[string]int }

func newSlugger() *slugger { return &slugger{seen: map[string]int{}} }

func (s *slugger) slug(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(heading)) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r > 127:
			b.WriteRune(r)
		}
	}
	base := b.String()
	n := s.seen[base]
	s.seen[base] = n + 1
	if n == 0 {
		return base
	}
	return base + "-" + itoa(n)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// IsMarkdown reports whether a path is a Markdown file.
func IsMarkdown(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".mdx":
		return true
	}
	return false
}
