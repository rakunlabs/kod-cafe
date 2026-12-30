package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/rakunlabs/kod-cafe/internal/mail"
)

var _ mail.Store = (*Store)(nil)

// Setting returns mail.ErrNotFound if nobody has set it.
func (s *Store) Setting(ctx context.Context, name string) (string, error) {
	var value string

	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = $1`, name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", mail.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get setting; %w", err)
	}

	return value, nil
}

// SetSetting changes or adds one.
func (s *Store) SetSetting(ctx context.Context, name, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (name, value) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value)
	if err != nil {
		return fmt.Errorf("change setting; %w", err)
	}

	return nil
}
