package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Diagram languages that Kroki draws by itself, without its companion
// containers (Mermaid, Excalidraw, BPMN and draw.io need those; the browser
// draws Mermaid and Excalidraw instead).
var KrokiKinds = map[string]bool{
	"plantuml": true, "c4plantuml": true, "dbml": true, "graphviz": true, "d2": true,
	"ditaa": true, "erd": true, "nomnoml": true, "pikchr": true, "svgbob": true,
	"wavedrom": true, "vega": true, "vegalite": true, "structurizr": true, "bytefield": true,
	"blockdiag": true, "seqdiag": true, "actdiag": true, "nwdiag": true, "umlet": true, "wireviz": true,
}

// ErrNoRenderer means no Kroki server is configured.
var ErrNoRenderer = errors.New("no diagram renderer is configured (SEEALSO_KROKI_URL)")

// DiagramError is a mistake in a diagram's source, as the renderer reports it.
type DiagramError struct{ Message string }

func (e *DiagramError) Error() string { return e.Message }

var renderClient = &http.Client{Timeout: 20 * time.Second}

// Render draws a diagram as SVG with Kroki. Results are cached on disk by
// their content, so a page with ten diagrams costs ten renders once.
func (c *Core) Render(ctx context.Context, kind, source string) ([]byte, error) {
	if c.Kroki == "" {
		return nil, ErrNoRenderer
	}
	if !KrokiKinds[kind] {
		return nil, invalid("%q is not a diagram language the server draws", kind)
	}
	if len(source) > 1<<20 {
		return nil, invalid("the diagram is larger than 1 MB")
	}
	sum := sha256.Sum256([]byte(kind + "\x00" + source))
	cache := filepath.Join(filepath.Dir(c.ReposDir), "cache", "diagrams", hex.EncodeToString(sum[:])+".svg")
	if svg, err := os.ReadFile(cache); err == nil {
		return svg, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Kroki+"/"+kind+"/svg", strings.NewReader(source))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "text/plain")
	res, err := renderClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the diagram renderer did not answer: %w", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 20<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusBadRequest {
		return nil, &DiagramError{Message: cleanDiagramError(string(body))}
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the diagram renderer answered %s", res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o750); err == nil {
		tmp := cache + ".tmp"
		if os.WriteFile(tmp, body, 0o640) == nil {
			os.Rename(tmp, cache)
		}
	}
	return body, nil
}

// cleanDiagramError keeps the part of Kroki's message that helps a person:
// it wraps the renderer's own message in its error page.
func cleanDiagramError(msg string) string {
	msg = strings.TrimSpace(msg)
	if i := strings.Index(msg, "Error 400: "); i >= 0 {
		msg = msg[i+len("Error 400: "):]
	}
	lines := strings.Split(msg, "\n")
	var keep []string
	for _, l := range lines {
		l = strings.TrimRight(l, " \r")
		if strings.HasPrefix(strings.TrimSpace(l), "at ") || l == "" {
			continue // stack traces
		}
		keep = append(keep, l)
		if len(keep) == 12 {
			break
		}
	}
	return string(bytes.TrimSpace([]byte(strings.Join(keep, "\n"))))
}
