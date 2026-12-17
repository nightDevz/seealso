package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"see-also/internal/store"
)

// Sign-in with Google. With GoogleDomain set, only accounts of that Google
// Workspace domain get in.
type googleAuth struct {
	server   *Server
	once     sync.Once
	err      error
	config   *oauth2.Config
	verifier *oidc.IDTokenVerifier
}

const stateCookie = "seealso_oauth_state"

func (g *googleAuth) setup(ctx context.Context) error {
	g.once.Do(func() {
		provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
		if err != nil {
			g.err = err
			return
		}
		cfg := g.server.Cfg
		g.config = &oauth2.Config{
			ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			RedirectURL: cfg.PublicURL + "/api/auth/google/callback",
			Endpoint:    provider.Endpoint(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
		}
		g.verifier = provider.Verifier(&oidc.Config{ClientID: cfg.GoogleClientID})
	})
	return g.err
}

func (s *Server) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if s.google == nil {
		writeError(w, http.StatusNotFound, "not_found", "Google sign-in is not configured")
		return
	}
	if err := s.google.setup(r.Context()); err != nil {
		fail(w, err)
		return
	}
	buf := make([]byte, 24)
	rand.Read(buf)
	state := base64.RawURLEncoding.EncodeToString(buf)
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: state, Path: "/api/auth/google", HttpOnly: true, MaxAge: 600,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(s.Cfg.PublicURL, "https://")})
	var opts []oauth2.AuthCodeOption
	if s.Cfg.GoogleDomain != "" {
		opts = append(opts, oauth2.SetAuthURLParam("hd", s.Cfg.GoogleDomain))
	}
	http.Redirect(w, r, s.google.config.AuthCodeURL(state, opts...), http.StatusFound)
}

func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	if s.google == nil {
		writeError(w, http.StatusNotFound, "not_found", "Google sign-in is not configured")
		return
	}
	if err := s.google.setup(r.Context()); err != nil {
		fail(w, err)
		return
	}
	if s.driveCallback(w, r) {
		return
	}
	cookie, err := r.Cookie(stateCookie)
	if err != nil || cookie.Value == "" || cookie.Value != r.URL.Query().Get("state") {
		signInFailed(w, r, "expired")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Path: "/api/auth/google", MaxAge: -1})
	token, err := s.google.config.Exchange(r.Context(), r.URL.Query().Get("code"))
	if err != nil {
		signInFailed(w, r, "rejected")
		return
	}
	raw, _ := token.Extra("id_token").(string)
	idToken, err := s.google.verifier.Verify(r.Context(), raw)
	if err != nil {
		signInFailed(w, r, "rejected")
		return
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
		HostedDomain  string `json:"hd"`
	}
	if err := idToken.Claims(&claims); err != nil || claims.Email == "" || !claims.EmailVerified {
		signInFailed(w, r, "unverified")
		return
	}
	// The hd parameter on the way out is only a hint; the claim on the way back is the check.
	if s.Cfg.GoogleDomain != "" && !strings.EqualFold(claims.HostedDomain, s.Cfg.GoogleDomain) {
		signInFailed(w, r, "domain")
		return
	}
	u, err := s.Store.UpsertUser(r.Context(), claims.Email, claims.Name)
	if errors.Is(err, store.ErrDisabled) {
		signInFailed(w, r, "disabled")
		return
	}
	if err == nil {
		err = s.setSession(w, r, u)
	}
	if err != nil {
		fail(w, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

// signInFailed sends the person back to the sign-in page, which explains the
// reason. Only a short code travels in the address, never free text.
func signInFailed(w http.ResponseWriter, r *http.Request, reason string) {
	http.Redirect(w, r, "/?error="+reason, http.StatusFound)
}
