// Package config reads the settings from kod-cafe.yaml and from variables
// that start with KOD_CAFE_.
package config

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/rakunlabs/chu"
	"github.com/rakunlabs/chu/loader/loaderenv"
	"github.com/rakunlabs/logi"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/store"
)

var (
	ServiceName = "kod-cafe"
	Version     = "v0.0.0"
)

type Config struct {
	LogLevel string `cfg:"log_level,noprefix" default:"info"`

	// ExternalURL is the address that users see, such as "https://kod.cafe".
	ExternalURL string `cfg:"external_url" default:"http://localhost:8080"`

	// TicketKey signs tickets. `kod-cafe key` makes one.
	TicketKey string `cfg:"ticket_key" log:"-"`

	// Relays are the addresses of the kod-servers that take the tickets.
	// Without any, it is the one at ExternalURL. This, RelayAdmin and Signup
	// only count until an administrator changes them on the page.
	Relays []string `cfg:"relays"`

	// RelayAdmin are the kod-servers whose rooms administrators can see and
	// close here.
	RelayAdmin []relays.Config `cfg:"relay_admin"`

	// Signup lets everybody make an account.
	Signup bool `cfg:"signup"`

	// PasswordLogin brings the sign-in with a password back, whatever is set
	// on the page. For administrators who can't get in any more.
	PasswordLogin bool `cfg:"password_login"`

	// Admin is created when there are no users yet. Without it, the first
	// one who signs up becomes the administrator.
	Admin users.Bootstrap `cfg:"admin"`

	Server Server       `cfg:"server"`
	Store  store.Config `cfg:"store"`
}

type Server struct {
	Host string `cfg:"host"`
	Port string `cfg:"port" default:"8080"`
}

func Load(ctx context.Context) (*Config, error) {
	var cfg Config
	if err := chu.Load(ctx, ServiceName, &cfg,
		chu.WithLoaderOption(loaderenv.New(loaderenv.WithPrefix("KOD_CAFE_"))),
		chu.WithVersion(Version),
	); err != nil {
		return nil, fmt.Errorf("load config; %w", err)
	}

	if err := logi.SetLogLevel(cfg.LogLevel); err != nil {
		return nil, fmt.Errorf("set log level %s; %w", cfg.LogLevel, err)
	}

	slog.Info("loaded configuration", "config", chu.MarshalMap(cfg))

	return &cfg, nil
}
