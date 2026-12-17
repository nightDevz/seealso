package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// savePin sends a pinned design as the web app does; pin nil removes it.
func savePin(p *person, path string, index int, pin obj, images map[string][]byte, wantStatus int) obj {
	p.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("path", path)
	form.WriteField("index", strconv.Itoa(index))
	if pin != nil {
		data, _ := json.Marshal(pin)
		form.WriteField("pin", string(data))
	}
	for field, data := range images {
		name, file, _ := strings.Cut(field, ":")
		part, _ := form.CreateFormFile(name, file)
		part.Write(data)
	}
	form.Close()
	req, _ := http.NewRequest("POST", p.url+"/api/workspaces/docs/design-pins", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	res, err := p.http.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != wantStatus {
		p.t.Fatalf("save pin: status %d, want %d\n%s", res.StatusCode, wantStatus, data)
	}
	var out obj
	json.Unmarshal(data, &out)
	return out
}

func TestDesignPins(t *testing.T) {
	a, ana := withWorkspace(t)
	ana.commit("", 201, obj{"path": "features/checkout.md", "content": "# Checkout\n\nThe payment step.\n"})
	link := "https://www.figma.com/design/AbCdEfGhIjKl/Checkout?node-id=12-34&version-id=5678"
	png := []byte("\x89PNG\r\n\x1a\n\x00fake")

	// Pin a design with a picture of each frame.
	res := savePin(ana, "features/checkout.md", -1, obj{
		"title": "Checkout – payment step", "version": "Checkout v3 – approved", "link": link,
		"frames":       []obj{{"name": "Payment form"}, {"name": "Error state"}},
		"out_of_scope": "Saved cards (later)",
	}, map[string][]byte{"frame-0:Payment form.png": png, "frame-1:error.PNG": png}, 200)
	if res["commit"] == nil {
		t.Fatalf("res = %v", res)
	}
	var file struct{ Content string }
	ana.call("GET", "/api/workspaces/docs/files/features/checkout.md", nil, 200, &file)
	for _, want := range []string{"```figma-pin\n", "title: Checkout – payment step", "version: Checkout v3 – approved",
		"image: designs/checkout-payment-step/payment-form.png", "image: designs/checkout-payment-step/error-state.png", "out_of_scope: Saved cards (later)"} {
		if !strings.Contains(file.Content, want) {
			t.Errorf("page lacks %q:\n%s", want, file.Content)
		}
	}
	raw, err := ana.http.Get(ana.url + "/api/workspaces/docs/raw/features/designs/checkout-payment-step/payment-form.png")
	if err != nil || raw.StatusCode != 200 {
		t.Fatalf("picture: %v %v", err, raw.StatusCode)
	}
	raw.Body.Close()

	// Agents can look at the pictures.
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: a.url + "/mcp", HTTPClient: &http.Client{Transport: bearer{ana.token("read")}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	seen, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "read_image", Arguments: obj{"workspace": "docs", "path": "features/designs/checkout-payment-step/payment-form.png"}})
	if err != nil || seen.IsError || len(seen.Content) != 1 {
		t.Fatalf("read_image: %v %+v", err, seen)
	}
	if img, ok := seen.Content[0].(*mcp.ImageContent); !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, png) {
		t.Errorf("read_image gave %+v", seen.Content[0])
	}
	if seen, _ := session.CallTool(ctx, &mcp.CallToolParams{Name: "read_image", Arguments: obj{"workspace": "docs", "path": "features/checkout.md"}}); seen == nil || !seen.IsError {
		t.Error("read_image showed a Markdown file")
	}

	// Another link to the same file finds the page that pins it.
	var found struct {
		Ref  struct{ File, Version string }
		Pins []struct {
			Path, Title, Version string
			PageTitle            string `json:"page_title"`
		}
	}
	ana.call("GET", "/api/workspaces/docs/design-pins?link=https://figma.com/file/AbCdEfGhIjKl/Other-name", nil, 200, &found)
	if found.Ref.File != "AbCdEfGhIjKl" || len(found.Pins) != 1 || found.Pins[0].Path != "features/checkout.md" || found.Pins[0].Version != "Checkout v3 – approved" {
		t.Errorf("found = %+v", found)
	}
	ana.call("GET", "/api/workspaces/docs/design-pins?link=https://example.com/x", nil, 400, nil)

	// Moving the pin to a later version keeps the pictures it is not given.
	savePin(ana, "features/checkout.md", 0, obj{
		"title": "Checkout – payment step", "version": "Checkout v4", "link": link,
		"frames": []obj{{"name": "Payment form", "image": "designs/checkout-payment-step/payment-form.png"}},
	}, nil, 200)
	var history struct{ Versions []struct{ Message string } }
	ana.call("GET", "/api/workspaces/docs/history?path=features/checkout.md", nil, 200, &history)
	if len(history.Versions) == 0 || !strings.HasPrefix(history.Versions[0].Message, "Move the pinned design “Checkout – payment step” to (Checkout v4)") {
		t.Errorf("history = %+v", history)
	}

	// Viewers cannot pin; bad input is refused.
	vic := a.signIn("vic@example.com", "Vic")
	ana.call("PUT", "/api/workspaces/docs/members", obj{"email": "vic@example.com", "role": "viewer"}, 200, nil)
	savePin(vic, "features/checkout.md", -1, obj{"title": "X"}, nil, 403)
	savePin(ana, "features/checkout.md", -1, obj{"title": ""}, nil, 400)
	savePin(ana, "features/checkout.md", -1, obj{"title": "X", "link": "https://example.com/design"}, nil, 400)
	savePin(ana, "features/checkout.md", -1, obj{"title": "X", "frames": []obj{{"name": "A"}}}, map[string][]byte{"frame-0:a.exe": png}, 400)
	savePin(ana, "features/checkout.md", -1, obj{"title": "X", "frames": []obj{{"name": "A", "image": "../../secret.png"}}}, nil, 400)

	// Unpinning removes the block.
	savePin(ana, "features/checkout.md", 0, nil, nil, 200)
	ana.call("GET", "/api/workspaces/docs/files/features/checkout.md", nil, 200, &file)
	if strings.Contains(file.Content, "figma-pin") || file.Content != "# Checkout\n\nThe payment step.\n" {
		t.Errorf("after unpin:\n%q", file.Content)
	}
	ana.call("GET", "/api/workspaces/docs/design-pins?link="+link, nil, 200, &found)
	if len(found.Pins) != 0 {
		t.Errorf("still found = %+v", found)
	}
}
