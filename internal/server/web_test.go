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
