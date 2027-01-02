package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/friends"
	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

var _ friends.Store = (*Store)(nil)

func inOrder(a, b string) (string, string) {
	if a < b {
		return a, b
	}

	return b, a
}

// FriendsOf returns friends and open questions, by name.
func (s *Store) FriendsOf(ctx context.Context, me string) (*friends.List, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id, u.username, u.name, f.asked_by, f.state
		FROM friends f JOIN `+AuthPrefix+`users u ON u.id = CASE WHEN f.low_id = $1 THEN f.high_id ELSE f.low_id END
		WHERE f.low_id = $1 OR f.high_id = $1 ORDER BY u.username_key`, me)
	if err != nil {
		return nil, fmt.Errorf("list friends; %w", err)
	}
	defer func() { _ = rows.Close() }()

	found := &friends.List{Friends: []rooms.User{}, Asked: []rooms.User{}, Waiting: []rooms.User{}}
	for rows.Next() {
		var (
			user    rooms.User
			by, how string
		)
		if err := rows.Scan(&user.ID, &user.Username, &user.Name, &by, &how); err != nil {
			return nil, fmt.Errorf("list friends; %w", err)
		}

		switch {
		case how == "friends":
			found.Friends = append(found.Friends, user)
		case how == "asked" && by != me:
			found.Asked = append(found.Asked, user)
		case how != "gone" && by == me:
			found.Waiting = append(found.Waiting, user)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list friends; %w", err)
	}

	return found, nil
}

// CountFriends counts friends and the questions of one's own.
func (s *Store) CountFriends(ctx context.Context, me string) (int, error) {
	var count int

	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM friends
		WHERE (low_id = $1 OR high_id = $1) AND (state = 'friends' OR asked_by = $1)`, me).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count friends; %w", err)
	}

	return count, nil
}

// AreFriends says whether both have agreed.
func (s *Store) AreFriends(ctx context.Context, a, b string) (bool, error) {
	var count int

	low, high := inOrder(a, b)
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM friends WHERE low_id = $1 AND high_id = $2 AND state = 'friends'`, low, high).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("find friend; %w", err)
	}

	return count > 0, nil
}

// AskFriend does it in one step, so two who ask each other at the same time
// are friends.
func (s *Store) AskFriend(ctx context.Context, me, other string) error {
	low, high := inOrder(me, other)
	_, err := s.db.ExecContext(ctx, `INSERT INTO friends (low_id, high_id, asked_by, state, created_at)
		VALUES ($1, $2, $3, 'asked', $4) ON CONFLICT (low_id, high_id) DO UPDATE SET
		state = CASE
			WHEN friends.state = 'friends' THEN 'friends'
			WHEN friends.asked_by = excluded.asked_by THEN CASE WHEN friends.state = 'gone' THEN 'refused' ELSE friends.state END
			WHEN friends.state = 'gone' THEN 'asked'
			ELSE 'friends' END,
		asked_by = CASE WHEN friends.state = 'gone' THEN excluded.asked_by ELSE friends.asked_by END`,
		low, high, me, time.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("ask friend; %w", err)
	}

	return nil
}

// AcceptFriend returns friends.ErrNotFound if the other one has not asked.
func (s *Store) AcceptFriend(ctx context.Context, me, other string) error {
	low, high := inOrder(me, other)
	result, err := s.db.ExecContext(ctx, `UPDATE friends SET state = 'friends'
		WHERE low_id = $1 AND high_id = $2 AND asked_by = $3 AND state IN ('asked', 'friends')`, low, high, other)
	if err != nil {
		return fmt.Errorf("accept friend; %w", err)
	}

	return changed(result, friends.ErrNotFound)
}

// EndFriend is true if the two were friends.
func (s *Store) EndFriend(ctx context.Context, me, other string) (bool, error) {
	low, high := inOrder(me, other)
	were := false

	err := s.change(ctx, func(tx *sql.Tx) error {
		for i, query := range []string{
			`DELETE FROM friends WHERE low_id = $1 AND high_id = $2 AND state = 'friends' AND $3 <> ''`,
			`DELETE FROM friends WHERE low_id = $1 AND high_id = $2 AND state = 'asked' AND asked_by = $3`,
			`UPDATE friends SET state = 'refused' WHERE low_id = $1 AND high_id = $2 AND state = 'asked' AND asked_by <> $3`,
			`UPDATE friends SET state = 'gone' WHERE low_id = $1 AND high_id = $2 AND state = 'refused' AND asked_by = $3`,
		} {
			result, err := tx.ExecContext(ctx, query, low, high, me)
			if err != nil {
				return fmt.Errorf("end friend; %w", err)
			}
			count, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("end friend; %w", err)
			}
			if count > 0 {
				were = i == 0

				return nil
			}
		}

		return friends.ErrNotFound
	})

	return were, err
}
