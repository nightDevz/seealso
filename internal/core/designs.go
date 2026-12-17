package core

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strconv"
	"strings"

	"see-also/internal/markdown"
	"see-also/internal/media"
	"see-also/internal/store"
)

// Pinned designs: the part of a Figma design agreed for a piece of work, at a
// named version, with pictures of its frames kept next to the page
// (internal/markdown/designpin.go). The pictures are the spec; the Figma link
// and version name lead back to the source. Figma's API is not used: the
// pictures are exported from Figma and uploaded.

// PinImage is a picture of one of a pin's frames, uploaded with it.
type PinImage struct {
	Frame int    // which frame of the pin it shows
	Name  string // the uploaded file's name, for its ending
	File  *media.Spooled
}

var pinImageExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".svg": true}

var slugUnsafe = regexp.MustCompile(`[^a-z0-9]+`)

func slugOf(s, fallback string) string {
	s = strings.Trim(slugUnsafe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	if s == "" {
		return fallback
	}
	return s
}

// SavePin adds a pinned design to a page (index -1), replaces its index-th
// one, or removes it (pin nil), with the pictures uploaded for its frames.
// Where the folder is reviewed, the change is proposed instead.
func (c *Core) SavePin(ctx context.Context, ws *store.Workspace, actor Actor, p string, index int, pin *markdown.DesignPin, images []PinImage, base string) (*SummaryResult, error) {
	f, err := c.File(ctx, ws, "", p)
	if err != nil {
		return nil, err
	}
	if f.Kind != "markdown" || f.Content == nil {
		return nil, invalid("designs can only be pinned on Markdown pages")
	}
	if f.Google != nil {
		return nil, invalid("%s is a copy of a Google Doc and is replaced whenever the doc changes, so it cannot keep a pinned design", f.Path)
	}
	pageDir := path.Dir(f.Path)
	if pageDir == "." {
		pageDir = ""
	}
	var changes []Change
	message := ""
	var before *markdown.DesignPin
	if index >= 0 {
		fences := markdown.Fences([]byte(*f.Content), markdown.PinLang)
		if index >= len(fences) {
			return nil, invalid("the page has no pinned design number %d; it may have changed: read it again", index+1)
		}
		if old, err := markdown.ParsePin(fences[index].Text); err == nil {
			before = &old
		}
	}

	if pin != nil {
		pin.Title = strings.Join(strings.Fields(pin.Title), " ")
		pin.Version = strings.Join(strings.Fields(pin.Version), " ")
		pin.Link = strings.TrimSpace(pin.Link)
		pin.OutOfScope, pin.Notes = strings.TrimSpace(pin.OutOfScope), strings.TrimSpace(pin.Notes)
		switch {
		case pin.Title == "" || len(pin.Title) > 200:
			return nil, invalid("give the pinned design a title, up to 200 characters")
		case len(pin.Frames) > 40:
			return nil, invalid("pin at most 40 frames; pin the rest as another design")
		case len(pin.Version) > 200, len(pin.OutOfScope) > 4000, len(pin.Notes) > 4000:
			return nil, invalid("the version name, out of scope and notes are too long")
		}
		if pin.Link != "" {
			if _, ok := markdown.ParseFigmaLink(pin.Link); !ok {
				return nil, invalid("the link is not a link to a Figma design")
			}
		}
		dir := path.Join("designs", slugOf(pin.Title, "design"))
		used := map[string]bool{}
		for i := range pin.Frames {
			fr := &pin.Frames[i]
			fr.Name = strings.Join(strings.Fields(fr.Name), " ")
			if fr.Name == "" {
				return nil, invalid("give frame %d a name", i+1)
			}
			if fr.Image != "" {
				if _, err := CleanPath(path.Join(pageDir, fr.Image)); err != nil || strings.HasPrefix(path.Clean(fr.Image), "..") {
					return nil, invalid("the picture of %s is not in the workspace", fr.Name)
				}
				used[strings.ToLower(fr.Image)] = true
			}
		}
		attrs := ""
		if repo, head, err := c.resolve(ws, ""); err == nil {
			attrs = string(repo.ReadFileOrEmpty(head, ".gitattributes"))
		}
		attrsBefore := attrs
		for _, img := range images {
			if img.Frame < 0 || img.Frame >= len(pin.Frames) {
				return nil, invalid("a picture was uploaded for a frame the pin does not have")
			}
			ext := strings.ToLower(path.Ext(img.Name))
			if !pinImageExt[ext] {
				return nil, invalid("%s is not a picture: export frames from Figma as PNG, JPG, WebP or SVG", img.Name)
			}
			fr := &pin.Frames[img.Frame]
			rel := path.Join(dir, slugOf(fr.Name, "frame")+ext)
			for n := 2; used[strings.ToLower(rel)] && !strings.EqualFold(rel, fr.Image); n++ {
				rel = path.Join(dir, slugOf(fr.Name, "frame")+"-"+strconv.Itoa(n)+ext)
			}
			used[strings.ToLower(rel)] = true
			fr.Image = rel
			stored, err := c.fileChanges(ctx, ws, path.Join(pageDir, rel), img.File, &attrs)
			if err != nil {
				return nil, err
			}
			for _, ch := range stored {
				if ch.Path != ".gitattributes" {
					changes = append(changes, ch)
				}
			}
		}
		if attrs != attrsBefore {
			changes = append(changes, Change{Path: ".gitattributes", Content: &attrs})
		}
		switch {
		case before == nil:
			message = "Pin the design “" + pin.Title + "”" + versionWords(pin.Version) + " on " + f.Path
		case before.Version != pin.Version:
			message = "Move the pinned design “" + pin.Title + "” to" + versionWords(pin.Version)
		default:
			message = "Update the pinned design “" + pin.Title + "”"
		}
	} else {
		if before == nil {
			return nil, invalid("say which pinned design to remove")
		}
		message = "Unpin the design “" + before.Title + "” from " + f.Path
	}

	content, ok := markdown.SetPin([]byte(*f.Content), index, pin)
	if !ok {
		return nil, invalid("the pinned design could not be found on the page; it may have changed: read it again")
	}
	text := string(content)
	changes = append([]Change{{Path: f.Path, Content: &text}}, changes...)
	return c.saveChanges(ctx, ws, actor, base, f.Commit, changes, message, "A pinned design changes: the version of the design agreed for this work.")
}

func versionWords(v string) string {
	if v == "" {
		return ""
	}
	return " (" + v + ")"
}

// DesignPins lists the pages that pin a design of the Figma file a link is to.
func (c *Core) DesignPins(ctx context.Context, ws *store.Workspace, link string) (*markdown.FigmaRef, []store.PinnedDesign, error) {
	ref, ok := markdown.ParseFigmaLink(link)
	if !ok {
		return nil, nil, invalid("that is not a link to a Figma design")
	}
	pins, err := c.Store.DesignPinsOf(ctx, ws.ID, ref.File)
	return &ref, pins, err
}

// saveChanges saves several changes as one version, or proposes them where
// the folder is reviewed.
func (c *Core) saveChanges(ctx context.Context, ws *store.Workspace, actor Actor, base, current string, changes []Change, message, description string) (*SummaryResult, error) {
	if base == "" {
		base = current
	}
	req := SaveRequest{Base: base, KeepDrafts: true, Message: message, Changes: changes}
	commit, err := c.Save(ctx, ws, actor, req)
	var needsReview *ReviewError
	if errors.As(err, &needsReview) {
		prop, err := c.Propose(ctx, ws, actor, message, description, req)
		if err != nil {
			return nil, err
		}
		return &SummaryResult{Proposal: prop}, nil
	}
	if err != nil {
		return nil, err
	}
	return &SummaryResult{Commit: commit}, nil
}
