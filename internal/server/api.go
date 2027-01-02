package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/middleware/auth/identity"

	"github.com/rakunlabs/kod-cafe/internal/friends"
	"github.com/rakunlabs/kod-cafe/internal/invites"
	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

const maxBody = 16 << 10

// api is what kod uses, see docs/protocol.md in the kod repository.
type api struct {
	rooms   *rooms.Service
	friends *friends.Service
	invites *invites.Service
}

func newAPI(rooms *rooms.Service, friends *friends.Service, invites *invites.Service) *api {
	return &api{rooms, friends, invites}
}

// handler does something for the account me, and returns what to answer. nil
// means that there is nothing to say.
type handler func(r *http.Request, me string) (any, error)

// mount is called for kod, and again for the pages, which have another prefix
// and want a session in place of a token. They need no tickets.
func (a *api) mount(mux *ada.Server, prefix string, guard []func(http.Handler) http.Handler) {
	for _, route := range []struct {
		method, path string
		do           handler
	}{
		{http.MethodGet, "/me", a.me},
		{http.MethodGet, "/rooms/{room}", a.get},
		{http.MethodPut, "/rooms/{room}", a.put},
		{http.MethodDelete, "/rooms/{room}", a.remove},
		{http.MethodPut, "/rooms/{room}/people/{who}", a.change(rooms.ListPeople, true)},
		{http.MethodDelete, "/rooms/{room}/people/{who}", a.change(rooms.ListPeople, false)},
		{http.MethodPut, "/rooms/{room}/blocked/{who}", a.change(rooms.ListBlocked, true)},
		{http.MethodDelete, "/rooms/{room}/blocked/{who}", a.change(rooms.ListBlocked, false)},
		{http.MethodGet, "/friends", a.friendsGet},
		{http.MethodPost, "/friends", a.friendsAsk},
		{http.MethodPut, "/friends/{id}", a.friendsAccept},
		{http.MethodDelete, "/friends/{id}", a.friendsEnd},
		{http.MethodGet, "/friends/{id}/keys", a.friendKeys},
		{http.MethodGet, "/devices", a.devices},
		{http.MethodDelete, "/devices/{key}", a.deviceForget},
		{http.MethodGet, "/invitations", a.invitations},
		{http.MethodDelete, "/invitations/{room}", a.refuse},
		{http.MethodPut, "/rooms/{room}/invitations/{id}", a.invite},
		{http.MethodPost, "/tickets", a.ticket},
	} {
		// Only kod can encrypt an invitation.
		if prefix != apiPath && (route.path == "/tickets" || strings.HasSuffix(route.path, "/invitations/{id}")) {
			continue
		}
		mux.HandleWithMethod(route.method, prefix+route.path, answer(route.do), guard...)
	}
}

func answer(do handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)

		out, err := do(r, identity.FromContext(r.Context()).Subject)
		switch {
		case err != nil:
			fail(w, r, err)
		case out == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			send(w, http.StatusOK, out)
		}
	}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, known := range []struct {
		err    error
		status int
		name   string
	}{
		{rooms.ErrNotFound, http.StatusNotFound, "no_room"},
		{rooms.ErrNoUser, http.StatusNotFound, "no_user"},
		{rooms.ErrForbidden, http.StatusForbidden, "forbidden"},
		{rooms.ErrInvalid, http.StatusBadRequest, "invalid"},
		{rooms.ErrTooMany, http.StatusConflict, "too_many"},
		{friends.ErrSelf, http.StatusBadRequest, "self"},
		{friends.ErrTooMany, http.StatusConflict, "too_many"},
		{friends.ErrTooOften, http.StatusTooManyRequests, "too_often"},
		{friends.ErrNotFound, http.StatusNotFound, "no_request"},
		{invites.ErrInvalid, http.StatusBadRequest, "invalid"},
		{invites.ErrNoFriend, http.StatusForbidden, "no_friend"},
		{invites.ErrNoDevice, http.StatusConflict, "no_computer"},
		{invites.ErrBlocked, http.StatusConflict, "blocked"},
		{invites.ErrTooOften, http.StatusTooManyRequests, "too_often"},
		{invites.ErrNotFound, http.StatusNotFound, "no_invitation"},
		{invites.ErrNotUsed, http.StatusNotFound, "no_computer"},
		{invites.ErrNotYourOwn, http.StatusForbidden, "forbidden"},
	} {
		if errors.Is(err, known.err) {
			send(w, known.status, map[string]string{"error": known.name, "message": err.Error()})

			return
		}
	}

	slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
	send(w, http.StatusInternalServerError, map[string]string{
		"error": "internal", "message": "something went wrong on the server",
	})
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func read(r *http.Request, into any) error {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return rooms.ErrInvalid
	}

	return nil
}

func (a *api) me(r *http.Request, me string) (any, error) { return a.rooms.User(r.Context(), me) }

func (a *api) get(r *http.Request, me string) (any, error) {
	return a.rooms.Get(r.Context(), me, r.PathValue("room"))
}

func (a *api) put(r *http.Request, me string) (any, error) {
	var in struct {
		Access rooms.Access `json:"access"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}

	return nil, a.rooms.Put(r.Context(), me, r.PathValue("room"), in.Access)
}

func (a *api) remove(r *http.Request, me string) (any, error) {
	return nil, a.rooms.Delete(r.Context(), me, r.PathValue("room"))
}

func (a *api) change(list rooms.List, on bool) handler {
	return func(r *http.Request, me string) (any, error) {
		return nil, a.rooms.Change(r.Context(), me, r.PathValue("room"), list, r.PathValue("who"), on)
	}
}

func (a *api) friendsGet(r *http.Request, me string) (any, error) {
	return a.friends.List(r.Context(), me)
}

func (a *api) friendsAsk(r *http.Request, me string) (any, error) {
	var in struct {
		Username string `json:"username"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}

	return nil, a.friends.Ask(r.Context(), me, strings.TrimSpace(in.Username))
}

func (a *api) friendsAccept(r *http.Request, me string) (any, error) {
	return nil, a.friends.Accept(r.Context(), me, r.PathValue("id"))
}

func (a *api) friendsEnd(r *http.Request, me string) (any, error) {
	return nil, a.friends.End(r.Context(), me, r.PathValue("id"))
}

func (a *api) friendKeys(r *http.Request, me string) (any, error) {
	return a.invites.KeysOf(r.Context(), me, r.PathValue("id"))
}

func (a *api) devices(r *http.Request, me string) (any, error) {
	return a.invites.Devices(r.Context(), me)
}

func (a *api) deviceForget(r *http.Request, me string) (any, error) {
	return nil, a.invites.Forget(r.Context(), me, r.PathValue("key"))
}

func (a *api) invitations(r *http.Request, me string) (any, error) {
	return a.invites.For(r.Context(), me, r.URL.Query().Get("key"))
}

func (a *api) refuse(r *http.Request, me string) (any, error) {
	return nil, a.invites.Refuse(r.Context(), me, r.PathValue("room"))
}

func (a *api) invite(r *http.Request, me string) (any, error) {
	var in struct {
		Boxes map[string]string `json:"boxes"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}

	return nil, a.invites.Invite(r.Context(), me, r.PathValue("room"), r.PathValue("id"), in.Boxes)
}

func (a *api) ticket(r *http.Request, me string) (any, error) {
	var in struct {
		Room  string `json:"room"`
		Role  string `json:"role"`
		Relay string `json:"relay"`
	}
	if err := read(r, &in); err != nil {
		return nil, err
	}

	ticket, err := a.rooms.Ticket(r.Context(), me, in.Room, in.Role, in.Relay)
	if err != nil {
		return nil, err
	}

	return map[string]string{"ticket": ticket}, nil
}
