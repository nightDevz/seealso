package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"see-also/internal/markdown"
)

// The exact formats of the special blocks a page or note may hold. They live
// in a tool, not only in the server's instructions, because agents always see
// tool descriptions but some cut long instructions short.

const artifactFormat = "Artifacts are prototypes people run in a sandbox in SeeAlso, like the ones Claude makes in chat. Three ways to write one:\n\n" +
	"- A file ending .html: a whole HTML page (write_document).\n" +
	"- A file ending .jsx or .tsx: one React component with a default export (write_document).\n" +
	"- Inside a page or a Scratchpad note, a fenced code block with the language artifact-html (a whole HTML page), artifact-react or artifact-jsx (a React component with a default export), or artifact-tsx (the same in TypeScript).\n\n" +
	"React artifacts may use Tailwind classes and import packages from npm (served by esm.sh), such as lucide-react and recharts, and @/components/ui/* (a stand-in for shadcn/ui: button, card, badge, input, tabs and others). " +
	"They cannot call APIs other than a few public CDNs (cdnjs, jsDelivr, unpkg, esm.sh), open pop-up windows, or show pictures from other websites; keep data inside the component. Nothing runs until a person clicks Run."

const pinFormat = "A ```figma-pin block is a pinned design: the version of a Figma design agreed for a piece of work. People add and change pins in the app; leave the blocks as they are.\n\n" +
	"```figma-pin\ntitle: Checkout – payment step\nversion: Checkout v3 – approved\nlink: https://www.figma.com/design/KEY/Checkout?version-id=5678&node-id=12-34\nframes:\n  - name: Payment form\n    image: designs/checkout-payment-step/payment-form.png\nout_of_scope: Saved cards (later)\nnotes: Error messages are final.\n```\n\n" +
	"Build what the frames' pictures show (read them with read_image; paths are relative to the document's folder) and nothing listed in out_of_scope, even if the design in Figma now shows it."

type formatsIn struct {
	Block string `json:"block,omitempty" jsonschema:"decision-tree, artifact or figma-pin; leave empty for all of them"`
}

func addFormatTool(server *mcp.Server) {
	addTreePrompts(server)
	formats := map[string]string{"decision-tree": markdown.TreeFormat, "artifact": artifactFormat, "figma-pin": pinFormat}
	mcp.AddTool(server, &mcp.Tool{Name: "block_formats", Description: "The exact formats of the special fenced blocks pages and Scratchpad notes may hold: decision trees (```decision-tree, with steps, options, consequences, and changes and bugs rated by difficulty and impact), " +
		"artifacts (```artifact-react, ```artifact-html: runnable prototypes) and pinned designs (```figma-pin). Call it before writing one of them.", Annotations: readOnly("Formats of special blocks")},
		func(_ context.Context, _ *mcp.CallToolRequest, in formatsIn) (*mcp.CallToolResult, struct {
			Format string `json:"format"`
		}, error) {
			var out struct {
				Format string `json:"format"`
			}
			block := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(in.Block)), "```")
			switch {
			case block == "":
				out.Format = markdown.TreeFormat + "\n\n" + artifactFormat + "\n\n" + pinFormat
			case strings.HasPrefix(block, "artifact"):
				out.Format = artifactFormat
			case formats[block] != "":
				out.Format = formats[block]
			default:
				return nil, out, fmt.Errorf("no block called %q; the blocks are decision-tree, artifact and figma-pin", in.Block)
			}
			return nil, out, nil
		})
}

// Prompts people can start from their agent (in Claude Code, as
// /mcp__seealso__decision_tree), which bring the guide along with the task.
func addTreePrompts(server *mcp.Server) {
	text := func(role mcp.Role, t string) *mcp.PromptMessage {
		return &mcp.PromptMessage{Role: role, Content: &mcp.TextContent{Text: t}}
	}
	server.AddPrompt(&mcp.Prompt{
		Name:        "decision_tree",
		Title:       "Write a decision tree",
		Description: "Research a question and write a SeeAlso decision tree for it: options, consequences, and changes and bugs rated by difficulty and impact.",
		Arguments: []*mcp.PromptArgument{
			{Name: "question", Title: "Question", Description: "The decision to map, e.g. how should we retry a failed card payment?", Required: true},
			{Name: "where", Title: "Where", Description: "A page path to write it in, or scratchpad (the default) for a new Scratchpad note"},
			{Name: "workspace", Title: "Workspace", Description: "The workspace address; the agent asks list_workspaces if left out"},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		args := req.Params.Arguments
		question := strings.TrimSpace(args["question"])
		if question == "" {
			return nil, fmt.Errorf("give the question the tree should answer")
		}
		where := strings.TrimSpace(args["where"])
		target := "a new Scratchpad note (create_scratch_note), so the team can shape it before it becomes a page"
		if where != "" && !strings.EqualFold(where, "scratchpad") {
			target = fmt.Sprintf("the page %s (read it first, then edit_document, or write_document if it does not exist yet)", where)
		}
		ws := "the workspace that fits (list_workspaces)"
		if w := strings.TrimSpace(args["workspace"]); w != "" {
			ws = "the workspace " + w
		}
		return &mcp.GetPromptResult{Description: "Write a decision tree", Messages: []*mcp.PromptMessage{text("user",
			fmt.Sprintf("Write a decision tree in SeeAlso for this question: %s\n\nUse %s, and put the tree in %s. "+
				"Before writing, read what the docs and the code already say about it: search, get_overview, docs_for_paths for code you expect to change, and the code itself when you can. "+
				"Then write the ```decision-tree block, check the warnings the write returns, fix them, and tell me what you were unsure of, such as code you could not find or ratings you guessed.\n\n%s",
				question, ws, target, markdown.TreeFormat))}}, nil
	})

	server.AddPrompt(&mcp.Prompt{
		Name:        "investigate_decision_path",
		Title:       "Investigate a decision path",
		Description: "Look into a path copied from a SeeAlso decision tree (its Copy path button): check its changes and bugs against the code and the docs.",
		Arguments: []*mcp.PromptArgument{
			{Name: "path", Title: "Decision path", Description: "The Markdown the Copy path button put on the clipboard", Required: true},
			{Name: "focus", Title: "Focus", Description: "What to look at most, e.g. what breaks, or how big the changes are"},
		},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		path := strings.TrimSpace(req.Params.Arguments["path"])
		if path == "" {
			return nil, fmt.Errorf("paste the decision path copied from the tree")
		}
		focus := ""
		if f := strings.TrimSpace(req.Params.Arguments["focus"]); f != "" {
			focus = "\n\nFocus on: " + f
		}
		return &mcp.GetPromptResult{Description: "Investigate a decision path", Messages: []*mcp.PromptMessage{text("user",
			"Investigate this path through a decision tree. Read the page or Scratchpad note it names for the whole tree. "+
				"For each change and bug on the path, check it against the code (docs_for_paths, search, the repository) and the docs: is it real, is its difficulty and impact rating right, is anything missing, is any of it already done? "+
				"Compare with the options not taken where that matters. Report what you found, and offer to update the tree, following the guide below."+focus+"\n\n"+path+"\n\n"+markdown.TreeGuide)}}, nil
	})
}
