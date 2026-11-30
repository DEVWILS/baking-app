package httpx

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOriginAllowed(t *testing.T) {
	patterns := []string{"http://localhost:5173", "https://crumb-and-hearth-*.vercel.app"}
	cases := map[string]bool{
		"http://localhost:5173":                          true,
		"https://crumb-and-hearth-git-main.vercel.app":   true,
		"https://crumb-and-hearth-abc123.vercel.app":     true,
		"https://crumb-and-hearth-.vercel.app":           false,
		"https://crumb-and-hearth-a.evil.com.vercel.app": false,
		"https://evil.vercel.app":                        false,
		"http://localhost:5174":                          false,
		"null":                                           false,
	}
	for origin, want := range cases {
		if got := OriginAllowed(origin, patterns); got != want {
			t.Errorf("OriginAllowed(%q) = %v, want %v", origin, got, want)
		}
	}
}

func TestDecodeJSON(t *testing.T) {
	type body struct {
		Name string `json:"name"`
	}
	cases := []struct {
		raw, ct, code string
	}{
		{`{"name":"a"}`, "application/json", ""},
		{`{"name":"a"}`, "", ""},
		{`{"name":"a"}`, "text/plain", "unsupported_media_type"},
		{`{"name":"a","extra":1}`, "application/json", "invalid_json"},
		{`{"name":"a"}{"name":"b"}`, "application/json", "invalid_json"},
		{`{"name":`, "application/json", "invalid_json"},
		{``, "application/json", "invalid_json"},
		{`{"name":5}`, "application/json", "invalid_json"},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.raw))
		if tc.ct != "" {
			r.Header.Set("Content-Type", tc.ct)
		}
		var b body
		err := DecodeJSON(r, &b)
		code := ""
		if e, ok := err.(*Error); ok {
			code = e.Code
		} else if err != nil {
			t.Fatalf("%q: non-API error %v", tc.raw, err)
		}
		if code != tc.code {
			t.Errorf("%q (%s): code %q, want %q", tc.raw, tc.ct, code, tc.code)
		}
	}
}

func TestRateLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewRateLimiter(time.Second, 2)
	l.now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		if ok, _ := l.Allow("1.2.3.4"); !ok {
			t.Fatalf("request %d refused", i)
		}
	}
	ok, wait := l.Allow("1.2.3.4")
	if ok || wait <= 0 {
		t.Fatalf("third request: ok=%v wait=%v", ok, wait)
	}
	if ok, _ := l.Allow("5.6.7.8"); !ok {
		t.Fatal("another client was throttled")
	}
	now = now.Add(time.Second)
	if ok, _ := l.Allow("1.2.3.4"); !ok {
		t.Fatal("bucket did not refill")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	// The client wrote the first entry itself; two proxies appended theirs.
	r.Header.Set("X-Forwarded-For", "198.51.100.66, 203.0.113.9")
	r.Header.Add("X-Forwarded-For", "10.0.0.2")
	cases := map[int]string{
		0: "10.0.0.1",      // no trusted proxy: the TCP peer
		1: "10.0.0.2",      // one proxy: the address it saw
		2: "203.0.113.9",   // two proxies: the address the outer one saw
		9: "198.51.100.66", // fewer entries than proxies: the leftmost
	}
	for hops, want := range cases {
		if got := ClientIP(r, hops); got != want {
			t.Errorf("ClientIP(hops=%d) = %s, want %s", hops, got, want)
		}
	}

	// Whatever the client puts in front can never be picked over what the
	// trusted proxies appended.
	r.Header.Set("X-Forwarded-For", "192.0.2.1, 192.0.2.2, 203.0.113.9")
	if got := ClientIP(r, 1); got != "203.0.113.9" {
		t.Errorf("forged prefix: got %s", got)
	}
	// An entry that is not an address falls back to the TCP peer.
	r.Header.Set("X-Forwarded-For", "not-an-ip")
	if got := ClientIP(r, 1); got != "10.0.0.1" {
		t.Errorf("garbage entry: got %s", got)
	}
}

func TestCheckOriginSkipsSafeMethodsAndWebhooks(t *testing.T) {
	h := CheckOrigin([]string{"https://app.example"}, "/api/v1/webhooks/")(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	cases := []struct {
		method, path, origin string
		want                 int
	}{
		{http.MethodGet, "/api/v1/products", "https://evil.example", http.StatusNoContent},
		{http.MethodPost, "/api/v1/webhooks/paystack", "https://evil.example", http.StatusNoContent},
		{http.MethodPost, "/api/v1/checkout", "https://evil.example", http.StatusForbidden},
		{http.MethodPost, "/api/v1/checkout", "https://app.example", http.StatusNoContent},
		{http.MethodPost, "/api/v1/checkout", "", http.StatusNoContent},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s from %q: %d, want %d", tc.method, tc.path, tc.origin, w.Code, tc.want)
		}
	}
}

func TestWriteErrorWhenTheClientHangsUp(t *testing.T) {
	queryErr := fmt.Errorf("list menu: %w", context.Canceled)

	// The browser went away mid-request: not a server fault.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil).WithContext(ctx)
	w := httptest.NewRecorder()
	WriteError(w, r, queryErr)
	if w.Code != StatusClientClosedRequest {
		t.Errorf("client hung up: status = %d, want %d", w.Code, StatusClientClosedRequest)
	}

	// The same error while the client is still waiting is a real failure.
	r = httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
	w = httptest.NewRecorder()
	WriteError(w, r, queryErr)
	if w.Code != http.StatusInternalServerError {
		t.Errorf("client still waiting: status = %d, want 500", w.Code)
	}
}
