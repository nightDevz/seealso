package markdown

import (
	"strings"
	"testing"
)

func TestSetSummary(t *testing.T) {
	cases := []struct{ name, src, summary, want string }{
		{"adds front matter", "# Setup\n\nText.\n", "How to set up.", "---\nsummary: How to set up.\n---\n\n# Setup\n\nText.\n"},
		{"adds to front matter", "---\ntitle: Setup\norder: 2\n---\n\n# Setup\n", "How to set up.", "---\ntitle: Setup\norder: 2\nsummary: How to set up.\n---\n\n# Setup\n"},
		{"replaces in place", "---\ntitle: Setup\nsummary: Old one.\norder: 2\n---\n# Setup\n", "New one.", "---\ntitle: Setup\nsummary: New one.\norder: 2\n---\n# Setup\n"},
		{"replaces a block value", "---\nsummary: >\n  Old\n  text.\ntitle: Setup\n---\n# Setup\n", "New.", "---\nsummary: New.\ntitle: Setup\n---\n# Setup\n"},
		{"quotes what YAML needs quoted", "# A\n", "Covers: setup, #tags and \"quotes\".", "---\nsummary: 'Covers: setup, #tags and \"quotes\".'\n---\n\n# A\n"},
		{"one line", "# A\n", "Line one.\n\n  Line two.", "---\nsummary: Line one. Line two.\n---\n\n# A\n"},
		{"removes", "---\ntitle: A\nsummary: Old.\n---\n\n# A\n", "", "---\ntitle: A\n---\n\n# A\n"},
		{"removes the only key", "---\nsummary: Old.\n---\n\n# A\n", "", "# A\n"},
		{"a rule is not front matter", "---\n\nText.\n", "S.", "---\nsummary: S.\n---\n\n---\n\nText.\n"},
		{"keeps CRLF", "---\r\ntitle: A\r\n---\r\n# A\r\n", "S.", "---\r\ntitle: A\r\nsummary: S.\r\n---\r\n# A\r\n"},
	}
	for _, c := range cases {
		got := string(SetSummary([]byte(c.src), c.summary))
		if got != c.want {
			t.Errorf("%s:\ngot  %q\nwant %q", c.name, got, c.want)
		}
		if c.summary != "" && Parse("a.md", []byte(got)).Summary != CleanSummary(c.summary) {
			t.Errorf("%s: the summary does not read back: %q", c.name, Parse("a.md", []byte(got)).Summary)
		}
	}
	long := strings.Repeat("word ", 150)
	got := SetSummary([]byte("# A\n"), long)
	if Parse("a.md", got).Summary != CleanSummary(long) || strings.Count(string(got), "\n") != 5 {
		t.Errorf("a long summary is not kept on one line: %q", got)
	}
}

func TestBodyHash(t *testing.T) {
	a := BodyHash([]byte("---\nsummary: One.\n---\n\n# A\n\nText.\n"))
	if a != BodyHash([]byte("---\nsummary: Two.\n---\n# A\n\nText.")) {
		t.Error("the summary changed the hash of the text")
	}
	if a == BodyHash([]byte("# A\n\nOther text.\n")) {
		t.Error("different text, same hash")
	}
}

func TestSection(t *testing.T) {
	src := []byte("---\ntitle: Guide\n---\n# Guide\n\nIntro.\n\n## Install **it**\n\nRun it.\n\n```sh\n# not a heading\n```\n\n### Linux\n\nApt.\n\n## Use\n\nUse it.\n")
	sec, level, ok := Section(src, "Install it")
	if !ok || level != 2 || sec != "## Install **it**\n\nRun it.\n\n```sh\n# not a heading\n```\n\n### Linux\n\nApt.\n" {
		t.Errorf("by text: %v %d %q", ok, level, sec)
	}
	if sec, _, ok := Section(src, "#linux"); !ok || sec != "### Linux\n\nApt.\n" {
		t.Errorf("by id: %q", sec)
	}
	if sec, _, ok := Section(src, "use"); !ok || sec != "## Use\n\nUse it.\n" {
		t.Errorf("last section: %q", sec)
	}
	if _, _, ok := Section(src, "not a heading"); ok {
		t.Error("a comment in a code block was taken for a heading")
	}
}
