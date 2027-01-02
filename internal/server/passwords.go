package server

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/mail"
)

const (
	passwordsSetting = "passwords"
	signupSetting    = "signup"

	// passwordPage has the form also while the sign-in page doesn't.
	passwordPage = "/login/password"
)

// Where people can sign in with a username and a password.
const (
	passwordsShown  = "shown"
	passwordsHidden = "hidden"
	passwordsOff    = "off"
)

var errNoPasswords = &problem{http.StatusNotFound, "no_passwords", "Signing in with a password is turned off here."}

func (p *web) loadPasswords(ctx context.Context) error {
	mode, err := p.users.Setting(ctx, passwordsSetting)
	if errors.Is(err, mail.ErrNotFound) {
		mode = passwordsShown
	} else if err != nil {
		return err
	}
	p.passwords.Store(mode)

	// What is in the file only counts until somebody chooses on the page.
	signup, err := p.users.Setting(ctx, signupSetting)
	if err == nil {
		p.signup.Store(signup == "true")
	} else if !errors.Is(err, mail.ErrNotFound) {
		return err
	}

	return p.kit.AllowLocal(p.passwordsOn())
}

func (p *web) passwordMode() string {
	if p.passwordsForced {
		return passwordsShown
	}

	return p.passwords.Load().(string)
}

func (p *web) passwordsOn() bool { return p.passwordMode() != passwordsOff }

// canSignIn says whether somebody has a way in, without this provider.
func (p *web) canSignIn(ctx context.Context, user *users.User, without string) bool {
	if user.HasPassword() && p.passwordsOn() {
		return true
	}

	usable, err := p.providers.Usable(ctx, user.ID, without)
	if err != nil {
		slog.ErrorContext(ctx, "find ways to sign in", "user", user.ID, "error", err)
	}

	return usable
}

// keepsAdmin refuses to go on if no administrator could sign in without this
// provider.
func (p *web) keepsAdmin(ctx context.Context, without string) error {
	all, _, err := p.users.FindUsers(ctx, users.Filter{Role: users.RoleAdmin})
	if err != nil {
		return err
	}

	for _, user := range all {
		if !user.Disabled && p.canSignIn(ctx, user, without) {
			return nil
		}
	}

	return &problem{
		http.StatusConflict, "last_way", "No administrator could sign in without it. Turn on passwords first, or connect another provider.",
	}
}

func (p *web) passwordsGet(http.ResponseWriter, *http.Request) (any, error) {
	return map[string]any{
		"mode": p.passwords.Load(), "forced": p.passwordsForced, "address": p.external + passwordPage,
		"signup": p.signup.Load(), "mail": p.mail.Enabled(),
	}, nil
}

func (p *web) passwordsSet(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Mode string `json:"mode"`
		// Signup stays as it is without this.
		Signup *bool `json:"signup"`
	}
	if err := input(r, &in); err != nil {
		return nil, err
	}

	switch in.Mode {
	case passwordsShown:
	case passwordsHidden:
		offered, err := p.providers.Offered(r.Context())
		if err != nil {
			return nil, err
		}
		if len(offered) == 0 {
			return nil, &problem{
				http.StatusConflict, "no_provider", "Add a provider first. Otherwise the sign-in page would be empty.",
			}
		}
	case passwordsOff:
		usable, err := p.providers.Usable(r.Context(), me(r), "")
		if err != nil {
			return nil, err
		}
		if !usable {
			return nil, &problem{
				http.StatusConflict, "last_way", "Connect a provider to your own account first. Otherwise you couldn't sign in any more.",
			}
		}
	default:
		return nil, bad("invalid", "There is no such setting.")
	}

	if err := p.users.SetSetting(r.Context(), passwordsSetting, in.Mode); err != nil {
		return nil, err
	}
	p.passwords.Store(in.Mode)

	if in.Signup != nil {
		if err := p.users.SetSetting(r.Context(), signupSetting, strconv.FormatBool(*in.Signup)); err != nil {
			return nil, err
		}
		p.signup.Store(*in.Signup)
	}
	slog.InfoContext(r.Context(), "changed sign-in with passwords",
		"mode", in.Mode, "signup", p.signup.Load(), "by", me(r))

	return nil, p.kit.AllowLocal(p.passwordsOn())
}
