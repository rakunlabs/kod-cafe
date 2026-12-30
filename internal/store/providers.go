package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/providers"
)

var _ providers.Store = (*Store)(nil)

// Providers returns all of them.
func (s *Store) Providers(ctx context.Context) ([]providers.Provider, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, label, kind, issuer, client_id, client_secret, secret_in_body,
		enabled, signup, domains FROM providers ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("list providers; %w", err)
	}
	defer func() { _ = rows.Close() }()

	var found []providers.Provider
	for rows.Next() {
		var (
			p       providers.Provider
			domains string
		)
		if err := rows.Scan(&p.Name, &p.Label, &p.Kind, &p.Issuer, &p.ClientID, &p.Secret, &p.SecretInBody,
			&p.Enabled, &p.Signup, &domains); err != nil {
			return nil, fmt.Errorf("list providers; %w", err)
		}

		p.Domains = strings.Fields(domains)
		found = append(found, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list providers; %w", err)
	}

	return found, nil
}

// AddProvider returns providers.ErrTaken if there is one with this name.
func (s *Store) AddProvider(ctx context.Context, p providers.Provider) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO providers (name, label, kind, issuer, client_id, client_secret,
		secret_in_body, enabled, signup, domains) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
		p.Name, p.Label, p.Kind, p.Issuer, p.ClientID, p.Secret, p.SecretInBody, p.Enabled, p.Signup,
		strings.Join(p.Domains, " "))
	if err != nil {
		return fmt.Errorf("add provider; %w", err)
	}

	return changed(result, providers.ErrTaken)
}

// SetProvider changes everything but the name, the kind and the issuer:
// with another issuer, somebody else could have the same subject.
func (s *Store) SetProvider(ctx context.Context, p providers.Provider) error {
	result, err := s.db.ExecContext(ctx, `UPDATE providers SET label = $1, client_id = $2, client_secret = $3,
		secret_in_body = $4, enabled = $5, signup = $6, domains = $7 WHERE name = $8`,
		p.Label, p.ClientID, p.Secret, p.SecretInBody, p.Enabled, p.Signup, strings.Join(p.Domains, " "), p.Name)
	if err != nil {
		return fmt.Errorf("change provider; %w", err)
	}

	return changed(result, providers.ErrNotFound)
}

// DeleteProvider also forgets who has signed in with it.
func (s *Store) DeleteProvider(ctx context.Context, name string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM providers WHERE name = $1`, name)
	if err != nil {
		return fmt.Errorf("delete provider; %w", err)
	}

	return changed(result, providers.ErrNotFound)
}

// Identity says whose account it is here. providers.ErrNotFound if nobody's.
func (s *Store) Identity(ctx context.Context, provider, subject string) (string, error) {
	var user string

	err := s.db.QueryRowContext(ctx,
		`SELECT user_id FROM identities WHERE provider = $1 AND subject = $2`, provider, subject).Scan(&user)
	if errors.Is(err, sql.ErrNoRows) {
		return "", providers.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("find identity; %w", err)
	}

	return user, nil
}

// AddIdentity returns providers.ErrTaken if the identity belongs to somebody,
// or the user has another one of this provider.
func (s *Store) AddIdentity(ctx context.Context, user string, id providers.Identity) error {
	result, err := s.db.ExecContext(ctx, `INSERT INTO identities (provider, subject, user_id, label, created_at)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
		id.Provider, id.Subject, user, id.Label, time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("add identity; %w", err)
	}

	return changed(result, providers.ErrTaken)
}

// Identities returns those of a user.
func (s *Store) Identities(ctx context.Context, user string) ([]providers.Identity, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider, subject, label FROM identities WHERE user_id = $1 ORDER BY provider`, user)
	if err != nil {
		return nil, fmt.Errorf("list identities; %w", err)
	}
	defer func() { _ = rows.Close() }()

	var found []providers.Identity
	for rows.Next() {
		var id providers.Identity
		if err := rows.Scan(&id.Provider, &id.Subject, &id.Label); err != nil {
			return nil, fmt.Errorf("list identities; %w", err)
		}

		found = append(found, id)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list identities; %w", err)
	}

	return found, nil
}

// DeleteIdentity disconnects a provider from a user.
func (s *Store) DeleteIdentity(ctx context.Context, user, provider string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM identities WHERE user_id = $1 AND provider = $2`, user, provider)
	if err != nil {
		return fmt.Errorf("delete identity; %w", err)
	}

	return nil
}

func changed(result sql.Result, otherwise error) error {
	count, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count changes; %w", err)
	}
	if count == 0 {
		return otherwise
	}

	return nil
}
