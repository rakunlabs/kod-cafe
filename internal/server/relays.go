package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/mail"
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

const relaysSetting = "relays"

// relaySettings are sealed in the database, and win over the file.
type relaySettings struct {
	// Addresses are what kod uses. Without any, it is this server.
	Addresses []string        `json:"addresses"`
	Admin     []relays.Config `json:"admin"`
}

func (p *web) loadRelays(ctx context.Context) error {
	sealed, err := p.users.Setting(ctx, relaysSetting)
	if errors.Is(err, mail.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	var kept relaySettings
	text, err := p.box.Open(relaysSetting, sealed)
	if err == nil {
		err = json.Unmarshal(text, &kept)
	}
	if err == nil {
		err = p.useRelays(kept)
	}
	if err != nil {
		// An administrator has to get in to enter them again.
		slog.ErrorContext(ctx, "read relay settings, using those of the file", "error", err)
	}

	return nil
}

func (p *web) useRelays(in relaySettings) error {
	if err := p.relays.Set(in.Admin); err != nil {
		return err
	}

	p.addresses = in.Addresses
	if len(in.Addresses) == 0 {
		p.addresses = []string{p.external}
	}
	p.rooms.SetRelays(p.addresses)

	return nil
}

func (p *web) relaysGet(http.ResponseWriter, *http.Request) (any, error) {
	p.relaysMu.Lock()
	defer p.relaysMu.Unlock()

	admin := []string{}
	for _, one := range p.relays.All() {
		admin = append(admin, one.URL)
	}

	return map[string]any{"addresses": p.addresses, "admin": admin, "own": p.external}, nil
}

func (p *web) relaysSet(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in relaySettings
	if err := input(r, &in); err != nil {
		return nil, err
	}

	p.relaysMu.Lock()
	defer p.relaysMu.Unlock()

	wrong := func(err error) error {
		if errors.Is(err, relays.ErrInvalid) {
			return bad("invalid", "Not saved: "+strings.TrimPrefix(err.Error(), relays.ErrInvalid.Error()+": ")+".")
		}

		return err
	}
	for i, text := range in.Addresses {
		address, err := relays.Address(text)
		if err != nil {
			return nil, wrong(err)
		}
		in.Addresses[i] = address
	}
	for i, one := range in.Admin {
		// Only the same server gets the key that is there.
		for _, old := range p.relays.All() {
			if one.Key == "" && strings.TrimRight(strings.TrimSpace(one.URL), "/") == old.URL {
				in.Admin[i].Key = old.Key
			}
		}
	}
	if _, err := relays.New(in.Admin); err != nil {
		return nil, wrong(err)
	}

	text, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	if err := p.users.SetSetting(r.Context(), relaysSetting, p.box.Seal(relaysSetting, text)); err != nil {
		return nil, err
	}
	slog.InfoContext(r.Context(), "changed relays", "addresses", in.Addresses, "by", me(r))

	return nil, p.useRelays(in)
}
