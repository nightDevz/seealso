package server

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// The overview: every document with its summary, for agents that use the
// HTTP API instead of MCP. /llms.txt is the same as Markdown, in the shape
// of https://llmstxt.org.

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request, rq request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	o, err := s.Core.Overview(r.Context(), rq.WS, r.URL.Query().Get("path"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) handleLLMsTxt(w http.ResponseWriter, r *http.Request, rq request) {
	o, err := s.Core.Overview(r.Context(), rq.WS, r.URL.Query().Get("path"), 0)
	if err != nil {
		fail(w, err)
		return
	}
	api := strings.TrimRight(s.Cfg.PublicURL, "/") + "/api/workspaces/" + rq.WS.Slug
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", o.Name)
	fmt.Fprintf(&b, "> The documentation in the %s workspace of SeeAlso, at version %s: each document with a summary of what it covers. "+
		"Read a document at its link with an access token as a bearer token, or use the MCP server at %s/mcp.\n\n",
		o.Name, shortID(o.Commit), strings.TrimRight(s.Cfg.PublicURL, "/"))
	if o.Missing+o.Stale > 0 {
		fmt.Fprintf(&b, "%d documents have no summary yet and %d have a summary written before their latest change; read those before relying on what is said here.\n\n", o.Missing, o.Stale)
	}
	folder := "\x00"
	for _, d := range o.Documents {
		dir := path.Dir(d.Path)
		if dir != folder {
			folder = dir
			if dir == "." {
				b.WriteString("## Top level\n\n")
			} else {
				fmt.Fprintf(&b, "\n## %s\n\n", dir)
			}
		}
		fmt.Fprintf(&b, "- [%s](%s/raw/%s)", strings.ReplaceAll(d.Title, "]", "\\]"), api, (&url.URL{Path: d.Path}).EscapedPath())
		switch {
		case d.Summary != "" && d.SummaryStale:
			fmt.Fprintf(&b, ": %s (written before the latest change)", d.Summary)
		case d.Summary != "":
			fmt.Fprintf(&b, ": %s", d.Summary)
		}
		b.WriteString("\n")
	}
	if len(o.Documents) < o.Total {
		fmt.Fprintf(&b, "\n%d more documents are not listed; pass ?path=<folder> for one folder.\n", o.Total-len(o.Documents))
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Write([]byte(b.String()))
}

func shortID(commit string) string {
	if len(commit) > 7 {
		return commit[:7]
	}
	return commit
}

func (s *Server) handleSetSummary(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Path    string `json:"path"`
		Summary string `json:"summary"`
		Base    string `json:"base_commit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	res, err := s.Core.SetSummary(r.Context(), rq.WS, rq.actor(), in.Path, in.Summary, in.Base)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
