package server

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"see-also/internal/core"
	"see-also/internal/gitstore"
	"see-also/internal/review"
)

// newGitHandler serves /git/<workspace>.git so that people can clone, pull
// and push with their own git. They sign in with any user name and an API
// token as the password.
func newGitHandler(s *Server) (http.Handler, error) {
	backend, err := gitstore.HTTPHandler(s.Core.ReposDir, "/git")
	if err != nil {
		return nil, err
	}
	// Pushes to the main branch are checked against the reviewer rules by a
	// pre-receive hook, which is this binary run again (review.RunHook).
	binary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	hooks := filepath.Join(filepath.Dir(s.Core.ReposDir), "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-receive"), []byte(review.HookScript), 0o755); err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/git/")
		slug, sub, ok := strings.Cut(rest, ".git/")
		if !ok || strings.Contains(slug, "/") {
			http.NotFound(w, r)
			return
		}
		_, token, hasAuth := r.BasicAuth()
		user, scope := s.authenticate(r)
		if hasAuth {
			user, scope = nil, ""
			if u, t, err := s.Store.UserByToken(r.Context(), token); err == nil {
				user, scope = u, t.Scope
			}
		}
		if user == nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="SeeAlso"`)
			http.Error(w, "Sign in with any user name and an API token as the password.", http.StatusUnauthorized)
			return
		}
		ws, err := s.Store.WorkspaceBySlug(r.Context(), slug)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		role, _ := s.Store.Role(r.Context(), user, ws)
		if roleRank[role] == 0 {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(sub, "info/lfs/") {
			s.serveLFS(w, r, ws, user, scope, role, strings.TrimPrefix(sub, "info/lfs/"))
			return
		}
		push := sub == "git-receive-pack" || r.URL.Query().Get("service") == "git-receive-pack"
		if push && roleRank[role] < roleRank["editor"] {
			http.Error(w, "Your role in this workspace ("+role+") does not allow pushing.", http.StatusForbidden)
			return
		}
		if push && scope != "write" {
			http.Error(w, "This token may not push; use one with the scope \"write\".", http.StatusForbidden)
			return
		}

		before := ""
		received := push && r.Method == http.MethodPost
		if received {
			before, _ = s.Core.Head(ws)
		}
		admin := "0"
		if role == "admin" {
			admin = "1"
		}
		var own []string
		if received && admin == "0" {
			own, _ = s.Core.OwnOpenProposalBranches(r.Context(), ws, user)
		}
		backend(
			"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0="+hooks,
			review.EnvBinary+"="+binary, review.EnvEmail+"="+user.Email, review.EnvAdmin+"="+admin,
			review.EnvOwnProposals+"="+strings.Join(own, ","),
		).ServeHTTP(w, r)
		if received {
			actor := core.Actor{User: user, Via: "git"}
			if after, _ := s.Core.Head(ws); after != before {
				s.Core.HeadChanged(r.Context(), ws, actor, "push", "")
			}
			if _, err := s.Core.ProposeBranches(r.Context(), ws, actor); err != nil {
				slog.Error("turning pushed branches into proposals", "workspace", ws.Slug, "error", fmt.Sprint(err))
			}
		}
	}), nil
}
