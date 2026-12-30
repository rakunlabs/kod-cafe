package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
	"github.com/rakunlabs/kod-cafe/internal/relays"
)

func TestRelays(t *testing.T) {
	asked := make(chan string, 10)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusUnauthorized)

			return
		}
		if r.Method != http.MethodGet {
			asked <- r.Method + " " + r.URL.String()
		}
		_, _ = fmt.Fprintf(w, `{"version":"1.2.3","rooms":[
			{"room":"r1","owner":{"id":"1","name":"<ada>"},"since":%d,"bytes":2500000,"guests":[
				{"account":null,"since":1},{"account":{"id":"2","name":"bob"},"since":1}]},
			{"room":"r2","owner":null,"since":1,"bytes":0,"guests":[]}]}`, time.Now().Add(-3*time.Minute).Unix())
	}))
	t.Cleanup(ts.Close)

	a := start(t, relays.Config{URL: ts.URL + "/", Key: "key"}, relays.Config{URL: ts.URL + "/x", Key: "wrong"})
	want := func(path string) {
		t.Helper()
		select {
		case got := <-asked:
			if got != "DELETE /admin/v1/"+path {
				t.Fatalf("asked for %s, want %s", got, path)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("not asked for %s", path)
		}
	}

	ada, _ := a.signIn("ada")
	bob := a.browser()
	a.signUp(bob, "bob")
	a.see(bob, get, "/admin/rooms", nil, http.StatusForbidden, "/admin/rooms", "")
	a.see(bob, post, "/admin/rooms/close", url.Values{"relay": {ts.URL}, "room": {"r1"}}, http.StatusForbidden, "/admin/rooms/close", "")

	admin := a.admin()
	a.see(admin, get, "/admin/rooms", nil, http.StatusOK, "/admin/rooms", "2 guests · 3 min · 2.5 MB")
	a.see(admin, get, "/admin/rooms", nil, http.StatusOK, "/admin/rooms", "&lt;ada&gt;")
	a.see(admin, get, "/admin/rooms", nil, http.StatusOK, "/admin/rooms", "another admin key")
	a.see(admin, post, "/admin/rooms/close", url.Values{"relay": {ts.URL}, "room": {"r1"}}, http.StatusOK, "/admin/rooms", "")
	want("rooms/r1?seconds=3600")
	a.see(admin, post, "/admin/rooms/remove", url.Values{"relay": {ts.URL}, "room": {"r1"}, "account": {"2"}},
		http.StatusOK, "/admin/rooms", "")
	want("people/2?room=r1&seconds=3600")
	a.see(admin, post, "/admin/rooms/close", url.Values{"relay": {"http://evil.example"}, "room": {"r1"}},
		http.StatusNotFound, "/admin/rooms/close", "not in the settings")

	// Who is blocked or disabled doesn't stay until the next ticket.
	id := a.id("bob")
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, map[string]string{"access": "accounts"})
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/blocked/"+id, nil)
	want("people/" + id + "?room=" + room + "&seconds=120")
	off := true
	if _, err := a.srv.kit.Users.Update(t.Context(), id, users.UpdateRequest{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	want("people/" + id + "?seconds=120")
	if err := a.srv.kit.Users.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	want("people/" + id + "?seconds=120")

	for _, bad := range []relays.Config{{URL: "x", Key: "key"}, {URL: "http://a"}} {
		if _, err := relays.New([]relays.Config{bad}); err == nil {
			t.Fatalf("%+v was taken", bad)
		}
	}
}
