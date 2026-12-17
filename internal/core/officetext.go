package core

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

// officeText pulls the words out of a Word, Excel or PowerPoint file (the
// XML formats, .docx, .xlsx and .pptx), so search finds them. Layout is lost;
// paragraphs, slides and rows become lines.
func officeText(name string, data []byte) string {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ""
	}
	parts := map[string]*zip.File{}
	for _, f := range zr.File {
		parts[f.Name] = f
	}
	var names []string
	var textTag, breakTag string
	switch strings.ToLower(path.Ext(name)) {
	case ".docx":
		names, textTag, breakTag = []string{"word/document.xml"}, "t", "p"
	case ".pptx":
		for n := range parts {
			if strings.HasPrefix(n, "ppt/slides/slide") && strings.HasSuffix(n, ".xml") {
				names = append(names, n)
			}
		}
		// slide2 before slide10
		sort.Slice(names, func(i, j int) bool { return slideNumber(names[i]) < slideNumber(names[j]) })
		textTag, breakTag = "t", "p"
	case ".xlsx":
		names, textTag, breakTag = []string{"xl/sharedStrings.xml"}, "t", "si"
	default:
		return ""
	}
	var out strings.Builder
	for _, n := range names {
		f := parts[n]
		if f == nil || f.UncompressedSize64 > 50<<20 {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		collectText(io.LimitReader(rc, 50<<20), textTag, breakTag, &out)
		rc.Close()
		out.WriteByte('\n')
		if out.Len() > maxInlineText {
			break
		}
	}
	text := strings.TrimSpace(out.String())
	if len(text) > maxInlineText {
		text = text[:maxInlineText]
	}
	return text
}

func slideNumber(name string) int {
	n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "ppt/slides/slide"), ".xml"))
	return n
}

// collectText writes the character data inside <textTag> elements, with a
// new line after each <breakTag>. Namespaces are ignored.
func collectText(r io.Reader, textTag, breakTag string, out *strings.Builder) {
	dec := xml.NewDecoder(r)
	inText := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == textTag {
				inText++
			}
		case xml.EndElement:
			if t.Name.Local == textTag && inText > 0 {
				inText--
			}
			if t.Name.Local == breakTag {
				out.WriteByte('\n')
			}
		case xml.CharData:
			if inText > 0 {
				out.Write(t)
			}
		}
	}
}
