package markdown

import (
	"strings"
	"testing"
)

func TestRewriteLinks(t *testing.T) {
	// Every destination "old.md" becomes "new/place.md"; the rest must not change.
	rewrite := func(dest string) (string, bool) {
		file, rest, _ := strings.Cut(dest, "#")
		if rest != "" {
			rest = "#" + rest
		}
		switch file {
		case "old.md":
			return "new/place.md" + rest, true
		case "my file.md", "a(b).md":
			return "moved%20file.md" + rest, true
		case "images/shot.png":
			return "../images/shot.png", true
		}
		return "", false
	}
	cases := []struct{ name, in, want string }{
		{"inline link", "See [the page](old.md) and [another](other.md).\n", "See [the page](new/place.md) and [another](other.md).\n"},
		{"fragment and title", `[a](old.md#part "A title")` + "\n", `[a](new/place.md#part "A title")` + "\n"},
		{"image", "![shot](images/shot.png)\n", "![shot](../images/shot.png)\n"},
		{"image inside a link", "[![shot](images/shot.png)](old.md)\n", "[![shot](../images/shot.png)](new/place.md)\n"},
		{"angle brackets", "[a](<my file.md>)\n", "[a](<moved%20file.md>)\n"},
		{"percent-encoded is left to the caller", "[a](my%20file.md)\n", "[a](my%20file.md)\n"},
		{"escaped parentheses", `[a](a\(b\).md)` + "\n", "[a](moved%20file.md)\n"},
		{"balanced parentheses", "[a](a(b).md)\n", "[a](moved%20file.md)\n"},
		{"reference definition", "See [the page][p] and [p].\n\n[p]: old.md \"Title\"\n", "See [the page][p] and [p].\n\n[p]: new/place.md \"Title\"\n"},
		{"reference in angle brackets", "[the page][p]\n\n  [p]: <old.md>\n", "[the page][p]\n\n  [p]: <new/place.md>\n"},
		{"fenced code is not touched", "[a](old.md)\n\n```md\n[a](old.md)\n```\n", "[a](new/place.md)\n\n```md\n[a](old.md)\n```\n"},
		{"indented code is not touched", "[a](old.md)\n\n    [a](old.md)\n", "[a](new/place.md)\n\n    [a](old.md)\n"},
		{"a code span is not touched", "[a](old.md) is written `[a](old.md)`\n", "[a](new/place.md) is written `[a](old.md)`\n"},
		{"an escaped bracket is not a link", `[a](old.md) but \[a\](old.md)` + "\n", `[a](new/place.md) but \[a\](old.md)` + "\n"},
		{"html image", "<img src=\"images/shot.png\" width=\"300\">\n", "<img src=\"../images/shot.png\" width=\"300\">\n"},
		{"inline html link", "Go <a href='old.md#x'>there</a>.\n", "Go <a href='new/place.md#x'>there</a>.\n"},
		{"src in text is not html", "Set src=\"old.md\" in the tag.\n", "Set src=\"old.md\" in the tag.\n"},
		{"front matter stays", "---\ntitle: \"[a](old.md)\"\n---\n\n[a](old.md)\n", "---\ntitle: \"[a](old.md)\"\n---\n\n[a](new/place.md)\n"},
		{"table and list", "| a |\n|---|\n| [x](old.md) |\n\n- [y](old.md)\n  - ![z](images/shot.png)\n", "| a |\n|---|\n| [x](new/place.md) |\n\n- [y](new/place.md)\n  - ![z](../images/shot.png)\n"},
		{"windows line ends", "[a](old.md)\r\n\r\n[b](other.md)\r\n", "[a](new/place.md)\r\n\r\n[b](other.md)\r\n"},
		{"nothing to do", "# Title\n\nNo links, only https://example.com and <https://example.com>.\n", "# Title\n\nNo links, only https://example.com and <https://example.com>.\n"},
	}
	for _, c := range cases {
		if got := string(RewriteLinks([]byte(c.in), rewrite)); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.name, got, c.want)
		}
	}
}
