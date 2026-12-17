package markdown

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// A pinned design: the part of a Figma design agreed for a piece of work, at
// one of its versions, kept in the page as a fenced block:
//
//	```figma-pin
//	title: Checkout – payment step
//	version: Checkout v3 – approved
//	link: https://www.figma.com/design/KEY/Checkout?version-id=5678&node-id=12-34
//	frames:
//	  - name: Payment form
//	    image: designs/checkout-payment-step/payment-form.png
//	out_of_scope: Saved cards (later), the promo banner
//	notes: Error messages are final.
//	```
//
// The frames' pictures are files in the workspace, so the pinned design stays
// readable, and versioned with the page, whatever happens in Figma later.

// PinLang is the language of a pinned design's fenced block.
const PinLang = "figma-pin"

type PinFrame struct {
	Name  string `yaml:"name" json:"name"`
	Image string `yaml:"image,omitempty" json:"image,omitempty"` // relative to the page's folder
}

type DesignPin struct {
	Title      string     `yaml:"title" json:"title"`
	Version    string     `yaml:"version,omitempty" json:"version,omitempty"` // the name the designer gave the version in Figma
	Link       string     `yaml:"link,omitempty" json:"link,omitempty"`       // to the design, best at that version
	Frames     []PinFrame `yaml:"frames,omitempty" json:"frames,omitempty"`
	OutOfScope string     `yaml:"out_of_scope,omitempty" json:"out_of_scope,omitempty"` // what the design shows that is not part of this work
	Notes      string     `yaml:"notes,omitempty" json:"notes,omitempty"`
}

// ParsePin reads a pinned design's block.
func ParsePin(text string) (DesignPin, error) {
	var p DesignPin
	if err := yaml.Unmarshal([]byte(text), &p); err != nil {
		return p, fmt.Errorf("the pinned design is not valid: %v", err)
	}
	return p, nil
}

// Block writes a pinned design as its fenced block.
func (p DesignPin) Block() string {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	enc.Encode(p)
	enc.Close()
	return "```" + PinLang + "\n" + b.String() + "```\n"
}

// FigmaRef is what a Figma link points at, whatever form it was copied in.
type FigmaRef struct {
	File    string `json:"file"`              // the file's key: the same design under every link
	Branch  string `json:"branch,omitempty"`  // a branch of the file, if the link is to one
	Node    string `json:"node,omitempty"`    // the frame or layer, as 12:34
	Version string `json:"version,omitempty"` // a version from the file's history
}

var figmaKeyRe = regexp.MustCompile(`^[A-Za-z0-9]{10,}$`)

// ParseFigmaLink reads a link to a Figma design, prototype, board or
// presentation. ok is false for anything else.
func ParseFigmaLink(link string) (ref FigmaRef, ok bool) {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (u.Host != "figma.com" && u.Host != "www.figma.com") {
		return ref, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ref, false
	}
	switch parts[0] {
	case "design", "file", "proto", "board", "slides", "deck", "make": // make: Figma Make files
	default:
		return ref, false
	}
	if !figmaKeyRe.MatchString(parts[1]) {
		return ref, false
	}
	ref.File = parts[1]
	if len(parts) >= 4 && parts[2] == "branch" && figmaKeyRe.MatchString(parts[3]) {
		ref.Branch = parts[3]
	}
	q := u.Query()
	ref.Node = strings.ReplaceAll(q.Get("node-id"), "-", ":")
	ref.Version = q.Get("version-id")
	return ref, true
}

// Fence is a fenced code block of a Markdown file, by byte offsets.
type Fence struct {
	Lang       string
	Start, End int // the block, from its opening fence to after its closing one
	Text       string
}

// Fences lists the fenced code blocks of a Markdown file in a language.
func Fences(src []byte, lang string) []Fence {
	var out []Fence
	offset := 0
	var open *Fence
	marker := ""
	var body strings.Builder
	for _, line := range strings.SplitAfter(string(src), "\n") {
		trimmed := strings.TrimRight(line, "\r\n")
		if open == nil {
			if m := fenceRe.FindStringSubmatch(trimmed); m != nil {
				info := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(trimmed), "`~"))
				lang := ""
				if fields := strings.Fields(info); len(fields) > 0 {
					lang = strings.ToLower(fields[0])
				}
				open = &Fence{Lang: lang, Start: offset}
				marker = m[1]
				body.Reset()
			}
		} else if strings.HasPrefix(strings.TrimLeft(trimmed, " "), marker) && strings.Trim(strings.TrimSpace(trimmed), marker[:1]) == "" {
			open.End = offset + len(line)
			open.Text = body.String()
			if open.Lang == lang {
				out = append(out, *open)
			}
			open = nil
		} else {
			body.WriteString(line)
		}
		offset += len(line)
	}
	return out
}

// SetPin puts a pinned design in place of the index-th one of a Markdown file,
// or removes it when pin is nil. An index of -1 adds it at the end. ok is
// false if there is no such pin.
func SetPin(src []byte, index int, pin *DesignPin) (out []byte, ok bool) {
	block := ""
	if pin != nil {
		block = pin.Block()
	}
	if index < 0 {
		if pin == nil {
			return src, false
		}
		text := strings.TrimRight(string(src), "\n")
		if text != "" {
			text += "\n\n"
		}
		return []byte(text + block), true
	}
	fences := Fences(src, PinLang)
	if index >= len(fences) {
		return src, false
	}
	f := fences[index]
	rest := src[f.End:]
	head := src[:f.Start]
	if pin == nil {
		rest = bytes.TrimLeft(rest, "\r\n")
		if len(rest) == 0 {
			// The last thing on the page: keep one line ending.
			if head = bytes.TrimRight(head, "\r\n"); len(head) > 0 {
				head = append(head[:len(head):len(head)], '\n') // a copy: src stays as it was
			}
		}
	}
	return append(append(append([]byte{}, head...), block...), rest...), true
}

// DesignRef is what the index keeps of a pinned design, to tell when the same
// design is pinned on several pages.
type DesignRef struct {
	Title   string `json:"title"`
	Version string `json:"version,omitempty"`
	FigmaRef
}

// PinsOf lists the pinned designs of a Markdown file that link to Figma.
func PinsOf(src []byte) []DesignRef {
	var out []DesignRef
	for _, f := range Fences(src, PinLang) {
		p, err := ParsePin(f.Text)
		if err != nil {
			continue
		}
		ref, ok := ParseFigmaLink(p.Link)
		if !ok {
			continue
		}
		out = append(out, DesignRef{Title: p.Title, Version: p.Version, FigmaRef: ref})
	}
	return out
}
