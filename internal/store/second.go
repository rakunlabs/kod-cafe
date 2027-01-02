package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/second"
)

var _ second.Store = (*Store)(nil)

// Second returns second.ErrNone if the account needs no code.
func (s *Store) Second(ctx context.Context, user string) (*second.Factor, error) {
	var found second.Factor

	err := s.db.QueryRowContext(ctx, `SELECT secret, last_step,
		(SELECT COUNT(*) FROM recovery_codes c WHERE c.user_id = f.user_id)
		FROM second_factors f WHERE user_id = $1`, user).Scan(&found.Secret, &found.Step, &found.Codes)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, second.ErrNone
	}
	if err != nil {
		return nil, fmt.Errorf("find second factor; %w", err)
	}

	return &found, nil
}

// SecondUsers returns those of the accounts that need a code.
func (s *Store) SecondUsers(ctx context.Context, users []string) ([]string, error) {
	if len(users) == 0 {
		return []string{}, nil
	}

	places, args := make([]string, len(users)), make([]any, len(users))
	for i, user := range users {
		places[i], args[i] = "$"+strconv.Itoa(i+1), user
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT user_id FROM second_factors WHERE user_id IN (`+strings.Join(places, ", ")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("list second factors; %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := []string{}
	for rows.Next() {
		var user string
		if err := rows.Scan(&user); err != nil {
			return nil, fmt.Errorf("list second factors; %w", err)
		}
		found = append(found, user)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list second factors; %w", err)
	}

	return found, nil
}

// AddSecond returns second.ErrTaken if the account has one.
func (s *Store) AddSecond(ctx context.Context, user string, factor second.Factor, codes []string) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `INSERT INTO second_factors (user_id, secret, last_step, created_at)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, user, factor.Secret, factor.Step, time.Now().UnixMilli())
		if err != nil {
			return fmt.Errorf("add second factor; %w", err)
		}
		if err := changed(result, second.ErrTaken); err != nil {
			return err
		}

		return addCodes(ctx, tx, user, codes)
	})
}

// DeleteSecond also deletes the recovery codes.
func (s *Store) DeleteSecond(ctx context.Context, user string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM second_factors WHERE user_id = $1`, user)
	if err != nil {
		return fmt.Errorf("delete second factor; %w", err)
	}

	return changed(result, second.ErrNone)
}

// SetRecoveryCodes replaces all of them.
func (s *Store) SetRecoveryCodes(ctx context.Context, user string, codes []string) error {
	return s.change(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = $1`, user); err != nil {
			return fmt.Errorf("delete recovery codes; %w", err)
		}

		return addCodes(ctx, tx, user, codes)
	})
}

func addCodes(ctx context.Context, tx *sql.Tx, user string, codes []string) error {
	for _, code := range codes {
		_, err := tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, hash) VALUES ($1, $2)`, user, code)
		if err != nil {
			return fmt.Errorf("add recovery code; %w", err)
		}
	}

	return nil
}

// UseStep is false if a code of this time or a later one was used already.
func (s *Store) UseStep(ctx context.Context, user string, step int64) (bool, error) {
	return s.used(ctx, `UPDATE second_factors SET last_step = $1 WHERE user_id = $2 AND last_step < $1`, step, user)
}

// UseRecoveryCode deletes it. False if there is no such code.
func (s *Store) UseRecoveryCode(ctx context.Context, user, code string) (bool, error) {
	return s.used(ctx, `DELETE FROM recovery_codes WHERE user_id = $1 AND hash = $2`, user, code)
}

func (s *Store) used(ctx context.Context, query string, args ...any) (bool, error) {
	result, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("use code; %w", err)
	}

	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("use code; %w", err)
	}

	return count == 1, nil
}

func (s *Store) change(ctx context.Context, do func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin; %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := do(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit; %w", err)
	}

	return nil
}
