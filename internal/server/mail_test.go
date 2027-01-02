package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
)

var linkIn = regexp.MustCompile(`https?://\S+#\S+`)

func TestMail(t *testing.T) {
	type sent struct{ To, Subject, Text, HTML string }
	mails := make(chan sent, 20)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var one sent
		_ = json.NewDecoder(r.Body).Decode(&one)
		mails <- one
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(ts.Close)

	a := start(t)
	next := func(to string) (string, string) {
		t.Helper()
		select {
		case one := <-mails:
			if one.To != to {
				t.Fatalf("mail for %s, want %s", one.To, to)
			}

			link := linkIn.FindString(one.Text)
			title, _, _ := strings.Cut(one.Text, "\n")
			if !strings.Contains(one.HTML, `href="`+link) || !strings.Contains(one.HTML, title) {
				t.Fatalf("the page is another one: %s", one.HTML)
			}

			return link, one.Text
		case <-time.After(5 * time.Second):
			t.Fatalf("no mail for %s", to)

			return "", ""
		}
	}
	none := func() {
		t.Helper()
		select {
		case one := <-mails:
			t.Fatalf("a mail nobody should get: %+v", one)
		case <-time.After(100 * time.Millisecond):
		}
	}
	token := func(link string) string {
		_, secret, _ := strings.Cut(link, "#")

		return secret
	}
	email := func(address string) body { return body{"email": address} }

	// Off at first: people sign up on the login page.
	ada, adaRefresh := a.signIn("ada")
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"signup":"open"`)
	a.does(a.browser(), post, "/signup", email("x@x.example"), http.StatusNotFound, "not possible")
	a.does(a.browser(), post, "/forgot", email("x@x.example"), http.StatusNotFound, "no mails")

	admin, bob := a.admin(), a.browser()
	a.signUp(bob, "bob")
	form := body{
		"enabled": true, "provider": "nightmail", "from": "kod@x.example", "from_name": "kod",
		"url": ts.URL, "key": "nm_key", "security": "starttls", "port": 587,
	}
	a.does(bob, get, "/admin/mail", nil, http.StatusForbidden, "")
	a.does(bob, http.MethodPut, "/admin/mail", form, http.StatusForbidden, "")
	a.does(admin, http.MethodPut, "/admin/mail", body{"provider": "smtp", "from": "x"}, http.StatusBadRequest, "Not saved")
	a.does(admin, http.MethodPut, "/admin/mail", form, http.StatusNoContent, "")
	if out := a.does(admin, get, "/admin/mail", nil, http.StatusOK, `"has_key":true`); strings.Contains(fmt.Sprint(out), "nm_key") {
		t.Fatal("the page has the key")
	}
	a.does(admin, post, "/admin/mail/test", email("root@x.example"), http.StatusNoContent, "")
	next("root@x.example")

	// Now only with a link.
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"signup":"mail"`)
	if status := a.signUp(a.browser(), "mallory"); status == http.StatusOK {
		t.Fatal("signed up without a mail")
	}
	carol := a.browser()
	a.does(carol, post, "/signup", email("x"), http.StatusBadRequest, "no email")
	a.does(carol, post, "/signup", body{"email": "Carol@x.example", "next": "/account?a=b"}, http.StatusNoContent, "")
	link, _ := next("Carol@x.example")
	if !strings.HasPrefix(link, a.url+"/signup/confirm#") {
		t.Fatalf("link: %s", link)
	}
	a.does(carol, post, "/signup/link", body{"token": token(link)}, http.StatusOK, "Carol@x.example")
	a.does(carol, post, "/signup/link", body{"token": token(link) + "x"}, http.StatusGone, "any more")
	a.does(carol, post, "/reset/link", body{"token": token(link)}, http.StatusGone, "any more")
	with := func(name, password string) body {
		return body{"token": token(link), "username": name, "password": password}
	}
	a.does(carol, post, "/signup/confirm", with("bob", "long enough"), http.StatusConflict, "Somebody else")
	a.does(carol, post, "/signup/confirm", with("carol", "short"), http.StatusBadRequest, "at least 8")
	a.does(carol, post, "/signup/confirm", with("carol", ""), http.StatusBadRequest, "missing")
	a.does(carol, post, "/signup/confirm", with("carol", "long enough"), http.StatusOK, `"next":"/account?a=b"`)
	if _, out := a.web(carol, get, "/api/account", nil); out["email"] != "Carol@x.example" {
		t.Fatalf("account: %v", out)
	}
	a.does(a.browser(), post, "/signup/confirm", with("carol2", "long enough"), http.StatusConflict, "already")

	// The answer is the same for an address that has an account.
	a.does(a.browser(), post, "/signup", email("carol@X.example"), http.StatusNoContent, "")
	if link, text := next("carol@X.example"); link != "" || !strings.Contains(text, "carol") {
		t.Fatalf("mail: %s", text)
	}

	// A new password, which ends all that is signed in.
	a.does(a.browser(), post, "/forgot", email("nobody@x.example"), http.StatusNoContent, "")
	none()
	a.does(a.browser(), post, "/forgot", email("carol@x.example"), http.StatusNoContent, "")
	link, text := next("Carol@x.example")
	if !strings.Contains(text, "Username: carol") {
		t.Fatalf("mail: %s", text)
	}
	other := a.browser()
	a.does(other, post, "/reset/link", body{"token": token(link)}, http.StatusOK, `"username":"carol"`)
	a.does(other, post, "/reset", with("", "short"), http.StatusBadRequest, "at least 8")
	time.Sleep(2 * time.Millisecond)
	a.does(other, post, "/reset", with("", "another one"), http.StatusOK, `"next":"/rooms"`)
	if a.name(other) != "carol" || a.name(carol) != "" {
		t.Fatalf("signed in: %q %q", a.name(other), a.name(carol))
	}
	a.does(a.browser(), post, "/reset/link", body{"token": token(link)}, http.StatusGone, "any more")

	// The same goes for kod.
	word := "yet another"
	if _, err := a.srv.kit.Users.Update(t.Context(), a.id("ada"), users.UpdateRequest{Password: &word}); err != nil {
		t.Fatal(err)
	}
	a.want(http.StatusUnauthorized, ada, http.MethodGet, "/me", nil)
	a.refused(adaRefresh)

	// bob adds an address, which needs the password and the link.
	ask := func(address, password string) body { return body{"email": address, "password": password} }
	a.does(bob, post, "/email", ask("bob@x.example", "wrong"), http.StatusForbidden, "wrong")
	none()
	a.does(bob, post, "/email", ask("bob@x.example", "long enough"), http.StatusNoContent, "")
	link, _ = next("bob@x.example")
	a.does(a.browser(), post, "/email/link", body{"token": token(link)}, http.StatusUnauthorized, "")
	a.does(other, post, "/email/link", body{"token": token(link)}, http.StatusForbidden, "another account")
	a.does(bob, post, "/email/link", body{"token": token(link)}, http.StatusOK, "bob@x.example")
	if user, _ := a.srv.kit.Users.Store().GetUser(t.Context(), a.id("bob")); user.Email != "" {
		t.Fatal("opening the link was enough")
	}
	a.does(bob, post, "/email/confirm", body{"token": token(link)}, http.StatusNoContent, "")
	a.does(bob, post, "/email", ask("carol@x.example", "long enough"), http.StatusNoContent, "")
	link, _ = next("carol@x.example")
	a.does(bob, post, "/email/confirm", body{"token": token(link)}, http.StatusConflict, "Another account")
	a.does(bob, post, "/email", ask("robert@x.example", "long enough"), http.StatusNoContent, "")
	link, _ = next("robert@x.example")
	a.does(bob, post, "/email/confirm", body{"token": token(link)}, http.StatusNoContent, "")
	if _, text := next("bob@x.example"); !strings.Contains(text, "robert@x.example") {
		t.Fatalf("mail: %s", text)
	}

	// A friend invites carol, who gets one mail for that.
	device := strings.Repeat("A", 43)
	dora, doraID, carolID := a.browser(), "", a.id("carol")
	if _, err := a.srv.kit.Users.Create(t.Context(), users.CreateRequest{Username: "dora", Password: "long enough"}); err != nil {
		t.Fatal(err)
	}
	doraID = a.id("dora")
	if status, out := a.in(dora, "dora"); status != http.StatusOK {
		t.Fatalf("sign in: %d %v", status, out)
	}
	a.does(dora, post, "/friends", body{"username": "carol"}, http.StatusNoContent, "")
	a.does(other, http.MethodPut, "/friends/"+doraID, nil, http.StatusNoContent, "")
	a.does(other, get, "/invitations?key="+device, nil, http.StatusOK, "")
	invite := func(room string) {
		t.Helper()
		if err := a.srv.pages.rooms.Put(t.Context(), doraID, room, "accounts"); err != nil {
			t.Fatal(err)
		}
		if err := a.srv.pages.invites.Invite(t.Context(), doraID, room, carolID, map[string]string{device: "box"}); err != nil {
			t.Fatal(err)
		}
	}
	invite(room)
	if _, text := next("Carol@x.example"); !strings.HasPrefix(text, "dora invites you to a room") || strings.Contains(text, room) {
		t.Fatalf("mail: %s", text)
	}
	invite(room)
	invite("BBBBBBBBBBBBBBBBBBBBBA"[:21] + "A")
	none()
	a.does(other, http.MethodPut, "/invitation-mail", body{"on": false}, http.StatusNoContent, "")
	a.does(other, get, "/invitation-mail", nil, http.StatusOK, `"on":false`)
	a.does(dora, get, "/invitation-mail", nil, http.StatusOK, `"on":true`)
	if err := a.srv.pages.mailInvited(t.Context(), a.id("bob"), carolID); err != nil {
		t.Fatal(err)
	}
	none()
	a.does(other, http.MethodPut, "/invitation-mail", body{"on": true}, http.StatusNoContent, "")
	if err := a.srv.pages.mailInvited(t.Context(), a.id("bob"), carolID); err != nil {
		t.Fatal(err)
	}
	next("Carol@x.example")

	// Nobody can fill the mailbox of somebody else, or make accounts without
	// an end.
	for range maxToOne + 1 {
		a.does(a.browser(), post, "/signup", email("dave@x.example"), http.StatusNoContent, "")
	}
	for range maxToOne {
		next("dave@x.example")
	}
	none()
	status := 0
	for range maxAsked {
		status, _ = a.web(a.browser(), post, "/api/web/forgot", email("nobody@x.example"))
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("asked too often: %d", status)
	}

	// Off again.
	form["enabled"] = false
	a.does(admin, http.MethodPut, "/admin/mail", form, http.StatusNoContent, "")
	for range maxAccounts {
		status = a.signUp(a.browser(), "x")
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("signed up too often: %d", status)
	}
}

// refused makes sure that kod can't get a new token.
func (a *app) refused(refresh string) {
	a.t.Helper()

	resp, err := http.PostForm(a.url+"/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {"kod"},
	})
	if err != nil {
		a.t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		a.t.Fatal("kod is still signed in")
	}
}
