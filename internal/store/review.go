package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- reviews of proposals ----------------------------------------------------------

type ProposalReview struct {
	UserID    string    `json:"user_id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	State     string    `json:"state"` // approved, changes_requested
	Commit    string    `json:"commit"`
	CreatedAt time.Time `json:"created_at"`
}

// PutReview records a person's review of a proposal, replacing their earlier one.
func (s *Store) PutReview(ctx context.Context, proposalID, userID, state, commit string) error {
	_, err := s.Pool.Exec(ctx, `insert into proposal_reviews (proposal_id, user_id, state, commit) values ($1, $2, $3, $4)
		on conflict (proposal_id, user_id) do update set state = excluded.state, commit = excluded.commit, created_at = now()`,
		proposalID, userID, state, commit)
	return err
}

func (s *Store) Reviews(ctx context.Context, proposalID string) ([]ProposalReview, error) {
	rows, err := s.Pool.Query(ctx, `select r.user_id, u.name, u.email, r.state, r.commit, r.created_at
		from proposal_reviews r join users u on u.id = r.user_id where r.proposal_id = $1 order by r.created_at`, proposalID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (ProposalReview, error) {
		var r ProposalReview
		err := row.Scan(&r.UserID, &r.Name, &r.Email, &r.State, &r.Commit, &r.CreatedAt)
		return r, err
	})
}

// ProposalAuthor returns who opened a proposal.
func (s *Store) ProposalAuthor(ctx context.Context, proposalID string) (*User, error) {
	u := &User{}
	err := s.Pool.QueryRow(ctx, `select u.id, u.email, u.name, u.is_admin from proposals p join users u on u.id = p.created_by where p.id = $1`, proposalID).
		Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin)
	return u, notFound(err)
}

// ---- comments ------------------------------------------------------------------------

type Comment struct {
	ID        string     `json:"id"`
	AuthorID  string     `json:"author_id"`
	Author    string     `json:"author"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	EditedAt  *time.Time `json:"edited_at"`
}

type Thread struct {
	ID         string     `json:"id"`
	Path       string     `json:"path"`
	ProposalID string     `json:"proposal_id,omitempty"`
	Quote      string     `json:"quote"`
	Prefix     string     `json:"prefix"`
	Suffix     string     `json:"suffix"`
	Commit     string     `json:"commit"`
	Status     string     `json:"status"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedBy string     `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time `json:"resolved_at"`
	Unread     bool       `json:"unread"`
	Comments   []Comment  `json:"comments"`
}

type NewThread struct {
	Path, ProposalID, Quote, Prefix, Suffix, Commit string
}

// CreateThread makes a thread with its first comment, and returns both ids.
func (s *Store) CreateThread(ctx context.Context, wsID, userID string, t NewThread, body string) (string, string, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	var id, commentID string
	err = tx.QueryRow(ctx, `insert into comment_threads (workspace_id, path, proposal_id, quote, prefix, suffix, commit, created_by)
		values ($1, $2, nullif($3, '')::uuid, $4, $5, $6, $7, $8) returning id`,
		wsID, t.Path, t.ProposalID, t.Quote, t.Prefix, t.Suffix, t.Commit, userID).Scan(&id)
	if err != nil {
		return "", "", err
	}
	if err := tx.QueryRow(ctx, `insert into comments (thread_id, author_id, body) values ($1, $2, $3) returning id`, id, userID, body).Scan(&commentID); err != nil {
		return "", "", err
	}
	if _, err := tx.Exec(ctx, `insert into thread_reads (thread_id, user_id) values ($1, $2)`, id, userID); err != nil {
		return "", "", err
	}
	return id, commentID, tx.Commit(ctx)
}

const threadColumns = `t.id, t.path, coalesce(t.proposal_id::text, ''), t.quote, t.prefix, t.suffix, t.commit, t.status,
	coalesce(cu.name, ''), t.created_at, coalesce(ru.name, ''), t.resolved_at,
	exists (select 1 from comments c where c.thread_id = t.id and c.author_id::text is distinct from $2::text
		and c.created_at > coalesce((select read_at from thread_reads r where r.thread_id = t.id and r.user_id::text = $2::text), '-infinity'))`

func scanThread(row pgx.Row) (*Thread, error) {
	t := &Thread{Comments: []Comment{}}
	err := row.Scan(&t.ID, &t.Path, &t.ProposalID, &t.Quote, &t.Prefix, &t.Suffix, &t.Commit, &t.Status,
		&t.CreatedBy, &t.CreatedAt, &t.ResolvedBy, &t.ResolvedAt, &t.Unread)
	return t, notFound(err)
}

// Threads lists the threads on a page or on a proposal, with their comments.
// Unread is worked out for userID.
func (s *Store) Threads(ctx context.Context, wsID, userID, path, proposalID string) ([]*Thread, error) {
	rows, err := s.Pool.Query(ctx, `select `+threadColumns+` from comment_threads t
		left join users cu on cu.id = t.created_by left join users ru on ru.id = t.resolved_by
		where t.workspace_id = $1 and (($3 <> '' and t.path = $3 and t.proposal_id is null) or ($4 <> '' and t.proposal_id::text = $4))
		order by t.created_at`, wsID, userID, path, proposalID)
	if err != nil {
		return nil, err
	}
	threads, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Thread, error) { return scanThread(row) })
	if err != nil {
		return nil, err
	}
	return threads, s.fillComments(ctx, threads)
}

func (s *Store) fillComments(ctx context.Context, threads []*Thread) error {
	if len(threads) == 0 {
		return nil
	}
	ids := make([]string, len(threads))
	byID := map[string]*Thread{}
	for i, t := range threads {
		ids[i] = t.ID
		byID[t.ID] = t
	}
	rows, err := s.Pool.Query(ctx, `select c.thread_id, c.id, coalesce(c.author_id::text, ''), coalesce(u.name, 'Someone who has left'), c.body, c.created_at, c.edited_at
		from comments c left join users u on u.id = c.author_id where c.thread_id = any($1::uuid[]) order by c.created_at`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var threadID string
		var c Comment
		if err := rows.Scan(&threadID, &c.ID, &c.AuthorID, &c.Author, &c.Body, &c.CreatedAt, &c.EditedAt); err != nil {
			return err
		}
		byID[threadID].Comments = append(byID[threadID].Comments, c)
	}
	return rows.Err()
}

// Thread finds one thread, without its comments.
func (s *Store) Thread(ctx context.Context, wsID, id string) (*Thread, error) {
	return scanThread(s.Pool.QueryRow(ctx, `select `+threadColumns+` from comment_threads t
		left join users cu on cu.id = t.created_by left join users ru on ru.id = t.resolved_by
		where t.workspace_id = $1 and t.id::text = $3`, wsID, "", id))
}

// ThreadCreator returns the id of who started a thread.
func (s *Store) ThreadCreator(ctx context.Context, threadID string) (string, error) {
	var id *string
	err := s.Pool.QueryRow(ctx, `select created_by::text from comment_threads where id = $1`, threadID).Scan(&id)
	if id == nil {
		return "", notFound(err)
	}
	return *id, notFound(err)
}

func (s *Store) AddComment(ctx context.Context, threadID, userID, body string) (string, error) {
	var id string
	err := s.Pool.QueryRow(ctx, `insert into comments (thread_id, author_id, body) values ($1, $2, $3) returning id`, threadID, userID, body).Scan(&id)
	if err == nil {
		err = s.MarkThreadsRead(ctx, userID, []string{threadID})
	}
	return id, err
}

// CommentInfo is what deciding about one comment needs.
type CommentInfo struct {
	ThreadID, AuthorID, WorkspaceID string
	First                           bool // the comment that started the thread
}

func (s *Store) CommentInfo(ctx context.Context, commentID string) (*CommentInfo, error) {
	ci := &CommentInfo{}
	err := s.Pool.QueryRow(ctx, `select c.thread_id, coalesce(c.author_id::text, ''), t.workspace_id,
			c.id = (select id from comments f where f.thread_id = c.thread_id order by created_at limit 1)
		from comments c join comment_threads t on t.id = c.thread_id where c.id::text = $1`, commentID).
		Scan(&ci.ThreadID, &ci.AuthorID, &ci.WorkspaceID, &ci.First)
	return ci, notFound(err)
}

func (s *Store) EditComment(ctx context.Context, commentID, body string) error {
	_, err := s.Pool.Exec(ctx, `update comments set body = $2, edited_at = now() where id = $1`, commentID, body)
	return err
}

func (s *Store) DeleteComment(ctx context.Context, commentID string) error {
	_, err := s.Pool.Exec(ctx, `delete from comments where id = $1`, commentID)
	return err
}

func (s *Store) DeleteThread(ctx context.Context, threadID string) error {
	_, err := s.Pool.Exec(ctx, `delete from comment_threads where id = $1`, threadID)
	return err
}

func (s *Store) SetThreadStatus(ctx context.Context, threadID, userID string, resolved bool) error {
	var err error
	if resolved {
		_, err = s.Pool.Exec(ctx, `update comment_threads set status = 'resolved', resolved_by = $2, resolved_at = now() where id = $1`, threadID, userID)
	} else {
		_, err = s.Pool.Exec(ctx, `update comment_threads set status = 'open', resolved_by = null, resolved_at = null where id = $1`, threadID)
	}
	return err
}

func (s *Store) MarkThreadsRead(ctx context.Context, userID string, threadIDs []string) error {
	if len(threadIDs) == 0 {
		return nil
	}
	_, err := s.Pool.Exec(ctx, `insert into thread_reads (thread_id, user_id) select unnest($2::uuid[]), $1
		on conflict (thread_id, user_id) do update set read_at = now()`, userID, threadIDs)
	return err
}

// MoveThreads makes the threads on a page, or on everything in a folder,
// follow it to its new path.
func (s *Store) MoveThreads(ctx context.Context, wsID, from, to string) error {
	_, err := s.Pool.Exec(ctx, `update comment_threads set path = case when path = $2 then $3 else $3 || substr(path, length($2) + 1) end
		where workspace_id = $1 and proposal_id is null and (path = $2 or path like replace(replace(replace($2, '\', '\\'), '%', '\%'), '_', '\_') || '/%')`,
		wsID, from, to)
	return err
}

// OpenThreadCounts says how many open threads each page has.
func (s *Store) OpenThreadCounts(ctx context.Context, wsID string) (map[string]int, error) {
	rows, err := s.Pool.Query(ctx, `select path, count(*) from comment_threads where workspace_id = $1 and proposal_id is null and status = 'open' group by path`, wsID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		out[p] = n
	}
	return out, rows.Err()
}

// InboxThread is a thread with something new for someone who took part in it.
type InboxThread struct {
	ID             string    `json:"id"`
	Path           string    `json:"path"`
	ProposalNumber int       `json:"proposal_number,omitempty"`
	Quote          string    `json:"quote"`
	LastAuthor     string    `json:"last_author"`
	LastBody       string    `json:"last_body"`
	LastAt         time.Time `json:"last_at"`
	Mentioned      bool      `json:"mentioned"`              // a comment they have not read mentions them
	MentionedBy    string    `json:"mentioned_by,omitempty"` // who, most recently
}

// UnreadThreads lists open threads with something new for userID: replies
// in a thread they started or wrote in, or a comment that mentions them,
// since they last read it.
func (s *Store) UnreadThreads(ctx context.Context, wsID, userID string) ([]InboxThread, error) {
	rows, err := s.Pool.Query(ctx, `
		select t.id, t.path, coalesce(p.number, 0), t.quote, coalesce(u.name, ''), last.body, last.created_at, mentioned.by is not null, coalesce(mentioned.by, '')
		from comment_threads t
		left join proposals p on p.id = t.proposal_id
		cross join lateral (select c.author_id, c.body, c.created_at from comments c where c.thread_id = t.id order by c.created_at desc limit 1) last
		cross join lateral (select coalesce((select read_at from thread_reads r where r.thread_id = t.id and r.user_id = $2), '-infinity') at) seen
		left join lateral (select coalesce(mu.name, '') by from comment_mentions m left join users mu on mu.id = m.author_id
			where m.thread_id = t.id and m.user_id = $2 and m.author_id is distinct from $2 and m.created_at > seen.at
			order by m.created_at desc limit 1) mentioned on true
		left join users u on u.id = last.author_id
		where t.workspace_id = $1 and t.status = 'open'
		  and (mentioned.by is not null or (
		    (t.created_by = $2 or exists (select 1 from comments m where m.thread_id = t.id and m.author_id = $2)
		       or exists (select 1 from comment_mentions m where m.thread_id = t.id and m.user_id = $2))
		    and last.author_id is distinct from $2
		    and last.created_at > seen.at))
		order by last.created_at desc limit 50`, wsID, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (InboxThread, error) {
		var t InboxThread
		err := row.Scan(&t.ID, &t.Path, &t.ProposalNumber, &t.Quote, &t.LastAuthor, &t.LastBody, &t.LastAt, &t.Mentioned, &t.MentionedBy)
		return t, err
	})
}
