package authstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
)

const userCols = `id, username, name, email, password_hash, roles, disabled, attributes, created_at, updated_at, signed_out_at`

// usernameKey is the case-folded username the unique index is on, so "Ann"
// and "ann" cannot both exist on any database collation.
func usernameKey(name string) string { return strings.ToLower(name) }

// CreateUser implements users.Store.
func (s *Store) CreateUser(ctx context.Context, u *users.User) error {
	defer s.lock()()

	_, err := s.db.ExecContext(ctx, s.q(`INSERT INTO {p}users (`+userCols+`, username_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		u.ID, u.Username, u.Name, u.Email, u.PasswordHash, mustJSON(u.Roles), u.Disabled, mustJSON(u.Attributes),
		millis(u.CreatedAt), millis(u.UpdatedAt), millis(u.SignedOutAt), usernameKey(u.Username))
	if err != nil {
		if s.usernameTaken(ctx, u.Username, u.ID) {
			return users.ErrExists
		}
		if s.emailTaken(ctx, u.Email, u.ID) {
			return users.ErrEmailTaken
		}

		return fmt.Errorf("store: create user: %w", err)
	}

	return nil
}

// usernameTaken tells a unique violation from other failures without
// parsing driver-specific errors.
func (s *Store) usernameTaken(ctx context.Context, name, exceptID string) bool {
	var id string

	err := s.db.QueryRowContext(ctx, s.q(`SELECT id FROM {p}users WHERE username_key = ?`), usernameKey(name)).Scan(&id)

	return err == nil && id != exceptID
}

// GetUser implements users.Store.
func (s *Store) GetUser(ctx context.Context, id string) (*users.User, error) {
	defer s.lock()()

	return scanUser(s.db.QueryRowContext(ctx, s.q(`SELECT `+userCols+` FROM {p}users WHERE id = ?`), id))
}

// GetUserByUsername implements users.Store.
func (s *Store) GetUserByUsername(ctx context.Context, username string) (*users.User, error) {
	defer s.lock()()

	return scanUser(s.db.QueryRowContext(ctx, s.q(`SELECT `+userCols+` FROM {p}users WHERE username_key = ?`), usernameKey(username)))
}

// GetUserByEmail finds an address without looking at the case.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (*users.User, error) {
	defer s.lock()()

	if email == "" {
		return nil, users.ErrNotFound
	}

	return scanUser(s.db.QueryRowContext(ctx, s.q(`SELECT `+userCols+` FROM {p}users WHERE LOWER(email) = ?`), strings.ToLower(email)))
}

// emailTaken is like usernameTaken.
func (s *Store) emailTaken(ctx context.Context, email, exceptID string) bool {
	var id string

	err := s.db.QueryRowContext(ctx, s.q(`SELECT id FROM {p}users WHERE email <> '' AND LOWER(email) = ?`), strings.ToLower(email)).Scan(&id)

	return err == nil && id != exceptID
}

// likeText makes the signs of LIKE mean themselves.
var likeText = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// FindUsers implements users.Store.
func (s *Store) FindUsers(ctx context.Context, f users.Filter) ([]*users.User, int, error) {
	defer s.lock()()

	where, args := ` WHERE 1 = 1`, []any{}
	if f.Text != "" {
		part := "%" + likeText.Replace(strings.ToLower(f.Text)) + "%"
		where += ` AND (username_key LIKE ? ESCAPE '\' OR LOWER(name) LIKE ? ESCAPE '\' OR LOWER(email) LIKE ? ESCAPE '\')`
		args = append(args, part, part, part)
	}
	if f.Role != "" {
		// They are a JSON list, in which each name has quotes around it.
		where += ` AND roles LIKE ? ESCAPE '\'`
		args = append(args, "%"+likeText.Replace(mustJSON(f.Role))+"%")
	}

	var total int
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT COUNT(*) FROM {p}users`+where), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("store: count users: %w", err)
	}

	query := `SELECT ` + userCols + ` FROM {p}users` + where + ` ORDER BY username_key`
	if f.Limit > 0 {
		query += ` LIMIT ? OFFSET ?`
		args = append(args, f.Limit, f.Offset)
	}
	rows, err := s.db.QueryContext(ctx, s.q(query), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("store: find users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := []*users.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, err
		}

		out = append(out, u)
	}

	return out, total, rows.Err()
}

// UpdateUser implements users.Store.
func (s *Store) UpdateUser(ctx context.Context, u *users.User) error {
	defer s.lock()()

	res, err := s.db.ExecContext(ctx, s.q(`UPDATE {p}users SET
		username = ?, username_key = ?, name = ?, email = ?, password_hash = ?, roles = ?, disabled = ?, attributes = ?, updated_at = ?, signed_out_at = ?
		WHERE id = ?`),
		u.Username, usernameKey(u.Username), u.Name, u.Email, u.PasswordHash, mustJSON(u.Roles), u.Disabled, mustJSON(u.Attributes),
		millis(u.UpdatedAt), millis(u.SignedOutAt), u.ID)
	if err != nil {
		if s.usernameTaken(ctx, u.Username, u.ID) {
			return users.ErrExists
		}
		if s.emailTaken(ctx, u.Email, u.ID) {
			return users.ErrEmailTaken
		}

		return fmt.Errorf("store: update user: %w", err)
	}

	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return users.ErrNotFound
	}

	return nil
}

// DeleteUser implements users.Store. The user's OAuth tokens and consents
// go with it.
func (s *Store) DeleteUser(ctx context.Context, id string) error {
	defer s.lock()()

	return s.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, s.q(`DELETE FROM {p}users WHERE id = ?`), id)
		if err != nil {
			return fmt.Errorf("store: delete user: %w", err)
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return users.ErrNotFound
		}

		for _, stmt := range []string{`DELETE FROM {p}tokens WHERE subject = ?`, `DELETE FROM {p}consents WHERE subject = ?`} {
			if _, err := tx.ExecContext(ctx, s.q(stmt), id); err != nil {
				return fmt.Errorf("store: delete user: %w", err)
			}
		}

		return nil
	})
}

// CountUsers implements users.Store.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	defer s.lock()()

	var n int
	if err := s.db.QueryRowContext(ctx, s.q(`SELECT COUNT(*) FROM {p}users`)).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}

	return n, nil
}

func scanUser(row scanner) (*users.User, error) {
	var (
		u                 users.User
		roles, attributes string
		created, updated  int64
		signedOut         int64
	)

	err := row.Scan(&u.ID, &u.Username, &u.Name, &u.Email, &u.PasswordHash, &roles, &u.Disabled, &attributes, &created, &updated, &signedOut)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, users.ErrNotFound
		}

		return nil, fmt.Errorf("store: scan user: %w", err)
	}

	if err := json.Unmarshal([]byte(roles), &u.Roles); err != nil {
		return nil, fmt.Errorf("store: user roles: %w", err)
	}

	if attributes != "" && attributes != "null" {
		if err := json.Unmarshal([]byte(attributes), &u.Attributes); err != nil {
			return nil, fmt.Errorf("store: user attributes: %w", err)
		}
	}

	u.CreatedAt = fromMillis(created)
	u.UpdatedAt = fromMillis(updated)
	u.SignedOutAt = fromMillis(signedOut)

	return &u, nil
}
