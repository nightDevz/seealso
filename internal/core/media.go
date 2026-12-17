package core

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"see-also/internal/media"
	"see-also/internal/store"
)

// Files this big, and every video, go to the media store instead of git.
const mediaThreshold = 5 << 20

// MaxUpload is the largest file accepted, wherever it goes.
var MaxUpload int64 = 2 << 30

var unsafeNameChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// SafeFileName turns an uploaded file's name into one that works in links,
// on every operating system and in a URL: "My Flow (v2).png" → "My-Flow-v2-.png".
func SafeFileName(name string) string {
	name = strings.Trim(unsafeNameChars.ReplaceAllString(path.Base(strings.ReplaceAll(name, `\`, "/")), "-"), "-.")
	if name == "" {
		return "file"
	}
	return name
}

// Opened is a file's content, from git or from the media store.
type Opened struct {
	io.ReadSeekCloser
	Size  int64
	Media bool // stored outside git; git holds a pointer
}

type nopCloser struct{ *bytes.Reader }

func (nopCloser) Close() error { return nil }

// Open returns a file's content at ref. For a file kept in the media store it
// is the stored file, not the pointer.
func (c *Core) Open(ctx context.Context, ws *store.Workspace, ref, p string) (*Opened, error) {
	data, err := c.Raw(ws, ref, p)
	if err != nil {
		return nil, err
	}
	if ptr, ok := media.ParsePointer(data); ok && c.Media != nil {
		obj, err := c.Media.Open(ctx, ws.ID, ptr.OID)
		if err == media.ErrNotFound {
			return nil, fmt.Errorf("%w: the content of %s has not been uploaded (it was pushed as a Git LFS pointer; push again with git lfs installed)", ErrNotFound, p)
		}
		if err != nil {
			return nil, err
		}
		return &Opened{ReadSeekCloser: obj, Size: ptr.Size, Media: true}, nil
	}
	return &Opened{ReadSeekCloser: nopCloser{bytes.NewReader(data)}, Size: int64(len(data))}, nil
}

// mediaKind reports whether a file of this kind could be a pointer at all.
func mediaKind(kind string) bool {
	switch kind {
	case "image", "video", "pdf", "office", "binary":
		return true
	}
	return false
}

// Upload stores a file in folder dir under a free name based on name, and
// returns its path. Big files and videos go to the media store with a
// pointer in git; the rest go into git as they are.
func (c *Core) Upload(ctx context.Context, ws *store.Workspace, actor Actor, branch, dir, name string, file *media.Spooled) (string, string, error) {
	name = SafeFileName(name)
	dir = strings.Trim(dir, "/")
	repo, head, err := c.resolve(ws, branch)
	if err != nil {
		return "", "", err
	}
	entries, err := repo.Tree(head)
	if err != nil {
		return "", "", err
	}
	taken := map[string]bool{}
	for _, e := range entries {
		taken[strings.ToLower(e.Path)] = true
	}
	target := path.Join(dir, name)
	ext := path.Ext(name)
	for n := 1; taken[strings.ToLower(target)]; n++ {
		target = path.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext))
	}
	if _, err := CleanPath(target); err != nil {
		return "", "", err
	}

	req := SaveRequest{Base: head, Branch: branch, Message: "Add " + target}
	attrs := string(repo.ReadFileOrEmpty(head, ".gitattributes"))
	changes, err := c.fileChanges(ctx, ws, target, file, &attrs)
	if err != nil {
		return "", "", err
	}
	req.Changes = changes
	commit, err := c.Save(ctx, ws, actor, req)
	return target, commit, err
}

// fileChanges turns an uploaded file into the changes that store it: the
// file itself, or for videos and large files a pointer to the media store,
// with a rule added to attrs (the .gitattributes text, which it updates and
// includes when it changes).
func (c *Core) fileChanges(ctx context.Context, ws *store.Workspace, target string, file *media.Spooled, attrs *string) ([]Change, error) {
	if c.Media != nil && (file.Size > mediaThreshold || KindByExt(target) == "video") {
		if err := c.Media.Put(ctx, ws.ID, file.OID, file.Size, file); err != nil {
			return nil, fmt.Errorf("storing %s: %w", target, err)
		}
		pointer := base64.StdEncoding.EncodeToString(media.Pointer{OID: file.OID, Size: file.Size}.Bytes())
		changes := []Change{{Path: target, ContentBase64: &pointer}}
		// Tell git (and git lfs, in a clone) that files with this ending are pointers.
		if updated, changed := withLFSRule([]byte(*attrs), path.Ext(target)); changed {
			*attrs = string(updated)
			text := *attrs
			changes = append(changes, Change{Path: ".gitattributes", Content: &text})
		}
		return changes, nil
	}
	if file.Size > maxFileSize {
		return nil, invalid("%s is larger than %d MB", target, maxFileSize>>20)
	}
	data, err := file.ReadAll()
	if err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(data)
	return []Change{{Path: target, ContentBase64: &encoded}}, nil
}

// withLFSRule adds "*.ext filter=lfs diff=lfs merge=lfs -text" to a
// .gitattributes file unless a rule for the ending is already there.
func withLFSRule(attrs []byte, ext string) ([]byte, bool) {
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if ext == "" {
		return attrs, false
	}
	pattern := "*." + ext
	for _, line := range strings.Split(string(attrs), "\n") {
		f := strings.Fields(line)
		if len(f) > 1 && strings.EqualFold(f[0], pattern) && strings.Contains(line, "filter=lfs") {
			return attrs, false
		}
	}
	out := string(attrs)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return []byte(out + pattern + " filter=lfs diff=lfs merge=lfs -text\n"), true
}
