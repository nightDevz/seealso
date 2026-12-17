package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---- people and roles ---------------------------------------------------------
//
// An instance administrator (users.is_admin) is an administrator of every
// workspace and can create workspaces. Everyone else has the role of their
// membership in a workspace or, without one, the workspace's default role.

// ErrLastAdmin: the change would leave the installation without an administrator.
var ErrLastAdmin = errors.New("the last administrator cannot stop being one")

// ErrConfiguredAdmin: the person is named in SEEALSO_ADMIN_EMAILS, so only a change there removes them.
var ErrConfiguredAdmin = errors.New("this administrator is set in the server's configuration")

// Person is someone who has signed in or was added by an administrator.
type Person struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	Name    string `json:"name"`
	IsAdmin bool   `json:"is_admin"`
	// Configured: an administrator named in SEEALSO_ADMIN_EMAILS, who cannot be removed here.
	Configured bool       `json:"configured,omitempty"`
	SignedInAt *time.Time `json:"signed_in_at"` // nil: added, has not signed in yet
	CreatedAt  time.Time  `json:"created_at"`
	Disabled   bool       `json:"disabled,omitempty"` // deactivated: cannot sign in, sessions and tokens gone
}

// Member is a person's place in one workspace.
type Member struct {
	Person
	Role string `json:"role"` // viewer, editor or admin
	// Instance means the role comes from being an instance administrator,
	// not from a membership, so it cannot be changed in the workspace.
	Instance bool `json:"instance"`
}

const personColumns = `u.id, u.email, u.name, u.is_admin, u.signed_in_at, u.created_at, u.disabled_at is not null`

func scanPerson(row pgx.CollectableRow) (Person, error) {
	var p Person
	return p, row.Scan(&p.ID, &p.Email, &p.Name, &p.IsAdmin, &p.SignedInAt, &p.CreatedAt, &p.Disabled)
}

// People lists everyone, by name.
func (s *Store) People(ctx context.Context) ([]Person, error) {
	rows, err := s.Pool.Query(ctx, `select `+personColumns+` from users u order by lower(u.name), u.email`)
	if err != nil {
		return nil, err
	}
	people, err := pgx.CollectRows(rows, scanPerson)
	for i := range people {
		people[i].Configured = people[i].IsAdmin && s.IsConfiguredAdmin(people[i].Email)
	}
	return people, err
}

// Members lists the workspace's members and the instance administrators.
func (s *Store) Members(ctx context.Context, wsID string) ([]Member, error) {
	rows, err := s.Pool.Query(ctx, `
		select `+personColumns+`, case when u.is_admin then 'admin' else m.role end, u.is_admin
		from users u left join memberships m on m.user_id = u.id and m.workspace_id = $1
		where u.is_admin or (m.role is not null and m.role <> 'none')
		order by lower(u.name), u.email`, wsID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Member, error) {
		var m Member
		return m, row.Scan(&m.ID, &m.Email, &m.Name, &m.IsAdmin, &m.SignedInAt, &m.CreatedAt, &m.Disabled, &m.Role, &m.Instance)
	})
}

// EnsureUser finds the person with this email, or adds them so that they can
// be given a role before they first sign in. Their name is their email until
// they sign in.
func (s *Store) EnsureUser(ctx context.Context, email string) (*User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	u := &User{}
	err := s.Pool.QueryRow(ctx, `
		with added as (insert into users (email, name) values ($1, $1) on conflict (email) do nothing returning id, email, name, is_admin)
		select id, email, name, is_admin from added
		union all select id, email, name, is_admin from users where email = $1
		limit 1`, email).Scan(&u.ID, &u.Email, &u.Name, &u.IsAdmin)
	return u, err
}

// SetMembership gives the person this role in the workspace.
func (s *Store) SetMembership(ctx context.Context, wsID, userID, role string) error {
	_, err := s.Pool.Exec(ctx, `insert into memberships (workspace_id, user_id, role) values ($1, $2, $3)
		on conflict (workspace_id, user_id) do update set role = excluded.role`, wsID, userID, role)
	return err
}

// DeleteMembership removes the person from the workspace. They lose access
// even if the workspace lets everyone else in (its default role): the
// membership is kept with the role 'none' until someone adds them again.
func (s *Store) DeleteMembership(ctx context.Context, wsID, userID string) error {
	return s.SetMembership(ctx, wsID, userID, "none")
}

// UpdateWorkspace changes the name and the role of people who are not members.
func (s *Store) UpdateWorkspace(ctx context.Context, wsID, name, defaultRole string) error {
	_, err := s.Pool.Exec(ctx, `update workspaces set name = $2, default_role = $3 where id = $1`, wsID, name, defaultRole)
	return err
}

// SetInstanceAdmin makes the person an administrator of the installation, or
// stops it. The last administrator cannot be removed.
func (s *Store) SetInstanceAdmin(ctx context.Context, userID string, admin bool) error {
	if !admin {
		u, err := s.UserByID(ctx, userID)
		if err != nil {
			return err
		}
		if s.IsConfiguredAdmin(u.Email) {
			return ErrConfiguredAdmin
		}
	}
	tag, err := s.Pool.Exec(ctx, `
		update users set is_admin = $2
		where id = $1 and ($2 or not is_admin or (select count(*) from users where is_admin) > 1)`, userID, admin)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.UserByID(ctx, userID); err != nil {
			return err
		}
		return ErrLastAdmin
	}
	return nil
}

// ErrDisableAdmin: administrators of the installation cannot be deactivated; make them stop being one first.
var ErrDisableAdmin = errors.New("an administrator of the installation cannot be deactivated")

// SetDisabled deactivates an account, or lets it in again. Deactivating ends
// its sessions and deletes its access tokens, so nothing it holds keeps
// working; let in again, the person signs in afresh and makes new tokens.
func (s *Store) SetDisabled(ctx context.Context, userID string, disabled bool) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var admin bool
	if err := tx.QueryRow(ctx, `select is_admin from users where id = $1 for update`, userID).Scan(&admin); err != nil {
		return notFound(err)
	}
	if disabled && admin {
		return ErrDisableAdmin
	}
	if _, err := tx.Exec(ctx, `update users set disabled_at = case when $2 then coalesce(disabled_at, now()) end where id = $1`, userID, disabled); err != nil {
		return err
	}
	if disabled {
		if _, err := tx.Exec(ctx, `delete from sessions where user_id = $1`, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `delete from api_tokens where user_id = $1`, userID); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// UserDisabled says whether the account is deactivated (or gone).
func (s *Store) UserDisabled(ctx context.Context, userID string) bool {
	var disabled bool
	err := s.Pool.QueryRow(ctx, `select disabled_at is not null from users where id = $1`, userID).Scan(&disabled)
	return err != nil || disabled
}
