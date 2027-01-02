package store

import (
	"context"
	"fmt"
)

// Quiet says whether an account wants no mail about invitations.
func (s *Store) Quiet(ctx context.Context, user string) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM quiet_users WHERE user_id = $1`, user).Scan(&count); err != nil {
		return false, fmt.Errorf("find quiet user; %w", err)
	}

	return count > 0, nil
}

// SetQuiet changes that.
func (s *Store) SetQuiet(ctx context.Context, user string, on bool) error {
	query := `DELETE FROM quiet_users WHERE user_id = $1`
	if on {
		query = `INSERT INTO quiet_users (user_id) VALUES ($1) ON CONFLICT DO NOTHING`
	}
	if _, err := s.db.ExecContext(ctx, query, user); err != nil {
		return fmt.Errorf("change quiet user; %w", err)
	}

	return nil
}
