// Package friends knows who wants to work with whom. Both have to agree.
package friends

import (
	"context"
	"errors"

	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

// Max is how many friends and open questions of one's own an account has.
const Max = 500

var (
	ErrSelf     = errors.New("this is you")
	ErrTooMany  = errors.New("you have too many friends and open requests")
	ErrTooOften = errors.New("you have asked too many people, so try again in an hour")
	ErrNotFound = errors.New("there is no such request")
)

// List is what an account sees.
type List struct {
	Friends []rooms.User `json:"friends"`
	// Asked are those who wait for an answer of the account.
	Asked []rooms.User `json:"asked"`
	// Waiting are those whom the account has asked. It doesn't learn that
	// somebody has said no.
	Waiting []rooms.User `json:"waiting"`
}

// Store keeps who is a friend of whom.
type Store interface {
	FriendsOf(ctx context.Context, me string) (*List, error)
	CountFriends(ctx context.Context, me string) (int, error)
	// AskFriend also agrees if the other one has asked before. Who was
	// refused can ask again, but the other one doesn't see it.
	AskFriend(ctx context.Context, me, other string) error
	// AcceptFriend returns ErrNotFound if the other one has not asked.
	AcceptFriend(ctx context.Context, me, other string) error
	// EndFriend refuses, takes back, or ends what there is. True if the two
	// were friends.
	EndFriend(ctx context.Context, me, other string) (bool, error)
}

// Service is what the API uses.
type Service struct {
	store Store
	users rooms.Finder
	// allow says whether an account may ask once more.
	allow func(me string) bool
	// ended is told when two are no friends any more.
	ended func(ctx context.Context, a, b string)
}

// New returns a Service.
func New(
	store Store, users rooms.Finder, allow func(me string) bool, ended func(ctx context.Context, a, b string),
) *Service {
	return &Service{store: store, users: users, allow: allow, ended: ended}
}

// List returns all that an account sees.
func (s *Service) List(ctx context.Context, me string) (*List, error) {
	return s.store.FriendsOf(ctx, me)
}

// Ask asks somebody by username.
func (s *Service) Ask(ctx context.Context, me, username string) error {
	if !s.allow(me) {
		return ErrTooOften
	}

	other, err := s.users.ByUsername(ctx, username)
	if err != nil {
		return err
	}
	if other.ID == me {
		return ErrSelf
	}

	count, err := s.store.CountFriends(ctx, me)
	if err != nil {
		return err
	}
	if count >= Max {
		return ErrTooMany
	}

	return s.store.AskFriend(ctx, me, other.ID)
}

// Accept agrees to what somebody has asked.
func (s *Service) Accept(ctx context.Context, me, other string) error {
	return s.store.AcceptFriend(ctx, me, other)
}

// End refuses, takes a question back, or ends a friendship.
func (s *Service) End(ctx context.Context, me, other string) error {
	were, err := s.store.EndFriend(ctx, me, other)
	if err == nil && were {
		s.ended(ctx, me, other)
	}

	return err
}
