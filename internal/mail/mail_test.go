package mail

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/seal"
)

type memory struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memory) Setting(_ context.Context, name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if value, ok := m.values[name]; ok {
		return value, nil
	}

	return "", ErrNotFound
}

func (m *memory) SetSetting(_ context.Context, name, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.values[name] = value

	return nil
}

func service(t *testing.T, store Store, key string) *Service {
	t.Helper()

	box, err := seal.New(key)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(t.Context(), store, box)
	if err != nil {
		t.Fatal(err)
	}
	s.wait = time.Millisecond

	return s
}

// smtpServer takes mails without encryption, after turning refuse of them
// away for now.
func smtpServer(t *testing.T, refuse int) (int, chan string) {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	got := make(chan string, 10)

	serve := func(conn net.Conn, busy bool) {
		defer func() { _ = conn.Close() }()
		lines := bufio.NewReader(conn)
		say := func(text string) { _, _ = io.WriteString(conn, text+"\r\n") }
		var all strings.Builder
		say("220 test")
		for {
			line, err := lines.ReadString('\n')
			if err != nil {
				return
			}
			all.WriteString(line)
			switch verb, _, _ := strings.Cut(strings.ToUpper(strings.TrimSpace(line)), " "); verb {
			case "EHLO":
				say("250-test")
				say("250 AUTH PLAIN")
			case "AUTH":
				say("235 ok")
			case "RCPT":
				if busy {
					say("451 later")
				} else {
					say("250 ok")
				}
			case "DATA":
				say("354 go")
				for line != ".\r\n" {
					if line, err = lines.ReadString('\n'); err != nil {
						return
					}
					all.WriteString(line)
				}
				say("250 ok")
				got <- all.String()
			case "QUIT":
				say("221 bye")

				return
			default:
				say("250 ok")
			}
		}
	}
	go func() {
		for i := 0; ; i++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn, i < refuse)
		}
	}()

	return listener.Addr().(*net.TCPAddr).Port, got
}

func TestSMTP(t *testing.T) {
	port, got := smtpServer(t, 1)
	store := &memory{values: map[string]string{}}
	s := service(t, store, "key")
	if s.Enabled() {
		t.Fatal("on without settings")
	}

	settings := Defaults()
	settings.Enabled, settings.From, settings.Host, settings.Port = true, "kod@x.example", "127.0.0.1", port
	settings.Security, settings.Username, settings.Password = None, "me", "a secret"
	if err := s.Save(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(store.values[setting], "secret") {
		t.Fatal("the password can be read")
	}

	// It is refused for now the first time.
	s.Queue(Message{To: "bob@y.example", Subject: "Hellö", Text: "https://a.example/?token=" + strings.Repeat("x", 300) + "\n", HTML: "<p>page</p>"})
	select {
	case mail := <-got:
		login := base64.StdEncoding.EncodeToString([]byte("\x00me\x00a secret"))
		for _, part := range []string{login, "<bob@y.example>", "Auto-Submitted: auto-generated", "multipart/alternative", "text/html", "<p>page</p>", "@x.example>", `"kod.cafe" <kod@x.example>`} {
			if !strings.Contains(mail, part) {
				t.Fatalf("no %q in:\n%s", part, mail)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no mail: %+v", s.Failed())
	}

	// Another start reads the settings, but not with another key.
	if again := service(t, store, "key"); again.Settings() != s.Settings() {
		t.Fatalf("settings: %+v", again.Settings())
	}
	if other := service(t, store, "other"); other.Enabled() || other.Failed() == nil {
		t.Fatal("opened with another key")
	}

	// The password stays, but another server doesn't get it.
	settings.Password = ""
	if err := s.Save(t.Context(), settings); err != nil || s.Settings().Password != "a secret" {
		t.Fatalf("password: %v", err)
	}
	settings.Host = "localhost"
	if err := s.Save(t.Context(), settings); !errors.Is(err, ErrInvalid) {
		t.Fatalf("another server: %v", err)
	}

	// Never without encryption if it has to be there.
	settings.Host, settings.Security, settings.Password = "127.0.0.1", StartTLS, "a secret"
	if err := s.Save(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	if err := s.Send(t.Context(), Message{To: "bob@y.example"}); err == nil || len(got) > 0 {
		t.Fatalf("sent without encryption: %v", err)
	}
}

func TestNightmail(t *testing.T) {
	type request struct {
		key, id string
		body    map[string]any
	}
	got := make(chan request, 10)
	answers := make(chan int, 10)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		one := request{key: r.Header.Get("Authorization"), id: r.Header.Get("Idempotency-Key")}
		_ = json.NewDecoder(r.Body).Decode(&one.body)
		if r.URL.Path == "/v1/emails/send" {
			got <- one
		}
		w.WriteHeader(<-answers)
		_, _ = io.WriteString(w, `{"error":{"code":"SOME_CODE","message":"why","retryable":false}}`)
	}))
	t.Cleanup(ts.Close)

	s := service(t, &memory{values: map[string]string{}}, "key")
	settings := Defaults()
	settings.Enabled, settings.Provider, settings.From = true, Nightmail, "kod@x.example"
	settings.URL, settings.Key = ts.URL+"/", "nm_key"
	if err := s.Save(t.Context(), settings); err != nil {
		t.Fatal(err)
	}

	answers <- http.StatusServiceUnavailable
	answers <- http.StatusAccepted
	s.Queue(Message{To: "bob@y.example", Subject: "Hello", Text: "text", HTML: "<p>page</p>"})
	first, second := <-got, <-got
	if first.id == "" || first.id != second.id || first.key != "Bearer nm_key" {
		t.Fatalf("requests: %+v %+v", first, second)
	}
	for name, value := range map[string]any{
		"from": "kod@x.example", "to": "bob@y.example", "subject": "Hello", "text": "text", "html": "<p>page</p>",
		"autoSubmitted": "auto-generated", "tracking": false,
	} {
		if first.body[name] != value {
			t.Fatalf("%s: %v", name, first.body[name])
		}
	}

	answers <- http.StatusUnprocessableEntity
	err := s.Send(t.Context(), Message{To: "bob@y.example"})
	if err == nil || !strings.Contains(err.Error(), "SOME_CODE") {
		t.Fatalf("refused: %v", err)
	}
}

func TestSettings(t *testing.T) {
	good := Defaults()
	good.From, good.Host = "a@x.example", "smtp.x.example"
	for name, change := range map[string]func(*Settings){
		"from":       func(s *Settings) { s.From = "Ada <a@x.example>" },
		"name":       func(s *Settings) { s.FromName = "a\r\nBcc: b@x.example" },
		"host":       func(s *Settings) { s.Host = "" },
		"port":       func(s *Settings) { s.Port = 0 },
		"security":   func(s *Settings) { s.Security = "x" },
		"half":       func(s *Settings) { s.Username = "a" },
		"clear text": func(s *Settings) { s.Security, s.Username, s.Password = None, "a", "b" },
		"provider":   func(s *Settings) { s.Provider = "x" },
		"no key":     func(s *Settings) { s.Provider = Nightmail },
		"http":       func(s *Settings) { s.Provider, s.Key, s.URL = Nightmail, "k", "http://x.example" },
	} {
		bad := good
		change(&bad)
		if good.check() != nil || !errors.Is(bad.check(), ErrInvalid) {
			t.Fatalf("%s: %v", name, bad.check())
		}
	}

	for _, bad := range []string{"", "a", "a@", "<a@x.example>", "a@x.example, b@x.example", "a@x.example\r\nBcc: b", "ä@x.example"} {
		if got, err := Address(bad); err == nil {
			t.Fatalf("%q is %q", bad, got)
		}
	}
	if got, err := Address(" a+b@x.example "); err != nil || got != "a+b@x.example" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestLetter(t *testing.T) {
	m, err := Letter{
		Server: "kod.cafe", Home: "https://kod.cafe", Title: "Hello", Lines: []string{"One & two"},
		Name: "Username", Value: "<b>eve</b>", Button: "Go on", Link: "https://kod.cafe/reset#a-b_c", Notes: []string{"Note"},
	}.Message("a@x.example", "Subject")
	if err != nil {
		t.Fatal(err)
	}

	want := "Hello\n\nOne & two\n\nUsername: <b>eve</b>\n\nGo on:\nhttps://kod.cafe/reset#a-b_c\n\nNote\n\n-- \nkod.cafe\nhttps://kod.cafe\n"
	if m.Text != want {
		t.Fatalf("text: %s", m.Text)
	}
	for _, part := range []string{"One &amp; two", "&lt;b&gt;eve", `href="https://kod.cafe/reset#a-b_c"`, `src="https://kod.cafe/icon.png"`} {
		if !strings.Contains(m.HTML, part) {
			t.Fatalf("no %q in %s", part, m.HTML)
		}
	}
}
