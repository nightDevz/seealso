package server

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Figma's viewer may be framed only when Figma embeds are on.
func TestPolicyFigmaFrames(t *testing.T) {
	r := httptest.NewRequest("GET", "/w/docs", nil)
	off := appPolicy(r, false)
	if !strings.Contains(off, "frame-src 'self';") || strings.Contains(off, "figma") {
		t.Errorf("without Figma embeds: %s", off)
	}
	on := appPolicy(r, true)
	if !strings.Contains(on, "frame-src 'self' https://embed.figma.com https://www.figma.com;") {
		t.Errorf("with Figma embeds: %s", on)
	}
}
