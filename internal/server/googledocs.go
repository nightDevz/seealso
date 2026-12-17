package server

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2"

	"see-also/internal/core"
	"see-also/internal/store"
)

// Letting the app read someone's Google Docs: a second, separate consent
// after sign-in, asked for only when someone first links a doc. It uses the
// same OAuth client and the same redirect address as sign-in.

const (
	driveCookie = "seealso_drive_state"
	driveScope  = "https://www.googleapis.com/auth/drive.readonly"
)

// safeReturn keeps the person on this site after the detour through Google.
// It must be a path on this site: browsers drop tabs and line breaks from
// addresses, so "/\t/evil.example" would otherwise become "//evil.example".
func safeReturn(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.Contains(p, "\\") {
		return "/"
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	if u, err := url.Parse(p); err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return p
}

func (s *Server) handleDriveStart(w http.ResponseWriter, r *http.Request, user *store.User) {
	if s.google == nil {
		writeError(w, http.StatusNotFound, "not_found", "Google is not configured on this server")
		return
	}
	if err := s.google.setup(r.Context()); err != nil {
		fail(w, err)
		return
	}
	buf := make([]byte, 24)
	rand.Read(buf)
	state := base64.RawURLEncoding.EncodeToString(buf)
	value := state + "|" + url.QueryEscape(safeReturn(r.URL.Query().Get("return")))
	http.SetCookie(w, &http.Cookie{Name: driveCookie, Value: value, Path: "/api/auth/google", HttpOnly: true, MaxAge: 600,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.Cfg.PublicURL, "https://")})
	cfg := *s.google.config
	cfg.Scopes = append(append([]string{}, cfg.Scopes...), driveScope)
	opts := []oauth2.AuthCodeOption{oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"),
		oauth2.SetAuthURLParam("include_granted_scopes", "true"), oauth2.SetAuthURLParam("login_hint", user.Email)}
	if s.Cfg.GoogleDomain != "" {
		opts = append(opts, oauth2.SetAuthURLParam("hd", s.Cfg.GoogleDomain))
	}
	http.Redirect(w, r, cfg.AuthCodeURL(state, opts...), http.StatusFound)
}

// driveCallback finishes the consent for Drive. It reports false if this
// callback is not one (then it is a sign-in).
func (s *Server) driveCallback(w http.ResponseWriter, r *http.Request) bool {
	cookie, err := r.Cookie(driveCookie)
	if err != nil || cookie.Value == "" {
		return false
	}
	state, ret, _ := strings.Cut(cookie.Value, "|")
	if state != r.URL.Query().Get("state") {
		return false
	}
	http.SetCookie(w, &http.Cookie{Name: driveCookie, Path: "/api/auth/google", MaxAge: -1})
	back, _ := url.QueryUnescape(ret)
	back = safeReturn(back)
	done := func(outcome string) {
		sep := "?"
		if strings.Contains(back, "?") {
			sep = "&"
		}
		http.Redirect(w, r, back+sep+"google="+outcome, http.StatusFound)
	}
	user, _ := s.authenticate(r)
	if user == nil {
		signInFailed(w, r, "expired")
		return true
	}
	if r.URL.Query().Get("error") != "" {
		done("declined")
		return true
	}
	token, err := s.google.config.Exchange(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		done("declined")
		return true
	}
	granted, _ := token.Extra("scope").(string)
	if token.RefreshToken == "" || !strings.Contains(granted, driveScope) {
		done("declined")
		return true
	}
	raw, _ := token.Extra("id_token").(string)
	idToken, err := s.google.verifier.Verify(r.Context(), raw)
	var claims struct {
		Email string `json:"email"`
	}
	if err != nil || idToken.Claims(&claims) != nil {
		done("declined")
		return true
	}
	// The Drive must be the person's own work account, not another one they are signed in to.
	if !strings.EqualFold(claims.Email, user.Email) {
		done("wrong_account")
		return true
	}
	if err := s.Core.SaveGoogleGrant(r.Context(), user, claims.Email, token.RefreshToken); err != nil {
		fail(w, err)
		return true
	}
	done("connected")
	return true
}

// googleFail answers the errors that linking and refreshing share.
func (s *Server) googleFail(w http.ResponseWriter, err error, back string) {
	var gerr *core.GoogleError
	switch {
	case errors.Is(err, core.ErrGoogleGrant):
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"error": apiError{"google_grant", err.Error()},
			"start": "/api/google/drive/start?return=" + url.QueryEscape(safeReturn(back)),
		})
	case errors.Is(err, core.ErrGoogleOff):
		writeError(w, http.StatusNotImplemented, "google_off", "Google Docs cannot be linked: this server has no Google sign-in configured.")
	case errors.As(err, &gerr):
		writeError(w, http.StatusBadGateway, "google", gerr.Message)
	default:
		fail(w, err)
	}
}

func (s *Server) handleLinkGoogleDoc(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct{ Folder, URL, Return string }
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.Core.LinkGoogleDoc(r.Context(), rq.WS, rq.User, in.Folder, in.URL)
	if err != nil {
		s.googleFail(w, err, in.Return)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"path": p})
}

func (s *Server) handleRefreshGoogleDoc(w http.ResponseWriter, r *http.Request, rq request) {
	var in struct {
		Path     string
		TakeOver bool `json:"take_over"`
		Return   string
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.TakeOver {
		if err := s.Core.TakeOverGoogleDoc(r.Context(), rq.WS, rq.User, in.Path); err != nil {
			s.googleFail(w, err, in.Return)
			return
		}
	}
	doc, err := s.Store.GetDoc(r.Context(), rq.WS.ID, in.Path)
	if err != nil || doc.GoogleDoc == "" {
		writeError(w, http.StatusBadRequest, "invalid", in.Path+" is not a copy of a Google Doc")
		return
	}
	changed, err := s.Core.RefreshGoogleDoc(r.Context(), rq.WS, doc.GoogleDoc, true)
	if err != nil {
		s.googleFail(w, err, in.Return)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changed": changed})
}
