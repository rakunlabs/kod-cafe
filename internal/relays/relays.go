// Package relays asks the kod-servers which rooms are open, and ends
// connections there. See docs/protocol.md in the kod repository.
package relays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/ticket"
)

const (
	timeout   = 5 * time.Second
	maxAnswer = 16 << 20
	// recent is how old an answer for everybody can be.
	recent = 5 * time.Second
	// keepOut is longer than a ticket holds, with the difference that the
	// clocks may have. Then nobody comes back with one from before.
	keepOut = ticket.TTL + time.Minute
)

// ErrUnknown is for a relay that is not in the settings.
var ErrUnknown = errors.New("there is no such relay")

// Config is a kod-server that takes orders from here.
type Config struct {
	// URL is where this server reaches it, such as http://127.0.0.1:4455.
	URL string `cfg:"url" json:"url"`
	// Key is what is in the file for `kod-server --admin-key-file`.
	Key string `cfg:"key" log:"-" json:"key"`
}

// Account is somebody as the ticket has said.
type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Guest is a connection. Account is nil without a ticket.
type Guest struct {
	Account *Account `json:"account"`
	Since   int64    `json:"since"`
}

// Room is one that is open now.
type Room struct {
	ID     string   `json:"room"`
	Owner  *Account `json:"owner"`
	Since  int64    `json:"since"`
	Bytes  uint64   `json:"bytes"`
	Guests []Guest  `json:"guests"`
}

// State is what a relay has said, or why it hasn't.
type State struct {
	URL     string `json:"url"`
	Version string `json:"version"`
	Rooms   []Room `json:"rooms"`
	Err     error  `json:"-"`
}

// ErrInvalid is around messages for the administrator.
var ErrInvalid = errors.New("invalid")

// Relays are all in the settings.
type Relays struct {
	client *http.Client
	list   atomic.Pointer[[]Config]

	mu    sync.Mutex
	asked time.Time
	last  []State
}

// New checks the settings.
func New(list []Config) (*Relays, error) {
	r := &Relays{client: &http.Client{
		Timeout: timeout,
		// The key is for nobody else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}

	return r, r.Set(list)
}

// Set replaces all of them.
func (r *Relays) Set(list []Config) error {
	clean := make([]Config, 0, len(list))
	for _, one := range list {
		address, err := Address(one.URL)
		if err != nil {
			return err
		}
		if one.Key == "" {
			return fmt.Errorf("%w: %s needs its admin key", ErrInvalid, one.URL)
		}
		if slices.ContainsFunc(clean, func(other Config) bool { return other.URL == address }) {
			return fmt.Errorf("%w: %s is there twice", ErrInvalid, one.URL)
		}

		clean = append(clean, Config{URL: address, Key: one.Key})
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.list.Store(&clean)
	r.asked = time.Time{}

	return nil
}

// Address cleans up the address of a relay.
func Address(text string) (string, error) {
	text = strings.TrimRight(strings.TrimSpace(text), "/")

	address, err := url.Parse(text)
	if err != nil || address.Host == "" || (address.Scheme != "http" && address.Scheme != "https") ||
		address.User != nil || address.RawQuery != "" || address.Fragment != "" {
		return "", fmt.Errorf("%w: %q is no address such as https://kod.example", ErrInvalid, text)
	}

	return text, nil
}

// All returns them with their keys.
func (r *Relays) All() []Config { return *r.list.Load() }

// Any says whether there are some.
func (r *Relays) Any() bool { return len(r.All()) > 0 }

// States asks all of them at once.
func (r *Relays) States(ctx context.Context) []State {
	list := r.All()
	out := make([]State, len(list))

	var wait sync.WaitGroup
	for i, relay := range list {
		wait.Go(func() {
			var answer struct {
				Version string `json:"version"`
				Rooms   []Room `json:"rooms"`
			}
			err := r.ask(ctx, relay, http.MethodGet, "rooms", nil, &answer)
			out[i] = State{URL: relay.URL, Version: answer.Version, Rooms: answer.Rooms, Err: err}
		})
	}
	wait.Wait()

	return out
}

// Recent is States for everybody: it asks at most every few seconds.
func (r *Relays) Recent(ctx context.Context) []State {
	r.mu.Lock()
	defer r.mu.Unlock()

	if time.Since(r.asked) > recent {
		r.last = r.States(context.WithoutCancel(ctx))
		r.asked = time.Now()
	}

	return r.last
}

// Inside returns the accounts of the guests, by room.
func (r *Relays) Inside(ctx context.Context) map[string][]string {
	out := map[string][]string{}
	for _, state := range r.States(ctx) {
		for _, room := range state.Rooms {
			for _, guest := range room.Guests {
				if guest.Account != nil {
					out[room.ID] = append(out[room.ID], guest.Account.ID)
				}
			}
		}
	}

	return out
}

// CloseRoom ends a room, which can't open again for a while.
func (r *Relays) CloseRoom(ctx context.Context, relay, room string, during time.Duration) error {
	return r.end(ctx, relay, "rooms/"+url.PathEscape(room), nil, during)
}

// Remove ends the connections of an account in a room, and keeps it out for
// a while.
func (r *Relays) Remove(ctx context.Context, relay, room, account string, during time.Duration) error {
	return r.end(ctx, relay, "people/"+url.PathEscape(account), url.Values{"room": {room}}, during)
}

func (r *Relays) end(ctx context.Context, at, path string, query url.Values, during time.Duration) error {
	for _, relay := range r.All() {
		if relay.URL == at {
			return r.ask(ctx, relay, http.MethodDelete, path, lasting(query, during), nil)
		}
	}

	return ErrUnknown
}

func lasting(query url.Values, during time.Duration) url.Values {
	out := url.Values{"seconds": {strconv.Itoa(int(during.Seconds()))}}
	for name, values := range query {
		out[name] = values
	}

	return out
}

// Shut ends the connections of an account that gets no tickets any more, in
// a room or, if that is empty, in all. It doesn't wait for the relays: the
// account is out anyway once it needs a new ticket.
func (r *Relays) Shut(ctx context.Context, account, room string) {
	query := url.Values{}
	if room != "" {
		query.Set("room", room)
	}

	ctx = context.WithoutCancel(ctx)
	for _, relay := range r.All() {
		go func() {
			err := r.ask(ctx, relay, http.MethodDelete, "people/"+url.PathEscape(account), lasting(query, keepOut), nil)
			if err != nil {
				slog.WarnContext(ctx, "end connections", "relay", relay.URL, "account", account, "error", err)
			}
		}()
	}
}

func (r *Relays) ask(ctx context.Context, relay Config, method, path string, query url.Values, into any) error {
	address := relay.URL + "/admin/v1/" + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}

	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return fmt.Errorf("ask relay; %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+relay.Key)

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("ask relay; %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return errors.New("the relay has another admin key")
	case http.StatusNotFound:
		return errors.New("the relay was started without an admin key, or is too old")
	default:
		return fmt.Errorf("the relay answered with %d", resp.StatusCode)
	}

	if into == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(into); err != nil {
		return fmt.Errorf("read answer of relay; %w", err)
	}

	return nil
}
