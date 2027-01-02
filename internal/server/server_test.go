package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/config"
	"github.com/rakunlabs/kod-cafe/internal/relays"
	"github.com/rakunlabs/kod-cafe/internal/store"
	"github.com/rakunlabs/kod-cafe/internal/ticket"
)

const relay = "https://relay.example"

var (
	room  = base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	other = base64.RawURLEncoding.EncodeToString([]byte("another room 123"))
)

type app struct {
	t   *testing.T
	url string
	srv *Server
}

// start runs the whole server. KOD_CAFE_TEST_POSTGRES has the address of a
// database to use in place of SQLite. Its schema "public" is emptied.
func start(t *testing.T, control ...relays.Config) *app {
	t.Helper()

	cfg := store.Config{SQLite: filepath.Join(t.TempDir(), "test.db")}
	if address := os.Getenv("KOD_CAFE_TEST_POSTGRES"); address != "" {
		cfg.Postgres = address
		empty(t, address)
	}

	st, err := store.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	key, err := ticket.NewKey()
	if err != nil {
		t.Fatal(err)
	}

	signer, err := ticket.New(key)
	if err != nil {
		t.Fatal(err)
	}

	a := &app{t: t}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { a.srv.ServeHTTP(w, r) }))
	t.Cleanup(ts.Close)
	a.url = ts.URL

	a.srv, err = New(t.Context(), &config.Config{
		TicketKey:   key,
		RelayAdmin:  control,
		ExternalURL: ts.URL,
		Relays:      []string{relay + "/"},
		Signup:      true,
		Admin:       users.Bootstrap{Username: "root", Password: "long enough"},
	}, st, signer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.srv.Close() })

	return a
}

func empty(t *testing.T, address string) {
	t.Helper()

	db, err := sql.Open("pgx", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	if _, err := db.ExecContext(t.Context(), `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
}

func (a *app) browser() *http.Client {
	jar, _ := cookiejar.New(nil)

	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

func (a *app) signUp(browser *http.Client, name string) int {
	a.t.Helper()

	body := fmt.Sprintf(`{"username":%q,"password":"long enough","password_confirm":"long enough"}`, name)
	req, _ := http.NewRequestWithContext(a.t.Context(), http.MethodPost, a.url+"/login/register/local", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	_ = resp.Body.Close()

	return resp.StatusCode
}

// web sends JSON as the pages do, and returns the answer.
func (a *app) web(browser *http.Client, method, path string, body any) (int, map[string]any) {
	a.t.Helper()

	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(a.t.Context(), method, a.url+path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", a.url)
	req.Header.Set("Sec-Fetch-Site", "same-origin")

	resp, err := browser.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	text, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if json.Unmarshal(text, &out) != nil {
		out = map[string]any{"text": string(text)}
	}

	return resp.StatusCode, out
}

// does is web with the status that has to come, and a part of the answer.
func (a *app) does(browser *http.Client, method, path string, body any, status int, part string) map[string]any {
	a.t.Helper()

	got, out := a.web(browser, method, "/api/web"+path, body)
	text, _ := json.Marshal(out)
	if got != status || !strings.Contains(string(text), part) {
		a.t.Fatalf("%s %s: %d %s, want %d with %q", method, path, got, text, status, part)
	}

	return out
}

// signIn makes an account and does what kod does in the browser. Returns the
// tokens.
func (a *app) signIn(name string) (string, string) {
	a.t.Helper()

	browser := a.browser()
	if status := a.signUp(browser, name); status != http.StatusOK {
		a.t.Fatalf("sign up %s: %d", name, status)
	}

	verifier := strings.Repeat("k", 50)
	sum := sha256.Sum256([]byte(verifier))
	back := "http://127.0.0.1:45678/callback"
	query := url.Values{
		"client_id": {"kod"}, "redirect_uri": {back}, "response_type": {"code"}, "scope": {"kod"}, "state": {"s"},
		"resource":       {a.url + "/api/kod/v1"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}, "code_challenge_method": {"S256"},
	}

	resp, err := browser.Get(a.url + "/oauth/authorize?" + query.Encode())
	if err != nil {
		a.t.Fatal(err)
	}
	_ = resp.Body.Close()
	if at := resp.Header.Get("Location"); !strings.HasPrefix(at, a.url+"/authorize?") {
		a.t.Fatalf("no consent page: %d %s", resp.StatusCode, at)
	}

	answer := map[string]any{"approve": true}
	for name := range query {
		answer[name] = query.Get(name)
	}
	_, out := a.web(browser, http.MethodPost, "/oauth/authorize", answer)

	to, _ := url.Parse(fmt.Sprint(out["redirect"]))
	if !strings.HasPrefix(to.String(), back) || to.Query().Get("state") != "s" {
		a.t.Fatalf("went to %s", to)
	}

	return a.token(url.Values{
		"grant_type": {"authorization_code"}, "code": {to.Query().Get("code")}, "client_id": {"kod"},
		"redirect_uri": {back}, "code_verifier": {verifier},
	})
}

func (a *app) token(form url.Values) (string, string) {
	a.t.Helper()

	resp, err := http.PostForm(a.url+"/oauth/token", form)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.Access == "" || out.Refresh == "" {
		a.t.Fatalf("no tokens: %d", resp.StatusCode)
	}

	return out.Access, out.Refresh
}

// ask calls the API.
func (a *app) ask(token, method, path string, body any) (int, map[string]any) {
	a.t.Helper()

	raw, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(a.t.Context(), method, a.url+"/api/kod/v1"+path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)

	return resp.StatusCode, out
}

func (a *app) want(status int, token, method, path string, body any) map[string]any {
	a.t.Helper()

	got, out := a.ask(token, method, path, body)
	if got != status {
		a.t.Fatalf("%s %s: %d %v, want %d", method, path, got, out, status)
	}

	return out
}

// claims asks for a ticket. nil if there is none.
func (a *app) claims(token, room, role string) map[string]any {
	a.t.Helper()

	status, out := a.ask(token, http.MethodPost, "/tickets", map[string]string{"room": room, "role": role, "relay": relay})
	if status != http.StatusOK {
		return nil
	}

	raw, _ := out["ticket"].(string)
	body, err := base64.RawURLEncoding.DecodeString(strings.Split(raw, ".")[1])
	if err != nil {
		a.t.Fatal(err)
	}

	var claims map[string]any
	if err := json.Unmarshal(body, &claims); err != nil {
		a.t.Fatal(err)
	}

	return claims
}

func TestRooms(t *testing.T) {
	a := start(t)
	ada, _ := a.signIn("ada")
	bob, _ := a.signIn("Bob")
	eve, _ := a.signIn("eve")

	me := a.want(http.StatusOK, bob, http.MethodGet, "/me", nil)
	if me["username"] != "Bob" || me["id"] == "" {
		t.Fatalf("me: %v", me)
	}

	access := func(access string) map[string]string { return map[string]string{"access": access} }
	a.want(http.StatusNotFound, ada, http.MethodGet, "/rooms/"+room, nil)
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, access("chosen"))
	a.want(http.StatusBadRequest, ada, http.MethodPut, "/rooms/"+room, access("x"))
	a.want(http.StatusBadRequest, ada, http.MethodPut, "/rooms/short", access("chosen"))

	// The first one owns it, and nobody else may see or change it.
	for _, request := range [][2]string{
		{http.MethodGet, ""}, {http.MethodPut, ""}, {http.MethodDelete, ""},
		{http.MethodPut, "/people/eve"}, {http.MethodDelete, "/people/eve"}, {http.MethodPut, "/blocked/x"},
	} {
		a.want(http.StatusForbidden, eve, request[0], "/rooms/"+room+request[1], access("anyone"))
	}

	host := a.claims(ada, room, "host")
	if host["role"] != "host" || host["aud"] != relay || host["iss"] != a.url || host["name"] != "ada" || host["anyone"] != nil {
		t.Fatalf("host: %v", host)
	}
	if a.claims(bob, room, "host") != nil || a.claims(bob, room, "guest") != nil || a.claims(ada, other, "host") != nil {
		t.Fatal("a ticket for somebody who may not have it")
	}
	a.want(http.StatusBadRequest, ada, http.MethodPost, "/tickets",
		map[string]string{"room": room, "role": "host", "relay": "https://evil.example"})
	a.want(http.StatusBadRequest, ada, http.MethodPost, "/tickets",
		map[string]string{"room": room, "role": "root", "relay": relay})

	// Usernames don't depend on the case.
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/people/bob", nil)
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/people/bob", nil)
	a.want(http.StatusNotFound, ada, http.MethodPut, "/rooms/"+room+"/people/nobody", nil)
	a.want(http.StatusBadRequest, ada, http.MethodPut, "/rooms/"+room+"/people/ada", nil)
	guest := a.claims(bob, room, "guest")
	if guest["sub"] != me["id"] || guest["name"] != "Bob" || guest["anyone"] != nil {
		t.Fatalf("guest: %v", guest)
	}
	if a.claims(eve, room, "guest") != nil {
		t.Fatal("eve was not chosen")
	}

	// Who is blocked stays out, whatever the access is.
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/blocked/"+me["id"].(string), nil)
	for _, name := range []string{"chosen", "accounts", "anyone"} {
		a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, access(name))
		if a.claims(bob, room, "guest") != nil {
			t.Fatalf("bob is blocked, with %s", name)
		}
		if (a.claims(eve, room, "guest") != nil) != (name != "chosen") {
			t.Fatalf("eve with %s", name)
		}
	}
	if a.claims(ada, room, "host")["anyone"] != true {
		t.Fatal("the relay has to let others in")
	}

	info := a.want(http.StatusOK, ada, http.MethodGet, "/rooms/"+room, nil)
	if fmt.Sprint(info["people"]) != fmt.Sprint(info["blocked"]) || len(info["people"].([]any)) != 1 {
		t.Fatalf("info: %v", info)
	}
	a.want(http.StatusNoContent, ada, http.MethodDelete, "/rooms/"+room+"/blocked/"+me["id"].(string), nil)
	if a.claims(bob, room, "guest") == nil {
		t.Fatal("bob is not blocked any more")
	}
	a.want(http.StatusNoContent, ada, http.MethodDelete, "/rooms/"+room, nil)
	a.want(http.StatusNotFound, ada, http.MethodGet, "/rooms/"+room, nil)
	// Who was in it before is not in a new one.
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, access("chosen"))
	if a.claims(bob, room, "guest") != nil {
		t.Fatal("the list has stayed")
	}
}

func TestSignIn(t *testing.T) {
	a := start(t)
	ada, refresh := a.signIn("ada")
	a.want(http.StatusUnauthorized, "", http.MethodGet, "/me", nil)
	a.want(http.StatusUnauthorized, "oat_wrong", http.MethodGet, "/me", nil)

	again, _ := a.token(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {"kod"}})
	a.want(http.StatusOK, again, http.MethodGet, "/me", nil)

	// The session of a browser is no way into the API, and a token none to
	// the account.
	browser := a.browser()
	if status := a.signUp(browser, "bob"); status != http.StatusOK {
		t.Fatalf("sign up: %d", status)
	}
	for path, status := range map[string]int{"/api/kod/v1/me": http.StatusForbidden, "/api/account": http.StatusOK} {
		resp, err := browser.Get(a.url + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != status {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, a.url+"/api/account", nil)
	req.Header.Set("Authorization", "Bearer "+again)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 400 {
		t.Fatalf("account with a token: %d", resp.StatusCode)
	}

	// Names that look like others are not possible.
	for _, name := range []string{"ADA", "аda", "a da", "ada@x"} {
		if status := a.signUp(a.browser(), name); status == http.StatusOK {
			t.Fatalf("%q was taken", name)
		}
	}

	// Nobody can register another program that looks like kod.
	resp, err = http.Post(a.url+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"kod","redirect_uris":["https://evil.example"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 400 {
		t.Fatalf("register: %d", resp.StatusCode)
	}

	// Who is disabled has no access any more.
	user, err := a.srv.kit.Users.Store().GetUserByUsername(context.Background(), "ada")
	if err != nil {
		t.Fatal(err)
	}
	off := true
	if _, err := a.srv.kit.Users.Update(context.Background(), user.ID, users.UpdateRequest{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	a.want(http.StatusUnauthorized, again, http.MethodGet, "/me", nil)
	a.want(http.StatusUnauthorized, ada, http.MethodGet, "/me", nil)
}

func decode(from io.Reader, into any) error { return json.NewDecoder(from).Decode(into) }
