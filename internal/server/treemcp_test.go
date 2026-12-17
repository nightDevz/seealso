package server_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Agents learn the decision-tree format, ratings included, from a tool, and
// are told about mistakes in the trees they write.
func TestDecisionTreesOverMCP(t *testing.T) {
	a, ana := withWorkspace(t)
	writer := agent(t, a, ana.token("write"))

	out, errText := writer("block_formats", obj{"block": "decision-tree"})
	format, _ := out["format"].(string)
	if errText != "" || !strings.Contains(format, "difficulty: medium") || !strings.Contains(format, "impact: high") {
		t.Fatalf("format = %q %s", format, errText)
	}
	if out, _ = writer("block_formats", obj{}); !strings.Contains(out["format"].(string), "artifact-react") || !strings.Contains(out["format"].(string), "figma-pin") {
		t.Errorf("all formats = %v", out)
	}
	if _, errText = writer("block_formats", obj{"block": "pie-chart"}); errText == "" {
		t.Errorf("an unknown block was described")
	}

	tree := "```decision-tree\nsteps:\n  a:\n    title: A\n    options: [{ label: Go, to: b }, { label: Lost, to: nowhere }]\n    changes:\n      - api:x.go\n  b:\n    title: B\n```"
	out, errText = writer("create_scratch_note", obj{"workspace": "docs", "title": "Tree", "content": tree})
	warnings := strings.Join(toStrings(out["warnings"]), "\n")
	if errText != "" || !strings.Contains(warnings, `leads to a step "nowhere"`) || !strings.Contains(warnings, "no difficulty and impact rating") {
		t.Fatalf("create warnings = %q %s", warnings, errText)
	}
	id := out["id"].(string)
	fixed := strings.Replace(strings.Replace(tree, ", { label: Lost, to: nowhere }", "", 1), "      - api:x.go", "      - code: api:x.go\n        difficulty: low\n        impact: low", 1)
	if out, errText = writer("edit_scratch_note", obj{"workspace": "docs", "id": id, "content": "# Tree\n\n" + fixed}); errText != "" || out["warnings"] != nil {
		t.Errorf("after the fix: %v %s", out["warnings"], errText)
	}

	out, errText = writer("write_document", obj{"workspace": "docs", "path": "decisions/a.md", "content": "# A\n\n" + tree + "\n", "summary": "A decision."})
	if errText != "" || len(toStrings(out["warnings"])) != 2 {
		t.Errorf("write warnings = %v %s", out["warnings"], errText)
	}
	out, _ = writer("validate_document", obj{"workspace": "docs", "path": "decisions/a.md"})
	problems, _ := out["problems"].([]any)
	if len(problems) != 1 || problems[0].(obj)["kind"] != "decision-tree" || len(toStrings(out["advice"])) != 1 {
		t.Errorf("validate = %v", out)
	}
}

// The prompts bring the guide with the task, and say where the tree goes.
func TestDecisionTreePrompts(t *testing.T) {
	a, ana := withWorkspace(t)
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: a.url + "/mcp", HTTPClient: &http.Client{Transport: bearer{ana.token("write")}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	list, err := session.ListPrompts(ctx, nil)
	if err != nil || len(list.Prompts) != 2 {
		t.Fatalf("prompts = %v %v", list, err)
	}
	text := func(name string, args map[string]string) (string, error) {
		res, err := session.GetPrompt(ctx, &mcp.GetPromptParams{Name: name, Arguments: args})
		if err != nil {
			return "", err
		}
		return res.Messages[0].Content.(*mcp.TextContent).Text, nil
	}
	got, err := text("decision_tree", map[string]string{"question": "Redis or Postgres for sessions?", "where": "decisions/sessions.md", "workspace": "docs"})
	for _, want := range []string{"Redis or Postgres for sessions?", "the workspace docs", "the page decisions/sessions.md", "How to write an effective decision tree", "difficulty: medium"} {
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("decision_tree lacks %q: %v", want, err)
		}
	}
	if got, _ = text("decision_tree", map[string]string{"question": "X?"}); !strings.Contains(got, "a new Scratchpad note") {
		t.Errorf("default place: %q", got[:200])
	}
	if _, err = text("decision_tree", map[string]string{}); err == nil {
		t.Errorf("a tree with no question")
	}
	got, err = text("investigate_decision_path", map[string]string{"path": "# Decision path: Sessions\n\n1. A → chose **B**", "focus": "what breaks"})
	if err != nil || !strings.Contains(got, "# Decision path: Sessions") || !strings.Contains(got, "Focus on: what breaks") || !strings.Contains(got, "How to write an effective decision tree") {
		t.Errorf("investigate = %q %v", got, err)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range func() []any { l, _ := v.([]any); return l }() {
		out = append(out, x.(string))
	}
	return out
}
