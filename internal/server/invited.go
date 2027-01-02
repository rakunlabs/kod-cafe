package server

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/rakunlabs/kod-cafe/internal/mail"
)

const (
	friendsPage = "/friends"

	// Mails about invitations in an hour: from one friend, and from all. They
	// don't count as those for a new password, which has to get through.
	maxFromFriend = 1
	maxInvited    = 5
)

// invited sends a mail to somebody who has an invitation now.
func (p *web) invited(ctx context.Context, from, to string) {
	if !p.mail.Enabled() {
		return
	}

	if err := p.mailInvited(ctx, from, to); err != nil {
		slog.ErrorContext(ctx, "write mail about invitation", "error", err)
	}
}

func (p *web) mailInvited(ctx context.Context, from, to string) error {
	user, err := p.users.GetUser(ctx, to)
	if err != nil {
		return err
	}
	quiet, err := p.users.Quiet(ctx, to)
	if err != nil {
		return err
	}
	if user.Email == "" || user.Disabled || quiet ||
		!p.limit.Allow("invited "+from+" "+to, maxFromFriend) || !p.limit.Allow("invited "+to, maxInvited) {
		return nil
	}

	friend, err := p.users.GetUser(ctx, from)
	if err != nil {
		return err
	}

	message, err := p.write(user.Email, friend.Username+" invites you to a room", mail.Letter{
		Title: friend.Username + " invites you to a room",
		Lines: []string{"Open kod to join. The invitation is in the room panel, and only kod can read what it is about."},
		Name:  "Your username", Value: user.Username,
		Button: "See your invitations", Link: p.external + friendsPage,
		Notes: []string{"It is there for a week. You can turn these mails off on the page of your account."},
	})
	if err != nil {
		return err
	}
	p.mail.Queue(message)

	return nil
}

type invitedMail struct {
	On bool `json:"on"`
}

func (p *web) invitedGet(_ http.ResponseWriter, r *http.Request) (any, error) {
	quiet, err := p.users.Quiet(r.Context(), me(r))

	return invitedMail{!quiet}, err
}

func (p *web) invitedSet(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in invitedMail
	if err := input(r, &in); err != nil {
		return nil, err
	}

	return nil, p.users.SetQuiet(r.Context(), me(r), !in.On)
}
