package server

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"see-also/internal/store"
)

// Who may do what: a workspace's members and its default role, set by its
// administrators, and the installation's administrators, set by each other.
// A change takes effect at once, also for pages already open: the live
// channel tells them to load their role again, and closes the connections of
// people who can no longer see the workspace.

var defaultRoles = map[string]bool{"none": true, "viewer": true, "editor": true}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request, rq request) {
	members, err := s.Store.Members(r.Context(), rq.WS.ID)
	if err != nil {
		fail(w, err)
		return
	}
	// Everyone who has signed in, to suggest when adding someone.
	people, err := s.Store.People(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	known := make([]map[string]string, 0, len(people))
	for _, p := range people {
		known = append(known, map[string]string{"email": p.Email, "name": p.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"default_role": rq.WS.DefaultRole, "members": members, "people": known, "domain": s.Cfg.GoogleDomain})
}

// checkEmail returns a problem with an address someone wants to add, or "".
func (s *Server) checkEmail(email string) string {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || !strings.Contains(email, "@") {
		return "that is not an email address"
	}
	if d := s.Cfg.GoogleDomain; d != "" && !strings.HasSuffix(email, "@"+strings.ToLower(d)) {
		return "only addresses at " + d + " can sign in here"
	}
	return ""
}

func (s *Server) handlePutMember(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if roleRank[in.Role] == 0 {
		writeError(w, http.StatusBadRequest, "invalid", "the role must be viewer, editor or admin")
		return
	}
	if problem := s.checkEmail(in.Email); problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	u, err := s.Store.EnsureUser(r.Context(), in.Email)
	if err != nil {
		fail(w, err)
		return
	}
	if u.IsAdmin {
		writeError(w, http.StatusBadRequest, "invalid", u.Name+" administers the whole installation, which includes this workspace")
		return
	}
	if err := s.Store.SetMembership(r.Context(), rq.WS.ID, u.ID, in.Role); err != nil {
		fail(w, err)
		return
	}
	s.accessChanged(rq.WS.ID)
	s.handleListMembers(w, r, rq)
}

func (s *Server) handleDeleteMember(w http.ResponseWriter, r *http.Request, rq request) {
	if err := s.Store.DeleteMembership(r.Context(), rq.WS.ID, r.PathValue("user")); err != nil {
		fail(w, err)
		return
	}
	s.accessChanged(rq.WS.ID)
	s.handleListMembers(w, r, rq)
}

func (s *Server) handleUpdateWorkspace(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Name        *string `json:"name"`
		DefaultRole *string `json:"default_role"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	name, role := rq.WS.Name, rq.WS.DefaultRole
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.DefaultRole != nil {
		role = *in.DefaultRole
	}
	if name == "" || len(name) > 100 {
		writeError(w, http.StatusBadRequest, "invalid", "a workspace needs a name of at most 100 characters")
		return
	}
	if !defaultRoles[role] {
		writeError(w, http.StatusBadRequest, "invalid", "the default role must be none, viewer or editor")
		return
	}
	if err := s.Store.UpdateWorkspace(r.Context(), rq.WS.ID, name, role); err != nil {
		fail(w, err)
		return
	}
	rq.WS.Name, rq.WS.DefaultRole = name, role
	s.accessChanged(rq.WS.ID)
	writeJSON(w, http.StatusOK, map[string]any{"workspace": rq.WS})
}

// ---- the installation's administrators ---------------------------------------

func (s *Server) instanceAdmin(w http.ResponseWriter, r *http.Request, u *store.User, change bool) bool {
	if !u.IsAdmin {
		writeError(w, http.StatusForbidden, "forbidden", "only an administrator of the installation can do this")
		return false
	}
	if scope, _ := r.Context().Value(scopeKey).(string); change && scope != "write" {
		writeError(w, http.StatusForbidden, "forbidden", "this token may not make changes; use one with the scope \"write\"")
		return false
	}
	return true
}

func (s *Server) handleListPeople(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !s.instanceAdmin(w, r, u, false) {
		return
	}
	people, err := s.Store.People(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"people": people})
}

func (s *Server) handleSetInstanceAdmin(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !s.instanceAdmin(w, r, u, true) {
		return
	}
	var in struct {
		Admin bool `json:"admin"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := s.Store.SetInstanceAdmin(r.Context(), r.PathValue("id"), in.Admin)
	if errors.Is(err, store.ErrConfiguredAdmin) {
		writeError(w, http.StatusConflict, "configured_admin", "This administrator is named in the server's configuration (SEEALSO_ADMIN_EMAILS). Remove them there and restart the server.")
		return
	}
	if errors.Is(err, store.ErrLastAdmin) {
		writeError(w, http.StatusConflict, "last_admin", "There must be at least one administrator. Make someone else one first.")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.accessChanged("")
	s.handleListPeople(w, r, u)
}

// handleSetDisabled deactivates an account, or lets it in again.
func (s *Server) handleSetDisabled(w http.ResponseWriter, r *http.Request, u *store.User) {
	if !s.instanceAdmin(w, r, u, true) {
		return
	}
	var in struct {
		Disabled bool `json:"disabled"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	err := s.Store.SetDisabled(r.Context(), r.PathValue("id"), in.Disabled)
	if errors.Is(err, store.ErrDisableAdmin) {
		writeError(w, http.StatusConflict, "admin", "Administrators of the installation cannot be deactivated. Make them stop being one first.")
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	s.accessChanged("")
	s.handleListPeople(w, r, u)
}

// accessChanged tells open pages of the workspace (or of every workspace, for
// "") that roles changed, after closing the live connections of people who
// can no longer see it.
func (s *Server) accessChanged(wsID string) {
	ctx := context.Background()
	s.closeWithoutAccess(ctx, wsID)
	s.hub.mu.Lock()
	clients := make([]*client, 0, len(s.hub.clients))
	for c := range s.hub.clients {
		if wsID == "" || c.wsID == wsID {
			clients = append(clients, c)
		}
	}
	s.hub.mu.Unlock()

	notified := map[string]bool{}
	for _, c := range clients {
		role := ""
		if u, err := s.Store.UserByID(ctx, c.userID); err == nil && !s.Store.UserDisabled(ctx, c.userID) {
			if ws, err := s.Store.WorkspaceByID(ctx, c.wsID); err == nil {
				role, _ = s.Store.Role(ctx, u, ws)
			}
		}
		s.hub.mu.Lock()
		c.role = role
		s.hub.mu.Unlock()
		if role == "" {
			c.conn.Close(4403, "no access")
		}
		notified[c.wsID] = true
	}
	for id := range notified {
		s.hub.broadcast(id, map[string]any{"type": "access"})
	}
}
