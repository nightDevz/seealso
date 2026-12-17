package markdown

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	src := []byte(`---
title: Onboarding guide
order: 2
---

# Welcome

Read the [setup guide](../setup.md#install) and see ![flow](img/flow.png).

## Day one

Visit <https://example.com>.

## Day one

` + "```mermaid\ngraph TD; A-->B\n```\n")

	o := Parse("guides/onboarding.md", src)
	if o.Title != "Onboarding guide" {
		t.Errorf("title = %q", o.Title)
	}
	if o.NavOrder == nil || *o.NavOrder != 2 {
		t.Errorf("order = %v", o.NavOrder)
	}
	wantIDs := []string{"welcome", "day-one", "day-one-1"}
	if len(o.Headings) != len(wantIDs) {
		t.Fatalf("headings = %+v", o.Headings)
	}
	for i, id := range wantIDs {
		if o.Headings[i].ID != id {
			t.Errorf("heading %d id = %q, want %q", i, o.Headings[i].ID, id)
		}
	}
	var hrefs []string
	for _, l := range o.Links {
		hrefs = append(hrefs, l.Href)
	}
	if got := strings.Join(hrefs, " "); got != "../setup.md#install img/flow.png https://example.com" {
		t.Errorf("links = %q", got)
	}
	for _, want := range []string{"Welcome", "setup guide", "graph TD"} {
		if !strings.Contains(o.Text, want) {
			t.Errorf("text is missing %q:\n%s", want, o.Text)
		}
	}
	if strings.Contains(o.Text, "title:") {
		t.Errorf("front matter leaked into the text:\n%s", o.Text)
	}
}

func TestTitleFallbacks(t *testing.T) {
	if got := Parse("a/b.md", []byte("# From heading\n")).Title; got != "From heading" {
		t.Errorf("heading title = %q", got)
	}
	if got := Parse("guides/getting-started.md", []byte("no heading\n")).Title; got != "Getting started" {
		t.Errorf("path title = %q", got)
	}
	if got := Parse("guides/README.md", []byte("no heading\n")).Title; got != "Guides" {
		t.Errorf("readme title = %q", got)
	}
}

func TestSlugMatchesGitHub(t *testing.T) {
	s := newSlugger()
	for heading, want := range map[string]string{
		"What's new in 2.0?": "whats-new-in-20",
		"API & SDK":          "api--sdk",
		"snake_case name":    "snake_case-name",
	} {
		if got := s.slug(heading); got != want {
			t.Errorf("slug(%q) = %q, want %q", heading, got, want)
		}
	}
}
