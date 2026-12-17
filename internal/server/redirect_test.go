package server

import "testing"

func TestSafeReturn(t *testing.T) {
	for _, bad := range []string{"https://evil.example", "//evil.example", "/\t/evil.example", "/\n/evil.example", "/\r//evil.example", "/\\evil.example", "evil", "", "/%09/evil.example\x00", "/\x7f/x"} {
		if got := safeReturn(bad); got != "/" {
			t.Errorf("safeReturn(%q) = %q", bad, got)
		}
	}
	for _, ok := range []string{"/", "/w/docs/doc/guide.md", "/w/docs/edit/a%20b.md?x=1#h"} {
		if got := safeReturn(ok); got != ok {
			t.Errorf("safeReturn(%q) = %q", ok, got)
		}
	}
}
