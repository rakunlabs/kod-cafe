package server

import (
	"context"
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

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/middleware/auth/identity"
	"github.com/rakunlabs/ada/middleware/auth/strategy"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/mail"
)

const (
	mailPath   = "/admin/mail"
	signupPath = "/signup"
	forgotPath = "/forgot"
	resetPath  = "/reset"
	emailPath  = accountPath + "/email"

	permMail = "mail:write"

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

func (p *pages) mountMail(mux *ada.Server, user, own []func(http.Handler) http.Handler) {
	mux.HandleWithMethod(http.MethodGet, signupPath, p.signupForm)
	mux.HandleWithMethod(http.MethodPost, signupPath, p.signupAsk, own...)
	mux.HandleWithMethod(http.MethodGet, signupPath+"/confirm", p.signupConfirm)
	mux.HandleWithMethod(http.MethodPost, signupPath+"/confirm", p.signupDone, own...)

	mux.HandleWithMethod(http.MethodGet, forgotPath, p.forgotForm)
	mux.HandleWithMethod(http.MethodPost, forgotPath, p.forgotAsk, own...)
	mux.HandleWithMethod(http.MethodGet, resetPath, p.resetForm)
	mux.HandleWithMethod(http.MethodPost, resetPath, p.resetDone, own...)

	mux.HandleWithMethod(http.MethodPost, emailPath, p.emailAsk, user...)
	mux.HandleWithMethod(http.MethodGet, emailPath+"/confirm", p.emailConfirm, user...)
	mux.HandleWithMethod(http.MethodPost, emailPath+"/confirm", p.emailDone, user...)

	admin := append(append([]func(http.Handler) http.Handler{}, user...), p.kit.RequirePermission(permMail))
	mux.HandleWithMethod(http.MethodGet, mailPath, p.mailForm, admin...)
	mux.HandleWithMethod(http.MethodPost, mailPath, p.mailSave, admin...)
	mux.HandleWithMethod(http.MethodPost, mailPath+"/test", p.mailTest, admin...)
}

// link is a button on the login page that leads to a page here. The login
// page opens it in a tab, as it does for providers.
type link struct {
	name, label, path string
	priority          int
	shown             func() bool
	pages             *pages
}

var _ strategy.Authenticator = (*link)(nil)

func (l *link) Name() string { return l.name }

func (l *link) Descriptor() strategy.Descriptor {
	return strategy.Descriptor{
		Name: l.name, Kind: "oauth2", Label: l.label, Priority: l.priority, Hidden: !l.shown(),
	}
}

func (l *link) Login(w http.ResponseWriter, r *http.Request) (*identity.Identity, strategy.Outcome, error) {
	l.pages.Leave(w, r)
	http.Redirect(w, r, l.path, http.StatusSeeOther)

	return nil, strategy.OutcomePending, nil
}

func (l *link) Logout(context.Context, *identity.Identity) error { return nil }

func (p *pages) links() []strategy.Authenticator {
	return []strategy.Authenticator{
		&link{"signup", "Create an account", signupPath, 20, p.canSignUp, p},
		&link{"forgot", "Forgot your password?", forgotPath, 21, p.mail.Enabled, p},
	}
}

func (p *pages) canSignUp() bool { return p.signup && p.mail.Enabled() }

// hideTokens keeps the secret of a link out of the log, which only looks at
// RequestURI.
func hideTokens(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Has("token") {
			r.RequestURI = r.URL.EscapedPath() + "?token=..."
		}

		next.ServeHTTP(w, r)
	})
}

// limitSignup is for the sign-up of the login page, which is there without
// mails.
func (p *pages) limitSignup(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/login/register/") && !p.mayMakeAccount(r) {
			send(w, http.StatusTooManyRequests, map[string]string{"error": "too_many", "message": tooMany})

			return
		}

		next.ServeHTTP(w, r)
	})
}

const tooMany = "Too many tries. Try again in an hour."

func (p *pages) mayMakeAccount(r *http.Request) bool {
	return p.limit.Allow("account "+p.limit.From(r), maxAccounts)
}

// sealed makes a link that holds for a while.
func (p *pages) sealed(purpose, path string, during time.Duration, what any) (string, error) {
	text, err := json.Marshal(lasting{time.Now().Add(during).Unix(), what})
	if err != nil {
		return "", err
	}

	return p.external + path + "?token=" + p.box.Seal(purpose, text), nil
}

// opened reads the token of a link, from the address or the form.
func (p *pages) opened(w http.ResponseWriter, r *http.Request, purpose string, into any) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	token := r.FormValue("token")

	if !p.read(purpose, token, into) {
		p.Fail(w, http.StatusBadRequest, "This link doesn't work any more. Ask for a new one.")

		return "", false
	}

	return token, true
}

type askView struct {
	Title, Text, Action, Button, Error string
}

var (
	signupAsk = askView{
		Title: "Create an account", Action: signupPath, Button: "Send link",
		Text: "You get a mail with a link, and choose your username and password there.",
	}
	forgotAsk = askView{
		Title: "Forgot your password?", Action: forgotPath, Button: "Send link",
		Text: "You get a mail with your username, and a link to choose a new password.",
	}
)

func (p *pages) signupForm(w http.ResponseWriter, _ *http.Request) {
	if !p.canSignUp() {
		p.Fail(w, http.StatusNotFound, "New accounts are not possible here.")

		return
	}

	render(w, http.StatusOK, "ask", signupAsk)
}

func (p *pages) forgotForm(w http.ResponseWriter, _ *http.Request) {
	if !p.mail.Enabled() {
		p.Fail(w, http.StatusNotFound, "This server sends no mails. Ask the administrator for a new password.")

		return
	}

	render(w, http.StatusOK, "ask", forgotAsk)
}

// asked reads the address, and counts. It says the same whether there is an
// account with it or not.
func (p *pages) asked(w http.ResponseWriter, r *http.Request, view askView) (string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	address, err := mail.Address(r.PostFormValue("email"))
	if err != nil {
		view.Error = "This is no email address."
		render(w, http.StatusBadRequest, "ask", view)

		return "", false
	}
	if !p.limit.Allow("asked "+p.limit.From(r), maxAsked) {
		view.Error = tooMany
		render(w, http.StatusTooManyRequests, "ask", view)

		return "", false
	}

	return address, true
}

// post sends a mail, but not too many to one address.
func (p *pages) post(address, subject, text string) {
	if !p.limit.Allow("to "+strings.ToLower(address), maxToOne) {
		slog.Warn("too many mails to one address", "subject", subject)

		return
	}

	p.mail.Queue(mail.Message{To: address, Subject: subject, Text: text})
}

func (p *pages) signupAsk(w http.ResponseWriter, r *http.Request) {
	if !p.canSignUp() {
		p.signupForm(w, r)

		return
	}

	address, ok := p.asked(w, r, signupAsk)
	if !ok {
		return
	}

	known, err := p.users.GetUserByEmail(r.Context(), address)
	switch {
	case errors.Is(err, users.ErrNotFound):
		to, err := p.sealed(linkSignup, signupPath+"/confirm", signupTTL, address)
		if err != nil {
			p.broken(w, r, err)

			return
		}
		p.post(address, "Your new account at "+p.name, "Open this link to choose a username and a password:\n\n"+to+
			"\n\nIt works for a day. If you didn't ask for an account, ignore this mail.\n")
	case err != nil:
		p.broken(w, r, err)

		return
	default:
		p.post(address, "Your account at "+p.name, "Somebody wanted to create an account with this address, but you have one already: "+
			known.Username+"\n\nIf you forgot the password, choose a new one here:\n\n"+p.external+forgotPath+
			"\n\nIf that wasn't you, ignore this mail.\n")
	}

	render(w, http.StatusOK, "sent", address)
}

type passwordView struct {
	Token, Email, Username, Error string
	Own                           bool
}

func (p *pages) signupConfirm(w http.ResponseWriter, r *http.Request) {
	var address string
	if token, ok := p.opened(w, r, linkSignup, &address); ok {
		render(w, http.StatusOK, "signup", passwordView{Token: token, Email: address})
	}
}

func (p *pages) signupDone(w http.ResponseWriter, r *http.Request) {
	var address string
	token, ok := p.opened(w, r, linkSignup, &address)
	if !ok {
		return
	}
	if !p.signup {
		p.Fail(w, http.StatusForbidden, "New accounts are not possible any more.")

		return
	}

	view := passwordView{Token: token, Email: address, Username: strings.TrimSpace(r.PostFormValue("username"))}
	if !p.mayMakeAccount(r) {
		view.Error = tooMany
		render(w, http.StatusTooManyRequests, "signup", view)

		return
	}

	password := r.PostFormValue("password")
	if password == "" {
		view.Error = "The password is missing."
		render(w, http.StatusBadRequest, "signup", view)

		return
	}

	user, err := p.kit.Users.Create(r.Context(), users.CreateRequest{
		Username: view.Username, Password: password, Email: address,
	})
	switch {
	case errors.Is(err, users.ErrExists):
		view.Error = "Somebody else has this name."
		render(w, http.StatusConflict, "signup", view)
	case errors.Is(err, users.ErrInvalid):
		view.Error = said(err)
		render(w, http.StatusBadRequest, "signup", view)
	case errors.Is(err, users.ErrEmailTaken):
		p.Fail(w, http.StatusConflict, "You have an account with this address already. Sign in to it.")
	case err != nil:
		p.broken(w, r, err)
	default:
		p.enter(w, r, user, "local")
	}
}

// said is what is wrong with an input.
func said(err error) string {
	text := strings.TrimPrefix(err.Error(), users.ErrInvalid.Error()+": ")

	return strings.ToUpper(text[:1]) + text[1:] + "."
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

func (p *pages) forgotAsk(w http.ResponseWriter, r *http.Request) {
	if !p.mail.Enabled() {
		p.forgotForm(w, r)

		return
	}

	address, ok := p.asked(w, r, forgotAsk)
	if !ok {
		return
	}

	user, err := p.users.GetUserByEmail(r.Context(), address)
	if err != nil && !errors.Is(err, users.ErrNotFound) {
		p.broken(w, r, err)

		return
	}

	if user != nil && !user.Disabled {
		to, err := p.sealed(linkReset, resetPath, resetTTL, resetting{user.ID, user.Email, stateOf(user)})
		if err != nil {
			p.broken(w, r, err)

			return
		}
		p.post(user.Email, "A new password for "+p.name, "Your username is "+user.Username+
			". Open this link to choose a new password:\n\n"+to+
			"\n\nIt works for an hour. If you didn't ask for it, ignore this mail. Your password stays as it is.\n")
	}

	render(w, http.StatusOK, "sent", address)
}

func (p *pages) resetOf(w http.ResponseWriter, r *http.Request) (string, *users.User) {
	var wish resetting
	token, ok := p.opened(w, r, linkReset, &wish)
	if !ok {
		return "", nil
	}

	user, err := p.users.GetUser(r.Context(), wish.User)
	if err != nil && !errors.Is(err, users.ErrNotFound) {
		p.broken(w, r, err)

		return "", nil
	}
	if err != nil || user.Disabled || user.Email != wish.Email || stateOf(user) != wish.State {
		p.Fail(w, http.StatusBadRequest, "This link doesn't work any more. Ask for a new one.")

		return "", nil
	}

	return token, user
}

func (p *pages) resetForm(w http.ResponseWriter, r *http.Request) {
	if token, user := p.resetOf(w, r); user != nil {
		render(w, http.StatusOK, "reset", passwordView{Token: token, Username: user.Username})
	}
}

func (p *pages) resetDone(w http.ResponseWriter, r *http.Request) {
	token, user := p.resetOf(w, r)
	if user == nil {
		return
	}

	view := passwordView{Token: token, Username: user.Username}
	password := r.PostFormValue("password")
	if password == "" {
		view.Error = "The password is missing."
		render(w, http.StatusBadRequest, "reset", view)

		return
	}

	changed, err := p.kit.Users.Update(r.Context(), user.ID, users.UpdateRequest{Password: &password})
	switch {
	case errors.Is(err, users.ErrInvalid):
		view.Error = said(err)
		render(w, http.StatusBadRequest, "reset", view)
	case err != nil:
		p.broken(w, r, err)
	default:
		// Whoever has guessed wrong before doesn't keep the owner out.
		p.kit.Guard.Succeed("local:" + strings.ToLower(changed.Username))
		p.enter(w, r, changed, "local")
	}
}

// moving is in a link for another address.
type moving struct {
	User string `json:"user"`
	From string `json:"from"`
	To   string `json:"to"`
}

func (p *pages) emailAsk(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		p.broken(w, r, err)

		return
	}
	if !p.mail.Enabled() {
		p.showAccount(w, r, http.StatusNotFound, "This server sends no mails, so it can't check an address.")

		return
	}

	address, err := mail.Address(r.PostFormValue("email"))
	if err != nil {
		p.showAccount(w, r, http.StatusBadRequest, "This is no email address.")

		return
	}
	if !p.limit.Allow("email of "+user.ID, maxTries) {
		p.showAccount(w, r, http.StatusTooManyRequests, tooMany)

		return
	}
	// Who has the address gets into the account, so a browser that somebody
	// left open is not enough.
	if user.HasPassword() {
		if _, err := p.kit.Users.Verifier()(r.Context(), user.Username, r.PostFormValue("password")); err != nil {
			p.showAccount(w, r, http.StatusForbidden, "The password is wrong.")

			return
		}
	}

	to, err := p.sealed(linkEmail, emailPath+"/confirm", resetTTL, moving{user.ID, user.Email, address})
	if err != nil {
		p.broken(w, r, err)

		return
	}
	p.post(address, "Your address at "+p.name, "Open this link to use this address for the account "+user.Username+":\n\n"+to+
		"\n\nIt works for an hour. If you don't know this account, ignore this mail.\n")

	render(w, http.StatusOK, "sent", address)
}

func (p *pages) moveOf(w http.ResponseWriter, r *http.Request) (string, *moving) {
	var wish moving
	token, ok := p.opened(w, r, linkEmail, &wish)
	if !ok {
		return "", nil
	}

	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		p.broken(w, r, err)

		return "", nil
	}
	if user.ID != wish.User || user.Email != wish.From {
		p.Fail(w, http.StatusForbidden, "This link is for another account, or was used already.")

		return "", nil
	}

	return token, &wish
}

// emailConfirm only shows a button, as some programs open the links in mails
// by themselves.
func (p *pages) emailConfirm(w http.ResponseWriter, r *http.Request) {
	if token, wish := p.moveOf(w, r); wish != nil {
		render(w, http.StatusOK, "email", passwordView{Token: token, Email: wish.To})
	}
}

func (p *pages) emailDone(w http.ResponseWriter, r *http.Request) {
	_, wish := p.moveOf(w, r)
	if wish == nil {
		return
	}

	user, err := p.kit.Users.Update(r.Context(), wish.User, users.UpdateRequest{Email: &wish.To})
	switch {
	case errors.Is(err, users.ErrEmailTaken):
		p.Fail(w, http.StatusConflict, "Another account has this address.")
	case err != nil:
		p.broken(w, r, err)
	default:
		if wish.From != "" {
			p.post(wish.From, "Your address at "+p.name, "The account "+user.Username+" uses another address now: "+
				wish.To+"\n\nIf that wasn't you, tell the administrator.\n")
		}
		http.Redirect(w, r, accountPath, http.StatusSeeOther)
	}
}

type mailView struct {
	mail.Settings
	HasPassword, HasKey bool
	Failed              *mail.Failure
	Error, Notice       string
}

func (p *pages) mailForm(w http.ResponseWriter, _ *http.Request) {
	p.showMail(w, http.StatusOK, p.mail.Settings(), "", "")
}

func (p *pages) showMail(w http.ResponseWriter, status int, settings mail.Settings, message, notice string) {
	saved := p.mail.Settings()
	view := mailView{
		Settings: settings, HasPassword: saved.Password != "", HasKey: saved.Key != "",
		Failed: p.mail.Failed(), Error: message, Notice: notice,
	}
	view.Password, view.Key = "", ""

	render(w, status, "mail", view)
}

func (p *pages) mailSave(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	text := func(name string) string { return strings.TrimSpace(r.PostFormValue(name)) }

	port, _ := strconv.Atoi(text("port"))
	in := mail.Settings{
		Enabled:  text("enabled") != "",
		Provider: mail.Provider(text("provider")),
		From:     text("from"),
		FromName: text("from_name"),
		Host:     text("host"),
		Port:     port,
		Security: mail.Security(text("security")),
		Username: text("username"),
		Password: r.PostFormValue("password"),
		URL:      text("url"),
		Key:      text("key"),
	}

	err := p.mail.Save(r.Context(), in)
	switch {
	case errors.Is(err, mail.ErrInvalid):
		p.showMail(w, http.StatusBadRequest, in, "Not saved: "+strings.TrimPrefix(err.Error(), mail.ErrInvalid.Error()+": ")+".", "")
	case err != nil:
		p.broken(w, r, err)
	default:
		slog.InfoContext(r.Context(), "changed mail settings", "provider", in.Provider, "enabled", in.Enabled, "by", me(r))
		http.Redirect(w, r, mailPath, http.StatusSeeOther)
	}
}

func (p *pages) mailTest(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	settings := p.mail.Settings()

	address, err := mail.Address(r.PostFormValue("to"))
	if err != nil {
		p.showMail(w, http.StatusBadRequest, settings, "This is no email address.", "")

		return
	}

	err = p.mail.Send(r.Context(), mail.Message{
		To: address, Subject: "A test from " + p.name, Text: "Mails from " + p.name + " work.\n",
	})
	if err != nil {
		p.showMail(w, http.StatusBadGateway, settings, "The test didn't work: "+strings.TrimPrefix(err.Error(), mail.ErrInvalid.Error()+": ")+".", "")

		return
	}

	p.showMail(w, http.StatusOK, settings, "", "The mail to "+address+" is on its way.")
}

// nameOf is how mails call this server.
func nameOf(external string) string {
	if address, err := url.Parse(external); err == nil && address.Host != "" {
		return address.Host
	}

	return external
}
