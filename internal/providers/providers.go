// Package providers lets people sign in with an account that they have
// somewhere else, such as at Google or GitHub.
//
// The protocol is done by ada. This package keeps the settings, and knows
// which account there belongs to which one here.
package providers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/rakunlabs/ada/middleware/auth/strategy"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/seal"
)

var (
	ErrNotFound = errors.New("there is no such provider")
	ErrTaken    = errors.New("this is taken already")
	// ErrInvalid is around messages for the administrator.
	ErrInvalid = errors.New("invalid")
	// ErrOnlyWay means that somebody could not sign in any more.
	ErrOnlyWay = errors.New("this is your only way to sign in")
)

// Kind is how to talk to a provider.
type Kind string

const (
	// OIDC is OpenID Connect, which most providers have.
	OIDC Kind = "oidc"
	// GitHub has its own way.
	GitHub Kind = "github"
)

const (
	githubURL = "https://github.com"
	googleURL = "https://accounts.google.com"
)

// Provider is one that an administrator has set up.
type Provider struct {
	// Name is in the address to which the provider sends people back.
	Name  string
	Label string
	Kind  Kind
	// Issuer is the address of the provider.
	Issuer   string
	ClientID string
	// Secret is sealed.
	Secret string
	// SecretInBody is for providers that don't take the secret in a header.
	SecretInBody bool
	Enabled      bool
	// Signup lets people without an account here make one.
	Signup bool
	// Domains are the only ones that an email address can have, if there are
	// any.
	Domains []string
}

func (p Provider) brand() string {
	switch {
	case p.Kind == GitHub:
		return "github"
	case strings.TrimRight(p.Issuer, "/") == googleURL:
		return "google"
	default:
		return ""
	}
}

// Identity is an account at a provider.
type Identity struct {
	Provider string `json:"provider"`
	Subject  string `json:"subject"`
	// Label is what the user knows the account by.
	Label string `json:"label"`
}

// Store keeps the providers.
type Store interface {
	Providers(ctx context.Context) ([]Provider, error)
	AddProvider(ctx context.Context, p Provider) error
	SetProvider(ctx context.Context, p Provider) error
	DeleteProvider(ctx context.Context, name string) error

	Identity(ctx context.Context, provider, subject string) (string, error)
	AddIdentity(ctx context.Context, user string, id Identity) error
	Identities(ctx context.Context, user string) ([]Identity, error)
	DeleteIdentity(ctx context.Context, user, provider string) error
}

// Service has the providers that are in use.
type Service struct {
	store    Store
	users    *users.Service
	box      *seal.Box
	registry *strategy.Registry
	external *url.URL
	flow     Flow

	// mu is held for each change.
	mu   sync.Mutex
	used []string
}

// New puts the providers into the registry, from which the login page takes
// them.
func New(
	ctx context.Context, store Store, people *users.Service, box *seal.Box, registry *strategy.Registry,
	external string, flow Flow,
) (*Service, error) {
	address, err := url.Parse(external)
	if err != nil || address.Host == "" {
		return nil, fmt.Errorf("external_url %q is no address", external)
	}

	s := &Service{store: store, users: people, box: box, registry: registry, external: address, flow: flow}

	return s, s.load(ctx)
}

func (s *Service) load(ctx context.Context) error {
	all, err := s.store.Providers(ctx)
	if err != nil {
		return err
	}

	for _, name := range s.used {
		s.registry.Remove(name)
	}
	s.used = nil

	for _, p := range all {
		if !p.Enabled {
			continue
		}
		if err := s.registry.Add(&login{service: s, provider: p}); err != nil {
			return fmt.Errorf("use provider; %w", err)
		}

		s.used = append(s.used, p.Name)
	}

	return nil
}

// All returns the providers, also those that are off.
func (s *Service) All(ctx context.Context) ([]Provider, error) { return s.store.Providers(ctx) }

// Offered returns those on the sign-in page.
func (s *Service) Offered(ctx context.Context) ([]Connection, error) {
	all, err := s.store.Providers(ctx)
	if err != nil {
		return nil, err
	}

	out := []Connection{}
	for _, p := range all {
		if p.Enabled {
			out = append(out, Connection{Name: p.Name, Label: p.Label, Brand: p.brand()})
		}
	}

	return out, nil
}

// Get returns one.
func (s *Service) Get(ctx context.Context, name string) (*Provider, error) {
	all, err := s.store.Providers(ctx)
	if err != nil {
		return nil, err
	}

	i := slices.IndexFunc(all, func(p Provider) bool { return p.Name == name })
	if i < 0 {
		return nil, ErrNotFound
	}

	return &all[i], nil
}

// Callback is the address that the provider has to know.
func (s *Service) Callback(name string) string {
	return s.external.JoinPath("login/callback", name).String()
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// Add sets up a provider. The secret is not sealed yet.
func (s *Service) Add(ctx context.Context, p Provider) error {
	if !validName.MatchString(p.Name) || p.Name == "local" {
		return invalid("the name can have up to 32 small letters, digits and -, and can't be local")
	}
	if p.Kind == GitHub && p.Issuer == "" {
		p.Issuer = githubURL
	}

	address, err := url.Parse(p.Issuer)
	if err != nil || address.Host == "" || (address.Scheme != "https" && address.Scheme != "http") {
		return invalid("the address has to start with https://")
	}
	if p.Kind != OIDC && p.Kind != GitHub {
		return invalid("there is no kind %q", p.Kind)
	}

	return s.save(ctx, p, "", s.store.AddProvider)
}

// Set changes a provider, but not its name, kind or issuer. It keeps the
// secret if there is no new one.
func (s *Service) Set(ctx context.Context, p Provider) error {
	old, err := s.Get(ctx, p.Name)
	if err != nil {
		return err
	}

	p.Kind, p.Issuer = old.Kind, old.Issuer

	return s.save(ctx, p, old.Secret, s.store.SetProvider)
}

func (s *Service) save(ctx context.Context, p Provider, sealed string, write func(context.Context, Provider) error) error {
	if p.ClientID == "" {
		return invalid("the client ID is missing")
	}
	if p.Label == "" {
		p.Label = p.Name
	}

	for i, domain := range p.Domains {
		p.Domains[i] = strings.ToLower(strings.TrimPrefix(domain, "@"))
	}

	secret := p.Secret
	p.Secret = sealed
	if secret != "" {
		p.Secret = s.box.Seal(secretOf(p.Name), []byte(secret))
	}
	if p.Secret == "" {
		return invalid("the client secret is missing")
	}

	if p.Enabled {
		if _, err := s.connect(ctx, p); err != nil {
			return invalid("%s can't be used: %v", p.Issuer, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := write(ctx, p); err != nil {
		return err
	}
	slog.InfoContext(ctx, "changed provider", "name", p.Name, "enabled", p.Enabled)

	return s.load(ctx)
}

func secretOf(name string) string { return "client secret of " + name }

// Delete removes a provider, and with it which accounts belong to whom.
func (s *Service) Delete(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.store.DeleteProvider(ctx, name); err != nil {
		return err
	}
	slog.InfoContext(ctx, "deleted provider", "name", name)

	return s.load(ctx)
}

// Connection is a provider as one user sees it.
type Connection struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	// Brand is whose logo belongs to it: "github", "google" or nothing.
	Brand string `json:"brand"`
	// Account is empty if there is none.
	Account   string `json:"account"`
	Connected bool   `json:"connected"`
}

// Connections returns what a user has connected, and could connect.
func (s *Service) Connections(ctx context.Context, user string) ([]Connection, error) {
	all, err := s.store.Providers(ctx)
	if err != nil {
		return nil, err
	}

	mine, err := s.store.Identities(ctx, user)
	if err != nil {
		return nil, err
	}

	out := []Connection{}
	for _, p := range all {
		c := Connection{Name: p.Name, Label: p.Label, Brand: p.brand()}
		for _, id := range mine {
			if id.Provider == p.Name {
				c.Account, c.Connected = id.Label, true
			}
		}
		if c.Connected || p.Enabled {
			out = append(out, c)
		}
	}

	return out, nil
}

// Owner returns the user of an identity. ErrNotFound if there is none.
func (s *Service) Owner(ctx context.Context, id Identity) (*users.User, error) {
	user, err := s.store.Identity(ctx, id.Provider, id.Subject)
	if err != nil {
		return nil, err
	}

	found, err := s.users.Store().GetUser(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("find user; %w", err)
	}

	return found, nil
}

// Connect lets a user sign in with an identity from now on.
func (s *Service) Connect(ctx context.Context, user string, id Identity) error {
	return s.store.AddIdentity(ctx, user, id)
}

// Usable says whether a user can sign in with a provider that is on, without
// this one.
func (s *Service) Usable(ctx context.Context, user, without string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.usable(ctx, user, without)
}

func (s *Service) usable(ctx context.Context, user, without string) (bool, error) {
	mine, err := s.store.Identities(ctx, user)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(mine, func(id Identity) bool {
		return id.Provider != without && slices.Contains(s.used, id.Provider)
	}), nil
}

// Disconnect ends that, unless it is the only way to sign in. password says
// whether the user can do it with one.
func (s *Service) Disconnect(ctx context.Context, user, provider string, password bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	others, err := s.usable(ctx, user, provider)
	if err != nil {
		return err
	}
	if !others && !password {
		return ErrOnlyWay
	}

	return s.store.DeleteIdentity(ctx, user, provider)
}

// SignUp makes an account for an identity. Without a password, as the
// provider says who it is.
func (s *Service) SignUp(ctx context.Context, username, email string, id Identity) (*users.User, error) {
	p, err := s.Get(ctx, id.Provider)
	if err != nil {
		return nil, err
	}
	if !p.Enabled || !p.Signup {
		return nil, ErrNotFound
	}

	user, err := s.users.Create(ctx, users.CreateRequest{Username: username, Email: email})
	if err != nil {
		return nil, err
	}

	if err := s.store.AddIdentity(ctx, user.ID, id); err != nil {
		if failed := s.users.Delete(context.WithoutCancel(ctx), user.ID); failed != nil {
			slog.ErrorContext(ctx, "delete user without a way to sign in", "user", user.ID, "error", failed)
		}

		return nil, err
	}

	return user, nil
}
