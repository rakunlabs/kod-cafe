package server

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/rooms"
)

// download is all that this server knows about the own account, without what
// only proves who somebody is.
func (p *web) download(w http.ResponseWriter, r *http.Request) (any, error) {
	ctx, id := r.Context(), me(r)

	user, err := p.users.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	connections, err := p.providers.Connections(ctx, id)
	if err != nil {
		return nil, err
	}
	friends, err := p.friends.List(ctx, id)
	if err != nil {
		return nil, err
	}
	devices, err := p.invites.Devices(ctx, id)
	if err != nil {
		return nil, err
	}
	invitations, err := p.invites.For(ctx, id, "")
	if err != nil {
		return nil, err
	}
	quiet, err := p.users.Quiet(ctx, id)
	if err != nil {
		return nil, err
	}
	second, err := p.second.Needed(ctx, id)
	if err != nil {
		return nil, err
	}

	mine, err := p.rooms.Mine(ctx, id)
	if err != nil {
		return nil, err
	}
	type room struct {
		ID      string    `json:"id"`
		Name    string    `json:"name"`
		Created time.Time `json:"created"`
		*rooms.Info
	}
	own := []room{}
	for _, one := range mine {
		info, err := p.rooms.Get(ctx, id, one.ID)
		if err != nil {
			return nil, err
		}
		own = append(own, room{one.ID, one.Name, time.UnixMilli(one.Created).UTC(), info})
	}

	connected := []map[string]string{}
	for _, one := range connections {
		if one.Connected {
			connected = append(connected, map[string]string{"provider": one.Name, "account": one.Account})
		}
	}

	w.Header().Set("Content-Disposition", `attachment; filename="kod-account.json"`)

	return map[string]any{
		"account": map[string]any{
			"id": user.ID, "username": user.Username, "name": user.Name, "email": user.Email, "roles": user.Roles,
			"created": user.CreatedAt, "has_password": user.HasPassword(), "two_step_sign_in": second,
			"mails_about_invitations": !quiet,
		},
		"sign_in_with": connected, "friends": friends, "computers": devices, "invitations": invitations, "rooms": own,
	}, nil
}

// leave deletes the own account for good.
func (p *web) leave(w http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := input(r, &in); err != nil {
		return nil, err
	}

	user, err := p.users.GetUser(r.Context(), me(r))
	if err != nil {
		return nil, err
	}
	if in.Username != user.Username {
		return nil, bad("username", "This is not your username.")
	}
	if err := p.sure(r, user, in.Password); err != nil {
		return nil, err
	}
	needed, err := p.second.Needed(r.Context(), user.ID)
	if err != nil {
		return nil, err
	}
	if needed {
		if err := p.checkCode(r, user, in.Code); err != nil {
			return nil, codeProblem(err)
		}
	}

	err = p.kit.Users.Delete(r.Context(), user.ID)
	if errors.Is(err, users.ErrLastAdmin) {
		return nil, &problem{
			http.StatusConflict, "last_admin", "You are the last administrator. Make somebody else one first.",
		}
	}
	if err != nil {
		return nil, err
	}
	slog.InfoContext(r.Context(), "somebody has deleted their own account", "user", user.ID)
	p.tell(user, "Your account is deleted", "Your account and all that belonged to it are gone.")

	if err := p.kit.Auth.Issuer().Revoke(r.Context(), p.kit.Auth.Session().CurrentSessionID(r)); err != nil {
		slog.WarnContext(r.Context(), "end session of deleted account", "error", err)
	}

	return nil, nil
}

func (p *web) nameRoom(_ http.ResponseWriter, r *http.Request) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := input(r, &in); err != nil {
		return nil, err
	}

	return nil, p.rooms.Rename(r.Context(), me(r), r.PathValue("room"), in.Name)
}
