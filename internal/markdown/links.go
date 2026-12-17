package markdown

import (
	"html"
	"regexp"
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// What a byte of the document belongs to, as far as links are concerned.
const (
	inCode = 1 << iota // code blocks and code spans: never a link
	inHTML             // raw HTML: links are attributes, not Markdown
)

// A reference definition: "[label]: destination".
var definitionRe = regexp.MustCompile(`(?m)^ {0,3}\[(?:[^\]\\\n]|\\.)+\]:[ \t]*\n?[ \t]*(<[^<>\n]*>|[^\s<]\S*)`)

// A link or an image in raw HTML.
var attributeRe = regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*(?:"([^"]*)"|'([^']*)')`)

type edit struct {
	start, stop int
	text        string
}

// RewriteLinks returns src with the destinations of its links and images
// changed where rewrite says so, and every other byte as it was.
//
// rewrite is given a destination as the document means it (backslash escapes
// and entities resolved) and returns the new one, percent-encoded so that it
// has no spaces, brackets or parentheses left, and whether to change it.
//
// Only what the Markdown parser itself sees as a link is touched: the text
// "](x)" in a code sample stays, even if x is also linked for real.
func RewriteLinks(src []byte, rewrite func(dest string) (string, bool)) []byte {
	_, body := SplitFrontMatter(src)
	doc := parser.Parse(text.NewReader(body))

	known := map[string]bool{} // destinations as written, of real links
	where := make([]byte, len(body))
	mark := func(start, stop int, what byte) {
		for i := max(start, 0); i < stop && i < len(where); i++ {
			where[i] |= what
		}
	}
	markLines := func(n ast.Node, what byte) {
		lines := n.Lines()
		for i := 0; i < lines.Len(); i++ {
			mark(lines.At(i).Start, lines.At(i).Stop, what)
		}
	}
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			known[string(node.Destination)] = true
		case *ast.Image:
			known[string(node.Destination)] = true
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			markLines(n, inCode)
		case *ast.CodeSpan:
			for c := node.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					mark(t.Segment.Start, t.Segment.Stop, inCode)
				}
			}
		case *ast.HTMLBlock:
			markLines(n, inHTML)
			if node.HasClosure() {
				mark(node.ClosureLine.Start, node.ClosureLine.Stop, inHTML)
			}
		case *ast.RawHTML:
			for i := 0; i < node.Segments.Len(); i++ {
				mark(node.Segments.At(i).Start, node.Segments.At(i).Stop, inHTML)
			}
		}
		return ast.WalkContinue, nil
	})

	var edits []edit
	consider := func(start, stop int) {
		raw := string(body[start:stop])
		if !known[raw] {
			return
		}
		if next, ok := rewrite(html.UnescapeString(unescapePunctuation(raw))); ok {
			edits = append(edits, edit{start, stop, next})
		}
	}

	// [text](destination) and ![alt](destination)
	for i := 0; i+2 < len(body); i++ {
		if body[i] != ']' || body[i+1] != '(' || where[i] != 0 || escaped(body, i) {
			continue
		}
		if start, stop := destinationAt(body, i+2); start >= 0 {
			consider(start, stop)
		}
	}
	// [label]: destination
	for _, m := range definitionRe.FindAllSubmatchIndex(body, -1) {
		start, stop := m[2], m[3]
		if where[m[0]] != 0 {
			continue
		}
		if body[start] == '<' {
			start, stop = start+1, stop-1
		}
		consider(start, stop)
	}
	// <img src="destination"> and <a href="destination">
	for _, m := range attributeRe.FindAllSubmatchIndex(body, -1) {
		start, stop := m[2], m[3]
		if start < 0 {
			start, stop = m[4], m[5]
		}
		if where[m[0]]&inHTML == 0 || where[m[0]]&inCode != 0 {
			continue
		}
		if next, ok := rewrite(html.UnescapeString(string(body[start:stop]))); ok {
			edits = append(edits, edit{start, stop, html.EscapeString(next)})
		}
	}
	if len(edits) == 0 {
		return src
	}

	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	out := make([]byte, 0, len(src)+64)
	out = append(out, src[:len(src)-len(body)]...)
	last := 0
	for _, e := range edits {
		if e.start < last {
			continue // the same destination found twice
		}
		out = append(out, body[last:e.start]...)
		out = append(out, e.text...)
		last = e.stop
	}
	return append(out, body[last:]...)
}

// escaped reports whether the byte at i has a backslash in front of it that
// is not itself escaped.
func escaped(b []byte, i int) bool {
	n := 0
	for i--; i >= 0 && b[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// destinationAt finds the link destination that starts at or after i, right
// behind "](". It returns -1 if there is none.
func destinationAt(b []byte, i int) (start, stop int) {
	newlines := 0
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		if b[i] == '\n' {
			newlines++
		}
		i++
	}
	if i >= len(b) || newlines > 1 {
		return -1, -1
	}
	if b[i] == '<' {
		for k := i + 1; k < len(b); k++ {
			switch b[k] {
			case '\\':
				k++
			case '\n', '<':
				return -1, -1
			case '>':
				return i + 1, k
			}
		}
		return -1, -1
	}
	depth, k := 0, i
scan:
	for k < len(b) {
		switch c := b[k]; {
		case c == '\\' && k+1 < len(b) && isPunctuation(b[k+1]):
			k++
		case c == '(':
			depth++
		case c == ')':
			if depth == 0 {
				break scan
			}
			depth--
		case c <= ' ' || c == 0x7f:
			break scan
		}
		k++
	}
	if k == i {
		return -1, -1
	}
	return i, k
}

func isPunctuation(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// unescapePunctuation removes the backslashes Markdown allows in front of punctuation.
func unescapePunctuation(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) && isPunctuation(s[i+1]) {
			i++
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
