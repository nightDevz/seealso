package markdown

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// A document's summary is the `summary:` key of its front matter: a few
// sentences saying what the document covers, kept in the file so it is
// versioned, reviewed and cloned with it. Agents read summaries before they
// read documents, and must write one when they change a document.

// MaxSummary is the longest summary accepted, in characters.
const MaxSummary = 1000

// CleanSummary puts a summary on one line, with single spaces.
func CleanSummary(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// BodyHash identifies the text of a document without its front matter, to
// tell whether the text changed since its summary was written.
func BodyHash(src []byte) string {
	_, body := SplitFrontMatter(src)
	sum := sha256.Sum256(bytes.TrimSpace(body))
	return hex.EncodeToString(sum[:8])
}

var summaryKeyRe = regexp.MustCompile(`^summary[ \t]*:`)

// SetSummary writes the summary into the front matter of a Markdown file,
// adding front matter if there is none, and leaves every other byte as it
// was. An empty summary removes the key.
func SetSummary(src []byte, summary string) []byte {
	summary = CleanSummary(summary)
	line := ""
	if summary != "" {
		out, _ := yaml.Marshal(map[string]string{"summary": summary})
		line = strings.TrimRight(string(out), "\n")
		if strings.Contains(line, "\n") { // a long value folded by the encoder: keep it on one line
			quoted, _ := yaml.Marshal(summary)
			line = "summary: " + strings.TrimRight(string(quoted), "\n")
			if strings.Contains(line, "\n") {
				line = `summary: "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(summary) + `"`
			}
		}
	}
	return setFrontMatterKey(src, summaryKeyRe, line)
}

// setFrontMatterKey puts line (one key with its value, possibly over several
// lines) in place of the key keyRe matches in a Markdown file's front matter,
// or adds it, adding front matter if there is none. Every other byte stays as
// it was. An empty line removes the key, and the front matter if nothing is
// left in it.
func setFrontMatterKey(src []byte, keyRe *regexp.Regexp, line string) []byte {
	crlf := bytes.Contains(src, []byte("\r\n"))
	nl := "\n"
	if crlf {
		nl = "\r\n"
		line = strings.ReplaceAll(line, "\n", nl)
	}

	m := frontMatterRe.FindSubmatchIndex(src)
	if m == nil || !hasKeys(src[m[2]:m[3]]) {
		if line == "" {
			return src
		}
		return append([]byte("---"+nl+line+nl+"---"+nl+nl), src...)
	}
	yamlText := string(src[m[2]:m[3]])
	lines := strings.Split(strings.ReplaceAll(yamlText, "\r\n", "\n"), "\n")
	var kept []string
	replaced := false
	for i := 0; i < len(lines); i++ {
		if !keyRe.MatchString(lines[i]) {
			kept = append(kept, lines[i])
			continue
		}
		// The key's value may go on over indented lines (a block or a folded
		// value) or over list items, which YAML allows at the key's own indent.
		for i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t") || strings.HasPrefix(lines[i+1], "-")) {
			i++
		}
		if line != "" && !replaced {
			kept = append(kept, line)
		}
		replaced = true
	}
	if !replaced && line != "" {
		kept = append(kept, line)
	}
	for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
		kept = kept[:len(kept)-1]
	}
	rest := src[m[1]:]
	if len(kept) == 0 {
		return bytes.TrimLeft(rest, "\r\n")
	}
	head := src[:m[2]]
	tail := src[m[3]:m[1]]
	out := append([]byte{}, head...)
	out = append(out, strings.Join(kept, nl)...)
	out = append(out, tail...)
	return append(out, rest...)
}

// hasKeys tells front matter from a horizontal rule that happens to start a file.
func hasKeys(yamlText []byte) bool {
	var meta map[string]any
	return yaml.Unmarshal(yamlText, &meta) == nil && len(meta) > 0
}

var atxRe = regexp.MustCompile(`^ {0,3}(#{1,6})(?:[ \t]+(.*?))?(?:[ \t]+#+)?[ \t]*$`)
var fenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

// Section returns the part of a Markdown file under one heading: the heading
// line and everything up to the next heading of the same or a higher level.
// heading is matched by its text (case ignored) or by its id. ok is false if
// no heading matches.
func Section(src []byte, heading string) (section string, level int, ok bool) {
	_, body := SplitFrontMatter(src)
	want := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(heading), "#")))
	lines := strings.SplitAfter(string(body), "\n")
	slugs := newSlugger()
	start, fence := -1, ""
	for i, l := range lines {
		trimmed := strings.TrimRight(l, "\r\n")
		if f := fenceRe.FindStringSubmatch(trimmed); f != nil {
			switch {
			case fence == "":
				fence = f[1][:1]
			case strings.HasPrefix(strings.TrimLeft(trimmed, " "), fence):
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		h := atxRe.FindStringSubmatch(trimmed)
		if h == nil {
			continue
		}
		n := len(h[1])
		text := strings.TrimSpace(h[2])
		id := slugs.slug(plainHeading(text))
		if start >= 0 {
			if n <= level {
				return strings.TrimRight(strings.Join(lines[start:i], ""), "\r\n") + "\n", level, true
			}
			continue
		}
		if strings.EqualFold(plainHeading(text), want) || strings.EqualFold(text, want) || id == want {
			start, level = i, n
		}
	}
	if start < 0 {
		return "", 0, false
	}
	return strings.TrimRight(strings.Join(lines[start:], ""), "\r\n") + "\n", level, true
}

var inlineMarks = strings.NewReplacer("**", "", "__", "", "`", "", "*", "", "_", "")

// plainHeading drops the commonest inline marks from a heading's source, so
// it matches the heading's text as the outline gives it.
func plainHeading(s string) string {
	s = linkRe.ReplaceAllString(s, "$1")
	return strings.TrimSpace(inlineMarks.Replace(s))
}

var linkRe = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// Words counts the words of plain text.
func Words(s string) int {
	return len(strings.Fields(s))
}
