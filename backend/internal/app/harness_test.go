package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/devwils/baking-app/backend/internal/app"
	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/config"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/payments"
	"github.com/devwils/baking-app/backend/internal/payments/fake"
	"github.com/devwils/baking-app/backend/internal/payments/paystack"
	"github.com/devwils/baking-app/backend/internal/seed"
	"github.com/devwils/baking-app/backend/internal/testutil"
)

const (
	testOrigin        = "http://localhost:5173"
	testWebhookSecret = "whsec_test_signing_secret"
	testSecretKey     = "sk_test_harness"
	testPassword      = "correct-horse-battery"
)

// clock is a settable time source shared by the app and the test.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type harness struct {
	t        *testing.T
	app      *app.App
	srv      *httptest.Server
	store    *db.Store
	clock    *clock
	paystack *paystackAPI
	fake     *fake.Provider
	products map[string]db.Product
}

type harnessOpts struct {
	provider   string // paystack (default) or fake
	rateLimits *app.RateLimits
	// noWebhookSecret leaves PAYSTACK_WEBHOOK_SECRET unset, like an account
	// whose dashboard offers no signing secret.
	noWebhookSecret bool
}

func newHarness(t *testing.T, opts harnessOpts) *harness {
	t.Helper()
	store := testutil.NewStore(t)
	lagos, err := time.LoadLocation("Africa/Lagos")
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, store: store, clock: &clock{t: time.Now()}}

	cfg := config.Config{
		Env:                   config.EnvTest,
		AllowedOrigins:        []string{testOrigin},
		AppBaseURL:            testOrigin,
		CookieSecure:          true,
		BakeryLocation:        lagos,
		Currency:              "NGN",
		PickupWindowDays:      7,
		PaymentWindow:         30 * time.Minute,
		SweepInterval:         time.Minute,
		PaymentProvider:       config.ProviderPaystack,
		PaystackSecretKey:     testSecretKey,
		PaystackWebhookSecret: testWebhookSecret,
	}
	if opts.noWebhookSecret {
		cfg.PaystackWebhookSecret = ""
	}

	var provider payments.Provider
	if opts.provider == config.ProviderFake {
		cfg.PaymentProvider = config.ProviderFake
		h.fake = fake.New()
		provider = h.fake
	} else {
		h.paystack = newPaystackAPI(t)
		provider = paystack.NewClient(testSecretKey, h.paystack.srv.URL)
	}

	limits := opts.rateLimits
	if limits == nil {
		// Generous limits so tests that make many requests are not
		// throttled; the rate-limit test sets its own.
		limits = &app.RateLimits{AuthEvery: time.Millisecond, AuthBurst: 1000, CheckoutEvery: time.Millisecond, CheckoutBurst: 1000}
	}
	h.app = app.New(app.Deps{
		Config: cfg, Store: store, Provider: provider, Logger: testutil.Logger(),
		RateLimits: limits, Now: h.clock.Now,
	})
	h.srv = httptest.NewTLSServer(h.app.Handler)
	t.Cleanup(h.srv.Close)

	ctx := context.Background()
	if err := seed.Run(ctx, store, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Menu.OpenBakeDays(ctx); err != nil {
		t.Fatal(err)
	}
	h.products = map[string]db.Product{}
	for _, p := range seed.Products {
		row, err := store.GetMenuProduct(ctx, db.GetMenuProductParams{BakeDate: h.today(), Slug: p.Slug})
		if err != nil {
			t.Fatal(err)
		}
		full, err := store.GetProduct(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		h.products[p.Slug] = full
	}
	return h
}

func (h *harness) today() time.Time { return h.app.Calendar.Today() }

func (h *harness) todayString() string { return bakery.FormatDate(h.today()) }

// setStock fixes one product's capacity for a day.
func (h *harness) setStock(slug string, day time.Time, capacity int32) {
	h.t.Helper()
	if _, err := h.store.SetInventoryCapacity(context.Background(), db.SetInventoryCapacityParams{
		ProductID: h.products[slug].ID, BakeDate: day, Capacity: capacity,
	}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) stock(slug string, day time.Time) db.Inventory {
	h.t.Helper()
	inv, err := h.store.GetInventory(context.Background(), db.GetInventoryParams{ProductID: h.products[slug].ID, BakeDate: day})
	if err != nil {
		h.t.Fatal(err)
	}
	return inv
}

// client is a browser-like client with its own cookie jar.
type client struct {
	h    *harness
	http *http.Client
}

func (h *harness) newClient() *client {
	jar, _ := cookiejar.New(nil)
	return &client{h: h, http: &http.Client{Transport: h.srv.Client().Transport, Jar: jar}}
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
}

func (r response) errorCode(t *testing.T) string {
	t.Helper()
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	r.decode(t, &e)
	if e.Message == "" {
		t.Fatalf("error response without a message: %s", r.body)
	}
	return e.Code
}

// do sends a request the way the web app does: JSON body, same-origin
// Origin header on state-changing methods.
func (c *client) do(method, path string, body any) response {
	c.h.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.h.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.h.srv.URL+path, reader)
	if err != nil {
		c.h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", testOrigin)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return response{status: resp.StatusCode, header: resp.Header, body: b}
}

func expectStatus(t *testing.T, r response, want int) {
	t.Helper()
	if r.status != want {
		t.Fatalf("status %d, want %d; body: %s", r.status, want, r.body)
	}
}

// registerClient registers a fresh customer and returns their client.
func (h *harness) registerClient(email string) *client {
	h.t.Helper()
	c := h.newClient()
	r := c.do(http.MethodPost, "/api/v1/auth/register", map[string]string{"email": email, "password": testPassword, "name": "Test " + email})
	expectStatus(h.t, r, http.StatusCreated)
	return c
}

// adminClient creates an admin account and logs it in.
func (h *harness) adminClient() *client {
	h.t.Helper()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.store.CreateUser(context.Background(), db.CreateUserParams{
		Email: "admin@example.com", PasswordHash: hash, Name: "Admin", Role: auth.RoleAdmin,
	}); err != nil {
		h.t.Fatal(err)
	}
	c := h.newClient()
	expectStatus(h.t, c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": testPassword}), http.StatusOK)
	return c
}

type orderJSON struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	PickupDate string `json:"pickupDate"`
	TotalMinor int64  `json:"totalMinor"`
	Currency   string `json:"currency"`
	Reference  string `json:"reference"`
	Items      []struct {
		ProductID      int64  `json:"productId"`
		Name           string `json:"name"`
		UnitPriceMinor int64  `json:"unitPriceMinor"`
		Quantity       int32  `json:"quantity"`
	} `json:"items"`
	Payment *struct {
		Provider   string `json:"provider"`
		Reference  string `json:"reference"`
		AccessCode string `json:"accessCode"`
	} `json:"payment"`
	RefundRequired bool    `json:"refundRequired"`
	NextStatus     *string `json:"nextStatus"`
}

// checkout buys qty of slug for today and returns the pending order.
func (c *client) checkout(slug string, qty int) orderJSON {
	c.h.t.Helper()
	r := c.do(http.MethodPost, "/api/v1/checkout", map[string]any{
		"items":      []map[string]any{{"productId": c.h.products[slug].ID, "quantity": qty}},
		"pickupDate": c.h.todayString(),
	})
	expectStatus(c.h.t, r, http.StatusCreated)
	var out struct {
		Order orderJSON `json:"order"`
	}
	r.decode(c.h.t, &out)
	return out.Order
}

// orderStatus reads an order's status straight from the database. Webhook
// tests use it instead of GET /orders/{id}, which would ask the provider
// itself (verify-on-read) and so test something else.
func (h *harness) orderStatus(id string) string {
	h.t.Helper()
	var status string
	if err := h.store.Pool.QueryRow(context.Background(), "SELECT status FROM orders WHERE id = $1::uuid", id).Scan(&status); err != nil {
		h.t.Fatal(err)
	}
	return status
}

func (c *client) order(id string) orderJSON {
	c.h.t.Helper()
	r := c.do(http.MethodGet, "/api/v1/orders/"+id, nil)
	expectStatus(c.h.t, r, http.StatusOK)
	var out struct {
		Order orderJSON `json:"order"`
	}
	r.decode(c.h.t, &out)
	return out.Order
}

// webhook posts a raw body to the Paystack webhook with the given
// signature header.
func (h *harness) webhook(body []byte, signature string) response {
	h.t.Helper()
	headers := map[string]string{}
	if signature != "" {
		headers[paystack.SignatureHeader] = signature
	}
	return h.webhookWith(body, headers)
}

// webhookWith delivers body with exactly the given signature headers.
func (h *harness) webhookWith(body []byte, headers map[string]string) response {
	h.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/api/v1/webhooks/paystack", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return response{status: resp.StatusCode, header: resp.Header, body: b}
}

// signedWebhook signs body as Paystack would right now.
func (h *harness) signedWebhook(body []byte) response {
	return h.webhook(body, paystack.SignatureHeaderValue(h.clock.Now(), body, testWebhookSecret))
}

// legacySignature signs body the old way: X-Paystack-Signature, keyed with
// the secret key.
func legacySignature(body []byte) string {
	return paystack.LegacySignatureHeaderValue(body, testSecretKey)
}

func chargeSuccess(reference string, amount int64) []byte {
	b, _ := json.Marshal(map[string]any{
		"event": "charge.success",
		"data": map[string]any{
			"id": 4099260516, "reference": reference, "amount": amount, "currency": "NGN", "status": "success",
		},
	})
	return b
}

// paystackAPI is a stand-in for api.paystack.co.
type paystackAPI struct {
	t           *testing.T
	srv         *httptest.Server
	mu          sync.Mutex
	txs         map[string]*paystackTx
	verifyCalls int
	failInit    bool
}

type paystackTx struct {
	amount   int64
	currency string
	status   string
}

func newPaystackAPI(t *testing.T) *paystackAPI {
	p := &paystackAPI{t: t, txs: map[string]*paystackTx{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /transaction/initialize", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testSecretKey {
			http.Error(w, `{"status":false,"message":"Invalid key"}`, http.StatusUnauthorized)
			return
		}
		var body struct {
			Email     string `json:"email"`
			Amount    int64  `json:"amount"`
			Currency  string `json:"currency"`
			Reference string `json:"reference"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Email == "" || body.Amount <= 0 {
			http.Error(w, `{"status":false,"message":"bad request"}`, http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		fail := p.failInit
		if !fail {
			p.txs[body.Reference] = &paystackTx{amount: body.Amount, currency: body.Currency, status: "abandoned"}
		}
		p.mu.Unlock()
		if fail {
			http.Error(w, `{"status":false,"message":"Service unavailable"}`, http.StatusServiceUnavailable)
			return
		}
		writeRaw(w, map[string]any{"status": true, "message": "Authorization URL created", "data": map[string]any{
			"authorization_url": "https://checkout.paystack.com/" + body.Reference,
			"access_code":       "acc_" + body.Reference,
			"reference":         body.Reference,
		}})
	})
	mux.HandleFunc("GET /transaction/verify/{reference}", func(w http.ResponseWriter, r *http.Request) {
		ref := r.PathValue("reference")
		p.mu.Lock()
		p.verifyCalls++
		tx, ok := p.txs[ref]
		var snapshot paystackTx
		if ok {
			snapshot = *tx
		}
		p.mu.Unlock()
		if !ok {
			http.Error(w, `{"status":false,"message":"Transaction reference not found"}`, http.StatusNotFound)
			return
		}
		writeRaw(w, map[string]any{"status": true, "message": "Verification successful", "data": map[string]any{
			"status": snapshot.status, "reference": ref, "amount": snapshot.amount, "currency": snapshot.currency,
			"paid_at": time.Now().UTC().Format(time.RFC3339),
		}})
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func writeRaw(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// pay marks a transaction as successfully paid at Paystack.
func (p *paystackAPI) pay(reference string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if tx, ok := p.txs[reference]; ok {
		tx.status = "success"
	} else {
		p.t.Fatalf("pay: unknown reference %s", reference)
	}
}

func (p *paystackAPI) setAmount(reference string, amount int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.txs[reference].amount = amount
}

func (p *paystackAPI) setFailInit(fail bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failInit = fail
}

func (p *paystackAPI) verifies() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.verifyCalls
}

func countRows(t *testing.T, store *db.Store, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := store.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
