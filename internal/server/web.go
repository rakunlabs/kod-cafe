package server

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rakunlabs/ada"
	"github.com/rakunlabs/ada/middleware/auth/cookie"
	"github.com/rakunlabs/ada/middleware/auth/identity"
	"github.com/rakunlabs/ada/middleware/auth/session"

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
)

const (
	// webPath has what the pages in _ui need. Nothing else may use it, so it
	// changes together with them.
	webPath = "/api/web"

	// Pages that the server leads to.
	homePage    = "/rooms"
	accountPage = "/account"
	loginPage   = "/login"
	welcomePage = "/welcome"

	permProviders = "providers:write"

	// Cookies that hold while somebody is somewhere else, such as at a
	// provider.
	cookieNext    = "kod_next"
	cookieConnect = "kod_connect"
	cookieNew     = "kod_new"
	cookieTTL     = 15 * time.Minute
)

// web is the API for the pages.
type web struct {
	kit       *authkit.Kit
	box       *seal.Box
	providers *providers.Service
	relays    *relays.Relays
	rooms     *rooms.Service
	friends   *friends.Service
	invites   *invites.Service
	kod       *releases.Latest
	mail      *mail.Service
	limit     *limit.Limiter
	users     *store.Store
	// external is the address of this server, and name what mails call it.
	external, name string
	// signup lets everybody make an account with a password.
	signup atomic.Bool
	// addresses are the relays from the file, and entering counts the
	// sign-ins that wait.
	addresses []string
	relaysMu  sync.Mutex
	entering  atomic.Int32

	second          *second.Service
	passwords       atomic.Value
	passwordsForced bool
}

var _ providers.Flow = (*web)(nil)

// doing answers with what it returns as JSON. nil means that there is nothing
// to say.
type doing func(w http.ResponseWriter, r *http.Request) (any, error)

// problem is an error that the page shows.
type problem struct {
	status        int
	name, message string
}

func (p *problem) Error() string { return p.message }

func bad(name, message string) error { return &problem{http.StatusBadRequest, name, message} }

var errTooMany = &problem{http.StatusTooManyRequests, "too_many", "Too many tries. Try again in an hour."}

func refuse(w http.ResponseWriter, status int, name, message string) {
	send(w, status, map[string]string{"error": name, "message": message})
}

func reply(do doing) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)

		out, err := do(w, r)

		var known *problem
		switch {
		case errors.As(err, &known):
			refuse(w, known.status, known.name, known.message)
		case err != nil:
			fail(w, r, err)
		case out == nil:
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNoContent)
		default:
			send(w, http.StatusOK, out)
		}
	}
}

func (p *web) mount(mux *ada.Server) {
	// Cookies are only for the own pages.
	own := []func(http.Handler) http.Handler{http.NewCrossOriginProtection().Handler}
	user := append(append(slices.Clone(own), p.kit.API()...), users.SessionOnly())
	for _, route := range []struct {
		method, path string
		guard        []func(http.Handler) http.Handler
		do           doing
	}{
		{http.MethodGet, "/info", own, p.info},
		{http.MethodGet, "/kod", own, p.latestKod},
		{http.MethodGet, "/welcome", own, p.welcome},
		{http.MethodPost, "/welcome", own, p.signUp},

		{http.MethodPost, "/signup", own, p.signupAsk},
		{http.MethodPost, "/signup/link", own, p.signupLink},
		{http.MethodPost, "/signup/confirm", own, p.signupDone},
		{http.MethodPost, "/forgot", own, p.forgotAsk},
		{http.MethodPost, "/reset/link", own, p.resetLink},
		{http.MethodPost, "/reset", own, p.resetDone},

		{http.MethodPost, "/code", own, p.codeDone},

		{http.MethodGet, "/second", user, p.secondGet},
		{http.MethodPost, "/second/setup", user, p.secondSetup},
		{http.MethodPost, "/second", user, p.secondOn},
		{http.MethodPost, "/second/codes", user, p.secondCodes},
		{http.MethodPost, "/second/off", user, p.secondOff},

		{http.MethodGet, "/connections", user, p.connections},
		{http.MethodPost, "/connections/{name}", user, p.connect},
		{http.MethodDelete, "/connections/{name}", user, p.disconnect},
		{http.MethodPost, "/email", user, p.emailAsk},
		{http.MethodPost, "/email/link", user, p.emailLink},
		{http.MethodPost, "/email/confirm", user, p.emailDone},
		{http.MethodGet, "/invitation-mail", user, p.invitedGet},
		{http.MethodPut, "/invitation-mail", user, p.invitedSet},
		{http.MethodGet, "/download", user, p.download},
		{http.MethodPost, "/leave", user, p.leave},
		{http.MethodPut, "/rooms/{room}/name", user, p.nameRoom},
		{http.MethodPost, "/signout", user, p.signOutEverywhere},
		{http.MethodGet, "/rooms", user, p.myRooms},

		{http.MethodGet, "/admin/providers", p.admin(user, permProviders), p.listProviders},
		{http.MethodPost, "/admin/providers", p.admin(user, permProviders), p.addProvider},
		{http.MethodPut, "/admin/providers/{name}", p.admin(user, permProviders), p.setProvider},
		{http.MethodDelete, "/admin/providers/{name}", p.admin(user, permProviders), p.deleteProvider},
		{http.MethodGet, "/admin/passwords", p.admin(user, permProviders), p.passwordsGet},
		{http.MethodPut, "/admin/passwords", p.admin(user, permProviders), p.passwordsSet},
		{http.MethodGet, "/admin/second", p.admin(user, users.PermUsersRead), p.secondUsers},
		{http.MethodDelete, "/admin/second/{id}", p.admin(user, users.PermUsersWrite), p.secondReset},
		{http.MethodGet, "/admin/rooms", p.admin(user, permRooms), p.openRooms},
		{http.MethodGet, "/admin/relays", p.admin(user, permRooms), p.relaysGet},
		{http.MethodPut, "/admin/relays", p.admin(user, permRooms), p.relaysSet},
		{http.MethodPost, "/admin/rooms/close", p.admin(user, permRooms), p.closeRoom},
		{http.MethodPost, "/admin/rooms/remove", p.admin(user, permRooms), p.removeGuest},
		{http.MethodGet, "/admin/mail", p.admin(user, permMail), p.mailGet},
		{http.MethodPut, "/admin/mail", p.admin(user, permMail), p.mailSave},
		{http.MethodPost, "/admin/mail/test", p.admin(user, permMail), p.mailTest},
	} {
		mux.HandleWithMethod(route.method, webPath+route.path, reply(route.do), route.guard...)
	}

	// Friends and the rooms of one's own are the same as for kod.
	newAPI(p.rooms, p.friends, p.invites).mount(mux, webPath, user)
}

func (p *web) admin(
	user []func(http.Handler) http.Handler, permission string,
) []func(http.Handler) http.Handler {
	return append(slices.Clone(user), p.kit.RequirePermission(permission))
}

func input(r *http.Request, into any) error {
	if err := json.NewDecoder(r.Body).Decode(into); err != nil {
		return bad("invalid", "The request is not right.")
	}

	return nil
}

// info is what the pages have to know before they show anything.
func (p *web) info(_ http.ResponseWriter, r *http.Request) (any, error) {
	offered, err := p.providers.Offered(r.Context())
	if err != nil {
		return nil, err
	}

	signup := ""
	if p.passwordsOn() && p.kit.Users.SignupOpen(r.Context()) {
		signup = "open"
	} else if p.canSignUp() {
		signup = "mail"
	}

	return map[string]any{
		"name":    p.name,
		"version": config.Version,
		// "open" makes an account at once, and "mail" needs a link first.
		"signup":    signup,
		"password":  p.passwordMode(),
		"first":     p.kit.Users.NoUsers(r.Context()),
		"mail":      p.mail.Enabled(),
		"providers": offered,
		// Whether it still holds is another question.
		"session": p.kit.Auth.Session().CurrentSessionID(r) != "",
	}, nil
}

func (p *web) latestKod(_ http.ResponseWriter, r *http.Request) (any, error) {
	return map[string]any{"release": p.kod.Get(r.Context())}, nil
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
func (p *web) keep(w http.ResponseWriter, r *http.Request, name string, what any) {
	text, err := json.Marshal(lasting{time.Now().Add(cookieTTL).Unix(), what})
	if err != nil {
		slog.ErrorContext(r.Context(), "encode cookie", "name", name, "error", err)

		return
	}

	cookieOptions().Set(w, r, name, p.box.Seal(name, text))
}

// kept reads it again. False if there is none, or it is too old.
func (p *web) kept(r *http.Request, name string, into any) bool {
	found, err := r.Cookie(name)
	if err != nil {
		return false
	}

	return p.read(name, found.Value, into)
}

// read opens what was sealed for this purpose and still holds.
func (p *web) read(purpose, sealed string, into any) bool {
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
func (p *web) Leave(w http.ResponseWriter, r *http.Request) {
	// Somebody who starts on the login page doesn't want what was begun on
	// the page of the account.
	if r.URL.Query().Get("connect") == "" {
		forget(w, r, cookieConnect)
	}
	p.keepNext(w, r, r.URL.Query().Get("next"))
}

func (p *web) keepNext(w http.ResponseWriter, r *http.Request, next string) {
	p.keep(w, r, cookieNext, session.SafeRedirectPath(next))
}

// Fail leads to a page that says why.
func (p *web) Fail(w http.ResponseWriter, r *http.Request, provider string, why providers.Problem) {
	page, query := loginPage, url.Values{"problem": {string(why)}, "provider": {provider}}

	var wish connecting
	if p.kept(r, cookieConnect, &wish) && wish.Provider == provider && why != providers.ProblemSignedOut {
		page = accountPage
	}
	forget(w, r, cookieConnect)

	next := ""
	if page == loginPage && p.kept(r, cookieNext, &next) && next != "" {
		query.Set("redirect_path", next)
	}

	http.Redirect(w, r, page+"?"+query.Encode(), http.StatusSeeOther)
}

func (p *web) broken(w http.ResponseWriter, r *http.Request, provider string, err error) {
	slog.ErrorContext(r.Context(), "sign in with provider", "provider", provider, "error", err)
	p.Fail(w, r, provider, providers.ProblemFailed)
}

// Back lets somebody in who was at a provider.
func (p *web) Back(
	w http.ResponseWriter, r *http.Request, id providers.Identity, claims providers.Claims, signup bool,
) {
	owner, err := p.providers.Owner(r.Context(), id)
	if err != nil && !errors.Is(err, providers.ErrNotFound) {
		p.broken(w, r, id.Provider, err)

		return
	}

	var wish connecting
	if p.kept(r, cookieConnect, &wish) && wish.Provider == id.Provider {
		p.connected(w, r, wish.User, owner, id)

		return
	}

	switch {
	case owner != nil && owner.Disabled:
		p.Fail(w, r, id.Provider, providers.ProblemDisabled)
	case owner != nil:
		next, err := p.enter(w, r, owner, id.Provider)
		if err != nil {
			p.broken(w, r, id.Provider, err)

			return
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	case !signup:
		p.Fail(w, r, id.Provider, providers.ProblemNoAccount)
	default:
		p.keep(w, r, cookieNew, newcomer{id, claims})
		http.Redirect(w, r, welcomePage, http.StatusSeeOther)
	}
}

func (p *web) connected(
	w http.ResponseWriter, r *http.Request, user string, owner *users.User, id providers.Identity,
) {
	// Somebody else can have signed in since then.
	pair, err := p.kit.Auth.Issuer().Resolve(r.Context(), p.kit.Auth.Session().CurrentSessionID(r))
	if err != nil || pair == nil || pair.Identity == nil || pair.Identity.Subject != user {
		p.Fail(w, r, id.Provider, providers.ProblemSignedOut)

		return
	}
	if _, err := p.kit.Users.Current(r.Context(), pair.Identity); err != nil {
		p.Fail(w, r, id.Provider, providers.ProblemSignedOut)

		return
	}

	if owner == nil {
		err = p.providers.Connect(r.Context(), user, id)
	} else if owner.ID != user {
		err = providers.ErrTaken
	}

	switch {
	case errors.Is(err, providers.ErrTaken):
		p.Fail(w, r, id.Provider, providers.ProblemTaken)
	case err != nil:
		p.broken(w, r, id.Provider, err)
	default:
		forget(w, r, cookieConnect)
		http.Redirect(w, r, accountPage, http.StatusSeeOther)
	}
}

// begin starts a session.
func (p *web) begin(w http.ResponseWriter, r *http.Request, user *users.User, provider string) error {
	who := p.kit.Users.Identity(user)
	who.Provider = provider

	pair, err := p.kit.Auth.Issuer().Issue(r.Context(), who)
	if err != nil {
		return err
	}
	p.kit.Auth.Session().IssueCookie(w, r, pair.SessionID)

	return nil
}

// enter starts a session, and returns where to go on. Who needs a code goes to
// the page for it first.
func (p *web) enter(w http.ResponseWriter, r *http.Request, user *users.User, provider string) (string, error) {
	needed, err := p.second.Needed(r.Context(), user.ID)
	if err != nil {
		return "", err
	}
	if needed {
		p.keep(w, r, cookieCode, waiting{user.ID, provider, stateOf(user)})

		return codePage, nil
	}

	return p.through(w, r, user, provider)
}

func (p *web) through(w http.ResponseWriter, r *http.Request, user *users.User, provider string) (string, error) {
	if err := p.begin(w, r, user, provider); err != nil {
		return "", err
	}

	next := ""
	p.kept(r, cookieNext, &next)
	forget(w, r, cookieNext)
	if next == "" {
		next = homePage
	}

	return next, nil
}

// again is after somebody has changed the own password, which has ended all
// sessions.
func (p *web) again(w http.ResponseWriter, r *http.Request, id string) {
	user, err := p.users.GetUser(r.Context(), id)
	if err == nil {
		err = p.begin(w, r, user, "local")
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "start session after new password", "error", err)
	}

	w.WriteHeader(http.StatusNoContent)
}

func (p *web) signOutEverywhere(w http.ResponseWriter, r *http.Request) (any, error) {
	user, err := p.kit.Users.SignOut(r.Context(), me(r))
	if err != nil {
		return nil, err
	}

	return nil, p.begin(w, r, user, identity.FromContext(r.Context()).Provider)
}

var errLate = &problem{http.StatusGone, "late", "This took too long. Sign in again."}

func (p *web) welcome(_ http.ResponseWriter, r *http.Request) (any, error) {
	var who newcomer
	if !p.kept(r, cookieNew, &who) {
		return nil, errLate
	}

	return map[string]string{
		"provider": who.Identity.Provider, "account": who.Identity.Label, "username": suggest(who.Claims),
	}, nil
}

func (p *web) signUp(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Username string `json:"username"`
	}
	if err := input(r, &in); err != nil {
		return nil, err
	}

	var who newcomer
	if !p.kept(r, cookieNew, &who) {
		return nil, errLate
	}
	if !p.mayMakeAccount(r) {
		return nil, errTooMany
	}

	user, err := p.providers.SignUp(r.Context(), strings.TrimSpace(in.Username), who.Claims.Email, who.Identity)
	switch {
	case errors.Is(err, users.ErrEmailTaken):
		return nil, &problem{http.StatusConflict, "email_taken", "You have an account with the address " +
			who.Claims.Email + " already. Sign in to it, and connect the two on the page of your account."}
	case errors.Is(err, providers.ErrTaken):
		return nil, &problem{http.StatusConflict, "taken", "You have an account already. Sign in again."}
	case errors.Is(err, providers.ErrNotFound):
		return nil, &problem{http.StatusForbidden, "closed", "New accounts are not possible any more."}
	case err != nil:
		return nil, account(err)
	}
	forget(w, r, cookieNew)

	return p.entered(w, r, user, who.Identity.Provider)
}

func (p *web) entered(w http.ResponseWriter, r *http.Request, user *users.User, provider string) (any, error) {
	next, err := p.enter(w, r, user, provider)
	if err != nil {
		return nil, err
	}

	return map[string]string{"next": next}, nil
}

// account says what is wrong with a username or a password.
func account(err error) error {
	switch {
	case errors.Is(err, users.ErrExists):
		return &problem{http.StatusConflict, "exists", "Somebody else has this name."}
	case errors.Is(err, users.ErrInvalid):
		text := strings.TrimPrefix(err.Error(), users.ErrInvalid.Error()+": ")

		return bad("invalid", strings.ToUpper(text[:1])+text[1:]+".")
	default:
		return err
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

func (p *web) connections(_ http.ResponseWriter, r *http.Request) (any, error) {
	return p.providers.Connections(r.Context(), me(r))
}

func (p *web) connect(w http.ResponseWriter, r *http.Request) (any, error) {
	name := r.PathValue("name")
	p.keep(w, r, cookieConnect, connecting{User: me(r), Provider: name})

	return map[string]string{"next": "/login/pass/" + url.PathEscape(name) + "?connect=1"}, nil
}

func (p *web) disconnect(_ http.ResponseWriter, r *http.Request) (any, error) {
	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		return nil, err
	}

	err = p.providers.Disconnect(r.Context(), user.ID, r.PathValue("name"), user.HasPassword() && p.passwordsOn())
	if errors.Is(err, providers.ErrOnlyWay) {
		return nil, &problem{http.StatusConflict, "only_way", "This is your only way to sign in. Connect another one first."}
	}

	return nil, err
}

// myRoom is a room of one's own, with what the relays say about it.
type myRoom struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Access  rooms.Access `json:"access"`
	Created int64        `json:"created"`
	// Open is nil if it isn't.
	Open *relays.Room `json:"open"`
}

func (p *web) myRooms(_ http.ResponseWriter, r *http.Request) (any, error) {
	mine, err := p.rooms.Mine(r.Context(), me(r))
	if err != nil {
		return nil, err
	}

	// known is false if a relay doesn't say what is open.
	known, open := p.relays.Any(), map[string]*relays.Room{}
	for _, state := range p.relays.Recent(r.Context()) {
		known = known && state.Err == nil
		for i := range state.Rooms {
			open[state.Rooms[i].ID] = &state.Rooms[i]
		}
	}

	out := make([]myRoom, 0, len(mine))
	for _, room := range mine {
		one := myRoom{ID: room.ID, Name: room.Name, Access: room.Access, Created: room.Created}
		if live := open[room.ID]; live != nil && live.Owner != nil && live.Owner.ID == room.OwnerID {
			one.Open = live
		}
		out = append(out, one)
	}

	return map[string]any{"known": known, "rooms": out}, nil
}

// shownProvider is without the secret.
type shownProvider struct {
	Name         string         `json:"name"`
	Label        string         `json:"label"`
	Kind         providers.Kind `json:"kind"`
	Issuer       string         `json:"issuer"`
	ClientID     string         `json:"client_id"`
	SecretInBody bool           `json:"secret_in_body"`
	Enabled      bool           `json:"enabled"`
	Signup       bool           `json:"signup"`
	Domains      []string       `json:"domains"`
	Callback     string         `json:"callback"`
}

func (p *web) listProviders(_ http.ResponseWriter, r *http.Request) (any, error) {
	all, err := p.providers.All(r.Context())
	if err != nil {
		return nil, err
	}

	list := []shownProvider{}
	for _, one := range all {
		list = append(list, shownProvider{
			one.Name, one.Label, one.Kind, one.Issuer, one.ClientID, one.SecretInBody, one.Enabled, one.Signup,
			append([]string{}, one.Domains...), p.providers.Callback(one.Name),
		})
	}

	return map[string]any{"providers": list, "callback": p.providers.Callback("NAME")}, nil
}

func readProvider(r *http.Request) (providers.Provider, error) {
	var in struct {
		shownProvider
		Secret string `json:"secret"`
	}
	if err := input(r, &in); err != nil {
		return providers.Provider{}, err
	}

	return providers.Provider{
		Name: strings.TrimSpace(in.Name), Label: strings.TrimSpace(in.Label), Kind: in.Kind,
		Issuer: strings.TrimSpace(in.Issuer), ClientID: strings.TrimSpace(in.ClientID), Secret: strings.TrimSpace(in.Secret),
		SecretInBody: in.SecretInBody, Enabled: in.Enabled, Signup: in.Signup, Domains: in.Domains,
	}, nil
}

func (p *web) addProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, err := readProvider(r)
	if err != nil {
		return nil, err
	}

	return nil, saved(p.providers.Add(r.Context(), in))
}

func (p *web) setProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, err := readProvider(r)
	if err != nil {
		return nil, err
	}
	in.Name = r.PathValue("name")
	if !in.Enabled {
		if err := p.keepsAdmin(r.Context(), in.Name); err != nil {
			return nil, err
		}
	}

	return nil, saved(p.providers.Set(r.Context(), in))
}

func (p *web) deleteProvider(_ http.ResponseWriter, r *http.Request) (any, error) {
	if err := p.keepsAdmin(r.Context(), r.PathValue("name")); err != nil {
		return nil, err
	}

	return nil, saved(p.providers.Delete(r.Context(), r.PathValue("name")))
}

func saved(err error) error {
	switch {
	case errors.Is(err, providers.ErrInvalid):
		return bad("invalid", "Not saved: "+strings.TrimPrefix(err.Error(), providers.ErrInvalid.Error()+": ")+".")
	case errors.Is(err, providers.ErrTaken):
		return &problem{http.StatusConflict, "taken", "Not saved: there is a provider with this name."}
	case errors.Is(err, providers.ErrNotFound):
		return &problem{http.StatusNotFound, "no_provider", "The provider was deleted."}
	default:
		return err
	}
}
