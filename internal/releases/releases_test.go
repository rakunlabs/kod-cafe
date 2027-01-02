package releases

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLatest(t *testing.T) {
	status := http.StatusInternalServerError
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"tag_name":"v0.1.0","published_at":"2027-01-02T10:00:00Z","assets":[
			{"name":"SHA256SUMS","browser_download_url":"`+files+`v0.1.0/SHA256SUMS","size":1},
			{"name":"kod-server-linux-x86_64.tar.gz","browser_download_url":"`+files+`v0.1.0/x","size":1},
			{"name":"kod-macos-arm64.tar.gz","browser_download_url":"https://evil.example/x","size":1},
			{"name":"kod-linux-x86_64.tar.gz","browser_download_url":"`+files+`v0.1.0/kod-linux-x86_64.tar.gz","size":5}]}`)
	}))
	t.Cleanup(ts.Close)

	l := New()
	l.address = ts.URL
	if _, err := l.ask(t.Context()); err == nil {
		t.Fatal("no error")
	}
	status = http.StatusNotFound
	if found, err := l.ask(t.Context()); found != nil || err != nil {
		t.Fatalf("no release: %v %v", found, err)
	}

	status = http.StatusOK
	l.Get(t.Context())
	for range 500 {
		if found := l.Get(t.Context()); found != nil {
			if found.Version != "0.1.0" || len(found.Files) != 1 || found.Files[0].System != "linux-x86_64" {
				t.Fatalf("found: %+v", found)
			}

			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("nothing was found")
}
