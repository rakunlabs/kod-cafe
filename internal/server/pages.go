package server

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/middleware/auth/cookie"
	"github.com/rakunlabs/ada/middleware/auth/identity"
	"github.com/rakunlabs/ada/middleware/auth/session"

	authkit "github.com/rakunlabs/kod-cafe/internal/auth"
	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/limit"
	"github.com/rakunlabs/kod-cafe/internal/mail"
	"github.com/rakunlabs/kod-cafe/internal/providers"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/seal"
	"github.com/rakunlabs/kod-cafe/internal/store"
)

const (
	accountPath   = "/account"
	welcomePath   = "/welcome"
	providersPath = "/admin/providers"

	permProviders = "providers:write"

	// Cookies that hold while somebody is at a provider.
	cookieNext    = "kod_next"
	cookieConnect = "kod_connect"
	cookieNew     = "kod_new"
	cookieTTL     = 15 * time.Minute

	// The login page looks for this one when the tab of the provider closes.
	cookieSuccess    = "auth_success"
	cookieSuccessAge = 60

	// leaveScript closes the tab that the login page has opened. Some
	// providers cut the tie between the two, and then it goes on in here.
	leaveScript = `if (window.opener) window.close(); else location.replace(document.querySelector("a").href);`
)

//go:embed pages.html
var pagesHTML string

var (
	pageTemplates = template.Must(template.New("").Funcs(template.FuncMap{
		"script": func() template.JS { return leaveScript },
		"since":  since,
		"size":   size,
		"join":   func(list []string) string { return strings.Join(list, ", ") },
	}).Parse(pagesHTML))

	pagePolicy = func() string {
		sum := sha256.Sum256([]byte(leaveScript))

		return "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; frame-ancestors 'none'; script-src 'sha256-" +
			base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}()
)

// pages are for people, and written without a framework.
type pages struct {
	kit       *authkit.Kit
	box       *seal.Box
	providers *providers.Service
	relays    *relays.Relays
	mail      *mail.Service
	limit     *limit.Limiter
	users     *store.Store
	// external is the address of this server, and name what mails call it.
	external, name string
	signup         bool
}

var _ providers.Flow = (*pages)(nil)

func (p *pages) mount(mux *ada.Server) {
	own := http.NewCrossOriginProtection().Handler
	user := append(p.kit.Browser(), users.SessionOnly(), own)
	admin := append(p.kit.Browser(), users.SessionOnly(), own, p.kit.RequirePermission(permProviders))

	mux.HandleWithMethod(http.MethodGet, accountPath, p.account, user...)
	mux.HandleWithMethod(http.MethodPost, accountPath+"/connect/{name}", p.connect, user...)
	mux.HandleWithMethod(http.MethodPost, accountPath+"/disconnect/{name}", p.disconnect, user...)

	mux.HandleWithMethod(http.MethodGet, welcomePath, p.welcome)
	mux.HandleWithMethod(http.MethodPost, welcomePath, p.signUp, own)

	mux.HandleWithMethod(http.MethodGet, providersPath, p.admin, admin...)
	mux.HandleWithMethod(http.MethodPost, providersPath, p.addProvider, admin...)
	mux.HandleWithMethod(http.MethodPost, providersPath+"/{name}", p.setProvider, admin...)
	mux.HandleWithMethod(http.MethodPost, providersPath+"/{name}/delete", p.deleteProvider, admin...)

	p.mountMail(mux, user, []func(http.Handler) http.Handler{own})

	watch := append(p.kit.Browser(), users.SessionOnly(), own, p.kit.RequirePermission(permRooms))
	mux.HandleWithMethod(http.MethodGet, roomsPath, p.rooms, watch...)
	mux.HandleWithMethod(http.MethodPost, roomsPath+"/close", p.closeRoom, watch...)
	mux.HandleWithMethod(http.MethodPost, roomsPath+"/remove", p.removeGuest, watch...)
}

func render(w http.ResponseWriter, status int, name string, data any) {
	var page bytes.Buffer
	if err := pageTemplates.ExecuteTemplate(&page, name, data); err != nil {
		slog.Error("render page", "name", name, "error", err)
		http.Error(w, "something went wrong on the server", http.StatusInternalServerError)

		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", pagePolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	// Some addresses have a secret in them.
	h.Set("Referrer-Policy", "same-origin")
	w.WriteHeader(status)
	_, _ = page.WriteTo(w)
}

// Fail shows a message.
func (p *pages) Fail(w http.ResponseWriter, status int, message string) {
	render(w, status, "message", message)
}

func (p *pages) broken(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "error", err)
	p.Fail(w, http.StatusInternalServerError, "Something went wrong on the server. Try again later.")
}

func cookieOptions() cookie.Options {
	return cookie.Options{MaxAge: int(cookieTTL.Seconds())}.WithDefaults()
}

// lasting is what is sealed.
type lasting struct {
	Until int64 `json:"until"`
	What  any   `json:"what"`
}

// keep puts something into a cookie that nobody can read or change.
func (p *pages) keep(w http.ResponseWriter, r *http.Request, name string, what any) {
	text, err := json.Marshal(lasting{time.Now().Add(cookieTTL).Unix(), what})
	if err != nil {
		slog.ErrorContext(r.Context(), "encode cookie", "name", name, "error", err)

		return
	}

	cookieOptions().Set(w, r, name, p.box.Seal(name, text))
}

// kept reads it again. False if there is none, or it is too old.
func (p *pages) kept(r *http.Request, name string, into any) bool {
	found, err := r.Cookie(name)
	if err != nil {
		return false
	}

	return p.read(name, found.Value, into)
}

// read opens what was sealed for this purpose and still holds.
func (p *pages) read(purpose, sealed string, into any) bool {
	text, err := p.box.Open(purpose, sealed)
	if err != nil {
		return false
	}

	kept := lasting{What: into}

	return json.Unmarshal(text, &kept) == nil && time.Now().Unix() < kept.Until
}

func forget(w http.ResponseWriter, r *http.Request, name string) { cookieOptions().Clear(w, r, name) }

// connecting is who wants to connect a provider to the own account.
type connecting struct {
	User     string `json:"user"`
	Provider string `json:"provider"`
}

// newcomer is somebody who has signed in at a provider, but has no account
// here.
type newcomer struct {
	Identity providers.Identity `json:"identity"`
	Claims   providers.Claims   `json:"claims"`
}

// Leave remembers where to go after signing in.
func (p *pages) Leave(w http.ResponseWriter, r *http.Request) {
	// Somebody who starts on the login page doesn't want what was begun on
	// the page of the account.
	if r.URL.Query().Get("connect") == "" {
		forget(w, r, cookieConnect)
	}

	next := ""
	if from, err := url.Parse(r.Referer()); err == nil && from.Host == r.Host {
		next = session.SafeRedirectPath(from.Query().Get("redirect_path"))
	}
	p.keep(w, r, cookieNext, next)
}

// Back lets somebody in who was at a provider.
func (p *pages) Back(
	w http.ResponseWriter, r *http.Request, id providers.Identity, claims providers.Claims, signup bool,
) {
	owner, err := p.providers.Owner(r.Context(), id)
	if err != nil && !errors.Is(err, providers.ErrNotFound) {
		p.broken(w, r, err)

		return
	}

	var wish connecting
	if p.kept(r, cookieConnect, &wish) && wish.Provider == id.Provider {
		forget(w, r, cookieConnect)
		p.connected(w, r, wish.User, owner, id)

		return
	}

	switch {
	case owner != nil && owner.Disabled:
		p.Fail(w, http.StatusForbidden, "Your account is disabled.")
	case owner != nil:
		p.enter(w, r, owner, id.Provider)
	case !signup:
		p.Fail(w, http.StatusForbidden, "No account here belongs to "+id.Label+
			". If you have one, sign in with your password and connect the two on the page of your account.")
	default:
		p.keep(w, r, cookieNew, newcomer{id, claims})
		http.Redirect(w, r, welcomePath, http.StatusSeeOther)
	}
}

func (p *pages) connected(
	w http.ResponseWriter, r *http.Request, user string, owner *users.User, id providers.Identity,
) {
	// Somebody else can have signed in since then.
	pair, err := p.kit.Auth.Issuer().Resolve(r.Context(), p.kit.Auth.Session().CurrentSessionID(r))
	if err != nil || pair == nil || pair.Identity == nil || pair.Identity.Subject != user {
		p.Fail(w, http.StatusForbidden, "You are not signed in any more. Sign in and try again.")

		return
	}

	if owner == nil {
		err = p.providers.Connect(r.Context(), user, id)
	} else if owner.ID != user {
		err = providers.ErrTaken
	}

	switch {
	case errors.Is(err, providers.ErrTaken):
		p.Fail(w, http.StatusConflict, id.Label+" belongs to another account here, or yours is connected already.")
	case err != nil:
		p.broken(w, r, err)
	default:
		http.Redirect(w, r, accountPath, http.StatusSeeOther)
	}
}

// enter starts a session.
func (p *pages) enter(w http.ResponseWriter, r *http.Request, user *users.User, provider string) {
	who := p.kit.Users.Identity(user)
	who.Provider = provider

	pair, err := p.kit.Auth.Issuer().Issue(r.Context(), who)
	if err != nil {
		p.broken(w, r, err)

		return
	}
	p.kit.Auth.Session().IssueCookie(w, r, pair.SessionID)

	success := cookie.Options{MaxAge: cookieSuccessAge, DisableHTTPOnly: true}.WithDefaults()
	success.Set(w, r, cookieSuccess, "true")

	next := ""
	p.kept(r, cookieNext, &next)
	forget(w, r, cookieNext)
	if next == "" {
		next = accountPath
	}

	render(w, http.StatusOK, "leave", next)
}

type welcomeView struct {
	Label, Username, Error string
}

func (p *pages) welcome(w http.ResponseWriter, r *http.Request) {
	var who newcomer
	if !p.kept(r, cookieNew, &who) {
		p.Fail(w, http.StatusBadRequest, "This took too long. Try again.")

		return
	}

	render(w, http.StatusOK, "welcome", welcomeView{Label: who.Identity.Label, Username: suggest(who.Claims)})
}

func (p *pages) signUp(w http.ResponseWriter, r *http.Request) {
	var who newcomer
	if !p.kept(r, cookieNew, &who) {
		p.Fail(w, http.StatusBadRequest, "This took too long. Try again.")

		return
	}

	if !p.mayMakeAccount(r) {
		p.Fail(w, http.StatusTooManyRequests, tooMany)

		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	username := strings.TrimSpace(r.PostFormValue("username"))

	user, err := p.providers.SignUp(r.Context(), username, who.Claims.Email, who.Identity)
	view := welcomeView{Label: who.Identity.Label, Username: username}
	switch {
	case errors.Is(err, users.ErrExists):
		view.Error = "Somebody else has this name."
		render(w, http.StatusConflict, "welcome", view)
	case errors.Is(err, users.ErrInvalid):
		view.Error = "A name has 2 to 64 of the letters a to z, digits and . _ -"
		render(w, http.StatusBadRequest, "welcome", view)
	case errors.Is(err, users.ErrEmailTaken):
		p.Fail(w, http.StatusConflict, "You have an account with the address "+who.Claims.Email+
			" already. Sign in to it, and connect the two on the page of your account.")
	case errors.Is(err, providers.ErrTaken):
		forget(w, r, cookieNew)
		p.Fail(w, http.StatusConflict, "You have an account already. Sign in again.")
	case errors.Is(err, providers.ErrNotFound):
		p.Fail(w, http.StatusForbidden, "New accounts are not possible any more.")
	case err != nil:
		p.broken(w, r, err)
	default:
		forget(w, r, cookieNew)
		p.enter(w, r, user, who.Identity.Provider)
	}
}

// suggest makes a username out of what the provider knows.
func suggest(claims providers.Claims) string {
	name := claims.Username
	if name == "" {
		name = claims.Email
	}
	name, _, _ = strings.Cut(name, "@")

	return strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || strings.ContainsRune("._-", c) {
			return c
		}

		return -1
	}, name)
}

func me(r *http.Request) string { return identity.FromContext(r.Context()).Subject }

type accountView struct {
	User        *users.User
	Connections []providers.Connection
	Admin       bool
	Mail        bool
	Error       string
}

func (p *pages) account(w http.ResponseWriter, r *http.Request) {
	p.showAccount(w, r, http.StatusOK, "")
}

func (p *pages) showAccount(w http.ResponseWriter, r *http.Request, status int, message string) {
	user, err := p.kit.Users.Store().GetUser(r.Context(), me(r))
	if err != nil {
		p.broken(w, r, err)

		return
	}

	connections, err := p.providers.Connections(r.Context(), user.ID)
	if err != nil {
		p.broken(w, r, err)

		return
	}

	render(w, status, "account", accountView{
		User:        user,
		Connections: connections,
		Admin:       p.kit.Users.Can(identity.FromContext(r.Context()), permProviders),
		Mail:        p.mail.Enabled(),
		Error:       message,
	})
}

func (p *pages) connect(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p.keep(w, r, cookieConnect, connecting{User: me(r), Provider: name})
	http.Redirect(w, r, "/login/pass/"+url.PathEscape(name)+"?connect=1", http.StatusSeeOther)
}

func (p *pages) disconnect(w http.ResponseWriter, r *http.Request) {
	user, err := p.kit.Users.Store().GetUser(r.Context(), me(r))
	if err == nil {
		err = p.providers.Disconnect(r.Context(), user, r.PathValue("name"))
	}

	switch {
	case errors.Is(err, providers.ErrOnlyWay):
		p.showAccount(w, r, http.StatusConflict, "This is your only way to sign in. Connect another one first.")
	case err != nil:
		p.broken(w, r, err)
	default:
		http.Redirect(w, r, accountPath, http.StatusSeeOther)
	}
}

type providerView struct {
	providers.Provider
	Callback string
}

type providersView struct {
	List     []providerView
	New      providers.Provider
	Callback string
	Error    string
}

func (p *pages) admin(w http.ResponseWriter, r *http.Request) {
	p.showProviders(w, r, http.StatusOK, "")
}

func (p *pages) showProviders(w http.ResponseWriter, r *http.Request, status int, message string) {
	all, err := p.providers.All(r.Context())
	if err != nil {
		p.broken(w, r, err)

		return
	}

	view := providersView{
		New:      providers.Provider{Enabled: true},
		Callback: p.providers.Callback("NAME"),
		Error:    message,
	}
	for _, one := range all {
		one.Secret = ""
		view.List = append(view.List, providerView{one, p.providers.Callback(one.Name)})
	}

	render(w, status, "providers", view)
}

func posted(w http.ResponseWriter, r *http.Request) providers.Provider {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	text := func(name string) string { return strings.TrimSpace(r.PostFormValue(name)) }

	out := providers.Provider{
		Name:         text("name"),
		Label:        text("label"),
		Kind:         providers.OIDC,
		Issuer:       text("issuer"),
		ClientID:     text("client_id"),
		Secret:       text("secret"),
		SecretInBody: text("secret_in_body") != "",
		Enabled:      text("enabled") != "",
		Signup:       text("signup") != "",
		Domains: strings.FieldsFunc(text("domains"), func(c rune) bool {
			return c == ',' || c == ' '
		}),
	}

	switch kind := text("kind"); kind {
	case "google":
		out.Issuer = "https://accounts.google.com"
		if out.Label == "" {
			out.Label = "Google"
		}
	case string(providers.GitHub):
		out.Kind = providers.GitHub
		if out.Label == "" {
			out.Label = "GitHub"
		}
	}

	return out
}

func (p *pages) addProvider(w http.ResponseWriter, r *http.Request) {
	p.changed(w, r, p.providers.Add(r.Context(), posted(w, r)))
}

func (p *pages) setProvider(w http.ResponseWriter, r *http.Request) {
	in := posted(w, r)
	in.Name = r.PathValue("name")
	p.changed(w, r, p.providers.Set(r.Context(), in))
}

func (p *pages) deleteProvider(w http.ResponseWriter, r *http.Request) {
	p.changed(w, r, p.providers.Delete(r.Context(), r.PathValue("name")))
}

func (p *pages) changed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, providers.ErrInvalid):
		p.showProviders(w, r, http.StatusBadRequest, "Not saved: "+strings.TrimPrefix(err.Error(), providers.ErrInvalid.Error()+": ")+".")
	case errors.Is(err, providers.ErrTaken):
		p.showProviders(w, r, http.StatusConflict, "Not saved: there is a provider with this name.")
	case errors.Is(err, providers.ErrNotFound):
		p.showProviders(w, r, http.StatusNotFound, "Not saved: the provider was deleted.")
	case err != nil:
		p.broken(w, r, err)
	default:
		http.Redirect(w, r, providersPath, http.StatusSeeOther)
	}
}
