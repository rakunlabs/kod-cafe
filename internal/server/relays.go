package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/store"
)

const (
	permRooms = "rooms:write"

	// closedFor is how long an administrator keeps a room closed or somebody
	// out. For longer, there is disabling the account.
	closedFor = time.Hour
)

// userStore ends the connections of those who are disabled or deleted.
type userStore struct {
	*store.Store
	relays *relays.Relays
}

var _ users.Store = userStore{}

func (s userStore) UpdateUser(ctx context.Context, u *users.User) error {
	if err := s.Store.UpdateUser(ctx, u); err != nil {
		return err
	}
	if u.Disabled {
		s.relays.Shut(ctx, u.ID, "")
	}

	return nil
}

func (s userStore) DeleteUser(ctx context.Context, id string) error {
	if err := s.Store.DeleteUser(ctx, id); err != nil {
		return err
	}
	s.relays.Shut(ctx, id, "")

	return nil
}

// relayState is what a relay has said, or why it hasn't.
type relayState struct {
	relays.State
	Error string `json:"error,omitempty"`
}

func (p *web) openRooms(_ http.ResponseWriter, r *http.Request) (any, error) {
	out := []relayState{}
	for _, state := range p.relays.States(r.Context()) {
		one := relayState{State: state}
		if state.Err != nil {
			slog.WarnContext(r.Context(), "ask relay", "relay", state.URL, "error", state.Err)
			one.Error = state.Err.Error()
		}
		if one.Rooms == nil {
			one.Rooms = []relays.Room{}
		}
		out = append(out, one)
	}

	return map[string]any{"relays": out}, nil
}

type ending struct {
	Relay   string `json:"relay"`
	Room    string `json:"room"`
	Account string `json:"account"`
}

func (p *web) closeRoom(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in ending
	if err := input(r, &in); err != nil {
		return nil, err
	}

	return nil, ended(r, p.relays.CloseRoom(r.Context(), in.Relay, in.Room, closedFor), "room", in.Room)
}

func (p *web) removeGuest(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in ending
	if err := input(r, &in); err != nil {
		return nil, err
	}

	err := p.relays.Remove(r.Context(), in.Relay, in.Room, in.Account, closedFor)

	return nil, ended(r, err, "room", in.Room, "account", in.Account)
}

func ended(r *http.Request, err error, what ...any) error {
	switch {
	case errors.Is(err, relays.ErrUnknown):
		return &problem{http.StatusNotFound, "no_relay", "This relay is not in the settings any more."}
	case err != nil:
		slog.WarnContext(r.Context(), "end connections", append(what, "error", err)...)

		return &problem{http.StatusBadGateway, "relay", "That didn't work: " + err.Error() + "."}
	default:
		slog.InfoContext(r.Context(), "an administrator ended connections", append(what, "by", me(r))...)

		return nil
	}
}
