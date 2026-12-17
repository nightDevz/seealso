package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"see-also/internal/core"
)

// Pages linked to code: the code repositories that report pushes, and the
// pages' covers. See internal/core/covers.go.

func (s *Server) codeHookURL() string { return s.Cfg.PublicURL + "/api/hooks/code/{id}" }

func (s *Server) handleListCodeRepos(w http.ResponseWriter, r *http.Request, rq request) {
	repos, err := s.Store.ListCodeRepos(r.Context(), rq.WS.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos, "hook_url": s.codeHookURL()})
}

func (s *Server) handleAddCodeRepo(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Name, Branch string }
	if !readJSON(w, r, &in) {
		return
	}
	repo, secret, err := s.Core.AddCodeRepo(r.Context(), rq.WS, in.Name, in.Branch)
	if err != nil {
		fail(w, err)
		return
	}
	// The secret is shown this once.
	writeJSON(w, http.StatusCreated, map[string]any{"repo": repo, "secret": secret, "hook_url": strings.Replace(s.codeHookURL(), "{id}", repo.ID, 1)})
}

func (s *Server) handleDeleteCodeRepo(w http.ResponseWriter, r *http.Request, rq request) {
	if err := s.Store.DeleteCodeRepo(r.Context(), rq.WS.ID, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetCovers(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Path string `json:"path"`
		core.CodeLinks
		Base string `json:"base_commit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	res, err := s.Core.SetCodeLinks(r.Context(), rq.WS, rq.actor(), in.Path, in.CodeLinks, in.Base)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleConfirmCode(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Path string `json:"path"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Core.ConfirmCode(r.Context(), rq.WS, rq.actor(), in.Path); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDocsForPaths: GET /docs-for-paths?repo=billing-api&path=a.go&path=b.go
func (s *Server) handleDocsForPaths(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	res, err := s.Core.DocsForPaths(r.Context(), rq.WS, q.Get("repo"), q["path"])
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// pushPayload is a push as GitHub and GitLab report it; the two agree on the
// parts used here.
type pushPayload struct {
	Ref     string `json:"ref"`
	Commits []struct {
		ID        string    `json:"id"`
		Message   string    `json:"message"`
		Timestamp time.Time `json:"timestamp"`
		URL       string    `json:"url"`
		Author    struct {
			Name string `json:"name"`
		} `json:"author"`
		Added    []string `json:"added"`
		Modified []string `json:"modified"`
		Removed  []string `json:"removed"`
	} `json:"commits"`
}

// plainPush is a push reported by a script, for hosts that are not GitHub or
// GitLab: either a list of commits, or one commit's fields at the top level.
type plainPush struct {
	Branch  string            `json:"branch"`
	Commits []core.CodeCommit `json:"commits"`
	core.CodeCommit
	Commit string `json:"commit"`
}

// handleCodeHook receives a code repository's pushes. GitHub signs them with
// the secret, GitLab sends it as a header, and anything else (a CI job, a
// script) sends it as a Bearer token with a plain list of changed files.
func (s *Server) handleCodeHook(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetCodeRepo(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "no such code repository")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 30<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "body too large")
		return
	}
	secretIs := func(given string) bool {
		return given != "" && subtle.ConstantTimeCompare([]byte(given), []byte(repo.Secret)) == 1
	}

	var branch string
	var commits []core.CodeCommit
	switch {
	case r.Header.Get("X-GitHub-Event") != "":
		mac := hmac.New(sha256.New, []byte(repo.Secret))
		mac.Write(body)
		if !hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-Hub-Signature-256"))) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "the signature does not match: set the webhook's secret to the one SeeAlso gave for this repository")
			return
		}
		switch r.Header.Get("X-GitHub-Event") {
		case "ping":
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		case "push":
		default:
			writeJSON(w, http.StatusAccepted, map[string]any{"ignored": "only pushes are used"})
			return
		}
		branch, commits, err = readPush(body)
	case r.Header.Get("X-Gitlab-Event") != "":
		if !secretIs(r.Header.Get("X-Gitlab-Token")) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "the secret token does not match the one SeeAlso gave for this repository")
			return
		}
		if r.Header.Get("X-Gitlab-Event") != "Push Hook" {
			writeJSON(w, http.StatusAccepted, map[string]any{"ignored": "only pushes are used"})
			return
		}
		branch, commits, err = readPush(body)
	default:
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !secretIs(token) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "send the repository's secret as a Bearer token")
			return
		}
		var in plainPush
		if err = json.Unmarshal(body, &in); err == nil {
			branch, commits = in.Branch, in.Commits
			if len(commits) == 0 && len(in.Paths) > 0 {
				one := in.CodeCommit
				if one.ID == "" {
					one.ID = in.Commit
				}
				commits = []core.CodeCommit{one}
			}
		}
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "the push could not be read: "+err.Error())
		return
	}
	ws, err := s.Store.WorkspaceByID(r.Context(), repo.WorkspaceID)
	if err != nil {
		fail(w, err)
		return
	}
	res, err := s.Core.CodePushed(r.Context(), ws, repo, branch, commits)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func readPush(body []byte) (branch string, commits []core.CodeCommit, err error) {
	var p pushPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return "", nil, err
	}
	for _, c := range p.Commits {
		paths := append(append(append([]string{}, c.Added...), c.Modified...), c.Removed...)
		commits = append(commits, core.CodeCommit{ID: c.ID, URL: c.URL, Author: c.Author.Name, Message: c.Message, At: c.Timestamp, Paths: paths})
	}
	return strings.TrimPrefix(p.Ref, "refs/heads/"), commits, nil
}
