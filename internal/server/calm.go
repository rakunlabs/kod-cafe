package server

import (
	"bytes"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/rakunlabs/ada/middleware/auth/password"
)

const (
	// maxLogins is for one internet address in an hour, right or wrong.
	maxLogins = 100
	// maxEntering is how many sign-ins can wait at the same time. More would
	// take longer than anybody waits.
	maxEntering = 50
	// loginPatience is how long a sign-in may take to arrive.
	loginPatience = 10 * time.Second
)

// calm checks passwords with at most half of the processors. Each takes a
// tenth of a second on purpose, so a flood of them would stop all else.
type calm struct {
	*password.PBKDF2
	slots chan struct{}
}

func newCalm() *calm {
	return &calm{password.New(), make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))}
}

func (c *calm) Hash(text string) (string, error) {
	c.slots <- struct{}{}
	defer func() { <-c.slots }()

	return c.PBKDF2.Hash(text)
}

func (c *calm) Verify(encoded, text string) error {
	c.slots <- struct{}{}
	defer func() { <-c.slots }()

	return c.PBKDF2.Verify(encoded, text)
}

// limitLogin turns away who tries too many passwords, and everybody while too
// many wait. Providers and those who are signed in don't notice.
func (p *web) limitLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login := strings.HasPrefix(r.URL.Path, "/login/pass/local")
		if r.Method != http.MethodPost || (!login && !strings.HasPrefix(r.URL.Path, "/login/register/")) {
			next.ServeHTTP(w, r)

			return
		}
		if login && !p.limit.Allow("login "+p.limit.From(r), maxLogins) {
			refuse(w, errTooMany.status, errTooMany.name, errTooMany.message)

			return
		}

		// Who sends it slowly must not take a place.
		control := http.NewResponseController(w)
		_ = control.SetReadDeadline(time.Now().Add(loginPatience))
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		if err != nil {
			refuse(w, http.StatusBadRequest, "invalid", "The request is not right.")

			return
		}
		_ = control.SetReadDeadline(time.Time{})
		r.Body = io.NopCloser(bytes.NewReader(body))

		defer p.entering.Add(-1)
		if p.entering.Add(1) > maxEntering {
			w.Header().Set("Retry-After", "10")
			refuse(w, http.StatusServiceUnavailable, "busy", "Too many people are signing in right now. Try again in a moment.")

			return
		}

		next.ServeHTTP(w, r)
	})
}
