package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/devwils/baking-app/backend/internal/app"
	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/db"
)

func TestRegisterLoginLogout(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.newClient()

	r := c.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email": "  Ada@Example.com ", "password": testPassword, "name": "Ada",
	})
	expectStatus(t, r, http.StatusCreated)

	// The session cookie carries the flags the plan requires.
	cookie := sessionCookie(t, r)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie flags: HttpOnly=%v Secure=%v SameSite=%v", cookie.HttpOnly, cookie.Secure, cookie.SameSite)
	}
	if cookie.MaxAge != int(auth.SessionTTL.Seconds()) {
		t.Fatalf("cookie MaxAge = %d", cookie.MaxAge)
	}
	if cookie.Path != "/" || len(cookie.Value) < 40 {
		t.Fatalf("cookie path/value: %q %d", cookie.Path, len(cookie.Value))
	}
	// Only the token's hash is stored.
	if n := countRows(t, h.store, "SELECT count(*) FROM sessions WHERE token_hash = $1::bytea", []byte(cookie.Value)); n != 0 {
		t.Fatal("the raw session token was stored")
	}

	me := c.do(http.MethodGet, "/api/v1/auth/me", nil)
	expectStatus(t, me, http.StatusOK)
	if !strings.Contains(string(me.body), `"email":"ada@example.com"`) || !strings.Contains(string(me.body), `"role":"customer"`) {
		t.Fatalf("me: %s", me.body)
	}
	if strings.Contains(string(me.body), "password") {
		t.Fatal("me leaks password data")
	}

	expectStatus(t, c.do(http.MethodPost, "/api/v1/auth/logout", nil), http.StatusNoContent)
	expectStatus(t, c.do(http.MethodGet, "/api/v1/auth/me", nil), http.StatusUnauthorized)

	// The old token is revoked server-side, not just forgotten by the
	// browser.
	replay := h.newClient()
	replay.http.Jar.SetCookies(mustURL(t, h.srv.URL), []*http.Cookie{cookie})
	expectStatus(t, replay.do(http.MethodGet, "/api/v1/auth/me", nil), http.StatusUnauthorized)
	if n := countRows(t, h.store, "SELECT count(*) FROM sessions"); n != 0 {
		t.Fatalf("sessions after logout = %d", n)
	}

	// Log back in, with the email in a different case.
	expectStatus(t, c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "ADA@example.com", "password": testPassword}), http.StatusOK)
	expectStatus(t, c.do(http.MethodGet, "/api/v1/auth/me", nil), http.StatusOK)
}

func TestRegisterValidation(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.registerClient("taken@example.com")
	cases := []struct {
		name string
		body map[string]string
		code string
	}{
		{"duplicate email in another case", map[string]string{"email": "TAKEN@example.com", "password": testPassword, "name": "X"}, "email_taken"},
		{"bad email", map[string]string{"email": "not-an-email", "password": testPassword, "name": "X"}, "invalid_request"},
		{"reserved email ending", map[string]string{"email": "  Someone@Shop.TEST ", "password": testPassword, "name": "X"}, "invalid_request"},
		{"short password", map[string]string{"email": "short@example.com", "password": "1234567", "name": "X"}, "invalid_request"},
		{"missing name", map[string]string{"email": "noname@example.com", "password": testPassword, "name": "  "}, "invalid_request"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := h.newClient().do(http.MethodPost, "/api/v1/auth/register", tc.body)
			if code := r.errorCode(t); code != tc.code {
				t.Fatalf("code = %q, want %q (%s)", code, tc.code, r.body)
			}
		})
	}
}

// The reserved-ending rule is for sign-up only: an account that already
// has such an address (one seeded before the rule, say) still logs in.
func TestLoginAcceptsExistingReservedEmail(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.CreateUser(context.Background(), db.CreateUserParams{
		Email: "old-demo@shop.test", PasswordHash: hash, Name: "Old demo", Role: auth.RoleCustomer,
	}); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, h.newClient().do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "old-demo@shop.test", "password": testPassword}), http.StatusOK)
}

func TestLoginFailures(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	h.registerClient("real@example.com")
	for _, body := range []map[string]string{
		{"email": "real@example.com", "password": "wrong-password"},
		{"email": "ghost@example.com", "password": testPassword},
	} {
		r := h.newClient().do(http.MethodPost, "/api/v1/auth/login", body)
		expectStatus(t, r, http.StatusUnauthorized)
		if code := r.errorCode(t); code != "invalid_credentials" {
			t.Fatalf("code = %q", code)
		}
	}
}

func TestLoginIsRateLimited(t *testing.T) {
	h := newHarness(t, harnessOpts{rateLimits: &app.RateLimits{
		AuthEvery: time.Hour, AuthBurst: 3, CheckoutEvery: time.Hour, CheckoutBurst: 3,
	}})
	c := h.newClient()
	for i := 0; i < 3; i++ {
		expectStatus(t, c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "x@example.com", "password": "nope-nope"}), http.StatusUnauthorized)
	}
	r := c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "x@example.com", "password": "nope-nope"})
	expectStatus(t, r, http.StatusTooManyRequests)
	if r.header.Get("Retry-After") == "" || r.errorCode(t) != "rate_limited" {
		t.Fatalf("429 without Retry-After or code: %v %s", r.header, r.body)
	}
}

// CSRF: a cross-site form post never reaches a handler.
func TestOriginCheck(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/v1/auth/login", strings.NewReader(`{"email":"a@example.com","password":"whatever-pass"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin POST status = %d, want 403", resp.StatusCode)
	}

	req, _ = http.NewRequest(http.MethodPost, h.srv.URL+"/api/v1/auth/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err = h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site POST status = %d, want 403", resp.StatusCode)
	}
}

func TestBodyLimit(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	big := `{"email":"` + strings.Repeat("a", 2<<20) + `","password":"x"}`
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/v1/auth/login", strings.NewReader(big))
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", resp.StatusCode)
	}
}

func sessionCookie(t *testing.T, r response) *http.Cookie {
	t.Helper()
	resp := http.Response{Header: r.header}
	for _, c := range resp.Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatalf("no %s cookie in %v", auth.CookieName, r.header)
	return nil
}
