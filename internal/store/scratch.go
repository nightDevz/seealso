package store

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// ScratchNote is a document in a workspace's Scratchpad.
type ScratchNote struct {
	ID            string     `json:"id"`
	Title         string     `json:"title"`
	Folder        string     `json:"folder"` // "" is the top of the Scratchpad
	Content       string     `json:"content,omitempty"`
	CreatedBy     *string    `json:"created_by"`
	CreatedByName string     `json:"created_by_name"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedByName string     `json:"updated_by_name"`
	UpdatedAt     time.Time  `json:"updated_at"`
	MovedTo       *string    `json:"moved_to"`
	MovedProposal *int       `json:"moved_proposal"`
	MovedByName   string     `json:"moved_by_name,omitempty"`
	MovedAt       *time.Time `json:"moved_at"`
}

const scratchColumns = `n.id, n.title, n.folder, n.content, n.created_by, coalesce(c.name, ''), n.created_at, coalesce(u.name, ''), n.updated_at,
	n.moved_to, n.moved_proposal, coalesce(m.name, ''), n.moved_at`

const scratchFrom = ` from scratch_notes n
	left join users c on c.id = n.created_by
	left join users u on u.id = n.updated_by
	left join users m on m.id = n.moved_by`

func scanScratch(row pgx.Row) (*ScratchNote, error) {
	n := &ScratchNote{}
	err := row.Scan(&n.ID, &n.Title, &n.Folder, &n.Content, &n.CreatedBy, &n.CreatedByName, &n.CreatedAt, &n.UpdatedByName, &n.UpdatedAt,
		&n.MovedTo, &n.MovedProposal, &n.MovedByName, &n.MovedAt)
	return n, notFound(err)
}

// ScratchNotes lists a workspace's notes without their content, the most recently changed first.
func (s *Store) ScratchNotes(ctx context.Context, wsID string) ([]*ScratchNote, error) {
	notes, err := s.scratchNotes(ctx, wsID, "n.updated_at desc")
	for _, n := range notes {
		n.Content = ""
	}
	return notes, err
}

// ScratchNotesWithContent lists a workspace's notes with their text, for a download.
func (s *Store) ScratchNotesWithContent(ctx context.Context, wsID string) ([]*ScratchNote, error) {
	return s.scratchNotes(ctx, wsID, "n.folder, n.title, n.created_at")
}

func (s *Store) scratchNotes(ctx context.Context, wsID, order string) ([]*ScratchNote, error) {
	rows, err := s.Pool.Query(ctx, `select `+scratchColumns+scratchFrom+` where n.workspace_id = $1 order by `+order, wsID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*ScratchNote, error) { return scanScratch(row) })
}

func (s *Store) ScratchNote(ctx context.Context, wsID, id string) (*ScratchNote, error) {
	if !isUUID(id) {
		return nil, ErrNotFound
	}
	return scanScratch(s.Pool.QueryRow(ctx, `select `+scratchColumns+scratchFrom+` where n.workspace_id = $1 and n.id = $2`, wsID, id))
}

func (s *Store) CreateScratchNote(ctx context.Context, wsID, userID, folder, title, content string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `insert into scratch_notes (workspace_id, folder, title, content, created_by, updated_by) values ($1, $2, $3, $4, $5, $5) returning id`,
		wsID, folder, title, content, userID).Scan(&id)
	return id, err
}

// SetScratchNoteFolder puts a note in another folder.
func (s *Store) SetScratchNoteFolder(ctx context.Context, wsID, id, folder string) error {
	tag, err := s.Pool.Exec(ctx, `update scratch_notes set folder = $3 where workspace_id = $1 and id = $2`, wsID, id, folder)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ScratchFolders lists the folders kept for a workspace, empty or not.
func (s *Store) ScratchFolders(ctx context.Context, wsID string) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `select path from scratch_folders where workspace_id = $1`, wsID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// AddScratchFolders keeps folders (a new one and the folders it is in).
func (s *Store) AddScratchFolders(ctx context.Context, wsID, userID string, paths []string) error {
	_, err := s.Pool.Exec(ctx, `insert into scratch_folders (workspace_id, path, created_by)
		select $1, p, $2 from unnest($3::text[]) p on conflict do nothing`, wsID, userID, paths)
	return err
}

// under matches a folder path column against $2: the folder itself and everything in it.
const under = `(%[1]s = $2 or left(%[1]s, length($2) + 1) = $2 || '/')`

// ScratchFolderUsed says whether a folder exists (kept, or holding notes) and how many notes not yet moved are in it or below.
func (s *Store) ScratchFolderUsed(ctx context.Context, wsID, path string) (exists bool, open int, err error) {
	err = s.Pool.QueryRow(ctx, `select
		exists (select 1 from scratch_folders where workspace_id = $1 and `+fmt.Sprintf(under, "path")+`)
		or exists (select 1 from scratch_notes where workspace_id = $1 and `+fmt.Sprintf(under, "folder")+`),
		(select count(*) from scratch_notes where workspace_id = $1 and moved_at is null and `+fmt.Sprintf(under, "folder")+`)`,
		wsID, path).Scan(&exists, &open)
	return exists, open, err
}

// RenameScratchFolder moves a folder, with everything in it, to another path.
func (s *Store) RenameScratchFolder(ctx context.Context, wsID, from, to string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `update scratch_notes set folder = $3 || substr(folder, length($2) + 1)
		where workspace_id = $1 and `+fmt.Sprintf(under, "folder"), wsID, from, to); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `update scratch_folders set path = $3 || substr(path, length($2) + 1)
		where workspace_id = $1 and `+fmt.Sprintf(under, "path"), wsID, from, to); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// DeleteScratchFolder removes a folder and the folders in it. Notes already
// moved to the pages that were in it go to the top.
func (s *Store) DeleteScratchFolder(ctx context.Context, wsID, path string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `update scratch_notes set folder = '' where workspace_id = $1 and moved_at is not null and `+fmt.Sprintf(under, "folder"), wsID, path); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from scratch_folders where workspace_id = $1 and `+fmt.Sprintf(under, "path"), wsID, path); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpdateScratchNote writes a note's text. A note already moved to the pages is not changed.
func (s *Store) UpdateScratchNote(ctx context.Context, wsID, id, userID, title, content string) error {
	tag, err := s.Pool.Exec(ctx, `update scratch_notes set title = $3, content = $4, updated_by = $5, updated_at = now()
		where workspace_id = $1 and id = $2 and moved_at is null`, wsID, id, title, content, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) MarkScratchNoteMoved(ctx context.Context, wsID, id, userID, to string, proposal *int) error {
	_, err := s.Pool.Exec(ctx, `update scratch_notes set moved_to = $3, moved_proposal = $4, moved_by = $5, moved_at = now()
		where workspace_id = $1 and id = $2`, wsID, id, to, proposal, userID)
	return err
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isUUID(s string) bool { return uuidRe.MatchString(s) }

func (s *Store) DeleteScratchNote(ctx context.Context, wsID, id string) error {
	_, err := s.Pool.Exec(ctx, `delete from scratch_notes where workspace_id = $1 and id = $2`, wsID, id)
	return err
}
