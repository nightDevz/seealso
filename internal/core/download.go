package core

import (
	"context"
	"fmt"
	"path"
	"strings"
	"unicode"

	"see-also/internal/store"
)

// Downloads: a folder of the pages (or all of them) as a zip, and Scratchpad
// notes as Markdown files. The server writes the zip; this decides what goes in.

// FolderFiles lists the files at ref inside folder, or every file for "", with the commit they are from.
func (c *Core) FolderFiles(ctx context.Context, ws *store.Workspace, ref, folder string) (string, []TreeEntry, error) {
	if folder = strings.Trim(strings.TrimSpace(folder), "/"); folder != "" {
		var err error
		if folder, err = CleanPath(folder); err != nil {
			return "", nil, err
		}
	}
	tree, err := c.Tree(ctx, ws, ref)
	if err != nil {
		return "", nil, err
	}
	var files []TreeEntry
	for _, e := range tree.Entries {
		if folder == "" || strings.HasPrefix(e.Path, folder+"/") {
			files = append(files, e)
		}
	}
	if len(files) == 0 && folder != "" {
		return "", nil, fmt.Errorf("%w: folder %s", ErrNotFound, folder)
	}
	return tree.Commit, files, nil
}

// NoteFile is a Scratchpad note as a file: Name is its path inside the download.
type NoteFile struct {
	Name    string
	Content string
}

// FileName makes a title usable as a file name on any system.
func FileName(title, fallback string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, title)
	name = strings.Trim(strings.Join(strings.Fields(name), " "), " .")
	if len(name) > 100 {
		name = strings.TrimSpace(name[:100])
	}
	if name == "" {
		return fallback
	}
	return name
}

// ScratchFiles gives the notes still in the Scratchpad inside folder ("" for
// all of it), as Markdown files laid out in their folders below it. Notes
// already moved to the pages are left out: the pages have them.
func (c *Core) ScratchFiles(ctx context.Context, ws *store.Workspace, folder string) ([]NoteFile, error) {
	folder, err := cleanScratchFolder(folder, true)
	if err != nil {
		return nil, err
	}
	notes, err := c.Store.ScratchNotesWithContent(ctx, ws.ID)
	if err != nil {
		return nil, err
	}
	if folder != "" {
		folders, err := c.ScratchFolders(ctx, ws, notes)
		if err != nil {
			return nil, err
		}
		found := false
		for _, f := range folders {
			found = found || f == folder
		}
		if !found {
			return nil, fmt.Errorf("%w: Scratchpad folder %s", ErrNotFound, folder)
		}
	}
	used := map[string]bool{}
	var out []NoteFile
	for _, n := range notes {
		if n.MovedAt != nil || (folder != "" && n.Folder != folder && !strings.HasPrefix(n.Folder, folder+"/")) {
			continue
		}
		// Folder names may be anything a person typed: each becomes a safe name (no "..").
		var parts []string
		if rest := strings.TrimPrefix(strings.TrimPrefix(n.Folder, folder), "/"); rest != "" {
			for _, part := range strings.Split(rest, "/") {
				parts = append(parts, FileName(part, "Folder"))
			}
		}
		dir := strings.Join(parts, "/")
		base := FileName(n.Title, "Untitled note")
		name := path.Join(dir, base+".md")
		for i := 2; used[strings.ToLower(name)]; i++ {
			name = path.Join(dir, fmt.Sprintf("%s (%d).md", base, i))
		}
		used[strings.ToLower(name)] = true
		out = append(out, NoteFile{Name: name, Content: n.Content})
	}
	return out, nil
}
