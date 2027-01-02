package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestLeaving(t *testing.T) {
	a := start(t)
	token, _ := a.signIn("ada")
	bob, admin := a.browser(), a.admin()
	a.signUp(bob, "bob")
	ada := a.browser()
	if status, _ := a.in(ada, "ada"); status != http.StatusOK {
		t.Fatalf("sign in: %d", status)
	}

	// A name is only for the owner, and kod doesn't get it.
	a.want(http.StatusNoContent, token, http.MethodPut, "/rooms/"+room, body{"access": "chosen"})
	a.does(bob, http.MethodPut, "/rooms/"+room+"/name", body{"name": "x"}, http.StatusForbidden, "")
	a.does(ada, http.MethodPut, "/rooms/"+room+"/name", body{"name": strings.Repeat("ş", 61)}, http.StatusBadRequest, "60")
	a.does(ada, http.MethodPut, "/rooms/"+room+"/name", body{"name": " My shop "}, http.StatusNoContent, "")
	a.does(ada, get, "/rooms", nil, http.StatusOK, `"name":"My shop"`)
	if out := a.want(http.StatusOK, token, get, "/rooms/"+room, nil); strings.Contains(fmt.Sprint(out), "shop") {
		t.Fatalf("kod sees %v", out)
	}
	a.want(http.StatusNotFound, token, http.MethodPut, "/rooms/"+room+"/name", body{"name": "x"})

	a.does(ada, post, "/friends", body{"username": "bob"}, http.StatusNoContent, "")
	all := a.does(ada, get, "/download", nil, http.StatusOK, `"name":"My shop"`)
	text := fmt.Sprint(all)
	for _, secret := range []string{"pbkdf2", "Hash", "secret"} {
		if strings.Contains(text, secret) {
			t.Fatalf("%s is in %s", secret, text)
		}
	}
	if !strings.Contains(text, "username:bob") || !strings.Contains(text, "username:ada") {
		t.Fatalf("download: %s", text)
	}
	a.does(a.browser(), get, "/download", nil, http.StatusUnauthorized, "")

	// Going needs more than an open browser.
	with := func(name, password string) body { return body{"username": name, "password": password} }
	a.does(ada, post, "/leave", with("bob", "long enough"), http.StatusBadRequest, "username")
	a.does(ada, post, "/leave", with("ada", "wrong"), http.StatusForbidden, "password")
	a.does(admin, post, "/leave", with("root", "long enough"), http.StatusConflict, "last administrator")
	setup := a.does(ada, post, "/second/setup", body{"password": "long enough"}, http.StatusOK, "")
	secret := setup["secret"].(string)
	a.does(ada, post, "/second", body{"setup": setup["setup"], "code": a.code(secret, -1)}, http.StatusOK, "")
	a.does(ada, post, "/leave", with("ada", "long enough"), http.StatusForbidden, "code")
	going := with("ada", "long enough")
	going["code"] = a.code(secret, 0)
	a.does(ada, post, "/leave", going, http.StatusNoContent, "")

	if a.name(ada) != "" {
		t.Fatal("still signed in")
	}
	a.want(http.StatusUnauthorized, token, get, "/me", nil)
	if status, _ := a.in(a.browser(), "ada"); status != http.StatusUnauthorized {
		t.Fatalf("sign in: %d", status)
	}
	a.does(bob, get, "/friends", nil, http.StatusOK, `"asked":[]`)
	if _, err := a.srv.pages.users.Room(t.Context(), room); err == nil {
		t.Fatal("the room is still there")
	}
}
