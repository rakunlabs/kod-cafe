package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// provider is one with OpenID Connect that lets everybody in as who is next.
// Its paths for GitHub are there too.
type provider struct {
	url  string
	next map[string]any
}

func newProvider(t *testing.T) *provider {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	p := &provider{}
	nonce := ""
	mux := http.NewServeMux()
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	p.url = ts.URL

	answer := func(w http.ResponseWriter, body any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	}
	enter := func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		nonce = q.Get("nonce")
		back := url.Values{"code": {"code"}, "state": {q.Get("state")}}
		if p.next == nil {
			back = url.Values{"error": {"access_denied"}, "state": {q.Get("state")}}
		}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	}
	mux.HandleFunc("/authorize", enter)
	mux.HandleFunc("/login/oauth/authorize", enter)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]string{
			"issuer": p.url, "authorization_endpoint": p.url + "/authorize", "token_endpoint": p.url + "/token",
			"jwks_uri": p.url + "/keys",
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, map[string]any{"keys": []any{map[string]string{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "1",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if id, secret, _ := r.BasicAuth(); id != "client" || secret != "secret" || r.FormValue("code_verifier") == "" {
			http.Error(w, "{}", http.StatusUnauthorized)

			return
		}

		claims := map[string]any{"iss": p.url, "aud": "client", "nonce": nonce, "exp": time.Now().Add(time.Minute).Unix()}
		for name, value := range p.next {
			claims[name] = value
		}
		body, _ := json.Marshal(claims)
		signed := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"1"}`)) + "." +
			base64.RawURLEncoding.EncodeToString(body)
		sum := sha256.Sum256([]byte(signed))
		signature, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		answer(w, map[string]string{
			"access_token": "token", "id_token": signed + "." + base64.RawURLEncoding.EncodeToString(signature),
		})
	})
	mux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != "client" || r.FormValue("client_secret") != "secret" {
			answer(w, map[string]string{"error": "incorrect_client_credentials"})

			return
		}
		answer(w, map[string]string{"access_token": "token"})
	})
	mux.HandleFunc("/api/v3/user", func(w http.ResponseWriter, _ *http.Request) { answer(w, p.next) })
	mux.HandleFunc("/api/v3/user/emails", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer token" {
			http.Error(w, "{}", http.StatusUnauthorized)

			return
		}
		answer(w, []map[string]any{
			{"email": "old@x.example", "verified": true, "primary": false},
			{"email": "Mona@x.example", "verified": true, "primary": true},
		})
	})

	return p
}

// leads follows redirects as far as a page, and returns its address.
func (a *app) leads(browser *http.Client, address string) string {
	a.t.Helper()

	for range 10 {
		if strings.HasPrefix(address, "/") {
			address = a.url + address
		}
		req, _ := http.NewRequestWithContext(a.t.Context(), http.MethodGet, address, nil)
		if strings.HasPrefix(address, a.url) && (!strings.HasPrefix(req.URL.Path, "/login/") || req.URL.Path == codePage) && !strings.HasPrefix(req.URL.Path, "/oauth/") {
			return req.URL.RequestURI()
		}

		resp, err := browser.Do(req)
		if err != nil {
			a.t.Fatal(err)
		}
		_ = resp.Body.Close()

		to := resp.Header.Get("Location")
		if to == "" {
			return fmt.Sprintf("%d at %s", resp.StatusCode, req.URL.Path)
		}
		next, _ := req.URL.Parse(to)
		address = next.String()
	}

	a.t.Fatal("too many redirects")

	return ""
}

func (a *app) goes(browser *http.Client, address, to string) {
	a.t.Helper()

	if got := a.leads(browser, address); got != to {
		a.t.Fatalf("%s leads to %s, want %s", address, got, to)
	}
}

// name is who is signed in.
func (a *app) name(browser *http.Client) string {
	a.t.Helper()

	_, out := a.web(browser, http.MethodGet, "/api/account", nil)
	name, _ := out["username"].(string)

	return name
}

func (a *app) admin() *http.Client {
	a.t.Helper()

	browser := a.browser()
	resp, err := browser.Post(a.url+"/login/pass/local", "application/json",
		strings.NewReader(`{"username":"root","password":"long enough"}`))
	if err != nil {
		a.t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		a.t.Fatalf("admin: %d", resp.StatusCode)
	}

	return browser
}

const (
	get  = http.MethodGet
	post = http.MethodPost
)

func TestProviders(t *testing.T) {
	a := start(t)
	idp := newProvider(t)
	admin := a.admin()

	with := func(changes body) body {
		out := body{
			"name": "idp", "label": "My <IdP>", "kind": "oidc", "issuer": idp.url, "client_id": "client",
			"secret": "secret", "enabled": true, "signup": true,
		}
		for name, value := range changes {
			out[name] = value
		}

		return out
	}

	// Only for administrators, and only from the own pages.
	bob := a.browser()
	a.signUp(bob, "bob")
	a.does(bob, get, "/admin/providers", nil, http.StatusForbidden, "")
	a.does(bob, post, "/admin/providers", with(nil), http.StatusForbidden, "")
	a.does(a.browser(), get, "/admin/providers", nil, http.StatusUnauthorized, "")
	req, _ := http.NewRequestWithContext(t.Context(), post, a.url+"/api/web/admin/providers", strings.NewReader("{}"))
	req.Header.Set("Origin", "https://evil.example")
	resp, err := admin.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("from another site: %d", resp.StatusCode)
	}

	for _, wrong := range []body{
		{"name": "local"}, {"name": "A b"}, {"issuer": "x"}, {"issuer": "http://127.0.0.1:1"}, {"kind": "x"},
		{"secret": ""}, {"client_id": ""},
	} {
		a.does(admin, post, "/admin/providers", with(wrong), http.StatusBadRequest, "Not saved")
	}
	a.does(admin, post, "/admin/providers", with(nil), http.StatusNoContent, "")
	out := a.does(admin, get, "/admin/providers", nil, http.StatusOK, a.url+"/login/callback/idp")
	if strings.Contains(fmt.Sprint(out), "secret:") {
		t.Fatalf("the secret is in %v", out)
	}
	a.does(admin, post, "/admin/providers", with(nil), http.StatusConflict, "Not saved")
	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"name":"idp"`)

	all, err := a.srv.providers.All(t.Context())
	if err != nil || len(all) != 1 || strings.Contains(all[0].Secret, "secret") || all[0].Secret == "" {
		t.Fatalf("providers: %+v %v", all, err)
	}

	// A new account, with a name that is free. Nobody gets the account of
	// somebody else through an email address.
	in, problem := "/login/pass/idp", func(why string) string { return "/login?problem=" + why + "&provider=idp" }
	user := func(name string) body { return body{"username": name} }
	idp.next = map[string]any{"sub": "1", "preferred_username": "bob", "email": "bob@x.example", "email_verified": true}
	ada := a.browser()
	a.goes(ada, in, "/welcome")
	a.does(ada, get, "/welcome", nil, http.StatusOK, `"username":"bob"`)
	if name := a.name(ada); name != "" {
		t.Fatalf("signed in as %s", name)
	}
	a.does(ada, post, "/welcome", user("BOB"), http.StatusConflict, "Somebody else")
	a.does(ada, post, "/welcome", user("a da"), http.StatusBadRequest, "sername")
	a.does(ada, post, "/welcome", user("ada"), http.StatusOK, `"next":"/rooms"`)
	if name := a.name(ada); name != "ada" {
		t.Fatalf("signed in as %q", name)
	}
	a.does(ada, post, "/welcome", user("again"), http.StatusGone, "too long")
	a.does(a.browser(), get, "/welcome", nil, http.StatusGone, "too long")

	// The same one is let in again, and goes on where the login page was.
	a.goes(a.browser(), in+"?next="+url.QueryEscape("/account?a=b"), "/account?a=b")
	a.goes(a.browser(), in+"?next="+url.QueryEscape("https://evil.example"), "/rooms")
	a.goes(a.browser(), in+"?next="+url.QueryEscape("//evil.example"), "/rooms")

	// It is ada's only way in, and no other account can have it.
	connect := func(browser *http.Client, to string) {
		t.Helper()
		next := a.does(browser, post, "/connections/idp", nil, http.StatusOK, "next")["next"].(string)
		a.goes(browser, next, to)
	}
	a.does(ada, http.MethodDelete, "/connections/idp", nil, http.StatusConflict, "only way")
	connect(bob, "/account?problem=taken&provider=idp")

	// bob connects one, signs in with it, and disconnects it.
	idp.next = map[string]any{"sub": "2", "email": "robert@x.example"}
	connect(bob, "/account")
	connect(bob, "/account")
	a.does(bob, get, "/connections", nil, http.StatusOK, "robert@x.example")
	other := a.browser()
	a.goes(other, in, "/rooms")
	if name := a.name(other); name != "bob" {
		t.Fatalf("signed in as %q", name)
	}
	a.does(bob, http.MethodDelete, "/connections/idp", nil, http.StatusNoContent, "")
	a.goes(a.browser(), in, "/welcome")

	// What was begun on the page of the account doesn't count on the login
	// page, or for somebody else.
	a.does(bob, post, "/connections/idp", nil, http.StatusOK, "next")
	a.goes(bob, in, "/welcome")
	next := a.does(bob, post, "/connections/idp", nil, http.StatusOK, "next")["next"].(string)
	if status, _ := a.web(bob, post, "/logout", nil); status != http.StatusNoContent {
		t.Fatalf("sign out: %d", status)
	}
	a.goes(bob, next, problem("signed_out"))

	// Not without an account, a domain that is allowed, or a subject.
	a.does(admin, http.MethodPut, "/admin/providers/idp", body{
		"label": "IdP", "client_id": "client", "enabled": true, "domains": []string{"@X.example", "y.example"},
	}, http.StatusNoContent, "")
	a.goes(a.browser(), in, problem("domain"))
	idp.next = map[string]any{"sub": "3", "email": "eve@x.example", "email_verified": true}
	a.goes(a.browser(), in+"?next=/account", problem("no_account")+"&redirect_path=%2Faccount")
	idp.next = map[string]any{"email": "bob@x.example", "email_verified": true}
	a.goes(a.browser(), in, problem("failed"))
	idp.next = nil
	a.goes(a.browser(), in, problem("cancelled"))
	a.goes(a.browser(), "/login/callback/idp?code=x&state=y", problem("late"))

	// Who is disabled stays out.
	idp.next = map[string]any{"sub": "1", "email": "bob@x.example", "email_verified": true}
	a.goes(a.browser(), in, "/rooms")
	found, err := a.srv.kit.Users.Store().GetUserByUsername(t.Context(), "ada")
	if err != nil || len(found.Roles) != 1 || found.Roles[0] != "user" || found.Email != "bob@x.example" {
		t.Fatalf("ada: %+v %v", found, err)
	}
	found.Disabled = true
	if err := a.srv.kit.Users.Store().UpdateUser(t.Context(), found); err != nil {
		t.Fatal(err)
	}
	a.goes(a.browser(), in, problem("disabled"))

	// Off, and gone.
	a.does(admin, http.MethodPut, "/admin/providers/idp", body{"client_id": "client"}, http.StatusNoContent, "")
	a.goes(a.browser(), in, "404 at "+in)
	a.does(admin, http.MethodDelete, "/admin/providers/idp", nil, http.StatusNoContent, "")
	a.does(admin, http.MethodDelete, "/admin/providers/idp", nil, http.StatusNotFound, "")
}

func TestGitHub(t *testing.T) {
	a := start(t)
	hub := newProvider(t)
	hub.next = map[string]any{"id": 583231, "login": "mona", "email": nil}

	a.does(a.admin(), post, "/admin/providers", map[string]any{
		"kind": "github", "name": "github", "label": "GitHub", "issuer": hub.url, "client_id": "client",
		"secret": "secret", "enabled": true, "signup": true, "domains": []string{"x.example"},
	}, http.StatusNoContent, "")

	a.does(a.browser(), get, "/info", nil, http.StatusOK, `"brand":"github"`)
	browser := a.browser()
	a.goes(browser, "/login/pass/github", "/welcome")
	a.does(browser, get, "/welcome", nil, http.StatusOK, `"username":"mona"`)
	a.does(browser, post, "/welcome", map[string]any{"username": "mona"}, http.StatusOK, "next")
	if _, out := a.web(browser, get, "/api/account", nil); out["email"] != "mona@x.example" {
		t.Fatalf("account: %v", out)
	}

	found, err := a.srv.providers.Connections(t.Context(), a.id("mona"))
	if err != nil || fmt.Sprint(found) != "[{github GitHub github mona true}]" {
		t.Fatalf("connections: %v %v", found, err)
	}
}

func (a *app) id(name string) string {
	a.t.Helper()

	user, err := a.srv.kit.Users.Store().GetUserByUsername(a.t.Context(), name)
	if err != nil {
		a.t.Fatal(err)
	}

	return user.ID
}
