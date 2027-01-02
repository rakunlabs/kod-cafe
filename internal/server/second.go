package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/rakunlabs/ada/middleware/auth/identity"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/mail"
	"github.com/rakunlabs/kod-cafe/internal/second"
)

const (
	codePage = "/login/code"

	// cookieCode is there between the first step and the code.
	cookieCode = "kod_code"

	// maxSecond is how many accounts one question can be about.
	maxSecond = 100

	// sealSetup is for a secret that is not in use yet.
	sealSetup = "second setup"
)

// waiting is who has done the first step. With a new password, or after
// signing out everywhere, State is another one, and it has to be done again.
type waiting struct {
	User     string `json:"user"`
	Provider string `json:"provider"`
	State    string `json:"state"`
}

// step asks for a code after the right password, if the account needs one.
func (p *web) step(w http.ResponseWriter, r *http.Request, id *identity.Identity) bool {
	needed, err := p.second.Needed(r.Context(), id.Subject)
	if err == nil && !needed {
		return false
	}

	reply(func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err != nil {
			return nil, err
		}

		user, err := p.users.GetUser(r.Context(), id.Subject)
		if err != nil {
			return nil, err
		}
		p.keepNext(w, r, r.URL.Query().Get("next"))

		return p.entered(w, r, user, id.Provider)
	})(w, r)

	return true
}

type coded struct {
	Code string `json:"code"`
	// Setup is what secondSetup has sealed.
	Setup    string `json:"setup"`
	Password string `json:"password"`
}

func (p *web) codeDone(w http.ResponseWriter, r *http.Request) (any, error) {
	var in coded
	if err := input(r, &in); err != nil {
		return nil, err
	}

	var who waiting
	if !p.kept(r, cookieCode, &who) {
		return nil, errLate
	}

	user, err := p.users.GetUser(r.Context(), who.User)
	if err != nil && !errors.Is(err, users.ErrNotFound) {
		return nil, err
	}
	if err != nil || user.Disabled || stateOf(user) != who.State {
		return nil, errLate
	}

	// It can have been turned off in the meantime, which is fine.
	if err := p.checkCode(r, user, in.Code); err != nil && !errors.Is(err, second.ErrNone) {
		return nil, codeProblem(err)
	}

	next, err := p.through(w, r, user, who.Provider)
	if err != nil {
		return nil, err
	}
	forget(w, r, cookieCode)

	return map[string]string{"next": next}, nil
}

func (p *web) checkCode(r *http.Request, user *users.User, code string) error {
	recovery, err := p.second.Check(r.Context(), user.ID, code)
	if err == nil && recovery {
		p.tell(user, "A recovery code was used", "Somebody used a recovery code of your account. It doesn't work again.")
	}

	return err
}

func codeProblem(err error) error {
	switch {
	case errors.Is(err, second.ErrWrong):
		return &problem{http.StatusForbidden, "code", "The code is wrong, or was used already."}
	case errors.Is(err, second.ErrLocked):
		return &problem{http.StatusTooManyRequests, "too_many", "Too many wrong codes. Try again in a while."}
	case errors.Is(err, second.ErrTaken):
		return &problem{http.StatusConflict, "on", "Two-step sign-in is on already."}
	case errors.Is(err, second.ErrNone):
		return &problem{http.StatusConflict, "off", "Two-step sign-in is off already."}
	default:
		return err
	}
}

// tell sends a mail about something that only the owner should have done.
func (p *web) tell(user *users.User, title, text string) {
	if user.Email == "" || !p.mail.Enabled() {
		return
	}

	p.post(user.Email, title+" at "+p.name, mail.Letter{
		Title: title, Lines: []string{text}, Name: "Username", Value: user.Username,
		Notes: []string{"If that wasn't you, change your password and tell the administrator."},
	})
}

func (p *web) secondGet(_ http.ResponseWriter, r *http.Request) (any, error) {
	factor, err := p.second.Get(r.Context(), me(r))
	if errors.Is(err, second.ErrNone) {
		return map[string]any{"on": false, "codes": 0}, nil
	}
	if err != nil {
		return nil, err
	}

	return map[string]any{"on": true, "codes": factor.Codes}, nil
}

// proposed is a secret until the app has shown that it knows it.
type proposed struct {
	User   string `json:"user"`
	Secret string `json:"secret"`
}

func (p *web) secondSetup(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, user, err := p.withCode(r)
	if err != nil {
		return nil, err
	}
	if err := p.sure(r, user, in.Password); err != nil {
		return nil, err
	}

	setup, err := second.Propose(p.name, user.Username)
	if err != nil {
		return nil, err
	}
	sealed, err := p.sealFor(sealSetup, cookieTTL, proposed{user.ID, setup.Secret})
	if err != nil {
		return nil, err
	}

	return map[string]string{"secret": setup.Secret, "url": setup.URL, "setup": sealed}, nil
}

func (p *web) withCode(r *http.Request) (*coded, *users.User, error) {
	var in coded
	if err := input(r, &in); err != nil {
		return nil, nil, err
	}

	user, err := p.users.GetUser(r.Context(), me(r))

	return &in, user, err
}

func (p *web) secondOn(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, user, err := p.withCode(r)
	if err != nil {
		return nil, err
	}

	var wish proposed
	if !p.read(sealSetup, in.Setup, &wish) || wish.User != user.ID {
		return nil, &problem{http.StatusGone, "late", "This took too long. Start again."}
	}

	codes, err := p.second.Enable(r.Context(), user.ID, wish.Secret, in.Code)
	if err != nil {
		return nil, codeProblem(err)
	}
	p.tell(user, "Two-step sign-in is on", "From now on, your account needs a code from your app to sign in.")

	return map[string]any{"codes": codes}, nil
}

func (p *web) secondCodes(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, user, err := p.withCode(r)
	if err != nil {
		return nil, err
	}
	if err := p.checkCode(r, user, in.Code); err != nil {
		return nil, codeProblem(err)
	}

	codes, err := p.second.Renew(r.Context(), user.ID)
	if err != nil {
		return nil, err
	}

	return map[string]any{"codes": codes}, nil
}

func (p *web) secondOff(_ http.ResponseWriter, r *http.Request) (any, error) {
	in, user, err := p.withCode(r)
	if err != nil {
		return nil, err
	}
	if err := p.checkCode(r, user, in.Code); err != nil {
		return nil, codeProblem(err)
	}
	if err := p.second.Disable(r.Context(), user.ID); err != nil {
		return nil, codeProblem(err)
	}
	p.tell(user, "Two-step sign-in is off", "Your account needs no code any more to sign in.")

	return nil, nil
}

func (p *web) secondUsers(_ http.ResponseWriter, r *http.Request) (any, error) {
	ids := r.URL.Query()["id"]
	if len(ids) > maxSecond {
		return nil, bad("invalid", "These are too many.")
	}

	return p.second.Of(r.Context(), ids)
}

// secondReset is for somebody who has lost the app and the recovery codes.
func (p *web) secondReset(_ http.ResponseWriter, r *http.Request) (any, error) {
	user, err := p.users.GetUser(r.Context(), r.PathValue("id"))
	if errors.Is(err, users.ErrNotFound) {
		return nil, &problem{http.StatusNotFound, "no_user", "There is no such user."}
	}
	if err != nil {
		return nil, err
	}
	if user.ID == me(r) {
		return nil, bad("self", "Turn it off on the page of your account, with a code.")
	}
	if !p.kit.Users.MayManage(identity.FromContext(r.Context()), user) {
		return nil, &problem{http.StatusForbidden, "forbidden", "This account has permissions that you don't have."}
	}

	if err := p.second.Disable(r.Context(), user.ID); err != nil {
		return nil, codeProblem(err)
	}
	slog.InfoContext(r.Context(), "turned off second factor", "user", user.ID, "by", me(r))
	p.tell(user, "Two-step sign-in is off", "An administrator has turned it off. Your account needs no code any more to sign in.")

	return nil, nil
}
