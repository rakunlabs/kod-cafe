package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/rakunlabs/kod-cafe/internal/auth/users"
)

var linkIn = regexp.MustCompile(`https?://\S+token=\S+`)

func TestMail(t *testing.T) {
	type sent struct{ To, Subject, Text string }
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

			return linkIn.FindString(one.Text), one.Text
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
		address, _ := url.Parse(link)

		return address.Query().Get("token")
	}

	// Off at first: people sign up on the login page.
	ada, adaRefresh := a.signIn("ada")
	a.see(a.browser(), get, "/signup", nil, http.StatusNotFound, "/signup", "not possible")
	a.see(a.browser(), get, "/forgot", nil, http.StatusNotFound, "/forgot", "no mails")

	admin, bob := a.admin(), a.browser()
	a.signUp(bob, "bob")
	form := url.Values{
		"enabled": {"on"}, "provider": {"nightmail"}, "from": {"kod@x.example"}, "from_name": {"kod"},
		"url": {ts.URL}, "key": {"nm_key"}, "security": {"starttls"}, "port": {"587"},
	}
	a.see(bob, get, "/admin/mail", nil, http.StatusForbidden, "/admin/mail", "")
	a.see(bob, post, "/admin/mail", form, http.StatusForbidden, "/admin/mail", "")
	a.see(admin, post, "/admin/mail", url.Values{"provider": {"smtp"}, "from": {"x"}}, http.StatusBadRequest, "/admin/mail", "Not saved")
	page := a.see(admin, post, "/admin/mail", form, http.StatusOK, "/admin/mail", `placeholder="Unchanged"`)
	if strings.Contains(page, "nm_key") {
		t.Fatal("the page has the key")
	}
	a.see(admin, post, "/admin/mail/test", url.Values{"to": {"root@x.example"}}, http.StatusOK, "/admin/mail/test", "on its way")
	next("root@x.example")

	// Now only with a link.
	info := a.see(a.browser(), get, "/login/info", nil, http.StatusOK, "/login/info", "/login/pass/signup")
	if strings.Contains(info, `"register"`) || !strings.Contains(info, "/login/pass/forgot") {
		t.Fatalf("login page: %s", info)
	}
	if status := a.signUp(a.browser(), "mallory"); status == http.StatusOK {
		t.Fatal("signed up without a mail")
	}
	carol := a.browser()
	a.see(carol, get, "/login/pass/signup", nil, http.StatusOK, "/signup", "Send link")
	a.see(carol, post, "/signup", url.Values{"email": {"x"}}, http.StatusBadRequest, "/signup", "no email")
	a.see(carol, post, "/signup", url.Values{"email": {"Carol@x.example"}}, http.StatusOK, "/signup", "Look into")
	link, _ := next("Carol@x.example")
	a.see(carol, get, link, nil, http.StatusOK, "/signup/confirm", "Carol@x.example")
	a.see(carol, get, link+"x", nil, http.StatusBadRequest, "/signup/confirm", "any more")
	a.see(carol, get, "/reset?token="+token(link), nil, http.StatusBadRequest, "/reset", "any more")
	with := func(name, password string) url.Values {
		return url.Values{"token": {token(link)}, "username": {name}, "password": {password}}
	}
	a.see(carol, post, "/signup/confirm", with("bob", "long enough"), http.StatusConflict, "/signup/confirm", "Somebody else")
	a.see(carol, post, "/signup/confirm", with("carol", "short"), http.StatusBadRequest, "/signup/confirm", "at least 8")
	a.see(carol, post, "/signup/confirm", with("carol", ""), http.StatusBadRequest, "/signup/confirm", "missing")
	a.see(carol, post, "/signup/confirm", with("carol", "long enough"), http.StatusOK, "/signup/confirm", "You are signed in")
	a.see(carol, get, "/account", nil, http.StatusOK, "/account", "Carol@x.example")
	a.see(a.browser(), post, "/signup/confirm", with("carol2", "long enough"), http.StatusConflict, "/signup/confirm", "already")

	// The page is the same for an address that has an account.
	a.see(a.browser(), post, "/signup", url.Values{"email": {"carol@X.example"}}, http.StatusOK, "/signup", "Look into")
	if link, text := next("carol@X.example"); link != "" || !strings.Contains(text, "carol") {
		t.Fatalf("mail: %s", text)
	}

	// A new password, which ends all that is signed in.
	a.see(a.browser(), post, "/forgot", url.Values{"email": {"nobody@x.example"}}, http.StatusOK, "/forgot", "Look into")
	none()
	a.see(a.browser(), post, "/forgot", url.Values{"email": {"carol@x.example"}}, http.StatusOK, "/forgot", "Look into")
	link, text := next("Carol@x.example")
	if !strings.Contains(text, "Your username is carol") {
		t.Fatalf("mail: %s", text)
	}
	other := a.browser()
	a.see(other, get, link, nil, http.StatusOK, "/reset", `value="carol"`)
	a.see(other, post, "/reset", url.Values{"token": {token(link)}, "password": {"short"}}, http.StatusBadRequest, "/reset", "at least 8")
	time.Sleep(2 * time.Millisecond)
	a.see(other, post, "/reset", url.Values{"token": {token(link)}, "password": {"another one"}}, http.StatusOK, "/reset", "You are signed in")
	a.see(other, get, "/account", nil, http.StatusOK, "/account", "<h1>carol</h1>")
	a.see(carol, get, "/account", nil, http.StatusOK, "/login/", "")
	a.see(a.browser(), get, link, nil, http.StatusBadRequest, "/reset", "any more")

	// The same goes for kod.
	word := "yet another"
	if _, err := a.srv.kit.Users.Update(t.Context(), a.id("ada"), users.UpdateRequest{Password: &word}); err != nil {
		t.Fatal(err)
	}
	a.want(http.StatusUnauthorized, ada, http.MethodGet, "/me", nil)
	resp, err := http.PostForm(a.url+"/oauth/token", url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {adaRefresh}, "client_id": {"kod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		t.Fatal("kod is still signed in")
	}

	// bob adds an address, which needs the password and the link.
	ask := func(address, password string) url.Values {
		return url.Values{"email": {address}, "password": {password}}
	}
	a.see(bob, post, "/account/email", ask("bob@x.example", "wrong"), http.StatusForbidden, "/account/email", "wrong")
	none()
	a.see(bob, post, "/account/email", ask("bob@x.example", "long enough"), http.StatusOK, "/account/email", "Look into")
	link, _ = next("bob@x.example")
	a.see(other, get, link, nil, http.StatusForbidden, "/account/email/confirm", "another account")
	a.see(bob, get, link, nil, http.StatusOK, "/account/email/confirm", "Use it")
	if user, _ := a.srv.kit.Users.Store().GetUser(t.Context(), a.id("bob")); user.Email != "" {
		t.Fatal("opening the link was enough")
	}
	a.see(bob, post, "/account/email/confirm", url.Values{"token": {token(link)}}, http.StatusOK, "/account", "bob@x.example")
	a.see(bob, post, "/account/email", ask("carol@x.example", "long enough"), http.StatusOK, "/account/email", "Look into")
	link, _ = next("carol@x.example")
	a.see(bob, post, "/account/email/confirm", url.Values{"token": {token(link)}}, http.StatusConflict, "/account/email/confirm", "Another account")
	a.see(bob, post, "/account/email", ask("robert@x.example", "long enough"), http.StatusOK, "/account/email", "Look into")
	link, _ = next("robert@x.example")
	a.see(bob, post, "/account/email/confirm", url.Values{"token": {token(link)}}, http.StatusOK, "/account", "robert@x.example")
	if _, text := next("bob@x.example"); !strings.Contains(text, "robert@x.example") {
		t.Fatalf("mail: %s", text)
	}

	// Nobody can fill the mailbox of somebody else, or make accounts without
	// an end.
	for range maxToOne + 1 {
		a.see(a.browser(), post, "/signup", url.Values{"email": {"dave@x.example"}}, http.StatusOK, "/signup", "Look into")
	}
	for range maxToOne {
		next("dave@x.example")
	}
	none()
	status := 0
	for range maxAsked {
		status, _, _ = a.open(a.browser(), post, "/forgot", url.Values{"email": {"nobody@x.example"}}, nil)
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("asked too often: %d", status)
	}

	// Off again.
	form.Del("enabled")
	a.see(admin, post, "/admin/mail", form, http.StatusOK, "/admin/mail", "")
	for range maxAccounts {
		status = a.signUp(a.browser(), "x")
	}
	if status != http.StatusTooManyRequests {
		t.Fatalf("signed up too often: %d", status)
	}
}
