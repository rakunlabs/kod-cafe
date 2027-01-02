// Package invites passes on invitations between friends. The kod of the one who
// invites encrypts the link for the computers of the other one, so nobody can
// read it here.
package invites

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

const (
	// MaxDevices is how many computers an account has. The one that was not
	// used for the longest time goes first.
	MaxDevices = 10
	// maxBox is enough for a link and the name of a project.
	maxBox = 1200

	// Lasts is how long an invitation stays, and deviceLasts a computer that
	// is not used.
	Lasts       = 7 * 24 * time.Hour
	deviceLasts = 180 * 24 * time.Hour
)

var (
	ErrInvalid    = errors.New("the request is not right")
	ErrNoFriend   = errors.New("you can only invite friends")
	ErrNoDevice   = errors.New("they have not used a kod that takes invitations yet, so send them the link")
	ErrBlocked    = errors.New("you keep this account out of the room, so let it in again first")
	ErrTooOften   = errors.New("these are too many invitations, so try again in an hour")
	ErrNotFound   = errors.New("there is no such invitation")
	ErrNotUsed    = errors.New("there is no such computer")
	ErrNotYourOwn = errors.New("you can only invite to a room of your own")
)

// Device is a computer with kod.
type Device struct {
	Key string `json:"key"`
	// Code is for comparing the key. kod shows the same one.
	Code string `json:"code"`
	Seen int64  `json:"seen"`
}

// Invitation is one for a room.
type Invitation struct {
	From    rooms.User `json:"from"`
	Room    string     `json:"room"`
	Created int64      `json:"created"`
	// Box is for the computer that has asked.
	Box string `json:"box,omitempty"`
	// Boxes are by key.
	Boxes map[string]string `json:"-"`
}

// Store keeps computers and invitations. Times are in milliseconds since 1970.
type Store interface {
	// Devices returns those that were used since then, and since the account
	// was signed out everywhere.
	Devices(ctx context.Context, user string, since int64) ([]Device, error)
	// SeeDevice adds or updates one, and keeps at most so many.
	SeeDevice(ctx context.Context, user, key string, now int64, most int) error
	DeleteDevice(ctx context.Context, user, key string) (bool, error)

	// Invite is true if there was none that still holds since then.
	Invite(ctx context.Context, room, to string, boxes map[string]string, now, since int64) (bool, error)
	InvitationsFor(ctx context.Context, user string, since int64) ([]Invitation, error)
	DeleteInvitation(ctx context.Context, room, to string) (bool, error)
	// DeleteInvitationsBetween deletes those of two in both directions.
	DeleteInvitationsBetween(ctx context.Context, a, b string) error

	AreFriends(ctx context.Context, a, b string) (bool, error)
	Room(ctx context.Context, id string) (*rooms.Room, error)
	Listed(ctx context.Context, room, user string, list rooms.List) (bool, error)
	Add(ctx context.Context, room, user string, list rooms.List) error
}

// Service is what the API uses.
type Service struct {
	store Store
	// allow says whether an account may invite once more.
	allow func(me string) bool
	// invited is told about each new invitation.
	invited func(ctx context.Context, from, to string)
	now     func() time.Time
}

// New returns a Service.
func New(store Store, allow func(me string) bool, invited func(ctx context.Context, from, to string)) *Service {
	return &Service{store: store, allow: allow, invited: invited, now: time.Now}
}

func validKey(key string) bool {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(key)

	return err == nil && len(raw) == 32
}

var letters = base32.StdEncoding.WithPadding(base32.NoPadding)

// Code is the beginning of a hash, in groups that people can read out.
func Code(key string) string {
	raw, _ := base64.RawURLEncoding.DecodeString(key)
	sum := sha256.Sum256(raw)
	code := strings.ToLower(letters.EncodeToString(sum[:10]))

	return code[:4] + " " + code[4:8] + " " + code[8:12] + " " + code[12:]
}

// Devices returns the computers of an account.
func (s *Service) Devices(ctx context.Context, user string) ([]Device, error) {
	found, err := s.store.Devices(ctx, user, s.now().Add(-deviceLasts).UnixMilli())
	for i := range found {
		found[i].Code = Code(found[i].Key)
	}

	return found, err
}

// See says that somebody uses a computer.
func (s *Service) See(ctx context.Context, me, key string) error {
	if !validKey(key) {
		return ErrInvalid
	}

	return s.store.SeeDevice(ctx, me, key, s.now().UnixMilli(), MaxDevices)
}

// Forget removes a computer. It is there again once kod is used on it.
func (s *Service) Forget(ctx context.Context, me, key string) error {
	known, err := s.store.DeleteDevice(ctx, me, key)
	if err == nil && !known {
		return ErrNotUsed
	}

	return err
}

// KeysOf returns the keys of a friend.
func (s *Service) KeysOf(ctx context.Context, me, friend string) ([]string, error) {
	if ok, err := s.store.AreFriends(ctx, me, friend); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNoFriend
	}

	devices, err := s.Devices(ctx, friend)
	if err != nil {
		return nil, err
	}

	keys := []string{}
	for _, device := range devices {
		keys = append(keys, device.Key)
	}

	return keys, nil
}

// Invite takes the place of an older one to the same room. Who is invited may
// enter, also if only people on the list may.
func (s *Service) Invite(ctx context.Context, me, room, to string, boxes map[string]string) error {
	if len(boxes) > MaxDevices {
		return ErrInvalid
	}
	for key, box := range boxes {
		if !validKey(key) || box == "" || len(box) > maxBox {
			return ErrInvalid
		}
	}
	if len(boxes) == 0 {
		return ErrNoDevice
	}
	if !s.allow(me) {
		return ErrTooOften
	}

	known, err := s.store.Room(ctx, room)
	if err != nil {
		return err
	}
	if known.OwnerID != me {
		return ErrNotYourOwn
	}
	if ok, err := s.store.AreFriends(ctx, me, to); err != nil {
		return err
	} else if !ok {
		return ErrNoFriend
	}
	if blocked, err := s.store.Listed(ctx, room, to, rooms.ListBlocked); err != nil {
		return err
	} else if blocked {
		return ErrBlocked
	}

	if known.Access == rooms.AccessChosen {
		if err := s.store.Add(ctx, room, to, rooms.ListPeople); err != nil {
			return err
		}
	}

	now := s.now()
	isNew, err := s.store.Invite(ctx, room, to, boxes, now.UnixMilli(), now.Add(-Lasts).UnixMilli())
	if err != nil {
		return err
	}
	// kod sends them again by itself when the link changes.
	if isNew {
		s.invited(ctx, me, to)
	}

	return nil
}

// For returns the invitations of an account. With a key, only those that this
// computer can read.
func (s *Service) For(ctx context.Context, me, key string) ([]Invitation, error) {
	if key != "" {
		if err := s.See(ctx, me, key); err != nil {
			return nil, err
		}
	}

	all, err := s.store.InvitationsFor(ctx, me, s.now().Add(-Lasts).UnixMilli())
	if err != nil {
		return nil, err
	}

	out := []Invitation{}
	for _, one := range all {
		one.Box = one.Boxes[key]
		if key == "" || one.Box != "" {
			out = append(out, one)
		}
	}

	return out, nil
}

// Refuse deletes an invitation that an account has got.
func (s *Service) Refuse(ctx context.Context, me, room string) error {
	known, err := s.store.DeleteInvitation(ctx, room, me)
	if err == nil && !known {
		return ErrNotFound
	}

	return err
}

// FriendsEnded is for two who are no friends any more.
func (s *Service) FriendsEnded(ctx context.Context, a, b string) error {
	return s.store.DeleteInvitationsBetween(ctx, a, b)
}
