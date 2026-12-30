package server

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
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

// open follows redirects, and returns the last page.
func (a *app) open(browser *http.Client, method, address string, form url.Values, header http.Header) (int, string, string) {
	a.t.Helper()

	for range 10 {
		if strings.HasPrefix(address, "/") {
			address = a.url + address
		}
		req, _ := http.NewRequestWithContext(a.t.Context(), method, address, strings.NewReader(form.Encode()))
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", a.url)
		}
		for name, values := range header {
			req.Header[name] = values
		}

		resp, err := browser.Do(req)
		if err != nil {
			a.t.Fatal(err)
		}
		page, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		to := resp.Header.Get("Location")
		if to == "" {
			return resp.StatusCode, req.URL.Path, string(page)
		}
		next, _ := req.URL.Parse(to)
		method, address, form, header = http.MethodGet, next.String(), nil, nil
	}

	a.t.Fatal("too many redirects")

	return 0, "", ""
}

// see opens a page and looks at what is on it.
func (a *app) see(browser *http.Client, method, address string, form url.Values, status int, path, text string) string {
	a.t.Helper()

	got, at, page := a.open(browser, method, address, form, nil)
	if got != status || at != path || !strings.Contains(page, text) {
		a.t.Fatalf("%s %s: %d at %s, want %d at %s with %q:\n%s", method, address, got, at, status, path, text, page)
	}

	return page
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

	form := url.Values{
		"kind": {"oidc"}, "name": {"idp"}, "label": {"My <IdP>"}, "issuer": {idp.url}, "client_id": {"client"},
		"secret": {"secret"}, "enabled": {"on"}, "signup": {"on"},
	}
	with := func(changes ...string) url.Values {
		out := url.Values{}
		for name, values := range form {
			out[name] = values
		}
		for i := 0; i < len(changes); i += 2 {
			out.Set(changes[i], changes[i+1])
		}

		return out
	}

	// Only for administrators.
	bob := a.browser()
	a.signUp(bob, "bob")
	a.see(bob, get, "/admin/providers", nil, http.StatusForbidden, "/admin/providers", "")
	a.see(bob, post, "/admin/providers", form, http.StatusForbidden, "/admin/providers", "")
	if _, at, _ := a.open(a.browser(), get, "/admin/providers", nil, nil); at != "/login/" {
		t.Fatalf("went to %s", at)
	}
	if status, _, _ := a.open(admin, post, "/admin/providers", form, http.Header{"Origin": {"https://evil.example"}}); status != http.StatusForbidden {
		t.Fatalf("from another site: %d", status)
	}

	for _, wrong := range []url.Values{
		with("name", "local"), with("name", "A b"), with("issuer", "x"), with("issuer", "http://127.0.0.1:1"),
		with("secret", ""), with("client_id", ""),
	} {
		a.see(admin, post, "/admin/providers", wrong, http.StatusBadRequest, "/admin/providers", "Not saved")
	}
	page := a.see(admin, post, "/admin/providers", form, http.StatusOK, "/admin/providers", a.url+"/login/callback/idp")
	if strings.Contains(page, `"secret"`) && strings.Contains(page, `value="secret"`) {
		t.Fatal("the page has the secret")
	}
	a.see(admin, post, "/admin/providers", form, http.StatusConflict, "/admin/providers", "Not saved")
	a.see(a.browser(), get, "/login/info", nil, http.StatusOK, "/login/info", `/login/pass/idp`)

	all, err := a.srv.providers.All(t.Context())
	if err != nil || len(all) != 1 || strings.Contains(all[0].Secret, "secret") || all[0].Secret == "" {
		t.Fatalf("providers: %+v %v", all, err)
	}

	// A new account, with a name that is free. Nobody gets the account of
	// somebody else through an email address.
	idp.next = map[string]any{"sub": "1", "preferred_username": "bob", "email": "bob@x.example", "email_verified": true}
	ada := a.browser()
	a.see(ada, get, "/login/pass/idp", nil, http.StatusOK, "/welcome", `value="bob"`)
	a.see(ada, get, "/account", nil, http.StatusOK, "/login/", "")
	a.see(ada, post, "/welcome", url.Values{"username": {"BOB"}}, http.StatusConflict, "/welcome", "Somebody else")
	a.see(ada, post, "/welcome", url.Values{"username": {"a da"}}, http.StatusBadRequest, "/welcome", "2 to 64")
	a.see(ada, post, "/welcome", url.Values{"username": {"ada"}}, http.StatusOK, "/welcome", `href="/account"`)
	a.see(ada, get, "/account", nil, http.StatusOK, "/account", "<h1>ada</h1>")
	a.see(ada, post, "/welcome", url.Values{"username": {"again"}}, http.StatusBadRequest, "/welcome", "too long")
	a.see(a.browser(), get, "/welcome", nil, http.StatusBadRequest, "/welcome", "too long")

	// The same one is let in again, and goes on where the login page was.
	_, _, page = a.open(a.browser(), get, "/login/pass/idp", nil,
		http.Header{"Referer": {a.url + "/login/?redirect_path=" + url.QueryEscape("/oauth/authorize?a=b")}})
	if !strings.Contains(page, `href="/oauth/authorize?a=b"`) {
		t.Fatalf("goes on at: %s", page)
	}
	_, _, page = a.open(a.browser(), get, "/login/pass/idp", nil,
		http.Header{"Referer": {a.url + "/login/?redirect_path=" + url.QueryEscape("https://evil.example")}})
	if !strings.Contains(page, `href="/account"`) {
		t.Fatalf("goes on at: %s", page)
	}

	// It is ada's only way in, and no other account can have it.
	a.see(ada, post, "/account/disconnect/idp", nil, http.StatusConflict, "/account/disconnect/idp", "only way")
	a.see(bob, post, "/account/connect/idp", nil, http.StatusConflict, "/login/callback/idp", "another account")

	// bob connects one, signs in with it, and disconnects it.
	idp.next = map[string]any{"sub": "2", "email": "robert@x.example"}
	a.see(bob, post, "/account/connect/idp", nil, http.StatusOK, "/account", "robert@x.example")
	a.see(bob, post, "/account/connect/idp", nil, http.StatusOK, "/account", "robert@x.example")
	other := a.browser()
	a.see(other, get, "/login/pass/idp", nil, http.StatusOK, "/login/callback/idp", "You are signed in")
	a.see(other, get, "/account", nil, http.StatusOK, "/account", "<h1>bob</h1>")
	a.see(bob, post, "/account/disconnect/idp", nil, http.StatusOK, "/account", "/account/connect/idp")
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusOK, "/welcome", "")

	// What was begun on the page of the account doesn't count on the login
	// page.
	req, _ := http.NewRequestWithContext(t.Context(), post, a.url+"/account/connect/idp", nil)
	resp, err := bob.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	a.see(bob, get, "/login/pass/idp", nil, http.StatusOK, "/welcome", "")

	// Not without an account, a domain that is allowed, or a subject.
	a.see(admin, post, "/admin/providers/idp", url.Values{
		"label": {"IdP"}, "client_id": {"client"}, "enabled": {"on"}, "domains": {"@X.example, y.example"},
	}, http.StatusOK, "/admin/providers", "x.example, y.example")
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusForbidden, "/login/callback/idp", "none of them")
	idp.next = map[string]any{"sub": "3", "email": "eve@x.example", "email_verified": true}
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusForbidden, "/login/callback/idp", "No account here")
	idp.next = map[string]any{"email": "bob@x.example", "email_verified": true}
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusBadGateway, "/login/callback/idp", "didn&#39;t work")
	idp.next = nil
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusUnauthorized, "/login/callback/idp", "cancelled at IdP")
	a.see(a.browser(), get, "/login/callback/idp?code=x&state=y", nil, http.StatusUnauthorized, "/login/callback/idp", "too long")

	// Who is disabled stays out.
	idp.next = map[string]any{"sub": "1", "email": "bob@x.example", "email_verified": true}
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusOK, "/login/callback/idp", "You are signed in")
	user, err := a.srv.kit.Users.Store().GetUserByUsername(t.Context(), "ada")
	if err != nil || len(user.Roles) != 1 || user.Roles[0] != "user" || user.Email != "bob@x.example" {
		t.Fatalf("ada: %+v %v", user, err)
	}
	user.Disabled = true
	if err := a.srv.kit.Users.Store().UpdateUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusForbidden, "/login/callback/idp", "disabled")

	// Off, and gone.
	a.see(admin, post, "/admin/providers/idp", url.Values{"client_id": {"client"}}, http.StatusOK, "/admin/providers", "· off")
	a.see(a.browser(), get, "/login/pass/idp", nil, http.StatusNotFound, "/login/pass/idp", "")
	a.see(admin, post, "/admin/providers/idp/delete", nil, http.StatusOK, "/admin/providers", "")
	a.see(admin, post, "/admin/providers/idp/delete", nil, http.StatusNotFound, "/admin/providers/idp/delete", "")
}

func TestGitHub(t *testing.T) {
	a := start(t)
	hub := newProvider(t)
	hub.next = map[string]any{"id": 583231, "login": "mona", "email": nil}

	a.see(a.admin(), post, "/admin/providers", url.Values{
		"kind": {"github"}, "name": {"github"}, "issuer": {hub.url}, "client_id": {"client"}, "secret": {"secret"},
		"enabled": {"on"}, "signup": {"on"}, "domains": {"x.example"},
	}, http.StatusOK, "/admin/providers", "GitHub")

	browser := a.browser()
	a.see(browser, get, "/login/pass/github", nil, http.StatusOK, "/welcome", `value="mona"`)
	a.see(browser, post, "/welcome", url.Values{"username": {"mona"}}, http.StatusOK, "/welcome", "You are signed in")
	a.see(browser, get, "/account", nil, http.StatusOK, "/account", "mona@x.example")

	found, err := a.srv.providers.Connections(t.Context(), a.id("mona"))
	if err != nil || fmt.Sprint(found) != "[{github GitHub mona true}]" {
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
