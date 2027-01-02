// Package second asks for a code from an app, after somebody has signed in
// with a password or at a provider.
package second

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rakunlabs/ada/middleware/auth/guard"
	"github.com/rakunlabs/ada/middleware/auth/strategy/totp"

	"github.com/rakunlabs/kod-cafe/internal/seal"
)

var (
	// ErrNone means that the account needs no code.
	ErrNone  = errors.New("two-step sign-in is off")
	ErrTaken = errors.New("two-step sign-in is on already")
	ErrWrong = errors.New("the code is wrong")
	// ErrLocked is after too many wrong codes.
	ErrLocked = errors.New("too many wrong codes")
)

const (
	recoveryCodes = 10
	// recoveryLength is 80 bits, so the hashes are of no use to others.
	recoveryLength = 16
)

// Factor is what an account needs besides the first step.
type Factor struct {
	// Secret is sealed.
	Secret string
	// Step is the time of the last code. Older ones don't count any more.
	Step int64
	// Codes is how many recovery codes are left.
	Codes int
}

// Store keeps the factors. Recovery codes are only there as hashes.
type Store interface {
	// Second returns ErrNone if there is none.
	Second(ctx context.Context, user string) (*Factor, error)
	// SecondUsers returns those of the users that have one.
	SecondUsers(ctx context.Context, users []string) ([]string, error)
	// AddSecond returns ErrTaken if there is one.
	AddSecond(ctx context.Context, user string, factor Factor, codes []string) error
	DeleteSecond(ctx context.Context, user string) error
	SetRecoveryCodes(ctx context.Context, user string, codes []string) error

	// UseStep and UseRecoveryCode are true for only one of several at once.
	UseStep(ctx context.Context, user string, step int64) (bool, error)
	UseRecoveryCode(ctx context.Context, user, code string) (bool, error)
}

// Service checks codes.
type Service struct {
	store Store
	box   *seal.Box
	guard guard.Limiter
	now   func() time.Time

	// mu is held while a code is checked, so that nobody can try many at
	// once before the first wrong one counts.
	mu sync.Mutex
}

// New counts wrong codes in limiter.
func New(store Store, box *seal.Box, limiter guard.Limiter) *Service {
	return &Service{store: store, box: box, guard: limiter, now: time.Now}
}

// Get returns ErrNone if the account needs no code.
func (s *Service) Get(ctx context.Context, user string) (*Factor, error) {
	return s.store.Second(ctx, user)
}

// Needed says whether the account needs a code.
func (s *Service) Needed(ctx context.Context, user string) (bool, error) {
	_, err := s.store.Second(ctx, user)
	if errors.Is(err, ErrNone) {
		return false, nil
	}

	return err == nil, err
}

// Of returns those of the accounts that need one.
func (s *Service) Of(ctx context.Context, users []string) ([]string, error) {
	return s.store.SecondUsers(ctx, users)
}

// Setup is for the app.
type Setup struct {
	Secret string `json:"secret"`
	// URL is for a QR code.
	URL string `json:"url"`
}

// Propose makes a secret. It counts after Enable.
func Propose(server, username string) (Setup, error) {
	secret, err := totp.NewSecret(rand.Reader, 0)
	if err != nil {
		return Setup{}, fmt.Errorf("new secret; %w", err)
	}

	return Setup{secret.Base32(), secret.URL(totp.KeyURIParams{Issuer: server, Account: username})}, nil
}

// Enable turns it on, if the app shows the right code. Returns the recovery
// codes, which nobody can see again.
func (s *Service) Enable(ctx context.Context, user, secret, code string) ([]string, error) {
	step := s.step(secret, plain(code))
	if step == 0 {
		return nil, ErrWrong
	}

	codes, hashes := newCodes()
	factor := Factor{Secret: s.box.Seal(purpose(user), []byte(secret)), Step: step}
	if err := s.store.AddSecond(ctx, user, factor, hashes); err != nil {
		return nil, err
	}

	return codes, nil
}

// Renew replaces the recovery codes.
func (s *Service) Renew(ctx context.Context, user string) ([]string, error) {
	codes, hashes := newCodes()

	return codes, s.store.SetRecoveryCodes(ctx, user, hashes)
}

// Disable turns it off.
func (s *Service) Disable(ctx context.Context, user string) error {
	return s.store.DeleteSecond(ctx, user)
}

// Check takes a code of the app or a recovery code, each of them once. It
// says whether it was a recovery code.
func (s *Service) Check(ctx context.Context, user, code string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := "code:" + user
	if !s.guard.Check(key).Allowed {
		return false, ErrLocked
	}

	factor, err := s.store.Second(ctx, user)
	if err != nil {
		return false, err
	}

	code = plain(code)
	recovery := len(code) == recoveryLength
	ok := false
	if recovery {
		ok, err = s.store.UseRecoveryCode(ctx, user, hashOf(code))
	} else {
		secret, failed := s.box.Open(purpose(user), factor.Secret)
		if failed != nil {
			return false, fmt.Errorf("secret of %s; %w", user, failed)
		}
		if step := s.step(string(secret), code); step != 0 {
			ok, err = s.store.UseStep(ctx, user, step)
		}
	}
	if err != nil {
		return false, err
	}
	if !ok {
		s.guard.Fail(key)

		return false, ErrWrong
	}
	s.guard.Succeed(key)

	return recovery, nil
}

// step returns when the code is from, or 0 if it is wrong. Clocks can differ
// by one step.
func (s *Service) step(secret, code string) int64 {
	key, err := totp.SecretFromBase32(secret)
	if err != nil {
		return 0
	}

	config, found := totp.Default(), int64(0)
	for _, off := range []time.Duration{-config.Period, 0, config.Period} {
		at := s.now().Add(off)
		want, err := config.Generate(key, at)
		if err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			found = at.Unix() / int64(config.Period/time.Second)
		}
	}

	return found
}

func purpose(user string) string { return "second factor of " + user }

// plain is without what people or apps put between.
func plain(code string) string {
	return strings.ToLower(strings.Map(func(c rune) rune {
		if c == '-' || c <= ' ' {
			return -1
		}

		return c
	}, code))
}

func hashOf(code string) string {
	sum := sha256.Sum256([]byte(code))

	return hex.EncodeToString(sum[:])
}

func newCodes() (codes, hashes []string) {
	for range recoveryCodes {
		code := strings.ToLower(rand.Text()[:recoveryLength])
		hashes = append(hashes, hashOf(code))
		codes = append(codes, code[:4]+"-"+code[4:8]+"-"+code[8:12]+"-"+code[12:])
	}

	return codes, hashes
}
