package app_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/checkout"
	"github.com/devwils/baking-app/backend/internal/config"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
)

// Fifty concurrent checkouts against ten units of stock sell exactly ten
// and oversell none.
func TestConcurrentCheckoutsNeverOversell(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	ctx := context.Background()
	h.setStock("sourdough", h.today(), 10)

	const buyers = 50
	users := make([]db.User, buyers)
	for i := range users {
		u, err := h.store.CreateUser(ctx, db.CreateUserParams{
			Email: fmt.Sprintf("buyer%d@example.com", i), PasswordHash: "unused", Name: "Buyer", Role: auth.RoleCustomer,
		})
		if err != nil {
			t.Fatal(err)
		}
		users[i] = u
	}

	var (
		wg       sync.WaitGroup
		start    = make(chan struct{})
		mu       sync.Mutex
		sold     int
		soldOut  int
		otherErr []error
	)
	for _, u := range users {
		wg.Add(1)
		go func(u db.User) {
			defer wg.Done()
			<-start
			_, err := h.app.Checkout.Checkout(ctx, u, checkout.Input{
				Items:      []checkout.ItemInput{{ProductID: h.products["sourdough"].ID, Quantity: 1}},
				PickupDate: h.todayString(),
			})
			mu.Lock()
			defer mu.Unlock()
			var apiErr *httpx.Error
			switch {
			case err == nil:
				sold++
			case errors.As(err, &apiErr) && apiErr.Code == "sold_out":
				soldOut++
			default:
				otherErr = append(otherErr, err)
			}
		}(u)
	}
	close(start)
	wg.Wait()

	if len(otherErr) > 0 {
		t.Fatalf("unexpected errors: %v", otherErr)
	}
	if sold != 10 || soldOut != 40 {
		t.Fatalf("sold %d and refused %d; want 10 and 40", sold, soldOut)
	}
	if inv := h.stock("sourdough", h.today()); inv.Reserved != 10 {
		t.Fatalf("reserved = %d, want 10", inv.Reserved)
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM orders"); n != 10 {
		t.Fatalf("orders = %d, want 10", n)
	}
}

// The server prices the cart from the database and copies names and
// prices onto the order.
func TestCheckoutPricesFromDatabase(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("pricing@example.com")

	r := c.do(http.MethodPost, "/api/v1/checkout", map[string]any{
		"items": []map[string]any{
			{"productId": h.products["morning-bun"].ID, "quantity": 2},
			{"productId": h.products["sourdough"].ID, "quantity": 1},
			{"productId": h.products["morning-bun"].ID, "quantity": 1}, // merged with the first line
		},
		"pickupDate": h.todayString(),
	})
	expectStatus(t, r, http.StatusCreated)
	var out struct {
		Order orderJSON `json:"order"`
	}
	r.decode(t, &out)
	o := out.Order

	want := 3*h.products["morning-bun"].PriceMinor + h.products["sourdough"].PriceMinor
	if o.TotalMinor != want {
		t.Fatalf("total = %d, want %d", o.TotalMinor, want)
	}
	if o.Status != "pending_payment" || o.Currency != "NGN" || len(o.Items) != 2 {
		t.Fatalf("unexpected order: %+v", o)
	}
	if o.Payment == nil || o.Payment.AccessCode != "acc_"+o.Reference || o.Payment.Provider != "paystack" {
		t.Fatalf("payment details missing: %+v", o.Payment)
	}
	if inv := h.stock("morning-bun", h.today()); inv.Reserved != 3 {
		t.Fatalf("morning-bun reserved = %d, want 3", inv.Reserved)
	}
}

func TestCheckoutRejectsBadCarts(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("bad@example.com")
	bun := h.products["morning-bun"].ID
	tomorrowPlusWeek := h.today().AddDate(0, 0, 7).Format("2006-01-02")
	yesterday := h.today().AddDate(0, 0, -1).Format("2006-01-02")

	cases := []struct {
		name   string
		body   any
		status int
		code   string
	}{
		{"empty basket", map[string]any{"items": []any{}, "pickupDate": h.todayString()}, 400, "invalid_request"},
		{"zero quantity", map[string]any{"items": []any{map[string]any{"productId": bun, "quantity": 0}}, "pickupDate": h.todayString()}, 400, "invalid_request"},
		{"huge quantity", map[string]any{"items": []any{map[string]any{"productId": bun, "quantity": 1000000}}, "pickupDate": h.todayString()}, 400, "invalid_request"},
		{"unknown product", map[string]any{"items": []any{map[string]any{"productId": 999999, "quantity": 1}}, "pickupDate": h.todayString()}, 409, "product_unavailable"},
		{"past date", map[string]any{"items": []any{map[string]any{"productId": bun, "quantity": 1}}, "pickupDate": yesterday}, 400, "invalid_pickup_date"},
		{"beyond window", map[string]any{"items": []any{map[string]any{"productId": bun, "quantity": 1}}, "pickupDate": tomorrowPlusWeek}, 400, "invalid_pickup_date"},
		{"client price ignored as unknown field", map[string]any{"items": []any{map[string]any{"productId": bun, "quantity": 1, "price": 1}}, "pickupDate": h.todayString()}, 400, "invalid_json"},
		{"sold out", map[string]any{"items": []any{map[string]any{"productId": h.products["chocolate-cake"].ID, "quantity": 7}}, "pickupDate": h.todayString()}, 409, "sold_out"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := c.do(http.MethodPost, "/api/v1/checkout", tc.body)
			expectStatus(t, r, tc.status)
			if code := r.errorCode(t); code != tc.code {
				t.Fatalf("code = %q, want %q", code, tc.code)
			}
		})
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM orders"); n != 0 {
		t.Fatalf("orders = %d, want 0", n)
	}
	if n := countRows(t, h.store, "SELECT COALESCE(sum(reserved), 0)::int FROM inventory"); n != 0 {
		t.Fatalf("reserved stock = %d, want 0", n)
	}
}

func TestCheckoutRequiresLogin(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	r := h.newClient().do(http.MethodPost, "/api/v1/checkout", map[string]any{"items": []any{}, "pickupDate": h.todayString()})
	expectStatus(t, r, http.StatusUnauthorized)
}

// If Paystack cannot start the payment, nothing stays reserved.
func TestCheckoutReleasesStockWhenPaymentCannotStart(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("down@example.com")
	h.paystack.setFailInit(true)

	r := c.do(http.MethodPost, "/api/v1/checkout", map[string]any{
		"items":      []map[string]any{{"productId": h.products["focaccia"].ID, "quantity": 2}},
		"pickupDate": h.todayString(),
	})
	expectStatus(t, r, http.StatusBadGateway)
	if code := r.errorCode(t); code != "payment_unavailable" {
		t.Fatalf("code = %q", code)
	}
	if inv := h.stock("focaccia", h.today()); inv.Reserved != 0 {
		t.Fatalf("reserved = %d, want 0", inv.Reserved)
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM orders WHERE status = 'expired'"); n != 1 {
		t.Fatalf("expired orders = %d, want 1", n)
	}
}
