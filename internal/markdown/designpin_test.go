package markdown

import (
	"strings"
	"testing"
)

func TestParseFigmaLink(t *testing.T) {
	cases := map[string]FigmaRef{
		"https://www.figma.com/design/AbCdEf123456/Checkout?node-id=12-34&version-id=5678&t=x":        {File: "AbCdEf123456", Node: "12:34", Version: "5678"},
		"https://figma.com/file/AbCdEf123456/Checkout?node-id=12%3A34":                                {File: "AbCdEf123456", Node: "12:34"},
		"https://www.figma.com/proto/AbCdEf123456/Checkout":                                           {File: "AbCdEf123456"},
		"https://www.figma.com/make/W62Gv7DrNOfBCesMQ3j0Hz/Notification-Configuration---V2.2?p=f&t=x": {File: "W62Gv7DrNOfBCesMQ3j0Hz"},
		"https://www.figma.com/design/AbCdEf123456/branch/XyZ9876543210/Checkout?node-id=1-2":         {File: "AbCdEf123456", Branch: "XyZ9876543210", Node: "1:2"},
	}
	for link, want := range cases {
		got, ok := ParseFigmaLink(link)
		if !ok || got != want {
			t.Errorf("%s = %+v %v, want %+v", link, got, ok, want)
		}
	}
	for _, bad := range []string{"https://example.com/design/AbCdEf123456/x", "https://www.figma.com/community/file/123", "not a link"} {
		if _, ok := ParseFigmaLink(bad); ok {
			t.Errorf("%s was read as a Figma link", bad)
		}
	}
}

func TestSetPin(t *testing.T) {
	src := []byte("# Checkout\n\n```go\nx := 1\n```\n\nText.\n")
	pin := DesignPin{Title: "Payment step", Version: "v3 – approved", Link: "https://www.figma.com/design/AbCdEf123456/C?version-id=9",
		Frames: []PinFrame{{Name: "Form", Image: "designs/payment-step/form.png"}}, OutOfScope: "Saved cards: later"}
	out, ok := SetPin(src, -1, &pin)
	if !ok || !strings.HasSuffix(string(out), "Text.\n\n```figma-pin\ntitle: Payment step\nversion: v3 – approved\nlink: https://www.figma.com/design/AbCdEf123456/C?version-id=9\nframes:\n  - name: Form\n    image: designs/payment-step/form.png\nout_of_scope: 'Saved cards: later'\n```\n") {
		t.Fatalf("added:\n%s", out)
	}
	if fences := Fences(out, PinLang); len(fences) != 1 {
		t.Fatalf("fences = %+v", fences)
	}
	if got, err := ParsePin(Fences(out, PinLang)[0].Text); err != nil || got.Title != pin.Title || got.Frames[0].Image != pin.Frames[0].Image || got.OutOfScope != pin.OutOfScope {
		t.Errorf("read back %+v %v", got, err)
	}
	refs := PinsOf(out)
	if len(refs) != 1 || refs[0].File != "AbCdEf123456" || refs[0].Version != "v3 – approved" {
		t.Errorf("refs = %+v", refs)
	}

	pin.Version = "v4"
	out2, ok := SetPin(out, 0, &pin)
	if !ok || !strings.Contains(string(out2), "version: v4\n") || strings.Count(string(out2), "```figma-pin") != 1 || !strings.Contains(string(out2), "```go\nx := 1\n```") {
		t.Errorf("replaced:\n%s", out2)
	}
	out3, ok := SetPin(out2, 0, nil)
	if !ok || string(out3) != "# Checkout\n\n```go\nx := 1\n```\n\nText.\n" {
		t.Errorf("removed: %q", out3)
	}
	if only, ok := SetPin([]byte(pin.Block()), 0, nil); !ok || len(only) != 0 {
		t.Errorf("removed the only block: %q", only)
	}
	if _, ok := SetPin(src, 0, &pin); ok {
		t.Error("replaced a pin that is not there")
	}
}
