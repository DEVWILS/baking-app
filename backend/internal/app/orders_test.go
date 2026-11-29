package app_test

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/devwils/baking-app/backend/internal/config"
)

// User B receives a 404 for user A's order.
func TestCustomersSeeOnlyTheirOwnOrders(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	alice := h.registerClient("alice@example.com")
	bob := h.registerClient("bob@example.com")
	order := alice.checkout("morning-bun", 1)

	r := bob.do(http.MethodGet, "/api/v1/orders/"+order.ID, nil)
	expectStatus(t, r, http.StatusNotFound)
	if r.errorCode(t) != "not_found" {
		t.Fatalf("body: %s", r.body)
	}

	r = bob.do(http.MethodGet, "/api/v1/orders", nil)
	expectStatus(t, r, http.StatusOK)
	if strings.Contains(string(r.body), order.ID) {
		t.Fatal("bob's order list includes alice's order")
	}

	// Alice sees it in both places.
	if got := alice.order(order.ID); got.ID != order.ID {
		t.Fatalf("alice's order: %+v", got)
	}
	r = alice.do(http.MethodGet, "/api/v1/orders", nil)
	expectStatus(t, r, http.StatusOK)
	if !strings.Contains(string(r.body), order.ID) {
		t.Fatal("alice's list is missing her order")
	}

	expectStatus(t, alice.do(http.MethodGet, "/api/v1/orders/not-a-uuid", nil), http.StatusNotFound)
	expectStatus(t, h.newClient().do(http.MethodGet, "/api/v1/orders/"+order.ID, nil), http.StatusUnauthorized)
}

func TestAdminRoutesNeedAdmin(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	customer := h.registerClient("cust@example.com")
	anon := h.newClient()
	routes := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/admin/orders"},
		{http.MethodPatch, "/api/v1/admin/orders/00000000-0000-0000-0000-000000000000/status"},
		{http.MethodGet, "/api/v1/admin/products"},
		{http.MethodPost, "/api/v1/admin/products"},
		{http.MethodPatch, "/api/v1/admin/products/1"},
		{http.MethodPut, "/api/v1/admin/inventory"},
	}
	for _, rt := range routes {
		var body any
		if rt.method != http.MethodGet {
			body = map[string]any{}
		}
		expectStatus(t, anon.do(rt.method, rt.path, body), http.StatusUnauthorized)
		expectStatus(t, customer.do(rt.method, rt.path, body), http.StatusForbidden)
	}
}

// Staff move a paid order one step at a time; anything else is refused.
func TestAdminStatusTransitions(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("buyer@example.com")
	admin := h.adminClient()
	o := c.checkout("sourdough", 1)

	setStatus := func(status string) response {
		return admin.do(http.MethodPatch, "/api/v1/admin/orders/"+o.ID+"/status", map[string]string{"status": status})
	}

	// Staff can't mark an unpaid order as anything.
	for _, s := range []string{"paid", "preparing", "picked_up"} {
		r := setStatus(s)
		expectStatus(t, r, http.StatusConflict)
		if r.errorCode(t) != "illegal_transition" {
			t.Fatalf("body: %s", r.body)
		}
	}

	// Pay through the fake provider's dev endpoint.
	r := c.do(http.MethodPost, "/api/v1/dev/fake-payments/"+o.ID+"/pay", nil)
	expectStatus(t, r, http.StatusOK)
	if got := c.order(o.ID).Status; got != "paid" {
		t.Fatalf("status = %s, want paid", got)
	}

	// No skipping steps, no going back.
	expectStatus(t, setStatus("ready"), http.StatusConflict)
	expectStatus(t, setStatus("picked_up"), http.StatusConflict)
	expectStatus(t, setStatus("expired"), http.StatusConflict)

	for _, s := range []string{"preparing", "ready", "picked_up"} {
		r := setStatus(s)
		expectStatus(t, r, http.StatusOK)
		if !strings.Contains(string(r.body), `"status":"`+s+`"`) {
			t.Fatalf("after %s: %s", s, r.body)
		}
	}
	expectStatus(t, setStatus("preparing"), http.StatusConflict)
	expectStatus(t, setStatus("bogus"), http.StatusBadRequest)
	if got := c.order(o.ID).Status; got != "picked_up" {
		t.Fatalf("final status = %s", got)
	}
}

func TestAdminMenuAndStockEditing(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	admin := h.adminClient()

	r := admin.do(http.MethodPost, "/api/v1/admin/products", map[string]any{
		"slug": "chin-chin", "name": "Chin Chin", "category": "Snacks", "priceMinor": 150000, "accent": "sunrise", "dailyCapacity": 30,
	})
	expectStatus(t, r, http.StatusCreated)
	var created struct {
		Product struct {
			ID int64 `json:"id"`
		} `json:"product"`
	}
	r.decode(t, &created)

	// The new product is on today's menu straight away.
	menu := h.newClient().do(http.MethodGet, "/api/v1/products", nil)
	expectStatus(t, menu, http.StatusOK)
	if !strings.Contains(string(menu.body), `"slug":"chin-chin"`) || !strings.Contains(string(menu.body), `"remaining":30`) {
		t.Fatalf("menu: %s", menu.body)
	}

	expectStatus(t, admin.do(http.MethodPost, "/api/v1/admin/products", map[string]any{
		"slug": "chin-chin", "name": "Again", "category": "Snacks", "priceMinor": 1,
	}), http.StatusConflict)
	expectStatus(t, admin.do(http.MethodPost, "/api/v1/admin/products", map[string]any{
		"slug": "Bad Slug", "name": "X", "category": "Snacks", "priceMinor": 1,
	}), http.StatusBadRequest)
	expectStatus(t, admin.do(http.MethodPost, "/api/v1/admin/products", map[string]any{
		"slug": "neg", "name": "X", "category": "Snacks", "priceMinor": -1,
	}), http.StatusBadRequest)

	// Price change and deactivation.
	path := "/api/v1/admin/products/" + itoa(created.Product.ID)
	expectStatus(t, admin.do(http.MethodPatch, path, map[string]any{"priceMinor": 175000}), http.StatusOK)
	expectStatus(t, admin.do(http.MethodPatch, path, map[string]any{"active": false}), http.StatusOK)
	menu = h.newClient().do(http.MethodGet, "/api/v1/products", nil)
	if strings.Contains(string(menu.body), "chin-chin") {
		t.Fatal("inactive product still on the menu")
	}
	all := admin.do(http.MethodGet, "/api/v1/admin/products", nil)
	expectStatus(t, all, http.StatusOK)
	if !strings.Contains(string(all.body), `"slug":"chin-chin"`) || !strings.Contains(string(all.body), `"priceMinor":175000`) {
		t.Fatalf("admin list: %s", all.body)
	}

	// Stock: capacity can't drop below what customers hold.
	c := h.registerClient("stock@example.com")
	c.checkout("sourdough", 4)
	inv := func(capacity int) response {
		return admin.do(http.MethodPut, "/api/v1/admin/inventory", map[string]any{
			"productId": h.products["sourdough"].ID, "date": h.todayString(), "capacity": capacity,
		})
	}
	r = inv(3)
	expectStatus(t, r, http.StatusConflict)
	if r.errorCode(t) != "capacity_below_reserved" {
		t.Fatalf("body: %s", r.body)
	}
	expectStatus(t, inv(4), http.StatusOK)
	if got := h.stock("sourdough", h.today()); got.Capacity != 4 || got.Reserved != 4 {
		t.Fatalf("stock = %+v", got)
	}
	// Sold out now shows on the menu.
	one := h.newClient().do(http.MethodGet, "/api/v1/products/sourdough", nil)
	expectStatus(t, one, http.StatusOK)
	if !strings.Contains(string(one.body), `"soldOut":true`) {
		t.Fatalf("product: %s", one.body)
	}
}

func TestMenuDates(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.newClient()
	r := c.do(http.MethodGet, "/api/v1/products", nil)
	expectStatus(t, r, http.StatusOK)
	var m struct {
		Date        string   `json:"date"`
		Currency    string   `json:"currency"`
		PickupDates []string `json:"pickupDates"`
		Products    []struct {
			PriceMinor int64 `json:"priceMinor"`
			Remaining  int32 `json:"remaining"`
		} `json:"products"`
	}
	r.decode(t, &m)
	if m.Date != h.todayString() || m.Currency != "NGN" || len(m.PickupDates) != 7 || len(m.Products) != 6 {
		t.Fatalf("menu: %+v", m)
	}
	if m.Products[0].PriceMinor != 250000 || m.Products[0].Remaining != 24 {
		t.Fatalf("first product: %+v", m.Products[0])
	}

	expectStatus(t, c.do(http.MethodGet, "/api/v1/products?date="+url.QueryEscape("next tuesday"), nil), http.StatusBadRequest)
	expectStatus(t, c.do(http.MethodGet, "/api/v1/products?date="+h.today().AddDate(0, 0, 30).Format("2006-01-02"), nil), http.StatusBadRequest)
	expectStatus(t, c.do(http.MethodGet, "/api/v1/products/no-such-bake", nil), http.StatusNotFound)
}

func TestHealthAndErrorShape(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.newClient()
	expectStatus(t, c.do(http.MethodGet, "/healthz", nil), http.StatusOK)
	expectStatus(t, c.do(http.MethodGet, "/readyz", nil), http.StatusOK)

	r := c.do(http.MethodGet, "/api/v1/nope", nil)
	expectStatus(t, r, http.StatusNotFound)
	if r.errorCode(t) != "not_found" {
		t.Fatalf("404 body: %s", r.body)
	}
	r = c.do(http.MethodDelete, "/api/v1/products", nil)
	expectStatus(t, r, http.StatusMethodNotAllowed)
	if r.errorCode(t) != "method_not_allowed" {
		t.Fatalf("405 body: %s", r.body)
	}
	if r.header.Get("X-Request-Id") == "" {
		t.Fatal("missing X-Request-Id")
	}

	h.store.Pool.Close()
	r = c.do(http.MethodGet, "/readyz", nil)
	expectStatus(t, r, http.StatusServiceUnavailable)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
