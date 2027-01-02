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

func TestFriends(t *testing.T) {
	a := start(t)
	ada, _ := a.signIn("ada")
	bob, _ := a.signIn("bob")
	eve, _ := a.signIn("eve")
	ids := map[string]string{"ada": a.id("ada"), "bob": a.id("bob"), "eve": a.id("eve")}

	// sees is who is a friend, who has asked, and who was asked.
	sees := func(token, want string) {
		t.Helper()
		out := a.want(http.StatusOK, token, get, "/friends", nil)
		var parts []string
		for _, list := range []string{"friends", "asked", "waiting"} {
			names := []string{}
			for _, one := range out[list].([]any) {
				names = append(names, one.(map[string]any)["username"].(string))
			}
			parts = append(parts, strings.Join(names, " "))
		}
		if got := strings.Join(parts, "|"); got != want {
			t.Fatalf("sees %q, want %q", got, want)
		}
	}
	ask := func(token, name string, status int) {
		t.Helper()
		a.want(status, token, post, "/friends", body{"username": name})
	}
	end := func(token, name string, status int) {
		t.Helper()
		a.want(status, token, http.MethodDelete, "/friends/"+ids[name], nil)
	}

	ask(ada, "ADA", http.StatusBadRequest)
	ask(ada, "nobody", http.StatusNotFound)
	ask(ada, "Bob", http.StatusNoContent)
	ask(ada, "bob", http.StatusNoContent)
	sees(ada, "||bob")
	sees(bob, "|ada|")

	// Only the one who was asked can agree.
	a.want(http.StatusNotFound, ada, http.MethodPut, "/friends/"+ids["bob"], nil)
	a.want(http.StatusNotFound, eve, http.MethodPut, "/friends/"+ids["bob"], nil)
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, body{"access": "friends"})
	if a.claims(bob, room, "guest") != nil {
		t.Fatal("asked is not a friend")
	}
	a.want(http.StatusNoContent, bob, http.MethodPut, "/friends/"+ids["ada"], nil)
	sees(ada, "bob||")
	sees(bob, "ada||")
	if a.claims(bob, room, "guest") == nil || a.claims(eve, room, "guest") != nil {
		t.Fatal("only friends come in")
	}
	end(bob, "ada", http.StatusNoContent)
	end(bob, "ada", http.StatusNotFound)
	if a.claims(bob, room, "guest") != nil {
		t.Fatal("no friend any more")
	}

	// Who has asked doesn't learn that the answer was no, and can't bother
	// the other one again and again.
	ask(eve, "ada", http.StatusNoContent)
	end(ada, "eve", http.StatusNoContent)
	sees(ada, "||")
	sees(eve, "||ada")
	ask(eve, "ada", http.StatusNoContent)
	sees(ada, "||")
	end(eve, "ada", http.StatusNoContent)
	sees(eve, "||")
	ask(eve, "ada", http.StatusNoContent)
	sees(ada, "||")
	sees(eve, "||ada")
	// But the other one can change their mind.
	ask(ada, "eve", http.StatusNoContent)
	sees(ada, "eve||")
	end(ada, "eve", http.StatusNoContent)

	// What was taken back while it was refused is a new question from the
	// other side.
	ask(eve, "ada", http.StatusNoContent)
	end(ada, "eve", http.StatusNoContent)
	end(eve, "ada", http.StatusNoContent)
	ask(ada, "eve", http.StatusNoContent)
	sees(eve, "|ada|")
	end(ada, "eve", http.StatusNoContent)
	sees(eve, "||")

	for range maxFriends {
		a.ask(bob, post, "/friends", body{"username": "nobody"})
	}
	ask(bob, "ada", http.StatusTooManyRequests)

	// It goes with the account.
	ask(ada, "eve", http.StatusNoContent)
	if err := a.srv.kit.Users.Delete(t.Context(), ids["eve"]); err != nil {
		t.Fatal(err)
	}
	sees(ada, "||")
}

func TestWhoIsInsideHasToGo(t *testing.T) {
	ended := make(chan string, 10)
	inside := ""
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			ended <- strings.TrimPrefix(r.URL.Path, "/admin/v1/people/") + " " + r.URL.Query().Get("room")
		}
		_, _ = io.WriteString(w, inside)
	}))
	t.Cleanup(ts.Close)

	a := start(t, relays.Config{URL: ts.URL, Key: "key"})
	ada, _ := a.signIn("ada")
	bob, _ := a.signIn("bob")
	a.signIn("eve")
	inside = fmt.Sprintf(`{"version":"1","rooms":[{"room":%q,"guests":[{"account":null},{"account":{"id":%q}},{"account":{"id":%q}},{"account":{"id":%q}}]}]}`,
		room, a.id("ada"), a.id("bob"), a.id("eve"))
	gone := func(names ...string) {
		t.Helper()
		// They go at the same time, in any order.
		left := map[string]bool{}
		for _, name := range names {
			left[a.id(name)+" "+room] = true
		}
		for range names {
			select {
			case got := <-ended:
				if !left[got] {
					t.Fatalf("ended %s, want %v", got, names)
				}
				delete(left, got)
			case <-time.After(5 * time.Second):
				t.Fatalf("still there: %v", left)
			}
		}
		select {
		case got := <-ended:
			t.Fatalf("ended %s", got)
		case <-time.After(100 * time.Millisecond):
		}
	}
	access := func(name string) {
		a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room, body{"access": name})
	}

	access("accounts")
	a.want(http.StatusNoContent, ada, post, "/friends", body{"username": "bob"})
	a.want(http.StatusNoContent, bob, http.MethodPut, "/friends/"+a.id("ada"), nil)
	access("anyone")
	gone()
	access("friends")
	gone("eve")
	a.want(http.StatusNoContent, bob, http.MethodDelete, "/friends/"+a.id("ada"), nil)
	gone("bob", "eve")
	a.want(http.StatusNoContent, ada, http.MethodPut, "/rooms/"+room+"/people/bob", nil)
	access("chosen")
	gone("eve")
	a.want(http.StatusNoContent, ada, http.MethodDelete, "/rooms/"+room+"/people/bob", nil)
	gone("bob", "eve")
}
