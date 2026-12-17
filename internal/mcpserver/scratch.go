package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"see-also/internal/markdown"
	"see-also/internal/store"
)

// The Scratchpad: notes still being planned, kept outside git, that anyone
// who can open the workspace may write (internal/core/scratch.go). Agents
// may read them and, with a token of scope "write", start and change them.

type scratchNoteOut struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Folder    string   `json:"folder" jsonschema:"the folder it is in; empty for the top of the Scratchpad"`
	Content   string   `json:"content,omitempty"`
	CreatedBy string   `json:"created_by"`
	UpdatedBy string   `json:"updated_by"`
	UpdatedAt string   `json:"updated_at"`
	MovedTo   string   `json:"moved_to,omitempty" jsonschema:"the page it became; a moved note can no longer be changed"`
	Link      string   `json:"link" jsonschema:"where people open it in SeeAlso, relative to the server's address"`
	Warnings  []string `json:"warnings,omitempty" jsonschema:"mistakes or missing details in the saved text, such as a decision tree's options leading nowhere or changes without ratings: fix them with edit_scratch_note"`
}

func scratchOut(slug string, n *store.ScratchNote, content bool) scratchNoteOut {
	out := scratchNoteOut{ID: n.ID, Title: n.Title, Folder: n.Folder, CreatedBy: n.CreatedByName, UpdatedBy: n.UpdatedByName,
		UpdatedAt: n.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z"), Link: "/w/" + slug + "/scratch/" + n.ID}
	if content {
		out.Content = n.Content
	}
	if n.MovedTo != nil {
		out.MovedTo = *n.MovedTo
	}
	return out
}

type scratchIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	ID        string `json:"id" jsonschema:"the note's id, from list_scratch_notes"`
}

type createScratchIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	Title     string `json:"title" jsonschema:"what the note is called; it becomes its first heading"`
	Content   string `json:"content,omitempty" jsonschema:"the note's Markdown, after its heading; leave out for an empty note"`
	Folder    string `json:"folder,omitempty" jsonschema:"a folder to put it in, such as plans/q3; made if it does not exist. Empty for the top"`
}

type editScratchIn struct {
	Workspace string  `json:"workspace" jsonschema:"the workspace address"`
	ID        string  `json:"id" jsonschema:"the note's id"`
	Content   *string `json:"content,omitempty" jsonschema:"the note's whole new Markdown, heading included; or give edits instead"`
	Edits     []edit  `json:"edits,omitempty" jsonschema:"exact pieces of text to replace, each old_text occurring once"`
}

type folderScratchIn struct {
	Workspace string `json:"workspace" jsonschema:"the workspace address"`
	ID        string `json:"id" jsonschema:"the note's id"`
	Folder    string `json:"folder" jsonschema:"the folder to move it to, made if it does not exist; empty for the top"`
}

// scratchWriter finds a workspace whose Scratchpad the token may change.
func (s *session) scratchWriter(ctx context.Context, slug string) (*store.Workspace, error) {
	ws, _, err := s.workspace(ctx, slug)
	if err != nil {
		return nil, err
	}
	if s.token.Scope != "write" {
		return nil, fmt.Errorf("this token has the scope %q and may only read the Scratchpad: changing it needs a token with the scope \"write\" (Settings › Access tokens)", s.token.Scope)
	}
	return ws, nil
}

// notBeingEdited refuses to change a note people are writing in now: their
// shared document would put back what they see, undoing the change.
func (s *session) notBeingEdited(ws *store.Workspace, id string) error {
	if s.core.NoteEditors == nil {
		return nil
	}
	if names := s.core.NoteEditors(ws.ID, id); len(names) > 0 {
		return fmt.Errorf("%s %s writing in this note now, and their editor would undo a change made from here. Try again when they have finished, or tell the person you work for what to add",
			strings.Join(names, " and "), map[bool]string{true: "is", false: "are"}[len(names) == 1])
	}
	return nil
}

func addScratchTools(server *mcp.Server, s *session) {
	mcp.AddTool(server, &mcp.Tool{Name: "list_scratch_notes", Description: "List the Scratchpad of a workspace: notes still being planned, outside the official pages, that anyone in the workspace may write. Returns its folders and each note's id, title and folder, without their text; read_scratch_note reads one.", Annotations: readOnly("List Scratchpad notes")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in wsIn) (*mcp.CallToolResult, struct {
			Folders []string         `json:"folders"`
			Notes   []scratchNoteOut `json:"notes"`
		}, error) {
			var out struct {
				Folders []string         `json:"folders"`
				Notes   []scratchNoteOut `json:"notes"`
			}
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, out, err
			}
			notes, err := s.core.ScratchNotes(ctx, ws)
			if err != nil {
				return nil, out, plain(err)
			}
			if out.Folders, err = s.core.ScratchFolders(ctx, ws, notes); err != nil {
				return nil, out, plain(err)
			}
			out.Notes = make([]scratchNoteOut, 0, len(notes))
			for _, n := range notes {
				out.Notes = append(out.Notes, scratchOut(ws.Slug, n, false))
			}
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "read_scratch_note", Description: "Read a Scratchpad note: its Markdown text, title and folder.", Annotations: readOnly("Read a Scratchpad note")},
		func(ctx context.Context, _ *mcp.CallToolRequest, in scratchIn) (*mcp.CallToolResult, scratchNoteOut, error) {
			ws, _, err := s.workspace(ctx, in.Workspace)
			if err != nil {
				return nil, scratchNoteOut{}, err
			}
			n, err := s.core.ScratchNote(ctx, ws, in.ID)
			if err != nil {
				return nil, scratchNoteOut{}, plain(err)
			}
			return nil, scratchOut(ws.Slug, n, true), nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "create_scratch_note", Description: "Start a note in the Scratchpad, for a plan, a draft or a prototype that is not ready to be an official page. Everyone in the workspace sees it at once and can edit it; it is not reviewed. " +
		"A note is Markdown. It may hold a decision tree (```decision-tree) or a working prototype (```artifact-react, ```artifact-html): call block_formats for their exact formats first. The answer's warnings list mistakes found in the saved text.",
		Annotations: writes("Create a Scratchpad note", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in createScratchIn) (*mcp.CallToolResult, scratchNoteOut, error) {
			ws, err := s.scratchWriter(ctx, in.Workspace)
			if err != nil {
				return nil, scratchNoteOut{}, err
			}
			n, err := s.core.CreateScratchNote(ctx, ws, s.user, in.Folder, in.Title)
			if err != nil {
				return nil, scratchNoteOut{}, plain(err)
			}
			if body := strings.TrimSpace(in.Content); body != "" {
				if n, err = s.core.SaveScratchNote(ctx, ws, s.user, n.ID, n.Content+body+"\n"); err != nil {
					return nil, scratchNoteOut{}, plain(err)
				}
			}
			out := scratchOut(ws.Slug, n, false)
			out.Warnings = markdown.TreeWarnings("note.md", []byte(n.Content))
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "edit_scratch_note", Description: "Change a Scratchpad note: give its whole new text as content, or edits that replace exact pieces of it (each old_text must occur once). Read it first with read_scratch_note. " +
		"Refused while someone is writing in the note in the app, since their editor would undo the change. For decision trees and artifacts, see block_formats. The answer's warnings list mistakes found in the saved text.",
		Annotations: writes("Edit a Scratchpad note", true)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in editScratchIn) (*mcp.CallToolResult, scratchNoteOut, error) {
			ws, err := s.scratchWriter(ctx, in.Workspace)
			if err != nil {
				return nil, scratchNoteOut{}, err
			}
			if (in.Content == nil) == (len(in.Edits) == 0) {
				return nil, scratchNoteOut{}, errors.New("give either content (the whole new text) or edits, not both")
			}
			n, err := s.core.ScratchNote(ctx, ws, in.ID)
			if err != nil {
				return nil, scratchNoteOut{}, plain(err)
			}
			if err := s.notBeingEdited(ws, n.ID); err != nil {
				return nil, scratchNoteOut{}, err
			}
			content := n.Content
			if in.Content != nil {
				content = *in.Content
			}
			for i, e := range in.Edits {
				switch c := strings.Count(content, e.OldText); {
				case e.OldText == "":
					return nil, scratchNoteOut{}, fmt.Errorf("edit %d: old_text is empty", i+1)
				case c == 0:
					return nil, scratchNoteOut{}, fmt.Errorf("edit %d: old_text was not found in the note. Nothing was changed; read it again and copy the text exactly", i+1)
				case c > 1:
					return nil, scratchNoteOut{}, fmt.Errorf("edit %d: old_text occurs %d times in the note. Nothing was changed; include more surrounding text so it is unique", i+1, c)
				}
				content = strings.Replace(content, e.OldText, e.NewText, 1)
			}
			if n, err = s.core.SaveScratchNote(ctx, ws, s.user, n.ID, content); err != nil {
				return nil, scratchNoteOut{}, plain(err)
			}
			out := scratchOut(ws.Slug, n, false)
			out.Warnings = markdown.TreeWarnings("note.md", []byte(n.Content))
			return nil, out, nil
		})

	mcp.AddTool(server, &mcp.Tool{Name: "move_scratch_note_to_folder", Description: "Put a Scratchpad note in another Scratchpad folder (made if it does not exist), or at the top with an empty folder. This does not make it a page.", Annotations: writes("Move a Scratchpad note to a folder", false)},
		func(ctx context.Context, _ *mcp.CallToolRequest, in folderScratchIn) (*mcp.CallToolResult, scratchNoteOut, error) {
			ws, err := s.scratchWriter(ctx, in.Workspace)
			if err != nil {
				return nil, scratchNoteOut{}, err
			}
			n, err := s.core.MoveScratchNoteToFolder(ctx, ws, s.user, in.ID, in.Folder)
			if err != nil {
				return nil, scratchNoteOut{}, plain(err)
			}
			return nil, scratchOut(ws.Slug, n, false), nil
		})
}
