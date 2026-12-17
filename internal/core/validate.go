package core

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"see-also/internal/markdown"
	"see-also/internal/store"
)

// Problem is something wrong in a document that a reader would trip over.
type Problem struct {
	Line    int    `json:"line,omitempty"`
	Kind    string `json:"kind"` // link, diagram, decision-tree
	Message string `json:"message"`
}

// ValidateResult lists the problems found, and what could not be checked.
type ValidateResult struct {
	Problems  []Problem `json:"problems"`
	Unchecked []string  `json:"unchecked,omitempty"`
	// Advice would make the document more useful without anything being wrong,
	// such as ratings missing from a decision tree's changes and bugs.
	Advice []string `json:"advice,omitempty"`
}

// Fence languages people write, and the renderer each one goes to.
var diagramLangs = map[string]string{
	"plantuml": "plantuml", "puml": "plantuml", "c4plantuml": "c4plantuml", "dbml": "dbml",
	"dot": "graphviz", "graphviz": "graphviz", "d2": "d2", "ditaa": "ditaa", "erd": "erd",
	"nomnoml": "nomnoml", "pikchr": "pikchr", "svgbob": "svgbob", "wavedrom": "wavedrom",
	"vega": "vega", "vega-lite": "vegalite", "vegalite": "vegalite", "structurizr": "structurizr",
}

// ValidateDocument checks a Markdown document (as it is saved at p, or as
// content if that is given) for links to files or headings that do not exist,
// and for diagrams that do not draw.
func (c *Core) ValidateDocument(ctx context.Context, ws *store.Workspace, p string, content *string) (*ValidateResult, error) {
	p, err := CleanPath(p)
	if err != nil {
		return nil, err
	}
	if !markdown.IsMarkdown(p) {
		return nil, invalid("%s is not a Markdown document", p)
	}
	repo, head, err := c.resolve(ws, "")
	if err != nil {
		return nil, err
	}
	var src []byte
	if content != nil {
		src = []byte(*content)
	} else if src, err = repo.ReadFile(head, p); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, p)
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return nil, err
	}
	files, dirs := map[string]bool{}, map[string]bool{}
	for _, e := range entries {
		files[e.Path] = true
		for d := path.Dir(e.Path); d != "." && d != "/"; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	outline := markdown.Parse(p, src)
	res := &ValidateResult{Problems: []Problem{}}

	headingsOf := func(target string) map[string]bool {
		ids := map[string]bool{}
		if target == p {
			for _, h := range outline.Headings {
				ids[h.ID] = true
			}
		} else if doc, err := c.Store.GetDoc(ctx, ws.ID, target); err == nil {
			for _, h := range doc.Headings {
				ids[h.ID] = true
			}
		}
		return ids
	}
	for _, l := range outline.Links {
		target, fragment, external := resolveLink(p, l.Href)
		switch {
		case external:
		case target == "" || target == p:
			if fragment != "" && !headingsOf(p)[fragment] {
				res.Problems = append(res.Problems, Problem{Kind: "link", Message: fmt.Sprintf("%q points at #%s, which is not a heading in this document", l.Href, fragment)})
			}
		case files[target]:
			if fragment != "" && markdown.IsMarkdown(target) && !headingsOf(target)[fragment] {
				res.Problems = append(res.Problems, Problem{Kind: "link", Message: fmt.Sprintf("%q points at #%s, which is not a heading in %s", l.Href, fragment, target)})
			}
		case dirs[target]:
		default:
			res.Problems = append(res.Problems, Problem{Kind: "link", Message: fmt.Sprintf("%q points at %s, which does not exist", l.Href, target)})
		}
	}

	for _, b := range outline.Blocks {
		if b.Lang == markdown.TreeLang {
			problems, advice := markdown.CheckTree(b.Text)
			for _, m := range problems {
				res.Problems = append(res.Problems, Problem{Line: b.Line, Kind: "decision-tree", Message: m})
			}
			for _, m := range advice {
				res.Advice = append(res.Advice, fmt.Sprintf("line %d: %s", b.Line, m))
			}
			continue
		}
		kind, ok := diagramLangs[b.Lang]
		if !ok {
			if b.Lang == "mermaid" {
				res.Unchecked = append(res.Unchecked, fmt.Sprintf("line %d: Mermaid diagrams are drawn in the browser and not checked here", b.Line))
			}
			continue
		}
		_, err := c.Render(ctx, kind, b.Text)
		var diagram *DiagramError
		switch {
		case err == nil:
		case errors.As(err, &diagram):
			res.Problems = append(res.Problems, Problem{Line: b.Line, Kind: "diagram", Message: fmt.Sprintf("the %s diagram does not draw: %s", b.Lang, diagram.Message)})
		case errors.Is(err, ErrNoRenderer):
			res.Unchecked = append(res.Unchecked, fmt.Sprintf("line %d: the %s diagram (this server has no diagram renderer)", b.Line, b.Lang))
		default:
			res.Unchecked = append(res.Unchecked, fmt.Sprintf("line %d: the %s diagram (%s)", b.Line, b.Lang, strings.TrimSpace(err.Error())))
		}
	}
	return res, nil
}
