package providers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/rakunlabs/ada/middleware/auth/strategy/oauth2"
)

const maxAnswer = 1 << 20

func github(p Provider, secret string) oauth2.Config {
	base := strings.TrimRight(p.Issuer, "/")
	// GitHub Enterprise has the API below its own address.
	api := base + "/api/v3"
	if base == githubURL {
		api = "https://api.github.com"
	}

	return oauth2.Config{
		ClientID:        p.ClientID,
		ClientSecret:    secret,
		Scopes:          []string{"user:email"},
		AuthURL:         base + "/login/oauth/authorize",
		TokenURL:        base + "/login/oauth/access_token",
		UserInfoURL:     api + "/user",
		AuthHeaderStyle: oauth2.AuthHeaderStylePost,
		DisableNonce:    true,
	}
}

// githubPeople makes what GitHub says about somebody look like OpenID
// Connect.
type githubPeople struct {
	user string
}

func (g githubPeople) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err != nil || r.URL.String() != g.user || resp.StatusCode != http.StatusOK {
		return resp, err
	}

	var user struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := decode(resp, &user); err != nil {
		return nil, err
	}
	if user.ID == 0 {
		return nil, errors.New("github: no user")
	}

	claims := map[string]any{"sub": strconv.FormatInt(user.ID, 10), "preferred_username": user.Login}

	// The address in the profile can be missing.
	ask := r.Clone(r.Context())
	ask.URL = r.URL.JoinPath("emails")
	emails, err := http.DefaultTransport.RoundTrip(ask)
	if err != nil {
		return nil, err
	}
	if emails.StatusCode == http.StatusOK {
		var list []struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}
		if err := decode(emails, &list); err != nil {
			return nil, err
		}
		for _, one := range list {
			if one.Primary && one.Verified {
				claims["email"], claims["email_verified"] = one.Email, true
			}
		}
	} else {
		_ = emails.Body.Close()
	}

	body, err := json.Marshal(claims)
	if err != nil {
		return nil, fmt.Errorf("github: %w", err)
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))

	return resp, nil
}

func decode(resp *http.Response, into any) error {
	defer func() { _ = resp.Body.Close() }()

	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(into); err != nil {
		return fmt.Errorf("github: read answer; %w", err)
	}

	return nil
}
