// Package server is the HTTP face of SeeAlso: the JSON API for the web app,
// git over HTTP, the live channel, and the mount point for MCP.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"see-also/internal/core"
	"see-also/internal/store"
)

type Config struct {
	PublicURL          string // where people reach the app, e.g. https://docs.example.com
	DevLogin           bool   // allow signing in with just an email; for development only
	GoogleClientID     string
	GoogleClientSecret string
	GoogleDomain       string // only accounts of this Google Workspace domain may sign in
	FigmaEmbeds        bool   // show Figma links on a line of their own as live designs, framed from figma.com
	MakerCredit        bool   // show who made SeeAlso on the landing page; organisations running it can turn it off
	WebDir             string // built web app to serve, if any
	AllowedOrigins     []string
}

type Server struct {
	Core  *core.Core
	Store *store.Store
	Cfg   Config
	MCP   http.Handler // mounted at /mcp when set

	hub    *hub
	collab *collabHub
	google *googleAuth
	git    http.Handler
}

const (
	sessionCookie = "seealso_session"
	sessionTTL    = 30 * 24 * time.Hour
)

func New(c *core.Core, cfg Config) (*Server, error) {
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	s := &Server{Core: c, Store: c.Store, Cfg: cfg, hub: newHub(), collab: newCollabHub()}
	if cfg.GoogleClientID != "" {
		s.google = &googleAuth{server: s}
	}
	gitHandler, err := newGitHandler(s)
	if err != nil {
		return nil, err
	}
	s.git = gitHandler
	c.Listen(s.hub.onEvent)
	c.Listen(s.collab.onEvent)
	c.NoteEditors = func(wsID, noteID string) []string { return s.collab.names(roomKey(wsID, scratchRoom(noteID))) }
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/auth/config", s.handleAuthConfig)
	mux.HandleFunc("POST /api/auth/dev", s.handleDevLogin)
	mux.HandleFunc("GET /api/auth/google/start", s.handleGoogleStart)
	mux.HandleFunc("GET /api/auth/google/callback", s.handleGoogleCallback)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/me", s.withUser(s.handleMe))
	mux.HandleFunc("GET /api/google/drive/start", s.withSession(s.handleDriveStart))
	mux.HandleFunc("GET /api/tokens", s.withUser(s.handleListTokens))
	mux.HandleFunc("POST /api/tokens", s.withSession(s.handleCreateToken))
	mux.HandleFunc("DELETE /api/tokens/{id}", s.withSession(s.handleDeleteToken))

	mux.HandleFunc("GET /api/workspaces", s.withUser(s.handleListWorkspaces))
	mux.HandleFunc("POST /api/workspaces", s.withSession(s.handleCreateWorkspace))
	mux.HandleFunc("GET /api/people", s.withUser(s.handleListPeople))
	mux.HandleFunc("PUT /api/people/{id}/admin", s.withSession(s.handleSetInstanceAdmin))
	mux.HandleFunc("PUT /api/people/{id}/disabled", s.withSession(s.handleSetDisabled))

	ws := func(pattern, role string, h wsHandler) {
		method, rest, _ := strings.Cut(pattern, " ")
		mux.HandleFunc(method+" /api/workspaces/{ws}"+rest, s.withWorkspace(role, h))
	}
	ws("GET ", "viewer", s.handleGetWorkspace)
	ws("PATCH ", "admin", s.handleUpdateWorkspace)
	ws("GET /members", "admin", s.handleListMembers)
	ws("PUT /members", "admin", s.handlePutMember)
	ws("DELETE /members/{user}", "admin", s.handleDeleteMember)
	ws("GET /tree", "viewer", s.handleTree)
	ws("GET /files/{path...}", "viewer", s.handleFile)
	ws("GET /raw/{path...}", "viewer", s.handleRaw)
	ws("GET /archive", "viewer", s.handleArchive)
	ws("GET /history", "viewer", s.handleHistory)
	ws("GET /recent", "viewer", s.handleRecent)
	ws("GET /backlinks", "viewer", s.handleBacklinks)
	ws("GET /diff", "viewer", s.handleDiff)
	ws("GET /search", "viewer", s.handleSearch)
	ws("GET /overview", "viewer", s.handleOverview)
	ws("GET /llms.txt", "viewer", s.handleLLMsTxt)
	ws("PUT /summary", "editor", s.handleSetSummary)
	ws("GET /links", "viewer", s.handleCheckLinks)
	ws("GET /live", "viewer", s.handleLive)
	ws("GET /collab/{path...}", "editor", s.handleCollab)
	// The Scratchpad: anyone who can open the workspace writes in it; making a page of a note takes an editor.
	ws("GET /scratch", "viewer", s.handleListScratch)
	ws("POST /scratch", "viewer", s.handleCreateScratch)
	ws("GET /scratch/{id}", "viewer", s.handleGetScratch)
	ws("PUT /scratch/{id}", "viewer", s.handlePutScratch)
	ws("PATCH /scratch/{id}", "viewer", s.handlePatchScratch)
	ws("POST /scratch-folders", "viewer", s.handleCreateScratchFolder)
	ws("PATCH /scratch-folders", "viewer", s.handleRenameScratchFolder)
	ws("DELETE /scratch-folders", "viewer", s.handleDeleteScratchFolder)
	ws("DELETE /scratch/{id}", "viewer", s.handleDeleteScratch)
	ws("POST /scratch/{id}/move", "editor", s.handleMoveScratch)
	ws("GET /scratch/{id}/collab", "viewer", s.handleScratchCollab)
	ws("GET /scratch/{id}/download", "viewer", s.handleDownloadScratch)
	ws("GET /scratch-archive", "viewer", s.handleScratchArchive)
	ws("GET /drafts", "viewer", s.handleListDrafts)
	ws("GET /drafts/{path...}", "viewer", s.handleGetDraft)
	ws("PUT /drafts/{path...}", "editor", s.handlePutDraft)
	ws("DELETE /drafts/{path...}", "editor", s.handleDeleteDraft)
	ws("POST /commits", "editor", s.handleCommit)
	ws("POST /move", "editor", s.handleMove)
	ws("POST /delete", "editor", s.handleDelete)
	ws("POST /restore", "editor", s.handleRestore)
	ws("POST /uploads", "editor", s.handleUpload)
	ws("POST /render", "viewer", s.handleRender)
	ws("POST /google/link", "editor", s.handleLinkGoogleDoc)
	ws("POST /google/refresh", "editor", s.handleRefreshGoogleDoc)
	ws("GET /proposals", "viewer", s.handleListProposals)
	ws("POST /proposals", "editor", s.handleCreateProposal)
	ws("GET /proposals/{id}", "viewer", s.handleGetProposal)
	ws("POST /proposals/{id}/merge", "editor", s.handleMergeProposal)
	ws("POST /proposals/{id}/reviews", "editor", s.handleReviewProposal)
	ws("POST /proposals/{id}/commits", "editor", s.handleProposalCommit)
	ws("POST /propose", "editor", s.handlePropose)
	ws("GET /reviewers", "viewer", s.handleReviewers)
	ws("PUT /reviewers", "admin", s.handlePutReviewers)
	ws("GET /threads", "viewer", s.handleListThreads)
	ws("POST /threads", "viewer", s.handleCreateThread)
	ws("POST /threads/{id}/comments", "viewer", s.handleReply)
	ws("POST /threads/{id}/resolve", "viewer", s.handleResolve)
	ws("PATCH /comments/{id}", "viewer", s.handleEditComment)
	ws("DELETE /comments/{id}", "viewer", s.handleDeleteComment)
	ws("GET /inbox", "viewer", s.handleInbox)
	ws("GET /mentionable", "viewer", s.handleMentionable)
	ws("POST /proposals/{id}/discard", "editor", s.handleDiscardProposal)
	ws("GET /remotes", "admin", s.handleListRemotes)
	ws("POST /remotes", "admin", s.handleAddRemote)
	ws("POST /remotes/{id}/sync", "admin", s.handleSyncRemote)
	ws("DELETE /remotes/{id}", "admin", s.handleDeleteRemote)
	mux.HandleFunc("POST /api/hooks/github/{id}", s.handleGitHubHook)
	// Pages linked to code.
	ws("GET /code-repos", "viewer", s.handleListCodeRepos)
	ws("POST /code-repos", "admin", s.handleAddCodeRepo)
	ws("DELETE /code-repos/{id}", "admin", s.handleDeleteCodeRepo)
	ws("PUT /covers", "editor", s.handleSetCovers)
	ws("POST /code-confirm", "editor", s.handleConfirmCode)
	ws("GET /docs-for-paths", "viewer", s.handleDocsForPaths)
	mux.HandleFunc("POST /api/hooks/code/{id}", s.handleCodeHook)
	mux.HandleFunc("POST /api/hooks/code/{id}/check", s.handleCodeCheck)
	// Pinned designs.
	ws("POST /design-pins", "editor", s.handleSavePin)
	ws("GET /design-pins", "viewer", s.handleDesignPins)

	mux.Handle("/git/", s.git)
	if s.MCP != nil {
		mux.Handle("/mcp", s.MCP)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	mux.HandleFunc("GET /sandbox", s.handleSandbox)
	mux.HandleFunc("/", s.handleWeb)
	return s.guard(mux)
}

// guard rejects state-changing browser requests that come from another site.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") &&
			!strings.HasPrefix(r.URL.Path, "/api/hooks/") {
			if origin := r.Header.Get("Origin"); origin != "" && !s.originAllowed(origin, r) {
				writeError(w, http.StatusForbidden, "forbidden", "request from another site refused")
				return
			}
		}
		// A change that has started is finished even if the client goes away:
		// half of a save (a commit without its index, a merge without its
		// proposal closed) is worse than a save nobody waited for.
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(r.URL.Path, "/git/") {
			r = r.WithContext(context.WithoutCancel(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) originAllowed(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if u.Host == r.Host || origin == s.Cfg.PublicURL {
		return true
	}
	for _, allowed := range s.Cfg.AllowedOrigins {
		if origin == allowed {
			return true
		}
	}
	return false
}

// handleWeb serves the built web app, falling back to index.html so that
// links into the app work.
func (s *Server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if s.Cfg.WebDir == "" {
		http.NotFound(w, r)
		return
	}
	p := filepath.Join(s.Cfg.WebDir, filepath.FromSlash(strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+r.URL.Path)), "/")))
	if info, err := os.Stat(p); err == nil && !info.IsDir() {
		if strings.Contains(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if strings.HasSuffix(p, ".html") {
			s.setPageHeaders(w, r)
		}
		// React artifacts import this module from a sandboxed frame, whose
		// origin is "null"; modules load with CORS. It is public, static code.
		if r.URL.Path == "/vendor/artifact-ui.js" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		http.ServeFile(w, r, p)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	s.setPageHeaders(w, r)
	http.ServeFile(w, r, filepath.Join(s.Cfg.WebDir, "index.html"))
}

// ---- helpers -----------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": apiError{code, message}})
}

// fail turns an error from the core into the right HTTP answer.
func fail(w http.ResponseWriter, err error) {
	var conflict *core.ConflictError
	var locked *core.LockedError
	var busy *core.BusyError
	var diagram *core.DiagramError
	var needsReview *core.ReviewError
	switch {
	case errors.As(err, &needsReview):
		writeJSON(w, http.StatusForbidden, map[string]any{"error": apiError{"review_required", needsReview.Error()}, "unmet": needsReview.Unmet})
	case errors.Is(err, core.ErrProposalChanged):
		writeError(w, http.StatusConflict, "proposal_changed", strings.TrimPrefix(err.Error(), core.ErrProposalChanged.Error()+": "))
	case errors.Is(err, core.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", strings.TrimPrefix(err.Error(), core.ErrForbidden.Error()+": "))
	case errors.As(err, &diagram):
		writeError(w, http.StatusUnprocessableEntity, "diagram", diagram.Message)
	case errors.Is(err, core.ErrNoRenderer):
		writeError(w, http.StatusNotImplemented, "no_renderer", "This server has no diagram renderer, so this kind of diagram is shown as text. An administrator can set SEEALSO_KROKI_URL.")
	case errors.As(err, &busy):
		writeError(w, http.StatusConflict, "busy", busy.Error())
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]any{"error": apiError{"conflict", conflict.Error()}, "conflict": conflict})
	case errors.As(err, &locked):
		writeJSON(w, http.StatusLocked, map[string]any{"error": apiError{"locked", locked.Error()}, "editor": locked.Editor})
	case errors.Is(err, core.ErrNotFound), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, core.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", strings.TrimPrefix(err.Error(), core.ErrInvalid.Error()+": "))
	case errors.Is(err, context.Canceled):
		// The client stopped waiting for a read. Nothing is wrong and no one is listening.
		w.WriteHeader(499)
	default:
		slog.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "something went wrong on the server")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 80<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "the request body is not valid JSON")
		return false
	}
	return true
}

// ---- who is asking -------------------------------------------------------------

type ctxKey int

const (
	userKey ctxKey = iota
	scopeKey
	viaTokenKey
)

// authenticate finds the user from a session cookie or an API token. scope
// is what the credential allows: a browser session allows everything its
// user may do ("write"); a token may be limited to "propose" or "read".
func (s *Server) authenticate(r *http.Request) (u *store.User, scope string) {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		if u, t, err := s.Store.UserByToken(r.Context(), strings.TrimPrefix(h, "Bearer ")); err == nil {
			return u, t.Scope
		}
		return nil, ""
	}
	if c, err := r.Cookie(sessionCookie); err == nil {
		if u, err := s.Store.UserBySession(r.Context(), c.Value); err == nil {
			return u, "write"
		}
	}
	return nil, ""
}

type userHandler func(w http.ResponseWriter, r *http.Request, u *store.User)

func (s *Server) withUser(h userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, scope := s.authenticate(r)
		if u == nil {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in first")
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), userKey, u), scopeKey, scope)
		ctx = context.WithValue(ctx, viaTokenKey, strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "))
		h(w, r.WithContext(ctx), u)
	}
}

// withSession is withUser for what only a person in the browser may do, such
// as making access tokens: a token, whatever its scope, could otherwise make
// itself a stronger one.
func (s *Server) withSession(h userHandler) http.HandlerFunc {
	return s.withUser(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		if viaToken(r) {
			writeError(w, http.StatusForbidden, "forbidden", "this can only be done signed in, in the browser, not with an access token")
			return
		}
		h(w, r, u)
	})
}

func viaToken(r *http.Request) bool {
	v, _ := r.Context().Value(viaTokenKey).(bool)
	return v
}

// request is what a workspace handler gets: who is asking, about which
// workspace, in what role.
type request struct {
	User *store.User
	WS   *store.Workspace
	Role string
}

func (rq request) actor() core.Actor { return core.Actor{User: rq.User, Via: "web"} }

type wsHandler func(w http.ResponseWriter, r *http.Request, rq request)

var roleRank = map[string]int{"viewer": 1, "editor": 2, "admin": 3}

func (s *Server) withWorkspace(minRole string, h wsHandler) http.HandlerFunc {
	return s.withUser(func(w http.ResponseWriter, r *http.Request, u *store.User) {
		ws, err := s.Store.WorkspaceBySlug(r.Context(), r.PathValue("ws"))
		if err != nil {
			fail(w, err)
			return
		}
		role, err := s.Store.Role(r.Context(), u, ws)
		if err != nil {
			fail(w, err)
			return
		}
		if roleRank[role] == 0 {
			writeError(w, http.StatusNotFound, "not_found", "no such workspace")
			return
		}
		// A token that may only read or propose cannot change the workspace through this API,
		// and a read token cannot change anything, not even what a viewer may (comments).
		scope, _ := r.Context().Value(scopeKey).(string)
		if scope == "read" && r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusForbidden, "forbidden", "this token may only read")
			return
		}
		if scope != "write" && roleRank[minRole] > roleRank["viewer"] {
			writeError(w, http.StatusForbidden, "forbidden", "this token may not make changes here; use one with the scope \"write\"")
			return
		}
		if roleRank[role] < roleRank[minRole] {
			writeError(w, http.StatusForbidden, "forbidden", "your role in this workspace ("+role+") does not allow this")
			return
		}
		ws.Role = role
		h(w, r, request{User: u, WS: ws, Role: role})
	})
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, u *store.User) error {
	token, err := s.Store.CreateSession(r.Context(), u.ID, sessionTTL)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(s.Cfg.PublicURL, "https://"), MaxAge: int(sessionTTL.Seconds())})
	return nil
}
