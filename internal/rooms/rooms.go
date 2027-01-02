// Package rooms decides who may open and join rooms. It knows neither what is
// in them nor their links.
package rooms

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/rakunlabs/kod-cafe/internal/ticket"
)

// Limits for one account, so that nobody fills the database.
const (
	MaxRooms = 200
	MaxUsers = 500
	maxName  = 60
)

// Access says which accounts get a ticket for a guest.
type Access string

const (
	// AccessAnyone also lets people in who have no account.
	AccessAnyone Access = "anyone"
	// AccessAccounts lets in everybody with an account.
	AccessAccounts Access = "accounts"
	// AccessFriends lets in the friends of the owner.
	AccessFriends Access = "friends"
	// AccessChosen lets in the accounts in ListPeople.
	AccessChosen Access = "chosen"
)

// List is one of the two that each room has.
type List string

const (
	// ListPeople has those who may come in.
	ListPeople List = "people"
	// ListBlocked has those who may not, whatever the access is.
	ListBlocked List = "blocked"
)

// Roles of a ticket.
const (
	RoleHost  = "host"
	RoleGuest = "guest"
)

var (
	ErrNotFound  = errors.New("there is no such room")
	ErrNoUser    = errors.New("there is no such user")
	ErrForbidden = errors.New("you may not do this in the room")
	ErrInvalid   = errors.New("the request is not right")
	ErrTooMany   = errors.New("there are too many")
)

// Room is one that somebody has made.
type Room struct {
	ID      string
	OwnerID string
	Access  Access
	// Name is what the owner calls it on the web page.
	Name string
	// Created is in milliseconds since 1970.
	Created int64
}

// User is an account as others see it.
type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

// Store keeps rooms. Room and ClaimRoom return ErrNotFound for unknown ones.
type Store interface {
	ClaimRoom(ctx context.Context, room Room) (*Room, error)
	Room(ctx context.Context, id string) (*Room, error)
	RoomsOf(ctx context.Context, ownerID string) ([]Room, error)
	CountRooms(ctx context.Context, ownerID string) (int, error)
	SetAccess(ctx context.Context, id string, access Access) error
	SetRoomName(ctx context.Context, id, name string) error
	DeleteRoom(ctx context.Context, id string) error
	Listed(ctx context.Context, room, user string, list List) (bool, error)
	List(ctx context.Context, room string, list List) ([]User, error)
	Add(ctx context.Context, room, user string, list List) error
	Remove(ctx context.Context, room, user string, list List) error
	AreFriends(ctx context.Context, a, b string) (bool, error)
	// DeleteInvitation is for who is blocked.
	DeleteInvitation(ctx context.Context, room, to string) (bool, error)
}

// Finder looks for accounts. It returns ErrNoUser for unknown ones.
type Finder interface {
	ByUsername(ctx context.Context, username string) (*User, error)
	ByID(ctx context.Context, id string) (*User, error)
}

// Shut ends the connections of an account in a room.
type Shut func(ctx context.Context, account, room string)

// Inside says which accounts are in which rooms now, as far as the relays
// tell.
type Inside func(ctx context.Context) map[string][]string

// Service is what the API uses.
type Service struct {
	store  Store
	users  Finder
	signer *ticket.Signer
	issuer string
	relays atomic.Pointer[[]string]
	shut   Shut
	inside Inside
	now    func() time.Time
}

// New returns a Service. issuer is the public address of this server, and
// relays are those that tickets may be for.
func New(
	store Store, users Finder, signer *ticket.Signer, issuer string, relays []string, shut Shut, inside Inside,
) *Service {
	s := &Service{
		store:  store,
		users:  users,
		signer: signer,
		issuer: strings.TrimRight(issuer, "/"),
		shut:   shut,
		inside: inside,
		now:    time.Now,
	}
	s.SetRelays(relays)

	return s
}

// SetRelays changes which relays tickets may be for.
func (s *Service) SetRelays(relays []string) {
	clean := make([]string, 0, len(relays))
	for _, relay := range relays {
		clean = append(clean, strings.TrimRight(relay, "/"))
	}
	s.relays.Store(&clean)
}

// User returns an account.
func (s *Service) User(ctx context.Context, id string) (*User, error) { return s.users.ByID(ctx, id) }

// ValidID says whether an ID can be the name of a room, which is a hash of 16
// bytes.
func ValidID(id string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(id)

	return err == nil && len(raw) == 16
}

// Put makes a room or changes who gets in. The first who does so owns it.
func (s *Service) Put(ctx context.Context, me, id string, access Access) error {
	if !ValidID(id) || !slices.Contains([]Access{AccessAnyone, AccessAccounts, AccessFriends, AccessChosen}, access) {
		return ErrInvalid
	}

	room, err := s.store.Room(ctx, id)
	if errors.Is(err, ErrNotFound) {
		count, err := s.store.CountRooms(ctx, me)
		if err != nil {
			return err
		}
		if count >= MaxRooms {
			return fmt.Errorf("%w rooms", ErrTooMany)
		}

		room, err = s.store.ClaimRoom(ctx, Room{ID: id, OwnerID: me, Access: access})
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	// Somebody else may have been faster.
	if room.OwnerID != me {
		return ErrForbidden
	}
	if room.Access == access {
		return nil
	}

	if err := s.store.SetAccess(ctx, id, access); err != nil {
		return err
	}
	s.lookAgain(ctx, *room)

	return nil
}

// lookAgain ends the connections of accounts that may not be in these rooms
// any more. Nobody waits for it.
func (s *Service) lookAgain(ctx context.Context, these ...Room) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		inside := s.inside(ctx)
		for _, old := range these {
			if len(inside[old.ID]) == 0 {
				continue
			}

			room, err := s.store.Room(ctx, old.ID)
			for _, who := range inside[old.ID] {
				ok := true
				if err == nil {
					ok, err = s.mayHave(ctx, who, room, RoleGuest)
				}
				if err == nil && !ok {
					s.shut(ctx, who, room.ID)
				}
			}
			if err != nil {
				slog.WarnContext(ctx, "look who is in a room", "error", err)
			}
		}
	}()
}

// FriendsEnded is for two who are no friends any more.
func (s *Service) FriendsEnded(ctx context.Context, a, b string) {
	var open []Room
	for _, owner := range []string{a, b} {
		mine, err := s.store.RoomsOf(ctx, owner)
		if err != nil {
			slog.WarnContext(ctx, "list rooms after a friendship", "error", err)
		}
		for _, room := range mine {
			if room.Access == AccessFriends {
				open = append(open, room)
			}
		}
	}
	if len(open) > 0 {
		s.lookAgain(ctx, open...)
	}
}

// Info is what the owner sees.
type Info struct {
	Access  Access `json:"access"`
	People  []User `json:"people"`
	Blocked []User `json:"blocked"`
}

// Mine returns the rooms of an account, the newest first.
func (s *Service) Mine(ctx context.Context, me string) ([]Room, error) {
	return s.store.RoomsOf(ctx, me)
}

// Get returns a room of one's own.
func (s *Service) Get(ctx context.Context, me, id string) (*Info, error) {
	room, err := s.own(ctx, me, id)
	if err != nil {
		return nil, err
	}

	people, err := s.store.List(ctx, id, ListPeople)
	if err != nil {
		return nil, err
	}

	blocked, err := s.store.List(ctx, id, ListBlocked)
	if err != nil {
		return nil, err
	}

	return &Info{Access: room.Access, People: people, Blocked: blocked}, nil
}

// Rename changes what the owner calls a room. An empty name takes it away.
func (s *Service) Rename(ctx context.Context, me, id, name string) error {
	if _, err := s.own(ctx, me, id); err != nil {
		return err
	}

	name = strings.TrimSpace(name)
	if len([]rune(name)) > maxName || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("%w: a name has at most %d letters", ErrInvalid, maxName)
	}

	return s.store.SetRoomName(ctx, id, name)
}

// Delete forgets a room of one's own.
func (s *Service) Delete(ctx context.Context, me, id string) error {
	if _, err := s.own(ctx, me, id); err != nil {
		return err
	}

	return s.store.DeleteRoom(ctx, id)
}

// Change puts an account in a list of one's own room, or takes it out. who is
// a username for ListPeople, and an ID for ListBlocked: those come from
// tickets, and stay the same when somebody changes their name.
func (s *Service) Change(ctx context.Context, me, id string, list List, who string, on bool) error {
	room, err := s.own(ctx, me, id)
	if err != nil {
		return err
	}

	find := s.users.ByUsername
	if list == ListBlocked {
		find = s.users.ByID
	}

	user, err := find(ctx, who)
	if err != nil {
		return err
	}

	if !on {
		if err := s.store.Remove(ctx, id, user.ID, list); err != nil {
			return err
		}
		if list == ListPeople {
			s.lookAgain(ctx, *room)
		}

		return nil
	}
	if user.ID == me {
		return fmt.Errorf("%w: it is your own room", ErrInvalid)
	}

	known, err := s.store.List(ctx, id, list)
	if err != nil {
		return err
	}
	if len(known) >= MaxUsers {
		return fmt.Errorf("%w people", ErrTooMany)
	}

	if err := s.store.Add(ctx, id, user.ID, list); err != nil {
		return err
	}
	if list == ListBlocked {
		if _, err := s.store.DeleteInvitation(ctx, id, user.ID); err != nil {
			return err
		}
		s.shut(ctx, user.ID, id)
	}

	return nil
}

// Ticket signs a ticket if the account may have it.
func (s *Service) Ticket(ctx context.Context, me, id, role, relay string) (string, error) {
	relay = strings.TrimRight(relay, "/")
	if !ValidID(id) || (role != RoleHost && role != RoleGuest) {
		return "", ErrInvalid
	}
	if !slices.Contains(*s.relays.Load(), relay) {
		return "", fmt.Errorf("%w: this server does not belong to %s", ErrInvalid, s.issuer)
	}

	user, err := s.users.ByID(ctx, me)
	if err != nil {
		return "", err
	}

	room, err := s.store.Room(ctx, id)
	if err != nil {
		return "", err
	}

	if ok, err := s.mayHave(ctx, me, room, role); err != nil {
		return "", err
	} else if !ok {
		return "", ErrForbidden
	}

	return s.signer.Sign(ticket.Claims{
		Issuer:   s.issuer,
		Audience: relay,
		Subject:  me,
		// Everybody can choose any name, but only one a username.
		Name:   user.Username,
		Room:   id,
		Role:   role,
		Anyone: role == RoleHost && room.Access == AccessAnyone,
	}, s.now())
}

func (s *Service) mayHave(ctx context.Context, me string, room *Room, role string) (bool, error) {
	// The owner can also join from another computer.
	if room.OwnerID == me {
		return true, nil
	}
	if role == RoleHost {
		return false, nil
	}

	blocked, err := s.store.Listed(ctx, room.ID, me, ListBlocked)
	if err != nil || blocked {
		return false, err
	}
	switch room.Access {
	case AccessChosen:
		return s.store.Listed(ctx, room.ID, me, ListPeople)
	case AccessFriends:
		return s.store.AreFriends(ctx, room.OwnerID, me)
	default:
		return true, nil
	}
}

func (s *Service) own(ctx context.Context, me, id string) (*Room, error) {
	room, err := s.store.Room(ctx, id)
	if err != nil {
		return nil, err
	}
	if room.OwnerID != me {
		return nil, ErrForbidden
	}

	return room, nil
}
