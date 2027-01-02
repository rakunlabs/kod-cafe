package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/invites"
)

var _ invites.Store = (*Store)(nil)

// seenEvery is how exact the time is at which a computer was used last.
const seenEvery = time.Hour

// Devices returns the computers of an account, the last used first.
func (s *Store) Devices(ctx context.Context, user string, since int64) ([]invites.Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.public_key, d.seen_at FROM devices d
		JOIN `+AuthPrefix+`users u ON u.id = d.user_id
		WHERE d.user_id = $1 AND d.seen_at >= $2 AND d.seen_at >= u.signed_out_at
		ORDER BY d.seen_at DESC, d.public_key`, user, since)
	if err != nil {
		return nil, fmt.Errorf("list devices; %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := []invites.Device{}
	for rows.Next() {
		var device invites.Device
		if err := rows.Scan(&device.Key, &device.Seen); err != nil {
			return nil, fmt.Errorf("list devices; %w", err)
		}
		found = append(found, device)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list devices; %w", err)
	}

	return found, nil
}

// SeeDevice adds a computer, or says that it was used now.
func (s *Store) SeeDevice(ctx context.Context, user, key string, now int64, most int) error {
	// kod asks often, and most of the time there is nothing to write.
	var fresh int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM devices d JOIN `+AuthPrefix+`users u ON u.id = d.user_id
		WHERE d.user_id = $1 AND d.public_key = $2 AND d.seen_at > $3 AND d.seen_at >= u.signed_out_at`,
		user, key, now-seenEvery.Milliseconds()).Scan(&fresh)
	if err != nil {
		return fmt.Errorf("find device; %w", err)
	}
	if fresh > 0 {
		return nil
	}

	return s.change(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO devices (user_id, public_key, created_at, seen_at)
			VALUES ($1, $2, $3, $3) ON CONFLICT (user_id, public_key) DO UPDATE SET seen_at = excluded.seen_at`,
			user, key, now)
		if err != nil {
			return fmt.Errorf("see device; %w", err)
		}

		_, err = tx.ExecContext(ctx, `DELETE FROM devices WHERE user_id = $1 AND public_key <> $2 AND public_key NOT IN (
			SELECT public_key FROM devices WHERE user_id = $1 AND public_key <> $2
			ORDER BY seen_at DESC, public_key LIMIT $3)`, user, key, most-1)
		if err != nil {
			return fmt.Errorf("forget old devices; %w", err)
		}

		return nil
	})
}

// DeleteDevice is true if there was one.
func (s *Store) DeleteDevice(ctx context.Context, user, key string) (bool, error) {
	return s.used(ctx, `DELETE FROM devices WHERE user_id = $1 AND public_key = $2`, user, key)
}

// Invite adds or replaces an invitation. True if there was none since then.
func (s *Store) Invite(
	ctx context.Context, room, to string, boxes map[string]string, now, since int64,
) (bool, error) {
	text, err := json.Marshal(boxes)
	if err != nil {
		return false, fmt.Errorf("encode invitation; %w", err)
	}

	known := 0
	err = s.change(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations
			WHERE room_id = $1 AND to_id = $2 AND created_at >= $3`, room, to, since).Scan(&known)
		if err != nil {
			return fmt.Errorf("find invitation; %w", err)
		}

		_, err = tx.ExecContext(ctx, `INSERT INTO invitations (room_id, to_id, boxes, created_at) VALUES ($1, $2, $3, $4)
			ON CONFLICT (room_id, to_id) DO UPDATE SET boxes = excluded.boxes, created_at = excluded.created_at`,
			room, to, string(text), now)
		if err != nil {
			return fmt.Errorf("add invitation; %w", err)
		}

		return nil
	})

	return known == 0, err
}

// InvitationsFor returns those that an account has got, the newest first.
func (s *Store) InvitationsFor(ctx context.Context, user string, since int64) ([]invites.Invitation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT i.room_id, i.boxes, i.created_at, u.id, u.username, u.name
		FROM invitations i JOIN rooms r ON r.id = i.room_id JOIN `+AuthPrefix+`users u ON u.id = r.owner_id
		WHERE i.to_id = $1 AND i.created_at >= $2 ORDER BY i.created_at DESC, i.room_id`, user, since)
	if err != nil {
		return nil, fmt.Errorf("list invitations; %w", err)
	}
	defer func() { _ = rows.Close() }()

	var found []invites.Invitation
	for rows.Next() {
		var (
			one   invites.Invitation
			boxes string
		)
		if err := rows.Scan(&one.Room, &boxes, &one.Created, &one.From.ID, &one.From.Username, &one.From.Name); err != nil {
			return nil, fmt.Errorf("list invitations; %w", err)
		}
		if err := json.Unmarshal([]byte(boxes), &one.Boxes); err != nil {
			return nil, fmt.Errorf("read invitation; %w", err)
		}
		found = append(found, one)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list invitations; %w", err)
	}

	return found, nil
}

// DeleteInvitation is true if there was one.
func (s *Store) DeleteInvitation(ctx context.Context, room, to string) (bool, error) {
	return s.used(ctx, `DELETE FROM invitations WHERE room_id = $1 AND to_id = $2`, room, to)
}

// DeleteInvitationsBetween deletes those of two in both directions.
func (s *Store) DeleteInvitationsBetween(ctx context.Context, a, b string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM invitations
		WHERE (to_id = $1 AND room_id IN (SELECT id FROM rooms WHERE owner_id = $2))
		OR (to_id = $2 AND room_id IN (SELECT id FROM rooms WHERE owner_id = $1))`, a, b)
	if err != nil {
		return fmt.Errorf("delete invitations; %w", err)
	}

	return nil
}

// DeleteOldInvitations forgets what nobody sees any more.
func (s *Store) DeleteOldInvitations(ctx context.Context, before time.Time) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM invitations WHERE created_at < $1`, before.UnixMilli()); err != nil {
		return fmt.Errorf("delete old invitations; %w", err)
	}

	return nil
}
