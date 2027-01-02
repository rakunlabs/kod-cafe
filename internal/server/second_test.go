package server

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/rakunlabs/ada/middleware/auth/strategy/totp"
)

type body = map[string]any

func (a *app) in(browser *http.Client, name string) (int, map[string]any) {
	a.t.Helper()

	return a.web(browser, post, "/login/pass/local?next=/account", body{"username": name, "password": "long enough"})
}

// code is the one of the app. Each works once, so others are from the steps
// around now.
func (a *app) code(secret string, off int) string {
	a.t.Helper()

	key, err := totp.SecretFromBase32(secret)
	if err != nil {
		a.t.Fatal(err)
	}
	code, _ := totp.Default().Generate(key, time.Now().Add(time.Duration(off)*30*time.Second))

	return code
}

func TestSecond(t *testing.T) {
	a := start(t)
	idp := newProvider(t)
	admin := a.admin()
	a.does(admin, post, "/admin/providers", body{
		"name": "idp", "kind": "oidc", "issuer": idp.url, "client_id": "client", "secret": "secret", "enabled": true,
	}, http.StatusNoContent, "")

	bob := a.browser()
	a.signUp(bob, "bob")
	idp.next = body{"sub": "2"}
	a.goes(bob, a.does(bob, post, "/connections/idp", nil, http.StatusOK, "next")["next"].(string), "/account")

	a.does(a.browser(), get, "/second", nil, http.StatusUnauthorized, "")
	a.does(bob, get, "/second", nil, http.StatusOK, `"on":false`)
	a.does(bob, post, "/second/setup", body{"password": "wrong"}, http.StatusForbidden, "wrong")
	setup := a.does(bob, post, "/second/setup", body{"password": "long enough"}, http.StatusOK, "otpauth://totp/")
	secret := setup["secret"].(string)
	a.does(bob, post, "/second", body{"setup": setup["setup"], "code": "000"}, http.StatusForbidden, "wrong")
	a.does(admin, post, "/second", body{"setup": setup["setup"], "code": a.code(secret, -1)}, http.StatusGone, "")
	// Until the app has shown a code, nothing changes.
	if status, out := a.in(a.browser(), "bob"); status != http.StatusOK || out["next"] != nil {
		t.Fatalf("sign in: %d %v", status, out)
	}

	out := a.does(bob, post, "/second", body{"setup": setup["setup"], "code": a.code(secret, -1)}, http.StatusOK, "codes")
	codes := out["codes"].([]any)
	if len(codes) != 10 {
		t.Fatalf("codes: %v", codes)
	}
	a.does(bob, post, "/second", body{"setup": setup["setup"], "code": a.code(secret, 0)}, http.StatusConflict, "already")
	if factor, err := a.srv.pages.second.Get(t.Context(), a.id("bob")); err != nil || factor.Secret == secret || factor.Codes != 10 {
		t.Fatalf("factor: %+v %v", factor, err)
	}

	// The password alone is no session, and neither is a provider.
	browser := a.browser()
	status, out := a.in(browser, "bob")
	if status != http.StatusOK || out["next"] != codePage || a.name(browser) != "" {
		t.Fatalf("sign in: %d %v %q", status, out, a.name(browser))
	}
	a.does(a.browser(), post, "/code", body{"code": a.code(secret, 0)}, http.StatusGone, "")
	a.does(browser, post, "/code", body{"code": a.code(secret, -1)}, http.StatusForbidden, "used already")
	a.does(browser, post, "/code", body{"code": a.code(secret, 0)}, http.StatusOK, `"next":"/account"`)
	if a.name(browser) != "bob" {
		t.Fatal("not signed in")
	}
	other := a.browser()
	a.goes(other, "/login/pass/idp?next=/rooms", codePage)
	if a.name(other) != "" {
		t.Fatal("the provider was enough")
	}
	a.does(other, post, "/code", body{"code": a.code(secret, 0)}, http.StatusForbidden, "used already")

	// Of several at once, a recovery code lets one in.
	var (
		all sync.WaitGroup
		mu  sync.Mutex
		got = map[int]int{}
	)
	for range 4 {
		one := a.browser()
		a.in(one, "bob")
		all.Go(func() {
			status, _ := a.web(one, post, "/api/web/code", body{"code": codes[0]})
			mu.Lock()
			defer mu.Unlock()
			got[status]++
		})
	}
	all.Wait()
	if got[http.StatusOK] != 1 || got[http.StatusForbidden] != 3 {
		t.Fatalf("recovery code: %v", got)
	}
	a.does(bob, get, "/second", nil, http.StatusOK, `"codes":9`)

	// Another password in between ends it.
	late := a.browser()
	a.in(late, "bob")
	if status, out := a.web(bob, post, "/api/account/password", body{"current": "long enough", "password": "long enough"}); status != http.StatusNoContent {
		t.Fatalf("password: %d %v", status, out)
	}
	a.does(late, post, "/code", body{"code": codes[1]}, http.StatusGone, "")

	// New codes end the old ones.
	a.does(bob, post, "/second/codes", body{"code": "x"}, http.StatusForbidden, "")
	renewed := a.does(bob, post, "/second/codes", body{"code": codes[1]}, http.StatusOK, "codes")["codes"].([]any)
	a.does(bob, post, "/second/off", body{"code": codes[2]}, http.StatusForbidden, "")

	// Too many wrong ones lock it, also for the right one.
	for range 4 {
		a.web(bob, post, "/api/web/second/off", body{"code": "000000"})
	}
	a.does(bob, post, "/second/off", body{"code": renewed[0]}, http.StatusTooManyRequests, "Too many")
	a.srv.kit.Guard.Succeed("code:" + a.id("bob"))
	a.does(bob, post, "/second/off", body{"code": renewed[0]}, http.StatusNoContent, "")
	if status, out := a.in(a.browser(), "bob"); status != http.StatusOK || out["next"] != nil {
		t.Fatalf("still on: %d %v", status, out)
	}

	// An administrator can turn it off for others.
	setup = a.does(bob, post, "/second/setup", body{"password": "long enough"}, http.StatusOK, "")
	a.does(bob, post, "/second", body{"setup": setup["setup"], "code": a.code(setup["secret"].(string), 0)}, http.StatusOK, "")
	path := "/admin/second/" + a.id("bob")
	a.does(bob, http.MethodDelete, path, nil, http.StatusForbidden, "")
	a.does(bob, get, "/admin/second", nil, http.StatusForbidden, "")
	a.does(admin, get, "/admin/second?id="+a.id("bob")+"&id="+a.id("root"), nil, http.StatusOK, "")
	if of, err := a.srv.pages.second.Of(t.Context(), []string{a.id("bob"), a.id("root")}); err != nil || len(of) != 1 || of[0] != a.id("bob") {
		t.Fatalf("with a second step: %v %v", of, err)
	}
	a.does(admin, http.MethodDelete, path, nil, http.StatusNoContent, "")
	a.does(admin, http.MethodDelete, path, nil, http.StatusConflict, "")
	a.does(admin, http.MethodDelete, "/admin/second/"+a.id("root"), nil, http.StatusBadRequest, "")
}

func TestPasswords(t *testing.T) {
	a := start(t)
	idp := newProvider(t)
	admin, bob := a.admin(), a.browser()
	a.signUp(bob, "bob")
	set := func(mode string, status int, part string) {
		t.Helper()
		a.does(admin, http.MethodPut, "/admin/passwords", body{"mode": mode}, status, part)
	}

	a.does(bob, http.MethodPut, "/admin/passwords", body{"mode": "off"}, http.StatusForbidden, "")
	a.does(bob, get, "/admin/passwords", nil, http.StatusForbidden, "")
	a.does(admin, get, "/admin/passwords", nil, http.StatusOK, a.url+"/login/password")
	set("x", http.StatusBadRequest, "")
	set("hidden", http.StatusConflict, "Add a provider")
	set("off", http.StatusConflict, "your own account")

	form := body{
		"name": "idp", "kind": "oidc", "issuer": idp.url, "client_id": "client", "secret": "secret", "enabled": true,
	}
	a.does(admin, post, "/admin/providers", form, http.StatusNoContent, "")

	// Hidden is only for the eye.
	set("hidden", http.StatusNoContent, "")
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"password":"hidden"`)
	if status, _ := a.in(a.browser(), "bob"); status != http.StatusOK {
		t.Fatalf("hidden: %d", status)
	}

	set("off", http.StatusConflict, "your own account")
	idp.next = body{"sub": "1"}
	a.goes(admin, a.does(admin, post, "/connections/idp", nil, http.StatusOK, "next")["next"].(string), "/account")
	set("off", http.StatusNoContent, "")
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"password":"off"`)
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"signup":""`)
	if status, _ := a.in(a.browser(), "bob"); status != http.StatusNotFound {
		t.Fatalf("off: %d", status)
	}
	if status := a.signUp(a.browser(), "eve"); status != http.StatusNotFound {
		t.Fatalf("sign up: %d", status)
	}
	a.does(a.browser(), post, "/forgot", body{"email": "x@x.example"}, http.StatusNotFound, "turned off")
	a.goes(a.browser(), "/login/pass/idp", "/rooms")

	// The last administrator keeps the way in.
	a.does(admin, http.MethodDelete, "/connections/idp", nil, http.StatusConflict, "only way")
	a.does(admin, http.MethodDelete, "/admin/providers/idp", nil, http.StatusConflict, "No administrator")
	form["enabled"] = false
	a.does(admin, http.MethodPut, "/admin/providers/idp", form, http.StatusConflict, "No administrator")
	a.web(admin, http.MethodPatch, "/api/admin/users/"+a.id("bob"), body{"roles": []string{"admin"}})
	if status, out := a.web(admin, http.MethodPatch, "/api/admin/users/"+a.id("root"), body{"roles": []string{"user"}}); status != http.StatusConflict {
		t.Fatalf("the other one can't sign in: %d %v", status, out)
	}

	// It is still off after a start, unless the file says otherwise.
	if err := a.srv.pages.loadPasswords(context.Background()); err != nil || a.srv.pages.passwordsOn() {
		t.Fatalf("start: %v", err)
	}
	a.srv.pages.passwordsForced = true
	if err := a.srv.pages.loadPasswords(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status, _ := a.in(a.browser(), "bob"); status != http.StatusOK {
		t.Fatalf("forced: %d", status)
	}
}
