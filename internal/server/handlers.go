package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"see-also/internal/core"
	"see-also/internal/media"
	"see-also/internal/store"
)

// ---- sign-in ---------------------------------------------------------------------

// handleHealth is for load balancers and container health checks: the
// server is up and can reach its database. It needs no sign-in and says
// nothing else.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.Store.Pool.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "the database cannot be reached")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"dev_login": s.Cfg.DevLogin, "google": s.google != nil, "google_domain": s.Cfg.GoogleDomain, "maker_credit": s.Cfg.MakerCredit})
}

func (s *Server) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !s.Cfg.DevLogin {
		writeError(w, http.StatusNotFound, "not_found", "development sign-in is turned off")
		return
	}
	var in struct{ Email, Name string }
	if !readJSON(w, r, &in) {
		return
	}
	if !strings.Contains(in.Email, "@") {
		writeError(w, http.StatusBadRequest, "invalid", "enter an email address")
		return
	}
	u, err := s.Store.UpsertUser(r.Context(), in.Email, in.Name)
	if errors.Is(err, store.ErrDisabled) {
		writeError(w, http.StatusForbidden, "disabled", "This account has been deactivated.")
		return
	}
	if err == nil {
		err = s.setSession(w, r, u)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Store.DeleteSession(r.Context(), c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *store.User) {
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleListTokens(w http.ResponseWriter, r *http.Request, u *store.User) {
	tokens, err := s.Store.ListTokens(r.Context(), u.ID)
	if err != nil {
		fail(w, err)
		return
	}
	if tokens == nil {
		tokens = []store.APIToken{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, u *store.User) {
	var in struct{ Name, Scope string }
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		in.Name = "token"
	}
	if in.Scope == "" {
		in.Scope = "propose"
	}
	if in.Scope != "read" && in.Scope != "propose" && in.Scope != "write" {
		writeError(w, http.StatusBadRequest, "invalid", "scope must be read, propose or write")
		return
	}
	secret, token, err := s.Store.CreateToken(r.Context(), u.ID, strings.TrimSpace(in.Name), in.Scope)
	if err != nil {
		fail(w, err)
		return
	}
	// The secret is shown this once and cannot be retrieved later.
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "secret": secret})
}

func (s *Server) handleDeleteToken(w http.ResponseWriter, r *http.Request, u *store.User) {
	if err := s.Store.DeleteToken(r.Context(), u.ID, r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- workspaces ------------------------------------------------------------------

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request, u *store.User) {
	all, err := s.Store.ListWorkspaces(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	visible := []store.Workspace{}
	for _, ws := range all {
		if role, _ := s.Store.Role(r.Context(), u, &ws); role != "" {
			ws.Role = role
			visible = append(visible, ws)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": visible})
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only an administrator can create a workspace")
		return
	}
	var in struct{ Slug, Name string }
	if !readJSON(w, r, &in) {
		return
	}
	ws, err := s.Core.CreateWorkspace(r.Context(), strings.TrimSpace(in.Slug), strings.TrimSpace(in.Name), u)
	if err != nil {
		fail(w, err)
		return
	}
	ws.Role = "admin"
	writeJSON(w, http.StatusCreated, map[string]any{"workspace": ws})
}

func (s *Server) handleGetWorkspace(w http.ResponseWriter, r *http.Request, rq request) {
	head, err := s.Core.Head(rq.WS)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": rq.WS, "head": head,
		"clone_url": s.Cfg.PublicURL + "/git/" + rq.WS.Slug + ".git",
		// What this server can do beyond the basics, so the app offers only what works.
		"features": map[string]bool{
			"diagram_renderer": s.Core.Kroki != "",
			"google_docs":      s.Core.Google != nil,
			"google_access":    s.Core.Google != nil && s.Core.HasGoogleGrant(r.Context(), rq.User),
			"figma_embeds":     s.Cfg.FigmaEmbeds,
		}})
}

// ---- reading -----------------------------------------------------------------------

func (s *Server) handleTree(w http.ResponseWriter, r *http.Request, rq request) {
	tree, err := s.Core.Tree(r.Context(), rq.WS, r.URL.Query().Get("ref"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tree)
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request, rq request) {
	file, err := s.Core.File(r.Context(), rq.WS, r.URL.Query().Get("ref"), r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

// Types a browser may display in place. Everything else is sent as a download,
// so a stored HTML file can never run as a page of this site.
var inlineTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".svg": "image/svg+xml", ".mp4": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
	".pdf": "application/pdf",
}

func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request, rq request) {
	p := r.PathValue("path")
	ref := r.URL.Query().Get("ref")
	file, err := s.Core.Open(r.Context(), rq.WS, ref, p)
	if err != nil {
		fail(w, err)
		return
	}
	defer file.Close()
	ext := strings.ToLower(path.Ext(p))
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	// Scripts inside an SVG (or anything else served here) must not run.
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	if ct, ok := inlineTypes[ext]; ok && r.URL.Query().Get("download") == "" {
		h.Set("Content-Type", ct)
	} else {
		ct := mime.TypeByExtension(ext)
		if ct == "" || strings.HasPrefix(ct, "text/html") || strings.Contains(ct, "javascript") || strings.Contains(ct, "xml") {
			ct = "application/octet-stream"
		}
		h.Set("Content-Type", ct)
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
	}
	if len(ref) == 40 {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, no-cache")
	}
	// ServeContent answers range requests, which video players need to seek.
	http.ServeContent(w, r, "", time.Time{}, file)
}

// handleRender draws a diagram the browser cannot draw itself (PlantUML, DBML, ...).
func (s *Server) handleRender(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Kind, Source string }
	if !readJSON(w, r, &in) {
		return
	}
	svg, err := s.Core.Render(r.Context(), in.Kind, in.Source)
	if err != nil {
		fail(w, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/svg+xml")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	w.Write(svg)
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	versions, err := s.Core.History(rq.WS, q.Get("ref"), q.Get("path"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (s *Server) handleRecent(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	changes, err := s.Core.Recent(rq.WS, q.Get("path"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": changes})
}

func (s *Server) handleBacklinks(w http.ResponseWriter, r *http.Request, rq request) {
	links, err := s.Core.Backlinks(r.Context(), rq.WS, r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pages": links})
}

func (s *Server) handleDiff(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	diff, err := s.Core.Diff(rq.WS, q.Get("from"), q.Get("to"), q.Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, rq request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	hits, err := s.Core.Search(r.Context(), rq.WS, q.Get("q"), q.Get("path"), limit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

func (s *Server) handleCheckLinks(w http.ResponseWriter, r *http.Request, rq request) {
	broken, err := s.Core.CheckLinks(r.Context(), rq.WS, r.URL.Query().Get("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"broken": broken})
}

// ---- drafts ------------------------------------------------------------------------

func (s *Server) handleListDrafts(w http.ResponseWriter, r *http.Request, rq request) {
	drafts, err := s.Core.ListDrafts(r.Context(), rq.WS)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": drafts})
}

func (s *Server) handleGetDraft(w http.ResponseWriter, r *http.Request, rq request) {
	draft, err := s.Core.GetDraft(r.Context(), rq.WS, r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (s *Server) handlePutDraft(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Content    string `json:"content"`
		BaseCommit string `json:"base_commit"`
		TakeOver   bool   `json:"take_over"`
		Shared     bool   `json:"shared"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	draft, err := s.Core.PutDraft(r.Context(), rq.WS, rq.User, r.PathValue("path"), in.Content, in.BaseCommit, core.PutDraftOptions{TakeOver: in.TakeOver, Shared: in.Shared})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (s *Server) handleDeleteDraft(w http.ResponseWriter, r *http.Request, rq request) {
	if err := s.Core.DiscardDraft(r.Context(), rq.WS, rq.User, r.PathValue("path")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- writing -----------------------------------------------------------------------

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request, rq request) {
	var in core.SaveRequest
	if !readJSON(w, r, &in) {
		return
	}
	commit, err := s.Core.Save(r.Context(), rq.WS, rq.actor(), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"commit": commit})
}

func (s *Server) handleMove(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ From, To, Message string }
	if !readJSON(w, r, &in) {
		return
	}
	moved, err := s.Core.Move(r.Context(), rq.WS, rq.actor(), "", in.From, in.To, in.Message)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, moved)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Path, Message string }
	if !readJSON(w, r, &in) {
		return
	}
	commit, err := s.Core.Delete(r.Context(), rq.WS, rq.actor(), "", in.Path, in.Message)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"commit": commit})
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Path, Commit string }
	if !readJSON(w, r, &in) {
		return
	}
	commit, err := s.Core.Restore(r.Context(), rq.WS, rq.actor(), in.Path, in.Commit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"commit": commit})
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request, rq request) {
	r.Body = http.MaxBytesReader(w, r.Body, core.MaxUpload+1<<20)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "send the file as multipart/form-data in the field \"file\"")
		return
	}
	// Fields come in order: "dir" first, then "file", which is streamed to disk, not held in memory.
	dir := ""
	for {
		part, err := reader.NextPart()
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "attach a file in the field \"file\"")
			return
		}
		if part.FormName() == "dir" {
			b, _ := io.ReadAll(io.LimitReader(part, 4096))
			dir = string(b)
			continue
		}
		if part.FormName() != "file" {
			continue
		}
		spooled, err := media.Spool(part, core.MaxUpload)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "the upload could not be read: "+err.Error())
			return
		}
		defer spooled.Close()
		target, commit, err := s.Core.Upload(r.Context(), rq.WS, rq.actor(), "", dir, part.FileName(), spooled)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"path": target, "commit": commit})
		return
	}
}

// ---- remotes -----------------------------------------------------------------------

func (s *Server) handleListRemotes(w http.ResponseWriter, r *http.Request, rq request) {
	remotes, err := s.Store.ListRemotes(r.Context(), rq.WS.ID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"remotes": remotes, "webhook_url": s.Cfg.PublicURL + "/api/hooks/github/{id}"})
}

func (s *Server) handleAddRemote(w http.ResponseWriter, r *http.Request, rq request) {
	var in core.NewRemote
	if !readJSON(w, r, &in) {
		return
	}
	remote, err := s.Core.AddRemote(r.Context(), rq.WS, in)
	if err != nil {
		fail(w, err)
		return
	}
	status, detail := s.Core.SyncRemote(r.Context(), rq.WS, remote)
	remote.LastStatus, remote.LastDetail = status, detail
	writeJSON(w, http.StatusCreated, map[string]any{"remote": remote})
}

func (s *Server) remoteOf(w http.ResponseWriter, r *http.Request, rq request) *store.Remote {
	remote, err := s.Store.GetRemote(r.Context(), r.PathValue("id"))
	if err != nil || remote.WorkspaceID != rq.WS.ID {
		writeError(w, http.StatusNotFound, "not_found", "no such remote")
		return nil
	}
	return remote
}

func (s *Server) handleSyncRemote(w http.ResponseWriter, r *http.Request, rq request) {
	remote := s.remoteOf(w, r, rq)
	if remote == nil {
		return
	}
	status, detail := s.Core.SyncRemote(r.Context(), rq.WS, remote)
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "detail": detail})
}

func (s *Server) handleDeleteRemote(w http.ResponseWriter, r *http.Request, rq request) {
	if remote := s.remoteOf(w, r, rq); remote != nil {
		if err := s.Store.DeleteRemote(r.Context(), rq.WS.ID, remote.ID); err != nil {
			fail(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleGitHubHook is called by GitHub when someone pushes to the connected
// repository. The request must be signed with the remote's webhook secret.
func (s *Server) handleGitHubHook(w http.ResponseWriter, r *http.Request) {
	remote, err := s.Store.GetRemote(r.Context(), r.PathValue("id"))
	if err != nil || remote.WebhookSecret == "" {
		writeError(w, http.StatusNotFound, "not_found", "no such webhook")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 30<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "body too large")
		return
	}
	mac := hmac.New(sha256.New, []byte(remote.WebhookSecret))
	mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(want), []byte(r.Header.Get("X-Hub-Signature-256"))) {
		writeError(w, http.StatusUnauthorized, "unauthenticated", "signature does not match")
		return
	}
	ws, err := s.Store.WorkspaceByID(r.Context(), remote.WorkspaceID)
	if err != nil {
		fail(w, err)
		return
	}
	s.Core.SyncInBackground(ws, remote)
	w.WriteHeader(http.StatusAccepted)
}

// ---- proposals ---------------------------------------------------------------------

func (s *Server) handleListProposals(w http.ResponseWriter, r *http.Request, rq request) {
	status := r.URL.Query().Get("status")
	if status == "all" {
		status = ""
	} else if status == "" {
		status = "open"
	}
	proposals, err := s.Core.Proposals(r.Context(), rq.WS, status)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposals": proposals})
}

func (s *Server) handleCreateProposal(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Title, Description string }
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.Core.CreateProposal(r.Context(), rq.WS, rq.actor(), in.Title, in.Description)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"proposal": p})
}

func (s *Server) handleGetProposal(w http.ResponseWriter, r *http.Request, rq request) {
	p, err := s.Core.Proposal(r.Context(), rq.WS, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	st, err := s.Core.Review(r.Context(), rq.WS, p, rq.User)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"proposal": p, "review": st})
}

func (s *Server) handleMergeProposal(w http.ResponseWriter, r *http.Request, rq request) {
	// The body is optional: {"commit": the version the person accepts}.
	var in struct {
		Commit string `json:"commit"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	commit, err := s.Core.MergeProposal(r.Context(), rq.WS, rq.actor(), r.PathValue("id"), in.Commit)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commit": commit})
}

func (s *Server) handleDiscardProposal(w http.ResponseWriter, r *http.Request, rq request) {
	if err := s.Core.DiscardProposal(r.Context(), rq.WS, rq.actor(), r.PathValue("id")); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
