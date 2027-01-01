// Package mail sends mails through an SMTP server or Nightmail. An
// administrator chooses which.
package mail

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/seal"
)

const (
	setting = "mail"
	timeout = 30 * time.Second
	tries   = 3
	workers = 2
	waiting = 256
)

// ErrNotFound means that nobody has set it yet.
var ErrNotFound = errors.New("there is no such setting")

// Store keeps settings as text.
type Store interface {
	Setting(ctx context.Context, name string) (string, error)
	SetSetting(ctx context.Context, name, value string) error
}

// Message is a mail. A Letter makes one.
type Message struct {
	To      string
	Subject string
	Text    string
	HTML    string

	// id stays the same when it is sent again.
	id string
}

// temporary is around errors after which it can work again.
type temporary struct{ error }

func (t temporary) Unwrap() error { return t.error }

// Failure is a mail that didn't get out.
type Failure struct {
	Time time.Time `json:"time"`
	Why  string    `json:"why"`
}

// Service sends mails.
type Service struct {
	store Store
	box   *seal.Box
	queue chan Message
	// wait is between two tries.
	wait time.Duration

	mu       sync.RWMutex
	settings Settings
	failed   *Failure
}

// New reads the settings, and sends what is queued until ctx ends.
func New(ctx context.Context, store Store, box *seal.Box) (*Service, error) {
	s := &Service{
		store: store, box: box, queue: make(chan Message, waiting), wait: 10 * time.Second, settings: Defaults(),
	}

	sealed, err := store.Setting(ctx, setting)
	switch {
	case errors.Is(err, ErrNotFound):
	case err != nil:
		return nil, err
	default:
		if err := s.open(sealed); err != nil {
			// Everything else works without mails, and an administrator has
			// to get in to set it up again.
			slog.ErrorContext(ctx, "read mail settings", "error", err)
			s.settings = Defaults()
			s.failed = &Failure{time.Now(), "The settings can't be read, as ticket_key was changed. Enter them again."}
		}
	}

	for range workers {
		go s.work(ctx)
	}

	return s, nil
}

func (s *Service) open(sealed string) error {
	text, err := s.box.Open(setting, sealed)
	if err != nil {
		return err
	}

	return json.Unmarshal(text, &s.settings)
}

// Enabled says whether mails can be sent.
func (s *Service) Enabled() bool { return s.Settings().Enabled }

// Settings returns them with the secrets.
func (s *Service) Settings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.settings
}

// Failed returns the last mail that didn't get out, if there is one.
func (s *Service) Failed() *Failure {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.failed
}

// Save changes the settings. Secrets that are empty stay as they were.
func (s *Service) Save(ctx context.Context, settings Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	settings.URL = strings.TrimRight(settings.URL, "/")
	settings = settings.keep(s.settings)
	if err := settings.check(); err != nil {
		return err
	}

	text, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("encode mail settings; %w", err)
	}
	if err := s.store.SetSetting(ctx, setting, s.box.Seal(setting, text)); err != nil {
		return err
	}

	s.settings, s.failed = settings, nil

	return nil
}

// Queue sends a mail soon. Nobody waits for it, so nobody can tell from the
// time whether there was one.
func (s *Service) Queue(m Message) {
	m.id = rand.Text()

	select {
	case s.queue <- m:
	default:
		s.fail(m, errors.New("too many mails are waiting"))
	}
}

func (s *Service) work(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-s.queue:
			if err := s.deliver(ctx, m); err != nil {
				s.fail(m, err)
			}
		}
	}
}

func (s *Service) fail(m Message, err error) {
	slog.Error("send mail", "subject", m.Subject, "error", err)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = &Failure{time.Now(), err.Error()}
}

func (s *Service) deliver(ctx context.Context, m Message) error {
	for try := 1; ; try++ {
		err := s.Settings().send(ctx, m)

		var again temporary
		if err == nil || try == tries || !errors.As(err, &again) {
			return err
		}

		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Duration(try) * s.wait):
		}
	}
}

// Send sends a mail now, also while it is off, to try the settings.
func (s *Service) Send(ctx context.Context, m Message) error {
	m.id = rand.Text()

	return s.Settings().send(ctx, m)
}

func (s Settings) send(ctx context.Context, m Message) error {
	if err := s.check(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if s.Provider == Nightmail {
		return s.sendNightmail(ctx, m)
	}

	return s.sendSMTP(ctx, m)
}
