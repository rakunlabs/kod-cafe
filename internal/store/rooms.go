package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

var _ rooms.Store = (*Store)(nil)

// ClaimRoom makes a room if there is none with this ID, and returns the one
// that is there now.
func (s *Store) ClaimRoom(ctx context.Context, room rooms.Room) (*rooms.Room, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO rooms (id, owner_id, access, created_at) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO NOTHING`,
		room.ID, room.OwnerID, room.Access, time.Now().UnixMilli())
	if err != nil {
		return nil, fmt.Errorf("claim room; %w", err)
	}

	return s.Room(ctx, room.ID)
}

// Room returns rooms.ErrNotFound if there is none.
func (s *Store) Room(ctx context.Context, id string) (*rooms.Room, error) {
	room := rooms.Room{ID: id}

	err := s.db.QueryRowContext(ctx, `SELECT owner_id, access FROM rooms WHERE id = $1`, id).
		Scan(&room.OwnerID, &room.Access)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, rooms.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get room; %w", err)
	}

	return &room, nil
}

// RoomsOf returns those that somebody owns, the newest first.
func (s *Store) RoomsOf(ctx context.Context, ownerID string) ([]rooms.Room, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, access, name, created_at FROM rooms WHERE owner_id = $1 ORDER BY created_at DESC, id`, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list rooms; %w", err)
	}
	defer func() { _ = rows.Close() }()

	var found []rooms.Room
	for rows.Next() {
		var room rooms.Room
		if err := rows.Scan(&room.ID, &room.OwnerID, &room.Access, &room.Name, &room.Created); err != nil {
			return nil, fmt.Errorf("list rooms; %w", err)
		}

		found = append(found, room)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list rooms; %w", err)
	}

	return found, nil
}

// CountRooms counts those that somebody owns.
func (s *Store) CountRooms(ctx context.Context, ownerID string) (int, error) {
	var count int

	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM rooms WHERE owner_id = $1`, ownerID).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count rooms; %w", err)
	}

	return count, nil
}

// SetAccess changes who can get in.
func (s *Store) SetAccess(ctx context.Context, id string, access rooms.Access) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE rooms SET access = $1 WHERE id = $2`, access, id); err != nil {
		return fmt.Errorf("set access; %w", err)
	}

	return nil
}

// SetRoomName changes what the owner calls a room.
func (s *Store) SetRoomName(ctx context.Context, id, name string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE rooms SET name = $1 WHERE id = $2`, name, id); err != nil {
		return fmt.Errorf("name room; %w", err)
	}

	return nil
}

// DeleteRoom forgets a room and who was in it.
func (s *Store) DeleteRoom(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM rooms WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete room; %w", err)
	}

	return nil
}

// Listed says whether an account is in a list of a room.
func (s *Store) Listed(ctx context.Context, room, user string, list rooms.List) (bool, error) {
	var count int

	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM room_users WHERE room_id = $1 AND user_id = $2 AND kind = $3`, room, user, list).
		Scan(&count)
	if err != nil {
		return false, fmt.Errorf("find account in room; %w", err)
	}

	return count > 0, nil
}

// List returns the accounts in a list of a room.
func (s *Store) List(ctx context.Context, room string, list rooms.List) ([]rooms.User, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT u.id, u.username, u.name FROM room_users r JOIN `+AuthPrefix+`users u ON u.id = r.user_id
		WHERE r.room_id = $1 AND r.kind = $2 ORDER BY u.username_key`, room, list)
	if err != nil {
		return nil, fmt.Errorf("list accounts of room; %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := []rooms.User{}
	for rows.Next() {
		var user rooms.User
		if err := rows.Scan(&user.ID, &user.Username, &user.Name); err != nil {
			return nil, fmt.Errorf("list accounts of room; %w", err)
		}

		found = append(found, user)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list accounts of room; %w", err)
	}

	return found, nil
}

// Add puts an account in a list. Nothing changes if it is there already.
func (s *Store) Add(ctx context.Context, room, user string, list rooms.List) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO room_users (room_id, user_id, kind) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, room, user, list)
	if err != nil {
		return fmt.Errorf("add account to room; %w", err)
	}

	return nil
}

// Remove takes an account out of a list.
func (s *Store) Remove(ctx context.Context, room, user string, list rooms.List) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM room_users WHERE room_id = $1 AND user_id = $2 AND kind = $3`, room, user, list)
	if err != nil {
		return fmt.Errorf("remove account from room; %w", err)
	}

	return nil
}
