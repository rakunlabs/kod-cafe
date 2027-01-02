package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/mail"
)

const (
	permMail = "mail:write"

	// Pages that links in mails lead to. The secret is behind `#`, which
	// browsers don't send, so it is in no log.
	signupPage = "/signup/confirm"
	resetPage  = "/reset"
	emailPage  = "/account/email"
	forgotPage = "/forgot"

	// What a link in a mail is for. One for something else doesn't open.
	linkSignup = "mail signup"
	linkReset  = "mail reset"
	linkEmail  = "mail address"

	signupTTL = 24 * time.Hour
	resetTTL  = time.Hour

	// Each in an hour. A school can have a single address for everybody.
	maxAccounts = 30
	maxAsked    = 20
	maxToOne    = 5
	maxTries    = 10
)

func (p *web) canSignUp() bool { return p.signup.Load() && p.passwordsOn() && p.mail.Enabled() }

// limitSignup is for the sign-up of the login page, which is there without
// mails.
func (p *web) limitSignup(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/login/register/") && !p.mayMakeAccount(r) {
			refuse(w, errTooMany.status, errTooMany.name, errTooMany.message)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (p *web) mayMakeAccount(r *http.Request) bool {
	return p.limit.Allow("account "+p.limit.From(r), maxAccounts)
}

// sealed makes a link that holds for a while.
func (p *web) sealed(purpose, page string, during time.Duration, what any) (string, error) {
	text, err := p.sealFor(purpose, during, what)
	if err != nil {
		return "", err
	}

	return p.external + page + "#" + text, nil
}

func (p *web) sealFor(purpose string, during time.Duration, what any) (string, error) {
	text, err := json.Marshal(lasting{time.Now().Add(during).Unix(), what})
	if err != nil {
		return "", err
	}

	return p.box.Seal(purpose, text), nil
}

var (
	errLink   = &problem{http.StatusGone, "link", "This link doesn't work any more. Ask for a new one."}
	errNoMail = &problem{
		http.StatusNotFound, "no_mail", "This server sends no mails. Ask the administrator for a new password.",
	}
	errClosed = &problem{http.StatusNotFound, "closed", "New accounts are not possible here."}
)

// asking is somebody who wants a mail.
type asking struct {
	Email string `json:"email"`
	// Next is where to go on after that.
	Next     string `json:"next"`
	Password string `json:"password"`
}

// asked reads the address, and counts. What is said then is the same whether
// there is an account with it or not.
func (p *web) asked(w http.ResponseWriter, r *http.Request) (string, error) {
	var in asking
	if err := input(r, &in); err != nil {
		return "", err
	}

	address, err := mail.Address(in.Email)
	if err != nil {
		return "", bad("email", "This is no email address.")
	}
	if !p.limit.Allow("asked "+p.limit.From(r), maxAsked) {
		return "", errTooMany
	}
	p.keepNext(w, r, in.Next)

	return address, nil
}

// post sends a mail, but not too many to one address.
func (p *web) post(address, subject string, letter mail.Letter) {
	if !p.limit.Allow("to "+strings.ToLower(address), maxToOne) {
		slog.Warn("too many mails to one address", "subject", subject)

		return
	}

	message, err := p.write(address, subject, letter)
	if err != nil {
		slog.Error("write mail", "subject", subject, "error", err)

		return
	}
	p.mail.Queue(message)
}

func (p *web) write(address, subject string, letter mail.Letter) (mail.Message, error) {
	letter.Server, letter.Home = p.name, p.external

	return letter.Message(address, subject)
}

func (p *web) signupAsk(w http.ResponseWriter, r *http.Request) (any, error) {
	if !p.canSignUp() {
		return nil, errClosed
	}

	address, err := p.asked(w, r)
	if err != nil {
		return nil, err
	}

	known, err := p.users.GetUserByEmail(r.Context(), address)
	switch {
	case errors.Is(err, users.ErrNotFound):
		to, err := p.sealed(linkSignup, signupPage, signupTTL, address)
		if err != nil {
			return nil, err
		}
		p.post(address, "Your new account at "+p.name, mail.Letter{
			Title:  "Create your account",
			Lines:  []string{"Your email address works. Now choose a username and a password."},
			Button: "Create account", Link: to,
			Notes: []string{"The link works for a day. If you didn't ask for an account, ignore this mail."},
		})
	case err != nil:
		return nil, err
	default:
		p.post(address, "Your account at "+p.name, mail.Letter{
			Title: "You have an account already",
			Lines: []string{"Somebody wanted to create an account with this address, but there is one. " +
				"If you forgot the password, you can choose a new one."},
			Name: "Username", Value: known.Username,
			Button: "Choose a new password", Link: p.external + forgotPage,
			Notes: []string{"If that wasn't you, ignore this mail."},
		})
	}

	return nil, nil
}

// choosing is what somebody fills in behind a link.
type choosing struct {
	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func (p *web) opened(r *http.Request, purpose string, into any) (*choosing, error) {
	var in choosing
	if err := input(r, &in); err != nil {
		return nil, err
	}
	if !p.read(purpose, in.Token, into) {
		return nil, errLink
	}

	return &in, nil
}

func (p *web) signupLink(_ http.ResponseWriter, r *http.Request) (any, error) {
	var address string
	if _, err := p.opened(r, linkSignup, &address); err != nil {
		return nil, err
	}

	return map[string]string{"email": address}, nil
}

func (p *web) signupDone(w http.ResponseWriter, r *http.Request) (any, error) {
	var address string
	in, err := p.opened(r, linkSignup, &address)
	if err != nil {
		return nil, err
	}
	if !p.signup.Load() || !p.passwordsOn() {
		return nil, errClosed
	}
	if !p.mayMakeAccount(r) {
		return nil, errTooMany
	}
	if in.Password == "" {
		return nil, bad("password", "The password is missing.")
	}

	user, err := p.kit.Users.Create(r.Context(), users.CreateRequest{
		Username: strings.TrimSpace(in.Username), Password: in.Password, Email: address,
	})
	if errors.Is(err, users.ErrEmailTaken) {
		return nil, &problem{
			http.StatusConflict, "email_taken", "You have an account with this address already. Sign in to it.",
		}
	}
	if err != nil {
		return nil, account(err)
	}

	return p.entered(w, r, user, "local")
}

// resetting is in a link for a new password. State changes with each
// password, so a link works once, and no older one after it.
type resetting struct {
	User  string `json:"user"`
	Email string `json:"email"`
	State string `json:"state"`
}

func stateOf(user *users.User) string {
	sum := sha256.Sum256([]byte(user.PasswordHash + " " + strconv.FormatInt(user.SignedOutAt.UnixMilli(), 10)))

	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (p *web) forgotAsk(w http.ResponseWriter, r *http.Request) (any, error) {
	if !p.passwordsOn() {
		return nil, errNoPasswords
	}
	if !p.mail.Enabled() {
		return nil, errNoMail
	}

	address, err := p.asked(w, r)
	if err != nil {
		return nil, err
	}

	user, err := p.users.GetUserByEmail(r.Context(), address)
	if err != nil && !errors.Is(err, users.ErrNotFound) {
		return nil, err
	}

	if user != nil && !user.Disabled {
		to, err := p.sealed(linkReset, resetPage, resetTTL, resetting{user.ID, user.Email, stateOf(user)})
		if err != nil {
			return nil, err
		}
		p.post(user.Email, "A new password for "+p.name, mail.Letter{
			Title: "Choose a new password",
			Lines: []string{"Somebody asked for a new password for your account."},
			Name:  "Username", Value: user.Username,
			Button: "Choose a new password", Link: to,
			Notes: []string{"The link works for an hour. If you didn't ask for it, ignore this mail. Your password stays as it is."},
		})
	}

	return nil, nil
}

func (p *web) resetOf(r *http.Request) (*choosing, *users.User, error) {
	if !p.passwordsOn() {
		return nil, nil, errNoPasswords
	}

	var wish resetting
	in, err := p.opened(r, linkReset, &wish)
	if err != nil {
		return nil, nil, err
	}

	user, err := p.users.GetUser(r.Context(), wish.User)
	if err != nil && !errors.Is(err, users.ErrNotFound) {
		return nil, nil, err
	}
	if err != nil || user.Disabled || user.Email != wish.Email || stateOf(user) != wish.State {
		return nil, nil, errLink
	}

	return in, user, nil
}

func (p *web) resetLink(_ http.ResponseWriter, r *http.Request) (any, error) {
	_, user, err := p.resetOf(r)
	if err != nil {
		return nil, err
	}

	return map[string]string{"username": user.Username}, nil
}

func (p *web) resetDone(w http.ResponseWriter, r *http.Request) (any, error) {
	in, user, err := p.resetOf(r)
	if err != nil {
		return nil, err
	}
	if in.Password == "" {
		return nil, bad("password", "The password is missing.")
	}

	user, err = p.kit.Users.Update(r.Context(), user.ID, users.UpdateRequest{Password: &in.Password})
	if err != nil {
		return nil, account(err)
	}
	// Whoever has guessed wrong before doesn't keep the owner out.
	p.kit.Guard.Succeed("local:" + strings.ToLower(user.Username))

	return p.entered(w, r, user, "local")
}

// sure makes sure that it is the owner, as a browser that somebody left open
// is not enough to get into the account for ever.
func (p *web) sure(r *http.Request, user *users.User, password string) error {
	if !p.limit.Allow("password of "+user.ID, maxTries) {
		return errTooMany
	}
	if user.HasPassword() && p.passwordsOn() {
		if _, err := p.kit.Users.Verifier()(r.Context(), user.Username, password); err != nil {
			return &problem{http.StatusForbidden, "password", "The password is wrong."}
		}
	}

	return nil
}

// moving is in a link for another address.
type moving struct {
	User string `json:"user"`
	From string `json:"from"`
	To   string `json:"to"`
}

func (p *web) emailAsk(_ http.ResponseWriter, r *http.Request) (any, error) {
	if !p.mail.Enabled() {
		return nil, &problem{
			http.StatusNotFound, "no_mail", "This server sends no mails, so it can't check an address.",
		}
	}

	var in asking
	if err := input(r, &in); err != nil {
		return nil, err
	}

	address, err := mail.Address(in.Email)
	if err != nil {
		return nil, bad("email", "This is no email address.")
	}

	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		return nil, err
	}
	if err := p.sure(r, user, in.Password); err != nil {
		return nil, err
	}

	to, err := p.sealed(linkEmail, emailPage, resetTTL, moving{user.ID, user.Email, address})
	if err != nil {
		return nil, err
	}
	p.post(address, "Your address at "+p.name, mail.Letter{
		Title: "Use this address?",
		Lines: []string{"Your account wants to use this email address."},
		Name:  "Username", Value: user.Username,
		Button: "Use this address", Link: to,
		Notes: []string{"The link works for an hour. If you don't know this account, ignore this mail."},
	})

	return nil, nil
}

func (p *web) moveOf(r *http.Request) (*moving, error) {
	var wish moving
	if _, err := p.opened(r, linkEmail, &wish); err != nil {
		return nil, err
	}

	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		return nil, err
	}
	if user.ID != wish.User || user.Email != wish.From {
		return nil, &problem{http.StatusForbidden, "link", "This link is for another account, or was used already."}
	}

	return &wish, nil
}

func (p *web) emailLink(_ http.ResponseWriter, r *http.Request) (any, error) {
	wish, err := p.moveOf(r)
	if err != nil {
		return nil, err
	}

	return map[string]string{"email": wish.To}, nil
}

func (p *web) emailDone(_ http.ResponseWriter, r *http.Request) (any, error) {
	wish, err := p.moveOf(r)
	if err != nil {
		return nil, err
	}

	user, err := p.kit.Users.Update(r.Context(), wish.User, users.UpdateRequest{Email: &wish.To})
	if errors.Is(err, users.ErrEmailTaken) {
		return nil, &problem{http.StatusConflict, "email_taken", "Another account has this address."}
	}
	if err != nil {
		return nil, err
	}
	if wish.From != "" {
		p.post(wish.From, "Your address at "+p.name, mail.Letter{
			Title: "Your address has changed",
			Lines: []string{"The account " + user.Username + " uses another email address now."},
			Name:  "New address", Value: wish.To,
			Notes: []string{"If that wasn't you, tell the administrator."},
		})
	}

	return nil, nil
}

func (p *web) mailGet(http.ResponseWriter, *http.Request) (any, error) {
	settings := p.mail.Settings()
	hasPassword, hasKey := settings.Password != "", settings.Key != ""
	settings.Password, settings.Key = "", ""

	return map[string]any{
		"settings": settings, "has_password": hasPassword, "has_key": hasKey, "failed": p.mail.Failed(),
	}, nil
}

func (p *web) mailSave(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in mail.Settings
	if err := input(r, &in); err != nil {
		return nil, err
	}
	for _, text := range []*string{&in.From, &in.FromName, &in.Host, &in.Username, &in.URL, &in.Key} {
		*text = strings.TrimSpace(*text)
	}

	err := p.mail.Save(r.Context(), in)
	if errors.Is(err, mail.ErrInvalid) {
		return nil, bad("invalid", "Not saved: "+strings.TrimPrefix(err.Error(), mail.ErrInvalid.Error()+": ")+".")
	}
	if err != nil {
		return nil, err
	}
	slog.InfoContext(r.Context(), "changed mail settings", "provider", in.Provider, "enabled", in.Enabled, "by", me(r))

	return nil, nil
}

func (p *web) mailTest(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in asking
	if err := input(r, &in); err != nil {
		return nil, err
	}

	address, err := mail.Address(in.Email)
	if err != nil {
		return nil, bad("email", "This is no email address.")
	}

	message, err := p.write(address, "A test from "+p.name, mail.Letter{
		Title: "It works", Lines: []string{"Mails from " + p.name + " get through, and look like this one."},
	})
	if err != nil {
		return nil, err
	}

	err = p.mail.Send(r.Context(), message)
	if err != nil {
		return nil, &problem{
			http.StatusBadGateway, "mail", "The test didn't work: " + strings.TrimPrefix(err.Error(), mail.ErrInvalid.Error()+": ") + ".",
		}
	}

	return nil, nil
}

// nameOf is how mails call this server.
func nameOf(external string) string {
	if address, err := url.Parse(external); err == nil && address.Host != "" {
		return address.Host
	}

	return external
}
