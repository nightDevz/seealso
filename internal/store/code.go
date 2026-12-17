package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"see-also/internal/markdown"
)

// ---- code repositories -------------------------------------------------------------
//
// A workspace's pages can cover code in other repositories (the `covers:` key
// of their front matter). Those repositories report their pushes here, and a
// push that touches covered code marks the pages that cover it.

// CodeRepo is a code repository that reports its pushes to a workspace.
type CodeRepo struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"-"`
	Name        string     `json:"name"`
	Branch      string     `json:"branch"`
	Secret      string     `json:"-"`
	LastPushAt  *time.Time `json:"last_push_at"`
	LastCommit  string     `json:"last_commit"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ErrNameTaken: another code repository of the workspace has this name.
var ErrNameTaken = errors.New("name taken")

const codeRepoColumns = `id, workspace_id, name, branch, secret, last_push_at, last_commit, created_at`

func scanCodeRepo(row pgx.Row) (*CodeRepo, error) {
	r := &CodeRepo{}
	err := row.Scan(&r.ID, &r.WorkspaceID, &r.Name, &r.Branch, &r.Secret, &r.LastPushAt, &r.LastCommit, &r.CreatedAt)
	return r, notFound(err)
}

func (s *Store) CreateCodeRepo(ctx context.Context, wsID, name, branch, secret string) (*CodeRepo, error) {
	r, err := scanCodeRepo(s.Pool.QueryRow(ctx, `
		insert into code_repos (workspace_id, name, branch, secret) values ($1, $2, $3, $4)
		returning `+codeRepoColumns, wsID, name, branch, secret))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrNameTaken
	}
	return r, err
}

func (s *Store) ListCodeRepos(ctx context.Context, wsID string) ([]*CodeRepo, error) {
	rows, err := s.Pool.Query(ctx, `select `+codeRepoColumns+` from code_repos where workspace_id = $1 order by lower(name)`, wsID)
	if err != nil {
		return nil, err
	}
	repos, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*CodeRepo, error) { return scanCodeRepo(row) })
	return nonNil(repos), err
}

func (s *Store) GetCodeRepo(ctx context.Context, id string) (*CodeRepo, error) {
	return scanCodeRepo(s.Pool.QueryRow(ctx, `select `+codeRepoColumns+` from code_repos where id::text = $1`, id))
}

func (s *Store) DeleteCodeRepo(ctx context.Context, wsID, id string) error {
	tag, err := s.Pool.Exec(ctx, `delete from code_repos where workspace_id = $1 and id::text = $2`, wsID, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// CodeRepoPushed records that a repository reported a push.
func (s *Store) CodeRepoPushed(ctx context.Context, id, commit string) error {
	_, err := s.Pool.Exec(ctx, `update code_repos set last_push_at = now(), last_commit = $2 where id = $1`, id, commit)
	return err
}

// ---- pages and the code they cover -------------------------------------------------

// CoveringDoc is a page linked to code or to services: it covers code,
// provides interfaces, or consumes them.
type CoveringDoc struct {
	Path          string
	Title         string
	Summary       string
	SummaryStale  bool
	Covers        []string
	Provides      []string
	Consumes      []string
	TextChangedAt time.Time
}

// CoveringDocs lists the pages of a workspace linked to code or to services.
func (s *Store) CoveringDocs(ctx context.Context, wsID string) ([]CoveringDoc, error) {
	rows, err := s.Pool.Query(ctx, `
		select path, title, summary, summary <> '' and summary_hash <> body_hash, covers, provides, consumes, text_changed_at
		from doc_index where workspace_id = $1 and (covers <> '[]' or provides <> '[]' or consumes <> '[]') order by path`, wsID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (CoveringDoc, error) {
		var d CoveringDoc
		var covers, provides, consumes []byte
		err := row.Scan(&d.Path, &d.Title, &d.Summary, &d.SummaryStale, &covers, &provides, &consumes, &d.TextChangedAt)
		json.Unmarshal(covers, &d.Covers)
		json.Unmarshal(provides, &d.Provides)
		json.Unmarshal(consumes, &d.Consumes)
		return d, err
	})
}

// CodeChange is a commit to a code repository that touched code a page covers.
type CodeChange struct {
	Repo        string    `json:"repo"`
	Commit      string    `json:"commit"`
	URL         string    `json:"url,omitempty"`
	Author      string    `json:"author,omitempty"`
	Message     string    `json:"message,omitempty"`
	CommittedAt time.Time `json:"committed_at"`
	// Paths are the changed files the page covers (on a page's list of changes).
	Paths []string `json:"paths"`
}

// RecordCodeChange stores a commit and marks the pages it affects, with the
// files of theirs it changed.
func (s *Store) RecordCodeChange(ctx context.Context, wsID string, c CodeChange, docs map[string][]string) error {
	if len(docs) == 0 {
		return nil
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id int64
	if err := tx.QueryRow(ctx, `
		insert into code_changes (workspace_id, repo, commit_id, url, author, message, committed_at)
		values ($1, $2, $3, $4, $5, $6, $7) returning id`,
		wsID, c.Repo, c.Commit, c.URL, c.Author, c.Message, c.CommittedAt).Scan(&id); err != nil {
		return err
	}
	for doc, paths := range docs {
		if _, err := tx.Exec(ctx, `insert into doc_code_flags (workspace_id, path, change_id, paths) values ($1, $2, $3, $4)`, wsID, doc, id, paths); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// CodeChangesOf lists the code changes a page has not answered yet, newest first.
func (s *Store) CodeChangesOf(ctx context.Context, wsID, path string) ([]CodeChange, error) {
	rows, err := s.Pool.Query(ctx, `
		select c.repo, c.commit_id, c.url, c.author, c.message, c.committed_at, f.paths
		from doc_code_flags f join code_changes c on c.id = f.change_id
		where f.workspace_id = $1 and f.path = $2
		order by c.committed_at desc, c.id desc`, wsID, path)
	if err != nil {
		return nil, err
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (CodeChange, error) {
		var c CodeChange
		return c, row.Scan(&c.Repo, &c.Commit, &c.URL, &c.Author, &c.Message, &c.CommittedAt, &c.Paths)
	})
	return nonNil(changes), err
}

// ClearCodeChanges records that a page was checked against the code it
// covers. It reports whether there was anything to clear.
func (s *Store) ClearCodeChanges(ctx context.Context, wsID, path string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `delete from doc_code_flags where workspace_id = $1 and path = $2`, wsID, path)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	// Commits no page is waiting on any more are not needed.
	_, err = s.Pool.Exec(ctx, `delete from code_changes c where c.workspace_id = $1 and not exists (select 1 from doc_code_flags f where f.change_id = c.id)`, wsID)
	return true, err
}

// PinnedDesign is a page that pins a design of a Figma file.
type PinnedDesign struct {
	Path      string `json:"path"`
	PageTitle string `json:"page_title"`
	markdown.DesignRef
}

// DesignPinsOf lists the pages that pin a design of a Figma file.
func (s *Store) DesignPinsOf(ctx context.Context, wsID, fileKey string) ([]PinnedDesign, error) {
	rows, err := s.Pool.Query(ctx, `
		select path, title, designs from doc_index
		where workspace_id = $1 and designs @> jsonb_build_array(jsonb_build_object('file', $2::text))
		order by path`, wsID, fileKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PinnedDesign{}
	for rows.Next() {
		var path, title string
		var raw []byte
		if err := rows.Scan(&path, &title, &raw); err != nil {
			return nil, err
		}
		var refs []markdown.DesignRef
		json.Unmarshal(raw, &refs)
		for _, r := range refs {
			if r.File == fileKey {
				out = append(out, PinnedDesign{Path: path, PageTitle: title, DesignRef: r})
			}
		}
	}
	return out, rows.Err()
}
