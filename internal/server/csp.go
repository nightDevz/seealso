package server

import (
	"net/http"
	"strings"
)

// The app's pages are sent with a Content-Security-Policy, a second line of
// defence behind cleaning every page with DOMPurify: if markup in a document
// got through, it still could not run script, load script from elsewhere,
// or send what it reads anywhere but this server.
//
//   - Scripts come only from this server. 'wasm-unsafe-eval' lets the
//     Graphviz and D2 renderers, which are WebAssembly, start; it does not
//     allow eval of JavaScript.
//   - Styles may be inline: Mermaid writes <style> into the diagrams it
//     draws, and the editors set styles from script.
//   - Pictures may come from any https address, because Markdown pages link
//     to pictures elsewhere (badges, screenshots). That lets a page's author
//     see who opened it, as with any e-mail; it cannot leak anything else.
//   - Third-party viewers run in /sandbox frames, with a policy of their own.
//   - With Figma embeds on, Figma's own viewer may be framed, to show a
//     design linked on a line of its own. It runs on Figma's origin and
//     cannot reach the app.
func appPolicy(r *http.Request, figma bool) string {
	frames := "frame-src 'self'"
	if figma {
		frames += " " + strings.Join(figmaFrameOrigins, " ")
	}
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' 'wasm-unsafe-eval'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data: blob: https:",
		"font-src 'self' data:",
		"connect-src 'self' " + wsOrigin(r),
		"media-src 'self' blob:",
		"worker-src 'self' blob:",
		frames,
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'none'",
	}, "; ")
}

// wsOrigin is this server's address for WebSockets, which older browsers do
// not count as 'self'.
func wsOrigin(r *http.Request) string {
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		return "wss://" + r.Host
	}
	return "ws://" + r.Host
}

// figmaFrameOrigins serve Figma's embed viewer (Embed Kit 2.0, and the older /embed address).
var figmaFrameOrigins = []string{"https://embed.figma.com", "https://www.figma.com"}

func (s *Server) setPageHeaders(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", appPolicy(r, s.Cfg.FigmaEmbeds))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
}

// sandboxPage is the frame third-party viewers (API references, draw.io) run
// in. The page that embeds it sends the viewer's document by postMessage,
// and the frame writes it into itself. A frame made with srcdoc would be
// simpler, but would inherit the app's policy, which rightly forbids what
// the viewers need: inline scripts, and for some eval or "try it" requests.
// This frame is sandboxed without allow-same-origin, so none of that can
// reach the app; the document it is given narrows the policy further with
// its own <meta> policy, per viewer.
const sandboxPage = `<!doctype html><meta charset="utf-8"><title>viewer</title><script>
addEventListener('message', function once(e) {
  if (e.source !== parent || !e.data || e.data.type !== 'seealso-frame') return
  removeEventListener('message', once)
  document.open()
  document.write(e.data.html)
  document.close()
})
parent.postMessage({ type: 'seealso-frame-ready' }, '*')
</script>`

// artifactCDNs are where artifacts (HTML pages and React components, as
// Claude makes them) load their libraries from. Each document in the frame
// narrows this further with its own policy; the artifact viewer's allows these
// and this server, and lets an artifact fetch nothing else
// (web/src/viewers/artifact.ts).
var artifactCDNs = []string{"https://cdnjs.cloudflare.com", "https://cdn.jsdelivr.net", "https://unpkg.com", "https://esm.sh", "https://cdn.tailwindcss.com"}

func (s *Server) handleSandbox(w http.ResponseWriter, r *http.Request) {
	origin := "http://" + r.Host
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		origin = "https://" + r.Host
	}
	h := w.Header()
	cdns := strings.Join(artifactCDNs, " ")
	h.Set("Content-Security-Policy", strings.Join([]string{
		"default-src 'none'",
		"script-src " + origin + " " + cdns + " 'unsafe-inline' 'unsafe-eval'",
		"style-src " + origin + " " + cdns + " https://fonts.googleapis.com 'unsafe-inline'",
		"img-src data: blob: https:",
		"media-src data: blob: https:",
		"font-src data: " + cdns + " https://fonts.gstatic.com",
		"connect-src https: http:",
		"frame-ancestors 'self'",
		// Sandboxed by its own policy too, so that opened on its own (in a tab,
		// not a frame) it is still a stranger to this site.
		"sandbox allow-scripts allow-popups",
	}, "; "))
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-cache")
	w.Write([]byte(sandboxPage))
}
