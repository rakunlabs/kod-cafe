package server

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/relays"
)

func TestOwnPages(t *testing.T) {
	id := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"version":"1","rooms":[
			{"room":"`+room+`","owner":{"id":"`+id+`","name":"ada"},"since":1,"bytes":5,"guests":[]},
			{"room":"`+other+`","owner":{"id":"x","name":"eve"},"since":1,"bytes":5,"guests":[]}]}`)
	}))
	t.Cleanup(ts.Close)

	a := start(t, relays.Config{URL: ts.URL, Key: "key"})
	token, refresh := a.signIn("ada")
	id = a.id("ada")
	browser := a.browser()
	in := func(password string) int {
		status, _ := a.web(browser, post, "/login/pass/local", map[string]string{"username": "ada", "password": password})

		return status
	}
	if status := in("long enough"); status != http.StatusOK {
		t.Fatalf("sign in: %d", status)
	}

	if _, out := a.web(browser, get, "/api/account", nil); fmt.Sprint(out["permissions"]) != "[]" {
		t.Fatalf("permissions: %v", out)
	}

	// The rooms are those that kod has made, with what is open now.
	a.does(browser, get, "/rooms", nil, http.StatusOK, `{"known":true,"rooms":[]}`)
	a.want(http.StatusNoContent, token, http.MethodPut, "/rooms/"+room, map[string]string{"access": "chosen"})
	a.want(http.StatusNoContent, token, http.MethodPut, "/rooms/"+other, map[string]string{"access": "chosen"})
	out := a.does(browser, get, "/rooms", nil, http.StatusOK, `"bytes":5`)
	open := 0
	for _, one := range out["rooms"].([]any) {
		if one.(map[string]any)["open"] != nil {
			open++
		}
	}
	// The other one is open as the room of somebody else.
	if open != 1 {
		t.Fatalf("rooms: %v", out)
	}
	a.does(browser, http.MethodPut, "/rooms/"+room, map[string]string{"access": "accounts"}, http.StatusNoContent, "")
	a.does(browser, get, "/rooms/"+room, nil, http.StatusOK, `"access":"accounts"`)
	a.does(a.browser(), get, "/rooms", nil, http.StatusUnauthorized, "")
	a.does(browser, post, "/tickets", nil, http.StatusNotFound, "")

	// A token of kod is none for the pages.
	req, _ := http.NewRequestWithContext(t.Context(), get, a.url+"/api/web/rooms", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("with a token: %d", resp.StatusCode)
	}

	// A new password ends everything but this browser.
	second := a.browser()
	a.web(second, post, "/login/pass/local", map[string]string{"username": "ada", "password": "long enough"})
	change := map[string]string{"current": "long enough", "password": "another one"}
	if status, out := a.web(browser, post, "/api/account/password", change); status != http.StatusNoContent {
		t.Fatalf("password: %d %v", status, out)
	}
	if a.name(browser) != "ada" || a.name(second) != "" {
		t.Fatalf("signed in: %q %q", a.name(browser), a.name(second))
	}
	a.want(http.StatusUnauthorized, token, http.MethodGet, "/me", nil)
	a.refused(refresh)

	a.web(second, post, "/login/pass/local", map[string]string{"username": "ada", "password": "another one"})
	// The database has whole milliseconds.
	time.Sleep(2 * time.Millisecond)
	a.does(browser, post, "/signout", nil, http.StatusNoContent, "")
	if a.name(browser) != "ada" || a.name(second) != "" {
		t.Fatalf("signed in: %q %q", a.name(browser), a.name(second))
	}

	// What is no page of the API says so, and the rest is one page.
	for path, want := range map[string]int{"/api/x": 404, "/api/web/x": 404, "/api/kod/v1/x": 404, "/rooms": 0} {
		resp, err := http.Get(a.url + path)
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		// Without `make build-ui`, there are no pages.
		page := resp.StatusCode == http.StatusNotImplemented ||
			(strings.Contains(string(text), `id="app"`) && resp.Header.Get("Content-Security-Policy") == uiPolicy)
		if want != 0 && resp.StatusCode != want || want == 0 && !page {
			t.Fatalf("%s: %d %s", path, resp.StatusCode, text)
		}
	}
}

func TestSettings(t *testing.T) {
	relayed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		_, _ = io.WriteString(w, `{"version":"9.9","rooms":[]}`)
	}))
	t.Cleanup(relayed.Close)

	a := start(t)
	admin := a.admin()
	token, _ := a.signIn("ada")
	bob := a.browser()
	a.signUp(bob, "bob")
	again := func() {
		t.Helper()
		// As after a start.
		a.srv.pages.signup.Store(true)
		if err := a.srv.pages.relays.Set(nil); err != nil {
			t.Fatal(err)
		}
		if err := a.srv.pages.loadPasswords(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := a.srv.pages.loadRelays(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	a.does(admin, http.MethodPut, "/admin/passwords", body{"mode": "shown"}, http.StatusNoContent, "")
	a.does(bob, get, "/info", nil, http.StatusOK, `"signup":"open"`)
	a.does(admin, http.MethodPut, "/admin/passwords", body{"mode": "shown", "signup": false}, http.StatusNoContent, "")
	again()
	a.does(bob, get, "/info", nil, http.StatusOK, `"signup":""`)
	if status := a.signUp(a.browser(), "eve"); status != http.StatusNotFound {
		t.Fatalf("sign up: %d", status)
	}
	a.does(admin, http.MethodPut, "/admin/passwords", body{"mode": "shown", "signup": true}, http.StatusNoContent, "")
	if status := a.signUp(a.browser(), "eve"); status != http.StatusOK {
		t.Fatalf("sign up: %d", status)
	}

	// The relays, whose keys nobody sees.
	set := func(url, key string, status int, part string) {
		t.Helper()
		a.does(admin, http.MethodPut, "/admin/relays", body{
			"addresses": []string{"https://new.example/"}, "admin": []body{{"url": url, "key": key}},
		}, status, part)
	}
	ask := func(status int, relay string) {
		t.Helper()
		a.want(status, token, http.MethodPost, "/tickets", body{"room": room, "role": "host", "relay": relay})
	}
	a.want(http.StatusNoContent, token, http.MethodPut, "/rooms/"+room, body{"access": "anyone"})
	ask(http.StatusOK, relay)
	a.does(bob, get, "/admin/relays", nil, http.StatusForbidden, "")
	a.does(bob, http.MethodPut, "/admin/relays", body{}, http.StatusForbidden, "")
	set("x", "key", http.StatusBadRequest, "no address")
	set(relayed.URL, "", http.StatusBadRequest, "admin key")
	set(relayed.URL+"/", "key", http.StatusNoContent, "")
	set(relayed.URL, "", http.StatusNoContent, "")
	set("http://other.example", "", http.StatusBadRequest, "admin key")
	again()
	ask(http.StatusBadRequest, relay)
	ask(http.StatusOK, "https://new.example")
	a.does(admin, get, "/admin/rooms", nil, http.StatusOK, `"version":"9.9"`)
	if out := a.does(admin, get, "/admin/relays", nil, http.StatusOK, relayed.URL); strings.Contains(fmt.Sprint(out), "key:") {
		t.Fatalf("the key is in %v", out)
	}
	if kept, err := a.srv.pages.users.Setting(t.Context(), relaysSetting); err != nil || strings.Contains(kept, "http") {
		t.Fatalf("not sealed: %s %v", kept, err)
	}

	// Users come in parts.
	_, out := a.web(admin, get, "/api/admin/users?limit=2&offset=1", nil)
	if list := out["users"].([]any); len(list) != 2 || out["total"] != 4.0 || list[0].(map[string]any)["username"] != "bob" {
		t.Fatalf("users: %v", out)
	}
}

func TestFlood(t *testing.T) {
	a := start(t)

	// Too many at once wait for nobody, and the rest goes on.
	a.srv.pages.entering.Store(maxEntering)
	if status, out := a.in(a.browser(), "root"); status != http.StatusServiceUnavailable || out["error"] != "busy" {
		t.Fatalf("busy: %d %v", status, out)
	}
	a.does(a.browser(), get, "/info", nil, http.StatusOK, "")
	a.srv.pages.entering.Store(0)
	if status, _ := a.in(a.browser(), "root"); status != http.StatusOK || a.srv.pages.entering.Load() != 0 {
		t.Fatalf("sign in: %d", status)
	}

	// One address can't try the accounts of everybody.
	a.srv.pages.limit.Allow("login 127.0.0.1", 1)
	for range maxLogins {
		a.srv.pages.limit.Allow("login 127.0.0.1", 1)
	}
	if status, _ := a.in(a.browser(), "root"); status != http.StatusTooManyRequests {
		t.Fatalf("too many: %d", status)
	}
}
