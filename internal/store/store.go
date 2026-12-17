// Package store holds everything that is not content: people, permissions,
// live drafts, the search index and sync state. Content lives in git.
package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"see-also/internal/markdown"
)

//go:embed migrations/*.sql
var migrations embed.FS

var ErrNotFound = errors.New("not found")

type Store struct {
	Pool *pgxpool.Pool
	// AdminEmails are the installation's administrators named in the server's
	// configuration (SEEALSO_ADMIN_EMAILS), in lower case. When set, nobody
	// else becomes one by signing in first, and these cannot be removed.
	AdminEmails []string
}

func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database: %w", err)
	}
	s := &Store{Pool: pool}
	if err := s.migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() { s.Pool.Close() }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.Pool.Exec(ctx, `create table if not exists schema_migrations (version text primary key, applied_at timestamptz not null default now())`); err != nil {
		return err
	}
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		var done bool
		if err := s.Pool.QueryRow(ctx, `select exists(select 1 from schema_migrations where version = $1)`, version).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := tx.Exec(ctx, `insert into schema_migrations (version) values ($1)`, version); err != nil {
			tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ---- users, sessions, tokens -------------------------------------------------

type User struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"is_admin"`
}

// UpsertUser finds or creates the user with this email. Without AdminEmails,
// the first user ever created becomes the instance admin; with them, the
// people they name are admins and nobody else is made one.
// A deactivated account gets ErrDisabled.
func (s *Store) UpsertUser(ctx context.Context, email, name string) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if name == "" {
		name = email
	}
	u := &User{}
	var disabled bool
	err := s.Pool.QueryRow(ctx, `
		insert into users (email, name, is_admin)
		values ($1, $2, case when cardinality($3::text[]) > 0 then $1 = any($3) else not exists (select 1 from users) end)
		on conflict (email) do update set name = excluded.name, is_admin = users.is_admin or users.email = any($3)
		returning id, email, name, is_admin, disabled_at is not null`, email, name, s.adminEmails()).Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin, &disabled)
	if err == nil && disabled {
		return nil, ErrDisabled
	}
	return u, err
}

// ErrDisabled: an administrator deactivated the account.
var ErrDisabled = errors.New("this account has been deactivated")

func (s *Store) adminEmails() []string {
	if s.AdminEmails == nil {
		return []string{}
	}
	return s.AdminEmails
}

// IsConfiguredAdmin tells whether the email is named in AdminEmails.
func (s *Store) IsConfiguredAdmin(email string) bool {
	return slices.Contains(s.AdminEmails, strings.ToLower(email))
}

// EnsureAdmins makes the people named in AdminEmails administrators of the
// installation, creating their accounts if they have not signed in yet. Their
// name is filled in when they first sign in.
func (s *Store) EnsureAdmins(ctx context.Context) error {
	if len(s.AdminEmails) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `
		insert into users (email, name, is_admin) select e, e, true from unnest($1::text[]) as e
		on conflict (email) do update set is_admin = true`, s.AdminEmails)
	return err
}

func newSecret(prefix string) (token string, hash []byte, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", nil, err
	}
	token = prefix + base64.RawURLEncoding.EncodeToString(buf)
	return token, hashToken(token), nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) CreateSession(ctx context.Context, userID string, ttl time.Duration) (string, error) {
	token, hash, err := newSecret("")
	if err != nil {
		return "", err
	}
	_, err = s.Pool.Exec(ctx, `insert into sessions (token_hash, user_id, expires_at) values ($1, $2, $3)`, hash, userID, time.Now().Add(ttl))
	if err == nil {
		_, err = s.Pool.Exec(ctx, `update users set signed_in_at = now() where id = $1`, userID)
	}
	return token, err
}

func (s *Store) UserByID(ctx context.Context, id string) (*User, error) {
	u := &User{}
	err := s.Pool.QueryRow(ctx, `select id, email, name, is_admin from users where id = $1`, id).Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin)
	return u, notFound(err)
}

func (s *Store) UserBySession(ctx context.Context, token string) (*User, error) {
	u := &User{}
	err := s.Pool.QueryRow(ctx, `
		select u.id, u.email, u.name, u.is_admin from sessions s join users u on u.id = s.user_id
		where s.token_hash = $1 and s.expires_at > now() and u.disabled_at is null`, hashToken(token)).Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin)
	return u, notFound(err)
}

func (s *Store) DeleteSession(ctx context.Context, token string) error {
	_, err := s.Pool.Exec(ctx, `delete from sessions where token_hash = $1`, hashToken(token))
	return err
}

// APIToken scopes: "read" may only read, "propose" may also write to
// proposals, "write" may do whatever its owner may.
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Scope      string     `json:"scope"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

// CreateToken returns the token once; only its hash is stored.
func (s *Store) CreateToken(ctx context.Context, userID, name, scope string) (string, *APIToken, error) {
	token, hash, err := newSecret("sa_")
	if err != nil {
		return "", nil, err
	}
	t := &APIToken{Name: name, Scope: scope}
	err = s.Pool.QueryRow(ctx, `insert into api_tokens (user_id, name, scope, token_hash) values ($1, $2, $3, $4) returning id, created_at`,
		userID, name, scope, hash).Scan(&t.ID, &t.CreatedAt)
	return token, t, err
}

// UserByToken returns the token's owner and the token itself.
func (s *Store) UserByToken(ctx context.Context, token string) (*User, *APIToken, error) {
	u, t := &User{}, &APIToken{}
	err := s.Pool.QueryRow(ctx, `
		update api_tokens t set last_used_at = now() from users u
		where t.token_hash = $1 and u.id = t.user_id and u.disabled_at is null
		returning u.id, u.email, u.name, u.is_admin, t.id, t.name, t.scope`, hashToken(token)).
		Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin, &t.ID, &t.Name, &t.Scope)
	return u, t, notFound(err)
}

func (s *Store) ListTokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.Pool.Query(ctx, `select id, name, scope, created_at, last_used_at from api_tokens where user_id = $1 order by created_at`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (APIToken, error) {
		var t APIToken
		return t, row.Scan(&t.ID, &t.Name, &t.Scope, &t.CreatedAt, &t.LastUsedAt)
	})
}

func (s *Store) DeleteToken(ctx context.Context, userID, id string) error {
	_, err := s.Pool.Exec(ctx, `delete from api_tokens where id = $1 and user_id = $2`, id, userID)
	return err
}

// ---- workspaces ---------------------------------------------------------------

type Workspace struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	DefaultRole string `json:"default_role"`
	Role        string `json:"role,omitempty"` // the asking user's role
}

func (s *Store) CreateWorkspace(ctx context.Context, slug, name string) (*Workspace, error) {
	w := &Workspace{}
	err := s.Pool.QueryRow(ctx, `insert into workspaces (slug, name) values ($1, $2) returning id, slug, name, default_role`,
		slug, name).Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultRole)
	return w, err
}

func (s *Store) WorkspaceBySlug(ctx context.Context, slug string) (*Workspace, error) {
	w := &Workspace{}
	err := s.Pool.QueryRow(ctx, `select id, slug, name, default_role from workspaces where slug = $1`, slug).
		Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultRole)
	return w, notFound(err)
}

func (s *Store) WorkspaceByID(ctx context.Context, id string) (*Workspace, error) {
	w := &Workspace{}
	err := s.Pool.QueryRow(ctx, `select id, slug, name, default_role from workspaces where id = $1`, id).
		Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultRole)
	return w, notFound(err)
}

func (s *Store) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	rows, err := s.Pool.Query(ctx, `select id, slug, name, default_role from workspaces order by name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Workspace, error) {
		var w Workspace
		return w, row.Scan(&w.ID, &w.Slug, &w.Name, &w.DefaultRole)
	})
}

// Role returns the user's role in the workspace: admin, editor, viewer or "".
func (s *Store) Role(ctx context.Context, u *User, w *Workspace) (string, error) {
	if u.IsAdmin {
		return "admin", nil
	}
	var role string
	err := s.Pool.QueryRow(ctx, `select role from memberships where workspace_id = $1 and user_id = $2`, w.ID, u.ID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		role = w.DefaultRole
	} else if err != nil {
		return "", err
	}
	if role == "none" {
		return "", nil // removed from it, or not a member of a workspace closed to others
	}
	return role, nil
}

// ---- drafts ---------------------------------------------------------------------

type Draft struct {
	Path         string     `json:"path"`
	BaseCommit   string     `json:"base_commit"`
	Content      string     `json:"content"`
	Conflicts    int        `json:"conflicts"`
	EditorID     *string    `json:"-"`
	EditorName   *string    `json:"-"`
	EditorSeenAt *time.Time `json:"-"`
	Exclusive    bool       `json:"-"` // the editor holds it alone (source editing, clashes)
	UpdatedAt    time.Time  `json:"updated_at"`
}

const draftColumns = `d.path, d.base_commit, d.content, d.conflicts, d.editor_id, u.name, d.editor_seen_at, d.exclusive, d.updated_at`

func scanDraft(row pgx.Row) (*Draft, error) {
	d := &Draft{}
	err := row.Scan(&d.Path, &d.BaseCommit, &d.Content, &d.Conflicts, &d.EditorID, &d.EditorName, &d.EditorSeenAt, &d.Exclusive, &d.UpdatedAt)
	return d, notFound(err)
}

func (s *Store) GetDraft(ctx context.Context, wsID, path string) (*Draft, error) {
	return scanDraft(s.Pool.QueryRow(ctx, `select `+draftColumns+` from drafts d left join users u on u.id = d.editor_id
		where d.workspace_id = $1 and d.branch = 'main' and d.path = $2`, wsID, path))
}

func (s *Store) ListDrafts(ctx context.Context, wsID string) ([]*Draft, error) {
	rows, err := s.Pool.Query(ctx, `select `+draftColumns+` from drafts d left join users u on u.id = d.editor_id
		where d.workspace_id = $1 and d.branch = 'main' order by d.path`, wsID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Draft, error) { return scanDraft(row) })
}

// PutDraft writes the draft and makes userID its editor, alone if exclusive.
func (s *Store) PutDraft(ctx context.Context, wsID, path, baseCommit, content string, conflicts int, userID string, exclusive bool) error {
	_, err := s.Pool.Exec(ctx, `
		insert into drafts (workspace_id, path, base_commit, content, conflicts, editor_id, editor_seen_at, exclusive, updated_at)
		values ($1, $2, $3, $4, $5, $6, now(), $7, now())
		on conflict (workspace_id, branch, path) do update set
			base_commit = excluded.base_commit, content = excluded.content, conflicts = excluded.conflicts,
			editor_id = excluded.editor_id, editor_seen_at = now(), exclusive = excluded.exclusive, updated_at = now()`,
		wsID, path, baseCommit, content, conflicts, userID, exclusive)
	return err
}

func (s *Store) DeleteDraft(ctx context.Context, wsID, path string) error {
	_, err := s.Pool.Exec(ctx, `delete from drafts where workspace_id = $1 and branch = 'main' and path = $2`, wsID, path)
	return err
}

// MoveDraft gives the draft of one path to another, with the content and base
// it has there. Whoever wrote it stays its editor.
func (s *Store) MoveDraft(ctx context.Context, wsID, from, to, baseCommit, content string, conflicts int) error {
	if err := s.DeleteDraft(ctx, wsID, to); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `update drafts set path = $3, base_commit = $4, content = $5, conflicts = $6
		where workspace_id = $1 and branch = 'main' and path = $2`, wsID, from, to, baseCommit, content, conflicts)
	return err
}

// TouchDraft records that userID is still editing path.
func (s *Store) TouchDraft(ctx context.Context, wsID, path, userID string) error {
	_, err := s.Pool.Exec(ctx, `update drafts set editor_seen_at = now()
		where workspace_id = $1 and branch = 'main' and path = $2 and editor_id = $3`, wsID, path, userID)
	return err
}

// ReleaseDrafts lets go of every edit lock userID holds in the workspace,
// keeping the draft contents.
func (s *Store) ReleaseDrafts(ctx context.Context, wsID, userID string) error {
	_, err := s.Pool.Exec(ctx, `update drafts set editor_seen_at = null, exclusive = false where workspace_id = $1 and editor_id = $2`, wsID, userID)
	return err
}

// ---- search index -----------------------------------------------------------------

type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	ID    string `json:"id"`
}

type Link struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

type Doc struct {
	Path     string    `json:"path"`
	Title    string    `json:"title"`
	NavOrder *int      `json:"nav_order,omitempty"`
	Headings []Heading `json:"headings,omitempty"`
	Links    []Link    `json:"links,omitempty"`
	Body     string    `json:"-"`
	// GoogleDoc is the Google file id of a page that is a copy of a Google Doc.
	GoogleDoc string `json:"google_doc,omitempty"`
	// Summary is the front matter's summary. SummaryStale: the text changed
	// since the summary was written or last confirmed.
	Summary      string `json:"summary"`
	SummaryStale bool   `json:"summary_stale,omitempty"`
	BodyHash     string `json:"-"`
	Words        int    `json:"words"`
	// Covers is the code the document describes, from its front matter.
	// CodeChanged: some of that code changed after the document was last updated.
	Covers      []string `json:"covers,omitempty"`
	CodeChanged bool     `json:"code_changed,omitempty"`
	// Provides and Consumes: the interfaces the page's service provides
	// ("name [code...]") and those it depends on.
	Provides []string `json:"provides,omitempty"`
	Consumes []string `json:"consumes,omitempty"`
	// Designs are the Figma designs the page pins.
	Designs []markdown.DesignRef `json:"designs,omitempty"`
}

func (s *Store) PutDoc(ctx context.Context, wsID string, d *Doc) error {
	headings, _ := json.Marshal(nonNil(d.Headings))
	links, _ := json.Marshal(nonNil(d.Links))
	// Postgres text cannot hold NUL bytes.
	body := strings.ReplaceAll(d.Body, "\x00", "")
	covers, _ := json.Marshal(nonNil(d.Covers))
	provides, _ := json.Marshal(nonNil(d.Provides))
	consumes, _ := json.Marshal(nonNil(d.Consumes))
	designs, _ := json.Marshal(nonNil(d.Designs))
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var before string
	known := tx.QueryRow(ctx, `select body_hash from doc_index where workspace_id = $1 and path = $2`, wsID, d.Path).Scan(&before) == nil
	// A summary is fresh when written: a new summary, or a new file, takes the
	// text's hash. Text changed under an unchanged summary keeps the old hash,
	// which makes the summary stale until someone writes or confirms it.
	// The text changing also answers any change to the code it covers.
	if _, err := tx.Exec(ctx, `
		insert into doc_index (workspace_id, path, title, nav_order, headings, links, body, google_doc, summary, body_hash, summary_hash, words, covers, provides, consumes, designs)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, case when $9 = '' then '' else $10 end, $11, $12, $13, $14, $15)
		on conflict (workspace_id, path) do update set
			title = excluded.title, nav_order = excluded.nav_order, headings = excluded.headings, links = excluded.links, body = excluded.body,
			google_doc = excluded.google_doc, summary = excluded.summary, body_hash = excluded.body_hash, words = excluded.words, covers = excluded.covers,
			provides = excluded.provides, consumes = excluded.consumes, designs = excluded.designs,
			summary_hash = case
				when excluded.summary = '' then ''
				when excluded.summary <> doc_index.summary or doc_index.summary_hash = '' then excluded.body_hash
				else doc_index.summary_hash end,
			text_changed_at = case when excluded.body_hash <> doc_index.body_hash then now() else doc_index.text_changed_at end`,
		wsID, d.Path, d.Title, d.NavOrder, headings, links, body, d.GoogleDoc, d.Summary, d.BodyHash, d.Words, covers, provides, consumes, designs); err != nil {
		return err
	}
	if known && before != d.BodyHash {
		if _, err := tx.Exec(ctx, `delete from doc_code_flags where workspace_id = $1 and path = $2`, wsID, d.Path); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// codeChangedSQL is true for a doc_index row with code changes not yet answered.
const codeChangedSQL = `exists (select 1 from doc_code_flags f where f.workspace_id = doc_index.workspace_id and f.path = doc_index.path)`

// ConfirmSummary records that the document's summary describes its current
// text, as an agent does by passing a summary when it saves.
func (s *Store) ConfirmSummary(ctx context.Context, wsID, path string) error {
	_, err := s.Pool.Exec(ctx, `update doc_index set summary_hash = body_hash where workspace_id = $1 and path = $2 and summary <> ''`, wsID, path)
	return err
}

// OverviewEntry is one file in a workspace's overview: enough for an agent
// to decide whether to read it.
type OverviewEntry struct {
	Path         string `json:"path"`
	Title        string `json:"title"`
	Summary      string `json:"summary,omitempty"`
	SummaryStale bool   `json:"summary_stale,omitempty"`
	Words        int    `json:"words,omitempty"`
	CodeChanged  bool   `json:"code_changed,omitempty"`
}

// Overview lists the indexed files under a folder, by path, with their
// summaries. truncated is true when there were more than limit.
func (s *Store) Overview(ctx context.Context, wsID, pathPrefix string, limit int) (entries []OverviewEntry, total int, err error) {
	rows, err := s.Pool.Query(ctx, `
		select path, title, summary, summary <> '' and summary_hash <> body_hash, words, `+codeChangedSQL+`, count(*) over ()
		from doc_index where workspace_id = $1 and (path like $2 || '/%' or $2 = '' or path = $2)
		order by path limit $3`, wsID, likeEscape(pathPrefix), limit)
	if err != nil {
		return nil, 0, err
	}
	entries, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (OverviewEntry, error) {
		var e OverviewEntry
		return e, row.Scan(&e.Path, &e.Title, &e.Summary, &e.SummaryStale, &e.Words, &e.CodeChanged, &total)
	})
	return nonNil(entries), total, err
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func (s *Store) DeleteDoc(ctx context.Context, wsID, path string) error {
	_, err := s.Pool.Exec(ctx, `
		with gone as (delete from doc_index where workspace_id = $1 and path = $2)
		delete from doc_code_flags where workspace_id = $1 and path = $2`, wsID, path)
	return err
}

func (s *Store) ClearDocs(ctx context.Context, wsID string) error {
	_, err := s.Pool.Exec(ctx, `delete from doc_index where workspace_id = $1`, wsID)
	return err
}

func (s *Store) GetDoc(ctx context.Context, wsID, path string) (*Doc, error) {
	d := &Doc{}
	var headings, links, covers, provides, consumes []byte
	err := s.Pool.QueryRow(ctx, `
		select path, title, nav_order, headings, links, body, google_doc, summary, summary <> '' and summary_hash <> body_hash, body_hash, words, covers, provides, consumes, `+codeChangedSQL+`
		from doc_index where workspace_id = $1 and path = $2`,
		wsID, path).Scan(&d.Path, &d.Title, &d.NavOrder, &headings, &links, &d.Body, &d.GoogleDoc, &d.Summary, &d.SummaryStale, &d.BodyHash, &d.Words, &covers, &provides, &consumes, &d.CodeChanged)
	if err != nil {
		return nil, notFound(err)
	}
	json.Unmarshal(headings, &d.Headings)
	json.Unmarshal(links, &d.Links)
	json.Unmarshal(covers, &d.Covers)
	json.Unmarshal(provides, &d.Provides)
	json.Unmarshal(consumes, &d.Consumes)
	return d, nil
}

// DocTitles returns title and order for every indexed file, for navigation.
func (s *Store) DocTitles(ctx context.Context, wsID string) (map[string]Doc, error) {
	rows, err := s.Pool.Query(ctx, `select path, title, nav_order, google_doc, summary, summary <> '' and summary_hash <> body_hash, `+codeChangedSQL+` from doc_index where workspace_id = $1`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Doc{}
	for rows.Next() {
		var d Doc
		if err := rows.Scan(&d.Path, &d.Title, &d.NavOrder, &d.GoogleDoc, &d.Summary, &d.SummaryStale, &d.CodeChanged); err != nil {
			return nil, err
		}
		out[d.Path] = d
	}
	return out, rows.Err()
}

// DocLinks returns the links of every indexed file, for link checking.
func (s *Store) DocLinks(ctx context.Context, wsID, prefix string) (map[string][]Link, error) {
	rows, err := s.Pool.Query(ctx, `select path, links from doc_index where workspace_id = $1 and path like $2 || '%' and links <> '[]'`, wsID, likeEscape(prefix))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Link{}
	for rows.Next() {
		var path string
		var raw []byte
		if err := rows.Scan(&path, &raw); err != nil {
			return nil, err
		}
		var links []Link
		json.Unmarshal(raw, &links)
		out[path] = links
	}
	return out, rows.Err()
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func (s *Store) IndexedCommit(ctx context.Context, wsID string) (string, error) {
	var commit string
	err := s.Pool.QueryRow(ctx, `select commit from index_state where workspace_id = $1`, wsID).Scan(&commit)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return commit, err
}

func (s *Store) SetIndexedCommit(ctx context.Context, wsID, commit string) error {
	_, err := s.Pool.Exec(ctx, `insert into index_state (workspace_id, commit) values ($1, $2)
		on conflict (workspace_id) do update set commit = excluded.commit`, wsID, commit)
	return err
}

type SearchHit struct {
	Path    string  `json:"path"`
	Title   string  `json:"title"`
	Summary string  `json:"summary,omitempty"`
	Snippet string  `json:"snippet"`
	Rank    float32 `json:"rank"`
}

// Search runs a full-text query. Snippets mark matches with « and ».
func (s *Store) Search(ctx context.Context, wsID, query, pathPrefix string, limit int) ([]SearchHit, error) {
	rows, err := s.Pool.Query(ctx, `
		with q as (select websearch_to_tsquery('english', $2) as en, websearch_to_tsquery('simple', $2) as simple)
		select d.path, d.title, d.summary,
			ts_headline('english', d.body, q.en, 'StartSel=«, StopSel=», MaxWords=30, MinWords=12, MaxFragments=2, FragmentDelimiter=" … "'),
			ts_rank(d.tsv, q.en) + ts_rank(d.tsv, q.simple) as rank
		from doc_index d, q
		where d.workspace_id = $1 and (d.tsv @@ q.en or d.tsv @@ q.simple) and d.path like $3 || '%'
		order by rank desc, d.path
		limit $4`, wsID, query, likeEscape(pathPrefix), limit)
	if err != nil {
		return nil, err
	}
	hits, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (SearchHit, error) {
		var h SearchHit
		return h, row.Scan(&h.Path, &h.Title, &h.Summary, &h.Snippet, &h.Rank)
	})
	return nonNil(hits), err
}

// ---- remotes ----------------------------------------------------------------------

type Remote struct {
	ID               string     `json:"id"`
	WorkspaceID      string     `json:"-"`
	Name             string     `json:"name"`
	URL              string     `json:"url"`
	Branch           string     `json:"branch"`
	Username         string     `json:"username"`
	TokenEncrypted   []byte     `json:"-"`
	HasToken         bool       `json:"has_token"`
	WebhookSecret    string     `json:"-"`
	LastSyncedCommit string     `json:"last_synced_commit"`
	LastStatus       string     `json:"last_status"`
	LastDetail       string     `json:"last_detail"`
	LastSyncedAt     *time.Time `json:"last_synced_at"`
}

const remoteColumns = `id, workspace_id, name, url, branch, username, token_encrypted, webhook_secret, last_synced_commit, last_status, last_detail, last_synced_at`

func scanRemote(row pgx.Row) (*Remote, error) {
	r := &Remote{}
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.URL, &r.Branch, &r.Username, &r.TokenEncrypted, &r.WebhookSecret,
		&r.LastSyncedCommit, &r.LastStatus, &r.LastDetail, &r.LastSyncedAt)
	r.HasToken = len(r.TokenEncrypted) > 0
	return r, notFound(err)
}

func (s *Store) CreateRemote(ctx context.Context, r *Remote) (*Remote, error) {
	return scanRemote(s.Pool.QueryRow(ctx, `
		insert into remotes (workspace_id, name, url, branch, username, token_encrypted, webhook_secret)
		values ($1, $2, $3, $4, $5, $6, $7) returning `+remoteColumns,
		r.WorkspaceID, r.Name, r.URL, r.Branch, r.Username, r.TokenEncrypted, r.WebhookSecret))
}

func (s *Store) ListRemotes(ctx context.Context, wsID string) ([]*Remote, error) {
	rows, err := s.Pool.Query(ctx, `select `+remoteColumns+` from remotes where workspace_id = $1 order by name`, wsID)
	if err != nil {
		return nil, err
	}
	remotes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Remote, error) { return scanRemote(row) })
	return nonNil(remotes), err
}

func (s *Store) GetRemote(ctx context.Context, id string) (*Remote, error) {
	return scanRemote(s.Pool.QueryRow(ctx, `select `+remoteColumns+` from remotes where id = $1`, id))
}

func (s *Store) DeleteRemote(ctx context.Context, wsID, id string) error {
	_, err := s.Pool.Exec(ctx, `delete from remotes where id = $1 and workspace_id = $2`, id, wsID)
	return err
}

func (s *Store) SetRemoteStatus(ctx context.Context, id, status, detail, syncedCommit string) error {
	_, err := s.Pool.Exec(ctx, `update remotes set last_status = $2, last_detail = $3,
		last_synced_commit = case when $4 = '' then last_synced_commit else $4 end, last_synced_at = now() where id = $1`,
		id, status, detail, syncedCommit)
	return err
}

// ---- audit --------------------------------------------------------------------------

func (s *Store) Audit(ctx context.Context, wsID string, userID *string, via, action, detail, commit string) {
	s.Pool.Exec(ctx, `insert into audit_log (workspace_id, user_id, via, action, detail, commit) values ($1, $2, $3, $4, $5, $6)`,
		wsID, userID, via, action, detail, commit)
}

// ---- proposals ----------------------------------------------------------------------

type Proposal struct {
	ID           string     `json:"id"`
	WorkspaceID  string     `json:"-"`
	Number       int        `json:"number"`
	Branch       string     `json:"branch"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Status       string     `json:"status"`
	Author       string     `json:"author"`
	CreatedVia   string     `json:"created_via"`
	CreatedAt    time.Time  `json:"created_at"`
	ClosedAt     *time.Time `json:"closed_at"`
	MergedCommit string     `json:"merged_commit"`
}

const proposalColumns = `p.id, p.workspace_id, p.number, p.branch, p.title, p.description, p.status, coalesce(u.name, ''), p.created_via, p.created_at, p.closed_at, p.merged_commit`

func scanProposal(row pgx.Row) (*Proposal, error) {
	p := &Proposal{}
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Number, &p.Branch, &p.Title, &p.Description, &p.Status, &p.Author, &p.CreatedVia,
		&p.CreatedAt, &p.ClosedAt, &p.MergedCommit)
	return p, notFound(err)
}

func (s *Store) CreateProposal(ctx context.Context, wsID, title, description, userID, via string) (*Proposal, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `
		with next as (select coalesce(max(number), 0) + 1 as n from proposals where workspace_id = $1)
		insert into proposals (workspace_id, number, branch, title, description, created_by, created_via)
		select $1, n, 'proposals/' || n, $2, $3, $4, $5 from next returning id`,
		wsID, title, description, userID, via).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetProposal(ctx, wsID, id)
}

// GetProposal finds a proposal by its id or its number.
func (s *Store) GetProposal(ctx context.Context, wsID, idOrNumber string) (*Proposal, error) {
	return scanProposal(s.Pool.QueryRow(ctx, `select `+proposalColumns+` from proposals p left join users u on u.id = p.created_by
		where p.workspace_id = $1 and (p.id::text = $2 or p.number::text = $2)`, wsID, idOrNumber))
}

func (s *Store) ListProposals(ctx context.Context, wsID, status string) ([]*Proposal, error) {
	rows, err := s.Pool.Query(ctx, `select `+proposalColumns+` from proposals p left join users u on u.id = p.created_by
		where p.workspace_id = $1 and ($2 = '' or p.status = $2) order by p.number desc`, wsID, status)
	if err != nil {
		return nil, err
	}
	proposals, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Proposal, error) { return scanProposal(row) })
	return nonNil(proposals), err
}

func (s *Store) CloseProposal(ctx context.Context, id, status, userID, mergedCommit string) error {
	_, err := s.Pool.Exec(ctx, `update proposals set status = $2, closed_by = $3, closed_at = now(), merged_commit = $4 where id = $1 and status = 'open'`,
		id, status, userID, mergedCommit)
	return err
}

// ---- Google Docs -----------------------------------------------------------------

// GoogleGrant is someone's permission for the app to read their Google Drive.
type GoogleGrant struct {
	UserID       string
	Email        string
	RefreshToken []byte // encrypted
}

func (s *Store) PutGoogleGrant(ctx context.Context, g GoogleGrant) error {
	_, err := s.Pool.Exec(ctx, `insert into google_grants (user_id, email, refresh_token) values ($1, $2, $3)
		on conflict (user_id) do update set email = excluded.email, refresh_token = excluded.refresh_token, granted_at = now()`,
		g.UserID, g.Email, g.RefreshToken)
	return err
}

func (s *Store) GoogleGrant(ctx context.Context, userID string) (*GoogleGrant, error) {
	g := &GoogleGrant{}
	err := s.Pool.QueryRow(ctx, `select user_id, email, refresh_token from google_grants where user_id = $1`, userID).Scan(&g.UserID, &g.Email, &g.RefreshToken)
	return g, notFound(err)
}

func (s *Store) DeleteGoogleGrant(ctx context.Context, userID string) error {
	_, err := s.Pool.Exec(ctx, `delete from google_grants where user_id = $1`, userID)
	return err
}

// GoogleLink is the refresh state of one linked Google Doc.
type GoogleLink struct {
	WorkspaceID  string     `json:"-"`
	FileID       string     `json:"file_id"`
	LinkedBy     string     `json:"-"`
	LinkedByName string     `json:"linked_by"`
	ModifiedTime string     `json:"modified_time"`
	CheckedAt    *time.Time `json:"checked_at"`
	Error        string     `json:"error"`
	Path         string     `json:"path"` // the page that holds the copy, from the index; "" if there is none any more
}

const googleLinkColumns = `l.workspace_id, l.file_id, l.linked_by, u.name, l.modified_time, l.checked_at, l.error,
	coalesce((select d.path from doc_index d where d.workspace_id = l.workspace_id and d.google_doc = l.file_id order by d.path limit 1), '')`

func scanGoogleLink(row pgx.Row) (*GoogleLink, error) {
	l := &GoogleLink{}
	err := row.Scan(&l.WorkspaceID, &l.FileID, &l.LinkedBy, &l.LinkedByName, &l.ModifiedTime, &l.CheckedAt, &l.Error, &l.Path)
	return l, notFound(err)
}

// PutGoogleLink records who linked a doc; it keeps no state of an earlier link.
func (s *Store) PutGoogleLink(ctx context.Context, wsID, fileID, userID, modified string) error {
	_, err := s.Pool.Exec(ctx, `insert into google_links (workspace_id, file_id, linked_by, modified_time, checked_at) values ($1, $2, $3, $4, now())
		on conflict (workspace_id, file_id) do update set linked_by = excluded.linked_by, modified_time = excluded.modified_time,
			checked_at = now(), error = ''`, wsID, fileID, userID, modified)
	return err
}

func (s *Store) GoogleLink(ctx context.Context, wsID, fileID string) (*GoogleLink, error) {
	return scanGoogleLink(s.Pool.QueryRow(ctx, `select `+googleLinkColumns+` from google_links l join users u on u.id = l.linked_by
		where l.workspace_id = $1 and l.file_id = $2`, wsID, fileID))
}

// GoogleLinks lists every linked doc of every workspace that still has a page.
func (s *Store) GoogleLinks(ctx context.Context) ([]*GoogleLink, error) {
	rows, err := s.Pool.Query(ctx, `select `+googleLinkColumns+` from google_links l join users u on u.id = l.linked_by`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*GoogleLink, error) { return scanGoogleLink(row) })
}

// GoogleChecked records the outcome of a refresh.
func (s *Store) GoogleChecked(ctx context.Context, wsID, fileID, modified, errText string) error {
	_, err := s.Pool.Exec(ctx, `update google_links set checked_at = now(), error = $4,
		modified_time = case when $3 = '' then modified_time else $3 end where workspace_id = $1 and file_id = $2`, wsID, fileID, modified, errText)
	return err
}

// PathOfGoogleDoc returns the page that is a copy of the Google file, or "".
func (s *Store) PathOfGoogleDoc(ctx context.Context, wsID, fileID string) string {
	var p string
	s.Pool.QueryRow(ctx, `select path from doc_index where workspace_id = $1 and google_doc = $2 order by path limit 1`, wsID, fileID).Scan(&p)
	return p
}

// SetGoogleLinker makes someone else's Google access the one that refreshes a doc.
func (s *Store) SetGoogleLinker(ctx context.Context, wsID, fileID, userID string) error {
	_, err := s.Pool.Exec(ctx, `insert into google_links (workspace_id, file_id, linked_by) values ($1, $2, $3)
		on conflict (workspace_id, file_id) do update set linked_by = excluded.linked_by, error = ''`, wsID, fileID, userID)
	return err
}
