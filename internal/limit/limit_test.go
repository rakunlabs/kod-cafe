package limit

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	l, err := New(time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	l.now = func() time.Time { return now }

	if !l.Allow("a", 2) || !l.Allow("a", 2) || l.Allow("a", 2) || !l.Allow("b", 2) {
		t.Fatal("counts wrong")
	}
	now = now.Add(time.Hour)
	if !l.Allow("a", 2) {
		t.Fatal("never starts again")
	}

	for _, c := range [][3]string{
		{"127.0.0.1:1", "203.0.113.7", "203.0.113.7"},
		// Only a web server in front may say that.
		{"203.0.113.8:1", "203.0.113.7", "203.0.113.8"},
		{"127.0.0.1:1", "2001:db8:1:2:3::4", "2001:db8:1:2::/64"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c[0]
		r.Header.Set("X-Forwarded-For", c[1])
		if got := l.From(r); got != c[2] {
			t.Fatalf("%v: %s", c, got)
		}
	}
}
