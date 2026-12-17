package markdown

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// TreeLang is the language of a decision tree's fenced block. The app draws
// it (web/src/markdown/decisiontree.ts reads it the same way); this side only
// checks it, so that agents learn about mistakes when they write one.
const TreeLang = "decision-tree"

// TreeFormat describes a decision tree's block, for agents.
const TreeFormat = "```decision-tree blocks are interactive documentation people click through, in a page or a Scratchpad note. The block is YAML:\n\n" +
	"```decision-tree\n" +
	"title: How should we retry a failed card payment?   # optional\n" +
	"start: when                                         # optional; otherwise the first step\n" +
	"steps:\n" +
	"  when:                                  # a step id, used by options' to\n" +
	"    title: When a card payment fails, what do we do first?\n" +
	"    text: Optional Markdown, links allowed.\n" +
	"    options:                             # a step with options is a decision; without, an outcome\n" +
	"      - label: Retry automatically\n" +
	"        to: auto\n" +
	"        note: Optional line under the label\n" +
	"      - label: Ask the guest to try again\n" +
	"        to: ask\n" +
	"  auto:\n" +
	"    title: Retry up to 3 times\n" +
	"    consequences:\n" +
	"      - Catches longer bank outages\n" +
	"    changes:\n" +
	"      - code: payments:src/charge/retry.ts   # code (repository:path), or page: ../x.md, or title: plain text\n" +
	"        difficulty: medium                   # how hard: high, medium or low\n" +
	"        impact: high                         # how much code it touches: high, medium or low\n" +
	"      - title: A queue job for retries that outlive the request\n" +
	"        link: https://tracker.example.com/PAY-7   # optional URL or ticket number\n" +
	"        difficulty: high\n" +
	"        impact: medium\n" +
	"    bugs:\n" +
	"      - title: Guest pays again while retries continue\n" +
	"        link: PAY-114\n" +
	"        severity: high                       # low, medium, high or critical\n" +
	"        status: open                         # open, in progress, fixed\n" +
	"        difficulty: high                     # impact may be left out: severity stands in for it\n" +
	"  ask:\n" +
	"    title: Show an error and let the guest retry\n" +
	"```\n\n" +
	"Rate every change and bug with difficulty and impact (high, medium or low): readers see, for the path they choose, how many things need fixing by difficulty and by impact. " +
	"A bare string entry (\"- payments:src/x.ts\") works but cannot carry ratings; write it out as code:, page: or title: with the ratings. " +
	"Every option's to must name a step. Several options may lead to the same step. People may paste a \"Decision path\" copied from a tree: it names the page or note the tree is in; read that for the whole tree. " +
	"validate_document reports mistakes in trees, and the write tools return them as warnings.\n\n" + TreeGuide

// TreeGuide is how to write a decision tree people can decide with, for agents.
const TreeGuide = `How to write an effective decision tree

1. Start from one open question that someone has to decide, and make it the title ("How should we retry a failed card payment?"). Read the pages about the topic first (search, docs_for_paths) so the tree rests on what the team already knows.
2. Give each decision 2 to 4 options that exclude each other, labelled as actions in a few words ("Retry automatically", not "Option A"). Put the trade-off in one line in note. Include the options you would reject, so readers see why.
3. Go 2 to 4 levels deep: stop at an outcome concrete enough to build. Past about 15 steps, split it into separate trees and link them from text.
4. When two paths lead to the same next question, point both options at one step instead of copying it.
5. Consequences are observable effects for guests, staff, operations or cost, one to three per step, not opinions.
6. Changes are the work a path needs, each one piece of work. Point at real code as code: repository:path: find the paths with docs_for_paths, search or the repository itself, and never invent one. If you do not know where the code is, write a title: entry and say so. Point at pages with page: and a path relative to the document.
7. Bugs are specific ways the path can go wrong ("the guest pays again while retries continue"), with severity, and link: to an existing ticket when there is one. Never make up ticket numbers.
8. Rate every change and bug, consistently within the tree:
   - difficulty: low = under a day in one place; medium = a few days, or one area with some unknowns; high = a week or more, several teams, or large unknowns.
   - impact (how much code it touches): low = isolated, one file or screen; medium = one module or service; high = shared or core code, data or several services.
   A bug may leave impact out: its severity stands in. Readers see, for the path they choose, how many things need fixing by difficulty and impact, so ratings are what make paths comparable.
9. Put each change or bug on the step where it first becomes necessary; work shared by several paths goes on the step they share.
10. Use text for context and evidence: a sentence on why the question matters, and links to the pages, tickets or measurements behind it.
11. Keep step ids short (when, retry-3x). After saving, read the warnings the write returns, or call validate_document, and fix them until there are none.

When someone pastes a "Decision path" copied from a tree: read the tree it names, check each change and bug on the path against the code and the docs, say what is missing, wrongly rated or already done, and update the tree if they agree.`

// TreeLevel reads high, medium or low from the words people use for them; "" for anything else.
func TreeLevel(v any) string {
	s := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
	switch s {
	case "high", "h", "hard", "large", "big", "major", "critical", "blocker", "3":
		return "high"
	case "medium", "med", "m", "moderate", "normal", "2":
		return "medium"
	case "low", "l", "easy", "small", "minor", "trivial", "1":
		return "low"
	}
	return ""
}

func treeStr(v any) string {
	switch v := v.(type) {
	case string:
		return strings.TrimSpace(v)
	case int, int64, float64, bool:
		return fmt.Sprint(v)
	}
	return ""
}

func treeList(v any) []any {
	switch v := v.(type) {
	case nil:
		return nil
	case []any:
		return v
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
	}
	return []any{v}
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v
		}
	}
	return nil
}

// CheckTree checks a decision tree's block. Problems are mistakes readers
// would see (the tree, or a part of it, does not work); advice is what would
// make it more useful, such as changes and bugs without ratings.
func CheckTree(text string) (problems, advice []string) {
	var data map[string]any
	if err := yaml.Unmarshal([]byte(text), &data); err != nil {
		return []string{"the decision tree's YAML cannot be read: " + strings.TrimPrefix(err.Error(), "yaml: ")}, nil
	}
	type step struct {
		id, title string
		options   []map[string]any
		entries   []map[string]any // changes and bugs written out
		bare      int              // changes and bugs written as bare strings
		bugs      int
	}
	var steps []step
	ids := map[string]bool{}
	add := func(id string, v any) {
		m, _ := v.(map[string]any)
		if m == nil {
			m = map[string]any{"title": v}
		}
		st := step{id: id, title: treeStr(firstOf(m, "title", "question", "outcome", "decision"))}
		if st.title == "" {
			st.title = id
		}
		for _, o := range treeList(firstOf(m, "options", "choices")) {
			if om, ok := o.(map[string]any); ok {
				st.options = append(st.options, om)
			} else {
				problems = append(problems, fmt.Sprintf("an option in step %q is not written as label: and to:", id))
			}
		}
		for i, key := range [][]string{{"changes", "change"}, {"bugs", "bug", "risks"}} {
			for _, e := range treeList(firstOf(m, key...)) {
				if i == 1 {
					st.bugs++
				}
				if em, ok := e.(map[string]any); ok {
					if i == 1 {
						em = withKind(em, "bug")
					}
					st.entries = append(st.entries, em)
				} else if treeStr(e) != "" {
					st.bare++
				}
			}
		}
		if ids[id] {
			problems = append(problems, fmt.Sprintf("two steps are called %q", id))
		}
		ids[id] = true
		steps = append(steps, st)
	}
	switch raw := firstOf(data, "steps", "nodes").(type) {
	case map[string]any:
		// yaml.v3 decodes a mapping into a Go map: read the order from the text.
		var doc struct {
			Steps yaml.Node `yaml:"steps"`
			Nodes yaml.Node `yaml:"nodes"`
		}
		_ = yaml.Unmarshal([]byte(text), &doc)
		node := doc.Steps
		if node.Kind == 0 {
			node = doc.Nodes
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			add(node.Content[i].Value, raw[node.Content[i].Value])
		}
	case []any:
		for i, v := range raw {
			id := fmt.Sprintf("step-%d", i+1)
			if m, ok := v.(map[string]any); ok && treeStr(m["id"]) != "" {
				id = treeStr(m["id"])
			}
			add(id, v)
		}
	}
	if len(steps) == 0 {
		return []string{"a decision tree needs steps:, each with a title and options"}, nil
	}

	if start := treeStr(data["start"]); start != "" && !ids[start] {
		problems = append(problems, fmt.Sprintf("start names a step %q that does not exist", start))
	}
	next := map[string][]string{}
	rated, unrated, bare := 0, 0, 0
	for _, st := range steps {
		for _, o := range st.options {
			label, to := treeStr(firstOf(o, "label", "choice", "title")), treeStr(firstOf(o, "to", "next", "goto"))
			switch {
			case label == "" || to == "":
				problems = append(problems, fmt.Sprintf("an option in step %q needs both a label and a to", st.id))
			case !ids[to]:
				problems = append(problems, fmt.Sprintf("the option %q in step %q leads to a step %q that does not exist", label, st.id, to))
			default:
				next[st.id] = append(next[st.id], to)
			}
		}
		for _, e := range st.entries {
			name := treeStr(firstOf(e, "title", "text", "name", "code", "page", "link", "url"))
			for _, key := range []string{"difficulty", "effort", "impact"} {
				if v, ok := e[key]; ok && TreeLevel(v) == "" {
					problems = append(problems, fmt.Sprintf("%q in step %q has %s %q; use high, medium or low", name, st.id, key, treeStr(v)))
				}
			}
			hasDifficulty := TreeLevel(firstOf(e, "difficulty", "effort")) != ""
			hasImpact := TreeLevel(e["impact"]) != "" || (e["kind"] == "bug" && TreeLevel(e["severity"]) != "")
			if hasDifficulty && hasImpact {
				rated++
			} else {
				unrated++
			}
		}
		bare += st.bare
	}

	start := treeStr(data["start"])
	if !ids[start] {
		start = steps[0].id
	}
	reached := map[string]bool{start: true}
	for queue := []string{start}; len(queue) > 0; queue = queue[1:] {
		for _, to := range next[queue[0]] {
			if !reached[to] {
				reached[to] = true
				queue = append(queue, to)
			}
		}
	}
	for _, st := range steps {
		if !reached[st.id] {
			advice = append(advice, fmt.Sprintf("no option leads to the step %q", st.id))
		}
	}
	if total := rated + unrated + bare; total > 0 && rated < total {
		advice = append(advice, fmt.Sprintf("%d of %d changes and bugs have no difficulty and impact rating (high, medium or low)%s; readers count what a path needs fixing by them",
			unrated+bare, total, map[bool]string{true: ", and bare strings cannot carry one: write them as code:, page: or title: entries", false: ""}[bare > 0]))
	}
	return problems, advice
}

func withKind(m map[string]any, kind string) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	out["kind"] = kind
	return out
}

// TreeWarnings checks every decision tree in a Markdown document, for the
// answer to a write: one line per mistake or piece of advice, with its line.
func TreeWarnings(path string, src []byte) []string {
	var out []string
	for _, b := range Parse(path, src).Blocks {
		if b.Lang != TreeLang {
			continue
		}
		problems, advice := CheckTree(b.Text)
		for _, p := range problems {
			out = append(out, fmt.Sprintf("line %d: %s", b.Line, p))
		}
		for _, a := range advice {
			out = append(out, fmt.Sprintf("line %d: %s", b.Line, a))
		}
	}
	return out
}
