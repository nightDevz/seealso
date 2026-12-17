// Command seealso runs the SeeAlso server.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"see-also/internal/core"
	"see-also/internal/mcpserver"
	"see-also/internal/media"
	"see-also/internal/review"
	"see-also/internal/server"
	"see-also/internal/store"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// devDatabaseURL is the Postgres from docker-compose.yml, used when no
// database setting is given at all.
const devDatabaseURL = "postgres://seealso:seealso-dev-only@127.0.0.1:55490/seealso?sslmode=disable"

// databaseURL builds the Postgres connection string. SEEALSO_DATABASE_URL, if
// set, is the starting point; SEEALSO_DATABASE_HOST, _PORT, _NAME, _USER,
// _PASSWORD and _SSLMODE replace the matching part of it, so a password can
// come from a secret of its own and needs no escaping. With parts but no URL,
// the parts alone are used (port 5432, user and database "seealso"). With
// nothing set, it is the development database.
func databaseURL(getenv func(string) string) (string, error) {
	part := func(name string) string { return strings.TrimSpace(getenv("SEEALSO_DATABASE_" + name)) }
	host, port, name, user, sslmode := part("HOST"), part("PORT"), part("NAME"), part("USER"), part("SSLMODE")
	password := getenv("SEEALSO_DATABASE_PASSWORD") // kept as given: spaces may belong to it
	raw := strings.TrimSpace(getenv("SEEALSO_DATABASE_URL"))
	if host == "" && port == "" && name == "" && user == "" && password == "" && sslmode == "" {
		if raw == "" {
			return devDatabaseURL, nil
		}
		return raw, nil
	}
	if raw == "" {
		raw = "postgres://seealso@localhost:5432/seealso"
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", errors.New("SEEALSO_DATABASE_URL must look like postgres://user@host:5432/name when SEEALSO_DATABASE_HOST, _PORT, _NAME, _USER, _PASSWORD or _SSLMODE is also set")
	}
	if host != "" || port != "" {
		h, p := u.Hostname(), u.Port()
		if host != "" {
			h = host
		}
		if port != "" {
			if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("SEEALSO_DATABASE_PORT %q is not a port number", port)
			}
			p = port
		}
		if p == "" {
			p = "5432"
		}
		u.Host = net.JoinHostPort(h, p)
	}
	if user != "" || password != "" {
		uname := u.User.Username()
		if user != "" {
			uname = user
		}
		if password != "" {
			u.User = url.UserPassword(uname, password)
		} else if pw, ok := u.User.Password(); ok {
			u.User = url.UserPassword(uname, pw)
		} else {
			u.User = url.User(uname)
		}
	}
	if name != "" {
		u.Path, u.RawPath = "/"+name, ""
	}
	if sslmode != "" {
		q := u.Query()
		q.Set("sslmode", sslmode)
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

func main() {
	// git runs this binary as the pre-receive hook of every push.
	if len(os.Args) > 1 && os.Args[1] == review.HookArg {
		os.Exit(review.RunHook(os.Args[2:], os.Stdin, os.Stderr))
	}
	if err := run(); err != nil {
		slog.Error("seealso stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	addr := env("SEEALSO_ADDR", "127.0.0.1:7480")
	dataDir := env("SEEALSO_DATA_DIR", "data")
	dbURL, err := databaseURL(os.Getenv)
	if err != nil {
		return err
	}
	cfg := server.Config{
		PublicURL:          env("SEEALSO_PUBLIC_URL", "http://localhost:7480"),
		DevLogin:           os.Getenv("SEEALSO_DEV_LOGIN") == "true",
		GoogleClientID:     os.Getenv("SEEALSO_GOOGLE_CLIENT_ID"),
		GoogleClientSecret: os.Getenv("SEEALSO_GOOGLE_CLIENT_SECRET"),
		GoogleDomain:       os.Getenv("SEEALSO_GOOGLE_DOMAIN"),
		FigmaEmbeds:        os.Getenv("SEEALSO_FIGMA_EMBEDS") != "false",
		MakerCredit:        os.Getenv("SEEALSO_MAKER_CREDIT") != "false",
		WebDir:             env("SEEALSO_WEB_DIR", "web/dist"),
	}
	if origins := os.Getenv("SEEALSO_ALLOWED_ORIGINS"); origins != "" {
		cfg.AllowedOrigins = strings.Split(origins, ",")
	}
	if _, err := os.Stat(filepath.Join(cfg.WebDir, "index.html")); err != nil {
		cfg.WebDir = ""
	}
	admins, err := adminEmails(os.Getenv("SEEALSO_ADMIN_EMAILS"), cfg.GoogleDomain)
	if err != nil {
		return err
	}
	if !cfg.DevLogin && cfg.GoogleClientID == "" {
		return errors.New("nobody could sign in: set SEEALSO_GOOGLE_CLIENT_ID and SEEALSO_GOOGLE_CLIENT_SECRET, or SEEALSO_DEV_LOGIN=true for development")
	}

	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return err
	}
	secret, err := loadSecret(dataDir)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer st.Close()
	st.AdminEmails = admins
	if err := st.EnsureAdmins(ctx); err != nil {
		return err
	}
	c, err := core.New(st, dataDir, secret)
	if err != nil {
		return err
	}
	if mb := os.Getenv("SEEALSO_MAX_UPLOAD_MB"); mb != "" {
		n, err := strconv.ParseInt(mb, 10, 64)
		if err != nil || n <= 0 {
			return errors.New("SEEALSO_MAX_UPLOAD_MB must be a number of megabytes")
		}
		core.MaxUpload = n << 20
	}
	if endpoint := os.Getenv("SEEALSO_S3_ENDPOINT"); endpoint != "" {
		insecure := strings.HasPrefix(endpoint, "http://")
		endpoint = strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
		s3, err := media.NewS3(ctx, media.S3Config{
			Endpoint:  strings.TrimRight(endpoint, "/"),
			Bucket:    env("SEEALSO_S3_BUCKET", "seealso"),
			Region:    os.Getenv("SEEALSO_S3_REGION"),
			AccessKey: os.Getenv("SEEALSO_S3_ACCESS_KEY"),
			SecretKey: os.Getenv("SEEALSO_S3_SECRET_KEY"),
			Insecure:  insecure,
		})
		if err != nil {
			return fmt.Errorf("media store: %w", err)
		}
		c.Media = s3
	}
	c.Kroki = strings.TrimRight(os.Getenv("SEEALSO_KROKI_URL"), "/")
	c.AllowPrivateRemotes = os.Getenv("SEEALSO_ALLOW_PRIVATE_REMOTES") == "true"
	if cfg.GoogleClientID != "" {
		c.Google = &core.GoogleConfig{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			TokenURL: "https://oauth2.googleapis.com/token", APIBase: "https://www.googleapis.com"}
		every := 5 * time.Minute
		if v := os.Getenv("SEEALSO_GOOGLE_REFRESH"); v != "" {
			if every, err = time.ParseDuration(v); err != nil || every < time.Minute {
				return errors.New("SEEALSO_GOOGLE_REFRESH must be a duration of at least 1m, for example 5m")
			}
		}
		go func() {
			for t := time.NewTicker(every); ; {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					func() {
						defer core.LogPanic("refreshing Google Docs")
						c.RefreshGoogleDocs(ctx)
					}()
				}
			}
		}()
	}
	if err := c.EnsureIndexed(ctx); err != nil {
		return fmt.Errorf("indexing: %w", err)
	}
	srv, err := server.New(c, cfg)
	if err != nil {
		return err
	}
	srv.MCP = mcpserver.Handler(c, publicHosts(cfg.PublicURL, cfg.AllowedOrigins)...)

	httpServer := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdown)
	}()
	slog.Info("seealso is running", "address", addr, "url", cfg.PublicURL, "dev_login", cfg.DevLogin, "configured_admins", len(admins), "figma_embeds", cfg.FigmaEmbeds, "google", cfg.GoogleClientID != "", "web", cfg.WebDir != "",
		"media", c.Media.Name(), "kroki", c.Kroki != "", "google_docs", c.Google != nil)
	if err := httpServer.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	c.Wait()
	return nil
}

// loadSecret returns the 32-byte key that encrypts stored access tokens. It
// comes from SEEALSO_SECRET_KEY (base64) or, failing that, from a key file
// created in the data directory on first start.
// adminEmails reads SEEALSO_ADMIN_EMAILS: the installation's administrators,
// set before anyone signs in. Each must be able to sign in, so with a Google
// domain set, each must be in it.
func adminEmails(list, domain string) ([]string, error) {
	var out []string
	for _, e := range strings.Split(list, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		at := strings.LastIndex(e, "@")
		if at < 1 || at == len(e)-1 || strings.ContainsAny(e, " <>") {
			return nil, fmt.Errorf("SEEALSO_ADMIN_EMAILS: %q is not an email address", e)
		}
		if domain != "" && e[at+1:] != strings.ToLower(domain) {
			return nil, fmt.Errorf("SEEALSO_ADMIN_EMAILS: %s could not sign in, because only accounts of %s can (SEEALSO_GOOGLE_DOMAIN)", e, domain)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

func loadSecret(dataDir string) ([]byte, error) {
	if v := os.Getenv("SEEALSO_SECRET_KEY"); v != "" {
		key, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(key) != 32 {
			return nil, errors.New("SEEALSO_SECRET_KEY must be 32 bytes, base64-encoded (for example from `openssl rand -base64 32`)")
		}
		return key, nil
	}
	path := filepath.Join(dataDir, "secret.key")
	if data, err := os.ReadFile(path); err == nil {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("%s is damaged", path)
		}
		return key, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(key)+"\n"), 0o600)
}

// publicHosts lists the host names in the public URL and allowed origins:
// the names a proxy in front of the server forwards requests under.
func publicHosts(publicURL string, origins []string) []string {
	var hosts []string
	for _, raw := range append([]string{publicURL}, origins...) {
		if u, err := url.Parse(strings.TrimSpace(raw)); err == nil && u.Host != "" {
			hosts = append(hosts, u.Host)
		}
	}
	return hosts
}
