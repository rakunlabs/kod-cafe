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

	"github.com/rakunlabs/kod-cafe/internal/limit"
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
	// Fail leads to a page that says what went wrong.
	Fail(w http.ResponseWriter, r *http.Request, provider string, why Problem)
}

// Problem is why somebody could not sign in.
type Problem string

const (
	ProblemDown      Problem = "down"
	ProblemCancelled Problem = "cancelled"
	ProblemLate      Problem = "late"
	ProblemBusy      Problem = "busy"
	ProblemDomain    Problem = "domain"
	ProblemFailed    Problem = "failed"
	// These are for who has signed in there, but can't here.
	ProblemNoAccount Problem = "no_account"
	ProblemDisabled  Problem = "disabled"
	ProblemTaken     Problem = "taken"
	ProblemSignedOut Problem = "signed_out"
)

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
		flow.Fail(w, r, l.provider.Name, ProblemDown)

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
		flow.Fail(w, r, l.provider.Name, held.problem())

		return nil, strategy.OutcomeFailed, nil
	}
	if outcome != strategy.OutcomeContinue || found == nil {
		return nil, outcome, nil
	}

	id, claims, problem := l.read(found)
	if problem != "" {
		flow.Fail(w, r, l.provider.Name, problem)

		return nil, strategy.OutcomeFailed, nil
	}

	// It has written the answer, also when somebody is signed in now.
	flow.Back(w, r, id, claims, l.provider.Signup)

	return nil, strategy.OutcomePending, nil
}

func (l *login) read(found *identity.Identity) (Identity, Claims, Problem) {
	// ada takes the email address if there is no subject, but that can
	// belong to somebody else one day.
	subject, _ := found.Claims["sub"].(string)
	if subject == "" {
		return Identity{}, Claims{}, ProblemFailed
	}

	var claims Claims
	claims.Username, _ = found.Claims["preferred_username"].(string)
	if found.EmailVerified {
		claims.Email = strings.ToLower(found.Email)
	}

	if len(l.provider.Domains) > 0 {
		_, domain, _ := strings.Cut(claims.Email, "@")
		if !slices.Contains(l.provider.Domains, domain) {
			return Identity{}, Claims{}, ProblemDomain
		}
	}

	label := claims.Username
	for _, other := range []string{found.Email, found.Name, subject} {
		if label == "" {
			label = other
		}
	}

	return Identity{Provider: l.provider.Name, Subject: subject, Label: label}, claims, ""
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
		TrustedProxies:          limit.Proxies(),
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

func (h *holder) problem() Problem {
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(h.body.Bytes(), &answer)

	switch {
	case answer.Error == "authorization_denied":
		return ProblemCancelled
	case answer.Error == "state_invalid":
		return ProblemLate
	case h.status == http.StatusTooManyRequests:
		return ProblemBusy
	default:
		return ProblemFailed
	}
}
