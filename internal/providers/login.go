package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rakunlabs/ada/middleware/auth/identity"
	"github.com/rakunlabs/ada/middleware/auth/strategy"
	"github.com/rakunlabs/ada/middleware/auth/strategy/oauth2"
)

const (
	// timeout is for each request to a provider.
	timeout = 10 * time.Second
	// retryAfter is how long a provider that didn't answer is left alone.
	retryAfter = 10 * time.Second
	// maxPending is how many people can be on their way from one address.
	maxPending = 100
)

// Flow is what happens in the browser once somebody is back.
type Flow interface {
	// Leave is before the browser goes to a provider.
	Leave(w http.ResponseWriter, r *http.Request)
	// Back answers when somebody has signed in at a provider. signup says
	// whether a new account is allowed.
	Back(w http.ResponseWriter, r *http.Request, id Identity, claims Claims, signup bool)
	// Fail shows a message.
	Fail(w http.ResponseWriter, status int, message string)
}

// Claims is what else a provider says about somebody.
type Claims struct {
	// Username is the one there, which can be anything.
	Username string `json:"username,omitempty"`
	// Email is only set if the provider has checked it.
	Email string `json:"email,omitempty"`
}

// login is one provider on the login page. It connects when somebody needs
// it, so that the server also starts while a provider is down.
type login struct {
	service  *Service
	provider Provider

	mu       sync.Mutex
	protocol *oauth2.Strategy
	failed   time.Time
}

var _ strategy.Authenticator = (*login)(nil)

func (l *login) Name() string { return l.provider.Name }

func (l *login) Descriptor() strategy.Descriptor {
	return strategy.Descriptor{Name: l.provider.Name, Kind: "oauth2", Label: l.provider.Label, Priority: 10}
}

func (l *login) Logout(context.Context, *identity.Identity) error { return nil }

// Login sends the browser to the provider, and is there again when it comes
// back.
func (l *login) Login(w http.ResponseWriter, r *http.Request) (*identity.Identity, strategy.Outcome, error) {
	flow := l.service.flow

	protocol, err := l.connected(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "connect to provider", "provider", l.provider.Name, "error", err)
		flow.Fail(w, http.StatusBadGateway, l.provider.Label+" can't be reached right now. Try again later.")

		return nil, strategy.OutcomeFailed, nil
	}

	if r.URL.Path != "/login/callback/"+l.provider.Name {
		flow.Leave(w, r)
	}

	// ada answers errors with JSON, which is nothing for people.
	held := &holder{ResponseWriter: w}
	found, outcome, err := protocol.Login(held, r)
	if err != nil {
		return nil, strategy.OutcomeFailed, fmt.Errorf("sign in with %s; %w", l.provider.Name, err)
	}
	if held.failed() {
		slog.WarnContext(r.Context(), "sign in with provider", "provider", l.provider.Name, "status", held.status,
			"answer", strings.TrimSpace(held.body.String()))
		flow.Fail(w, held.status, l.message(held))

		return nil, strategy.OutcomeFailed, nil
	}
	if outcome != strategy.OutcomeContinue || found == nil {
		return nil, outcome, nil
	}

	id, claims, err := l.read(found)
	if err != nil {
		flow.Fail(w, http.StatusForbidden, err.Error())

		return nil, strategy.OutcomeFailed, nil
	}

	// It has written the answer, also when somebody is signed in now.
	flow.Back(w, r, id, claims, l.provider.Signup)

	return nil, strategy.OutcomePending, nil
}

func (l *login) read(found *identity.Identity) (Identity, Claims, error) {
	// ada takes the email address if there is no subject, but that can
	// belong to somebody else one day.
	subject, _ := found.Claims["sub"].(string)
	if subject == "" {
		return Identity{}, Claims{}, errors.New(l.provider.Label + " didn't say who you are.")
	}

	var claims Claims
	claims.Username, _ = found.Claims["preferred_username"].(string)
	if found.EmailVerified {
		claims.Email = strings.ToLower(found.Email)
	}

	if len(l.provider.Domains) > 0 {
		_, domain, _ := strings.Cut(claims.Email, "@")
		if !slices.Contains(l.provider.Domains, domain) {
			return Identity{}, Claims{}, errors.New("Only some email addresses may sign in here, and yours is none of them.")
		}
	}

	label := claims.Username
	for _, other := range []string{found.Email, found.Name, subject} {
		if label == "" {
			label = other
		}
	}

	return Identity{Provider: l.provider.Name, Subject: subject, Label: label}, claims, nil
}

func (l *login) message(held *holder) string {
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(held.body.Bytes(), &answer)

	switch {
	case answer.Error == "authorization_denied":
		return "You were not signed in, because it was cancelled at " + l.provider.Label + "."
	case answer.Error == "state_invalid":
		return "This took too long, or was started somewhere else. Try again."
	case held.status == http.StatusTooManyRequests:
		return "Too many people are signing in right now. Try again in a few minutes."
	default:
		return "Signing in with " + l.provider.Label + " didn't work. Try again, or tell the administrator."
	}
}

func (l *login) connected(ctx context.Context) (*oauth2.Strategy, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.protocol != nil {
		return l.protocol, nil
	}
	if time.Since(l.failed) < retryAfter {
		return nil, errors.New("it didn't work a moment ago")
	}

	// Others wait for this too.
	protocol, err := l.service.connect(context.WithoutCancel(ctx), l.provider)
	if err != nil {
		l.failed = time.Now()

		return nil, err
	}
	l.protocol = protocol

	return protocol, nil
}

// connect finds out the addresses of a provider.
func (s *Service) connect(ctx context.Context, p Provider) (*oauth2.Strategy, error) {
	secret, err := s.box.Open(secretOf(p.Name), p.Secret)
	if err != nil {
		return nil, fmt.Errorf("client secret; %w", err)
	}

	client := &http.Client{Timeout: timeout}
	config := oauth2.Config{
		ClientID:        p.ClientID,
		ClientSecret:    string(secret),
		Scopes:          []string{"openid", "email", "profile"},
		IssuerURL:       p.Issuer,
		RequireIDToken:  true,
		AuthHeaderStyle: oauth2.AuthHeaderStyleBasic,
	}
	if p.SecretInBody {
		config.AuthHeaderStyle = oauth2.AuthHeaderStylePost
	}
	if p.Kind == GitHub {
		config = github(p, string(secret))
		client.Transport = githubPeople{config.UserInfoURL}
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	protocol, err := oauth2.NewWithContext(ctx, p.Name, config, oauth2.Options{
		HTTPClient:       client,
		CallbackBaseURL:  s.external.Scheme + "://" + s.external.Host,
		CallbackBasePath: strings.TrimRight(s.external.Path, "/") + "/login/callback",
		// Only for counting who is on the way: a web server is in front, and
		// everybody would have its address.
		TrustedProxies: []string{
			"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7",
		},
		FlowMaxPendingPerSource: maxPending,
	})
	if err != nil {
		return nil, fmt.Errorf("find its addresses; %w", err)
	}

	return protocol, nil
}

// holder keeps an answer back if it is an error.
type holder struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (h *holder) failed() bool { return h.status >= http.StatusBadRequest }

func (h *holder) WriteHeader(status int) {
	h.status = status
	if !h.failed() {
		h.ResponseWriter.WriteHeader(status)
	}
}

func (h *holder) Write(b []byte) (int, error) {
	if h.failed() {
		return h.body.Write(b)
	}

	return h.ResponseWriter.Write(b)
}
