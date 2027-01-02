// Package server has the web pages, the sign-in and the API for kod.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/middleware/auth"
	"github.com/rakunlabs/ada/middleware/auth/authz"
	"github.com/rakunlabs/ada/middleware/auth/identity"
	"github.com/rakunlabs/ada/middleware/auth/oauthserver"
	mencoding "github.com/rakunlabs/ada/middleware/encoding"
	mlog "github.com/rakunlabs/ada/middleware/log"
	mrecover "github.com/rakunlabs/ada/middleware/recover"

	authkit "github.com/rakunlabs/kod-cafe/internal/auth"
	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/config"
	"github.com/rakunlabs/kod-cafe/internal/friends"
	"github.com/rakunlabs/kod-cafe/internal/invites"
	"github.com/rakunlabs/kod-cafe/internal/limit"
	"github.com/rakunlabs/kod-cafe/internal/mail"
	"github.com/rakunlabs/kod-cafe/internal/providers"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/releases"
	"github.com/rakunlabs/kod-cafe/internal/rooms"
	"github.com/rakunlabs/kod-cafe/internal/seal"
	"github.com/rakunlabs/kod-cafe/internal/second"
	"github.com/rakunlabs/kod-cafe/internal/store"
	"github.com/rakunlabs/kod-cafe/internal/ticket"
)

const (
	// apiPath, scope and clientID are in the protocol, so they stay.
	apiPath  = "/api/kod/v1"
	scope    = "kod"
	clientID = "kod"

	// maxFriends is how many people an account can ask in an hour.
	maxFriends = 30
	// maxInvites is how many invitations an account can send in an hour. kod
	// sends them again when the link changes.
	maxInvites = 200

	// refreshTTL is how long kod stays signed in.
	refreshTTL = 180 * 24 * time.Hour
)

// Server is the whole application.
type Server struct {
	kit       *authkit.Kit
	providers *providers.Service
	pages     *web
	mux       *ada.Server
	addr      string
}

// New wires everything together.
func New(ctx context.Context, cfg *config.Config, st *store.Store, signer *ticket.Signer) (*Server, error) {
	external := strings.TrimRight(cfg.ExternalURL, "/")

	control, err := relays.New(cfg.RelayAdmin)
	if err != nil {
		return nil, err
	}

	box, err := seal.New(cfg.TicketKey)
	if err != nil {
		return nil, fmt.Errorf("encryption; %w", err)
	}

	mails, err := mail.New(ctx, st, box)
	if err != nil {
		return nil, fmt.Errorf("mail; %w", err)
	}

	limiter, err := limit.New(time.Hour)
	if err != nil {
		return nil, fmt.Errorf("limits; %w", err)
	}

	var pages *web

	kit, err := authkit.New(ctx, authkit.Config{
		ExternalURL: external,
		LocalStep:   func(w http.ResponseWriter, r *http.Request, id *identity.Identity) bool { return pages.step(w, r, id) },
		Login:       auth.Config{UI: auth.UIConfig{ExternalFolder: true}},
		Users: users.Config{
			// Whether it is on can change, see web.signup.
			Signup:          true,
			SignupElsewhere: func() bool { return !pages.signup.Load() || mails.Enabled() },
			Hasher:          newCalm(),
			PasswordChanged: func(w http.ResponseWriter, r *http.Request, id string) { pages.again(w, r, id) },
			CanSignIn:       func(ctx context.Context, u *users.User) bool { return pages.canSignIn(ctx, u, "") },
			Bootstrap:       cfg.Admin,
		},
		OAuth: authkit.OAuth{
			Enabled:      true,
			ResourcePath: apiPath,
			Scopes:       []string{scope},
			Server: oauthserver.Config{
				ServiceName:         "kod",
				DisableRegistration: true,
				ConsentURL:          "/authorize",
				RefreshTTL:          refreshTTL,
				Resources:           []string{external + apiPath},
			},
		},
	}, authkit.Stores{Users: userStore{st, control}, OAuth: st})
	if err != nil {
		return nil, fmt.Errorf("auth; %w", err)
	}

	if err := addClient(ctx, st); err != nil {
		_ = kit.Close()

		return nil, err
	}

	pages = &web{
		kit: kit, box: box, relays: control, mail: mails, limit: limiter, users: st,
		external: external, name: nameOf(external),
		kod: releases.New(), second: second.New(st, box, kit.Guard), passwordsForced: cfg.PasswordLogin,
	}
	pages.signup.Store(cfg.Signup)
	if err := pages.loadPasswords(ctx); err != nil {
		_ = kit.Close()

		return nil, fmt.Errorf("passwords; %w", err)
	}
	pages.providers, err = providers.New(ctx, st, kit.Users, box, kit.Auth.Registry(), external, pages)
	if err != nil {
		_ = kit.Close()

		return nil, fmt.Errorf("providers; %w", err)
	}

	addresses := cfg.Relays
	if len(addresses) == 0 {
		addresses = []string{external}
	}

	mux := ada.New()
	mux.Use(mrecover.Middleware(), mlog.Middleware(), mencoding.Middleware(), pages.limitSignup, pages.limitLogin)

	mux.GET("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := st.Ping(r.Context()); err != nil {
			http.Error(w, "the database does not answer", http.StatusServiceUnavailable)

			return
		}

		_, _ = w.Write([]byte("ok\n"))
	})

	kit.Mount(mux)
	pages.rooms = rooms.New(st, finder{kit.Users}, signer, external, addresses, control.Shut, control.Inside)
	pages.friends = friends.New(st, finder{kit.Users}, func(me string) bool {
		return limiter.Allow("friends of "+me, maxFriends)
	}, func(ctx context.Context, a, b string) {
		if err := pages.invites.FriendsEnded(ctx, a, b); err != nil {
			slog.ErrorContext(ctx, "end invitations", "error", err)
		}
		pages.rooms.FriendsEnded(ctx, a, b)
	})
	pages.invites = invites.New(st, func(me string) bool {
		return limiter.Allow("invitations of "+me, maxInvites)
	}, pages.invited)
	pages.addresses = addresses
	if err := pages.loadRelays(ctx); err != nil {
		_ = kit.Close()

		return nil, fmt.Errorf("relays; %w", err)
	}
	pages.mount(mux)

	// Only tokens have the scope, so a web page can't use the session of a
	// browser here.
	guard := append(kit.API(), authz.RequireScope(scope))
	newAPI(pages.rooms, pages.friends, pages.invites).mount(mux, apiPath, guard)

	if err := mountUI(mux); err != nil {
		_ = kit.Close()

		return nil, err
	}

	return &Server{kit: kit, providers: pages.providers, pages: pages, mux: mux, addr: cfg.Server.Host + ":" + cfg.Server.Port}, nil
}

// ServeHTTP answers one request.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// Start listens until ctx ends.
func (s *Server) Start(ctx context.Context) error { return s.mux.StartWithContext(ctx, s.addr) }

// Close releases what New has made.
func (s *Server) Close() error { return s.kit.Close() }

// addClient makes the one OAuth client that there is. kod has no secret, as
// everybody could read it in the program.
func addClient(ctx context.Context, st *store.Store) error {
	_, err := st.GetClient(ctx, clientID)
	if err == nil {
		return nil
	}
	if !errors.Is(err, oauthserver.ErrNotFound) {
		return fmt.Errorf("find client; %w", err)
	}

	err = st.CreateClient(ctx, &oauthserver.Client{
		ID:   clientID,
		Name: "kod",
		// Any port is fine on the same computer.
		RedirectURIs:            []string{"http://127.0.0.1/callback"},
		GrantTypes:              []string{oauthserver.GrantCode, oauthserver.GrantRefresh},
		TokenEndpointAuthMethod: oauthserver.AuthMethodNone,
		CreatedAt:               time.Now(),
	})
	if err != nil {
		return fmt.Errorf("create client; %w", err)
	}

	return nil
}

// finder shows accounts to the rooms.
type finder struct {
	users *users.Service
}

func (f finder) ByUsername(ctx context.Context, username string) (*rooms.User, error) {
	return shown(f.users.Store().GetUserByUsername(ctx, username))
}

func (f finder) ByID(ctx context.Context, id string) (*rooms.User, error) {
	return shown(f.users.Store().GetUser(ctx, id))
}

func shown(u *users.User, err error) (*rooms.User, error) {
	if errors.Is(err, users.ErrNotFound) {
		return nil, rooms.ErrNoUser
	}
	if err != nil {
		return nil, fmt.Errorf("find user; %w", err)
	}

	return &rooms.User{ID: u.ID, Username: u.Username, Name: u.Name}, nil
}
