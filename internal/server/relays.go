package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/store"
)

const (
	roomsPath = "/admin/rooms"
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

type roomsView struct {
	Relays []relays.State
	Error  string
}

func (p *pages) rooms(w http.ResponseWriter, r *http.Request) { p.showRooms(w, r, http.StatusOK, "") }

func (p *pages) showRooms(w http.ResponseWriter, r *http.Request, status int, message string) {
	states := p.relays.States(r.Context())
	for _, state := range states {
		if state.Err != nil {
			slog.WarnContext(r.Context(), "ask relay", "relay", state.URL, "error", state.Err)
		}
		// The biggest first, as those are what one looks for.
		slices.SortFunc(state.Rooms, func(a, b relays.Room) int {
			if a.Bytes != b.Bytes {
				if a.Bytes > b.Bytes {
					return -1
				}

				return 1
			}

			return strings.Compare(a.ID, b.ID)
		})
	}

	render(w, status, "rooms", roomsView{Relays: states, Error: message})
}

func (p *pages) closeRoom(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	relay, room := r.PostFormValue("relay"), r.PostFormValue("room")

	p.ended(w, r, p.relays.CloseRoom(r.Context(), relay, room, closedFor), "room", room)
}

func (p *pages) removeGuest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	relay, room, account := r.PostFormValue("relay"), r.PostFormValue("room"), r.PostFormValue("account")

	p.ended(w, r, p.relays.Remove(r.Context(), relay, room, account, closedFor), "room", room, "account", account)
}

func (p *pages) ended(w http.ResponseWriter, r *http.Request, err error, what ...any) {
	switch {
	case errors.Is(err, relays.ErrUnknown):
		p.showRooms(w, r, http.StatusNotFound, "This relay is not in the settings any more.")
	case err != nil:
		slog.WarnContext(r.Context(), "end connections", append(what, "error", err)...)
		p.showRooms(w, r, http.StatusBadGateway, "That didn't work: "+err.Error()+".")
	default:
		slog.InfoContext(r.Context(), "an administrator ended connections", append(what, "by", me(r))...)
		http.Redirect(w, r, roomsPath, http.StatusSeeOther)
	}
}

func since(seconds int64) string {
	passed := time.Since(time.Unix(seconds, 0))

	switch {
	case passed < time.Minute:
		return "less than a minute"
	case passed < time.Hour:
		return fmt.Sprintf("%d min", int(passed.Minutes()))
	case passed < 48*time.Hour:
		return fmt.Sprintf("%d h %d min", int(passed.Hours()), int(passed.Minutes())%60)
	default:
		return fmt.Sprintf("%d days", int(passed.Hours())/24)
	}
}

func size(bytes uint64) string {
	switch {
	case bytes < 1000:
		return fmt.Sprintf("%d B", bytes)
	case bytes < 1e6:
		return fmt.Sprintf("%.1f kB", float64(bytes)/1e3)
	case bytes < 1e9:
		return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
	default:
		return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
	}
}
