package store

import "context"

// Mentionable is someone a comment can mention: a person who can open the workspace.
type Mentionable struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Mentionable lists the people who can open w: administrators of the whole
// installation, members, and, unless it is closed to others, everyone else
// who is not deactivated or removed from it.
func (s *Store) Mentionable(ctx context.Context, w *Workspace) ([]Mentionable, error) {
	rows, err := s.Pool.Query(ctx, `
		select u.id, u.name, u.email
		from users u
		left join memberships m on m.workspace_id = $1 and m.user_id = u.id
		where u.disabled_at is null and (u.is_admin or coalesce(m.role, $2) <> 'none')
		order by lower(u.name), u.email`, w.ID, w.DefaultRole)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Mentionable
	for rows.Next() {
		var m Mentionable
		if err := rows.Scan(&m.ID, &m.Name, &m.Email); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// SetMentions records who a comment mentions. A mention it already had keeps
// its time, so an edit only tells the people it newly mentions.
func (s *Store) SetMentions(ctx context.Context, commentID, threadID, authorID string, userIDs []string) error {
	if userIDs == nil {
		userIDs = []string{}
	}
	if _, err := s.Pool.Exec(ctx, `delete from comment_mentions where comment_id = $1 and not (user_id::text = any($2))`, commentID, userIDs); err != nil {
		return err
	}
	_, err := s.Pool.Exec(ctx, `insert into comment_mentions (comment_id, thread_id, user_id, author_id)
		select $1, $2, u::uuid, $3 from unnest($4::text[]) u
		on conflict do nothing`, commentID, threadID, authorID, userIDs)
	return err
}
