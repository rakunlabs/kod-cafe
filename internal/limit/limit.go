// Package limit counts what somebody does, so that nobody does too much of
// it.
package limit

import (
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/rakunlabs/ada/middleware/auth/proxy"
)

// maxKeys is when old counts are thrown away.
const maxKeys = 10_000

// Proxies are the addresses where a web server in front of this one can be.
// Only that one may say where somebody comes from.
func Proxies() []string {
	return []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}
}

type count struct {
	number int
	ends   time.Time
}

// Limiter counts by a key, in this process.
type Limiter struct {
	during time.Duration
	policy proxy.Policy
	now    func() time.Time

	mu     sync.Mutex
	counts map[string]count
	swept  time.Time
}

// New returns one that starts again after this time.
func New(during time.Duration) (*Limiter, error) {
	policy, err := proxy.New(Proxies()...)
	if err != nil {
		return nil, err
	}

	return &Limiter{during: during, policy: policy, now: time.Now, counts: map[string]count{}}, nil
}

// Allow counts once more, and says whether that is at most this often.
func (l *Limiter) Allow(key string, most int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	if len(l.counts) >= maxKeys && now.Sub(l.swept) > time.Minute {
		l.swept = now
		for key, c := range l.counts {
			if !now.Before(c.ends) {
				delete(l.counts, key)
			}
		}
	}

	c := l.counts[key]
	if !now.Before(c.ends) {
		c = count{ends: now.Add(l.during)}
	}
	c.number++
	l.counts[key] = c

	return c.number <= most
}

// From is where a request comes from. A home has many addresses with IPv6,
// so those count as one.
func (l *Limiter) From(r *http.Request) string {
	text, err := l.policy.ClientIP(r)
	if err != nil {
		// Without the port, which is another one each time.
		if text, _, err = net.SplitHostPort(r.RemoteAddr); err != nil {
			return r.RemoteAddr
		}
	}

	ip, err := netip.ParseAddr(text)
	if err != nil {
		return text
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}

	network, err := ip.WithZone("").Prefix(64)
	if err != nil {
		return text
	}

	return network.String()
}
