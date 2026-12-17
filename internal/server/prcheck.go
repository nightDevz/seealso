package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"see-also/internal/core"
	"see-also/internal/store"
)

// The pull request check: a code repository's CI sends the files a pull
// request changes, and gets back the pages that describe them and the pages
// that depend on what they implement, as a comment to post on the pull
// request. Reviewers and agents see the documentation a change affects
// before it is merged. The comment starts with prCheckMarker, so the CI step
// can find its earlier comment and update it instead of adding another.

const prCheckMarker = "<!-- seealso-docs-check -->"

type prCheckResult struct {
	*core.DocsForPathsResult
	Matched bool   `json:"matched"` // whether any page is affected; when not, CI need not comment
	Comment string `json:"comment"` // Markdown for the pull request
}

func (s *Server) handleCodeCheck(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetCodeRepo(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no such code repository")
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(repo.Secret)) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "send the repository's secret as a Bearer token")
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 10<<20))
	if err == nil {
		err = json.Unmarshal(body, &in)
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", `send {"paths": [...]}: the files the pull request changes`)
		return
	}
	ws, err := s.Store.WorkspaceByID(r.Context(), repo.WorkspaceID)
	if err != nil {
		fail(w, err)
		return
	}
	var res *core.DocsForPathsResult
	if len(in.Paths) == 0 { // a pull request that changes no files
		res = &core.DocsForPathsResult{Repositories: []string{repo.Name}, Documents: []core.DocForPaths{}}
	} else {
		res, err = s.Core.DocsForPaths(r.Context(), ws, repo.Name, in.Paths)
	}
	if err != nil {
		fail(w, err)
		return
	}
	out := prCheckResult{DocsForPathsResult: res, Matched: len(res.Documents) > 0 || len(res.Interfaces) > 0}
	out.Comment = prComment(s.Cfg.PublicURL, ws, res)
	writeJSON(w, http.StatusOK, out)
}

// prComment writes the check's result as Markdown for a pull request.
func prComment(base string, ws *store.Workspace, res *core.DocsForPathsResult) string {
	page := func(path, title string) string {
		parts := strings.Split(path, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		return fmt.Sprintf("[%s](%s/w/%s/doc/%s)", mdText(title), base, ws.Slug, strings.Join(parts, "/"))
	}
	files := func(list []string, most int) string {
		var shown []string
		for i, f := range list {
			if i == most {
				shown = append(shown, fmt.Sprintf("and %d more", len(list)-most))
				break
			}
			shown = append(shown, "`"+strings.ReplaceAll(f, "`", "")+"`")
		}
		return strings.Join(shown, ", ")
	}
	plural := func(n int, one, many string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %s", n, many)
	}

	var b strings.Builder
	b.WriteString(prCheckMarker + "\n### Documentation this change may affect\n\n")
	if len(res.Documents) == 0 && len(res.Interfaces) == 0 {
		b.WriteString("No page in SeeAlso describes the files this pull request changes.\n")
		return b.String()
	}
	if n := len(res.Documents); n > 0 {
		if n == 1 {
			b.WriteString("**1 page describes code this pull request changes.** Read it before merging, and update it if this change makes it wrong.\n\n")
		} else {
			fmt.Fprintf(&b, "**%d pages describe code this pull request changes.** Read them before merging, and update any that this change makes wrong.\n\n", n)
		}
		for i, d := range res.Documents {
			if i == 20 {
				fmt.Fprintf(&b, "- and %d more pages\n", n-20)
				break
			}
			fmt.Fprintf(&b, "- %s", page(d.Path, d.Title))
			if d.Summary != "" {
				fmt.Fprintf(&b, ": %s", mdText(clip(d.Summary, 160)))
			}
			fmt.Fprintf(&b, "  \n  Covers %s", files(d.Files, 4))
			if len(d.CodeChanges) > 0 {
				fmt.Fprintf(&b, " · **already behind by %s**", plural(len(d.CodeChanges), "earlier change", "earlier changes"))
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	if len(res.Interfaces) > 0 {
		depended := 0
		for _, a := range res.Interfaces {
			if len(a.ConsumedBy) > 0 {
				depended++
			}
		}
		if depended > 0 {
			b.WriteString("**This changes interfaces that other services or pages depend on.** Check that the change keeps them working, or update them with it.\n\n")
		} else {
			b.WriteString("**This changes interfaces this service provides.** No page records depending on them.\n\n")
		}
		for i, a := range res.Interfaces {
			if i == 10 {
				fmt.Fprintf(&b, "- and %d more interfaces\n", len(res.Interfaces)-10)
				break
			}
			fmt.Fprintf(&b, "- `%s`, implemented in %s\n", strings.ReplaceAll(a.Name, "`", ""), files(a.Files, 3))
			if len(a.ConsumedBy) == 0 {
				b.WriteString("  - no page records depending on it\n")
			}
			for j, d := range a.ConsumedBy {
				if j == 10 {
					fmt.Fprintf(&b, "  - and %d more\n", len(a.ConsumedBy)-10)
					break
				}
				fmt.Fprintf(&b, "  - used by %s", page(d.Path, d.Title))
				if len(d.Services) > 0 {
					fmt.Fprintf(&b, " (%s)", mdText(strings.Join(d.Services, ", ")))
				}
				b.WriteString("\n")
			}
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "<sub>From [SeeAlso](%s/w/%s)", base, ws.Slug)
	if n := len(res.Uncovered); n > 0 {
		fmt.Fprintf(&b, " · %s no page describes", plural(n, "changed file", "changed files"))
	}
	b.WriteString("</sub>\n")
	return b.String()
}

// mdText keeps text from being read as Markdown links, tables or HTML.
var mdEscaper = strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`, "|", `\|`, "<", "&lt;", ">", "&gt;", "*", `\*`, "_", `\_`, "`", "'")

func mdText(s string) string { return mdEscaper.Replace(s) }

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n])) + "…"
	}
	return s
}
