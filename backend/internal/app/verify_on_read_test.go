package app_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/devwils/baking-app/backend/internal/config"
	"github.com/devwils/baking-app/backend/internal/payments/paystack"
)

// Verify-on-read: when customers view their own pending order, the API asks
// the payment provider itself, so a late or lost webhook does not leave a
// paid order waiting. These tests use the fake provider unless they need
// the real webhook endpoint.

func (c *client) orders() []orderJSON {
	c.h.t.Helper()
	r := c.do(http.MethodGet, "/api/v1/orders", nil)
	expectStatus(c.h.t, r, http.StatusOK)
	var out struct {
		Orders []orderJSON `json:"orders"`
	}
	r.decode(c.h.t, &out)
	return out.Orders
}

func paymentEvents(t *testing.T, h *harness) int {
	t.Helper()
	return countRows(t, h.store, "SELECT count(*) FROM payment_events")
}

// (a) Paid at the provider, no webhook yet: viewing the order marks it paid,
// once, and the webhook that turns up later changes nothing.
func TestVerifyOnReadConfirmsAPaidOrder(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("reader@example.com")
	o := c.checkout("lemon-tart", 2)
	h.fake.Settle(o.Reference, o.TotalMinor, o.Currency)

	got := c.order(o.ID)
	if got.Status != "paid" || got.Payment != nil {
		t.Fatalf("after viewing: %+v", got)
	}
	if n := h.fake.Verifies(); n != 1 {
		t.Fatalf("verify calls = %d, want 1", n)
	}
	if n := countRows(t, h.store, `SELECT count(*) FROM payment_events
		WHERE reference = $1 AND event_type = 'charge.success' AND outcome = 'paid'
		  AND processed_at IS NOT NULL AND payload->>'source' = 'verify-on-read'`, o.Reference); n != 1 {
		t.Fatalf("paid verify-on-read events = %d, want 1", n)
	}
	if n := paymentEvents(t, h); n != 1 {
		t.Fatalf("payment_events = %d, want 1", n)
	}

	// The fake provider's webhook stand-in arrives afterwards.
	r := c.do(http.MethodPost, "/api/v1/dev/fake-payments/"+o.ID+"/pay", nil)
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"duplicate"`) {
		t.Fatalf("later webhook: %s", r.body)
	}
	if n := paymentEvents(t, h); n != 1 {
		t.Fatalf("payment_events after the webhook = %d, want 1", n)
	}
	if n := h.fake.Verifies(); n != 1 {
		t.Fatalf("verify calls after the webhook = %d, want 1", n)
	}
	if got := h.orderStatus(o.ID); got != "paid" {
		t.Fatalf("status = %s, want paid", got)
	}
	if inv := h.stock("lemon-tart", h.today()); inv.Reserved != 2 {
		t.Fatalf("reserved = %d, want 2", inv.Reserved)
	}
}

// (a) The same with Paystack's real webhook endpoint: after verify-on-read
// has marked the order paid, a correctly signed webhook of either style is
// answered as a harmless duplicate and Paystack is not asked again.
func TestVerifyOnReadThenWebhookIsADuplicate(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("late-hook@example.com")
	o := c.checkout("sourdough", 1)
	h.paystack.pay(o.Reference)

	if got := c.order(o.ID).Status; got != "paid" {
		t.Fatalf("status after viewing = %s, want paid", got)
	}
	body := chargeSuccess(o.Reference, o.TotalMinor)
	for name, r := range map[string]response{
		"Paystack-Signature":   h.signedWebhook(body),
		"X-Paystack-Signature": h.webhookWith(body, map[string]string{paystack.LegacySignatureHeader: legacySignature(body)}),
	} {
		expectStatus(t, r, http.StatusOK)
		if !contains(string(r.body), `"outcome":"duplicate"`) {
			t.Fatalf("%s webhook: %s", name, r.body)
		}
	}
	if n := paymentEvents(t, h); n != 1 {
		t.Fatalf("payment_events = %d, want 1", n)
	}
	if n := h.paystack.verifies(); n != 1 {
		t.Fatalf("verify calls = %d, want 1", n)
	}
}

// (b) The provider has no successful payment: nothing is recorded and the
// order stays pending with its payment details.
func TestVerifyOnReadLeavesUnpaidOrdersAlone(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("unpaid@example.com")
	o := c.checkout("focaccia", 1)

	got := c.order(o.ID)
	if got.Status != "pending_payment" || got.Payment == nil {
		t.Fatalf("after viewing: %+v", got)
	}
	if n := h.fake.Verifies(); n != 1 {
		t.Fatalf("verify calls = %d, want 1", n)
	}
	if n := paymentEvents(t, h); n != 0 {
		t.Fatalf("payment_events = %d, want 0", n)
	}
}

// (c) The provider fails: the page still loads, the order stays pending
// and nothing is recorded. Once the provider answers again, the next view
// after the throttle confirms the payment.
func TestVerifyOnReadSurvivesProviderErrors(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("outage@example.com")
	o := c.checkout("focaccia", 1)
	h.fake.Settle(o.Reference, o.TotalMinor, o.Currency)
	h.fake.SetVerifyErr(errors.New("provider unavailable"))

	got := c.order(o.ID) // expects 200
	if got.Status != "pending_payment" || got.Payment == nil {
		t.Fatalf("after a failed verify: %+v", got)
	}
	if n := h.fake.Verifies(); n != 1 {
		t.Fatalf("verify calls = %d, want 1", n)
	}
	if n := paymentEvents(t, h); n != 0 {
		t.Fatalf("payment_events = %d, want 0", n)
	}
	if list := c.orders(); len(list) != 1 || list[0].Status != "pending_payment" {
		t.Fatalf("list after a failed verify: %+v", list)
	}

	h.fake.SetVerifyErr(nil)
	h.clock.Advance(10 * time.Second)
	if got := c.order(o.ID).Status; got != "paid" {
		t.Fatalf("status once the provider recovers = %s, want paid", got)
	}
}

// (d) At most one provider call per order per 10 seconds, even when the page
// polls or several requests land at once; other orders are not held back.
func TestVerifyOnReadIsThrottledPerOrder(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("poller@example.com")
	o := c.checkout("morning-bun", 1)
	other := c.checkout("morning-bun", 1)

	c.order(o.ID)
	h.clock.Advance(9 * time.Second)
	c.order(o.ID)
	if n := h.fake.Verifies(); n != 1 {
		t.Fatalf("verify calls for two views within 10s = %d, want 1", n)
	}
	c.order(other.ID)
	if n := h.fake.Verifies(); n != 2 {
		t.Fatalf("another order was held back: verify calls = %d, want 2", n)
	}
	h.clock.Advance(time.Second)
	c.order(o.ID)
	if n := h.fake.Verifies(); n != 3 {
		t.Fatalf("verify calls after 10s = %d, want 3", n)
	}

	// Ten simultaneous views, once the interval has passed again.
	h.clock.Advance(10 * time.Second)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses []int
	)
	for range 10 {
		wg.Go(func() {
			resp, err := c.http.Get(h.srv.URL + "/api/v1/orders/" + o.ID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				statuses = append(statuses, -1)
				return
			}
			_ = resp.Body.Close()
			statuses = append(statuses, resp.StatusCode)
		})
	}
	wg.Wait()
	for _, s := range statuses {
		if s != http.StatusOK {
			t.Fatalf("concurrent views returned %v", statuses)
		}
	}
	if n := h.fake.Verifies(); n != 4 {
		t.Fatalf("verify calls after 10 concurrent views = %d, want 4", n)
	}
}

// (e) The provider reports a success for the wrong amount or currency: the
// order is not marked paid. The mismatch is recorded, as for a webhook.
func TestVerifyOnReadChecksAmountAndCurrency(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("mismatch@example.com")
	short := c.checkout("sourdough", 1)
	dollars := c.checkout("sourdough", 1)
	h.fake.Settle(short.Reference, short.TotalMinor-100, short.Currency)
	h.fake.Settle(dollars.Reference, dollars.TotalMinor, "USD")

	for _, o := range []orderJSON{short, dollars} {
		if got := c.order(o.ID).Status; got != "pending_payment" {
			t.Fatalf("order %s status = %s, want pending_payment", o.Reference, got)
		}
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM payment_events WHERE outcome = 'amount_mismatch'"); n != 2 {
		t.Fatalf("amount_mismatch events = %d, want 2", n)
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM orders WHERE status = 'paid'"); n != 0 {
		t.Fatalf("paid orders = %d, want 0", n)
	}
}

// (f) Only the owner's pending orders are ever checked: never another
// customer's, an expired one or a paid one.
func TestVerifyOnReadOnlyTouchesTheOwnersPendingOrders(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	ctx := context.Background()
	alice := h.registerClient("alice-owner@example.com")
	bob := h.registerClient("bob-other@example.com")

	// Another customer's order: 404, no provider call, no change.
	mine := alice.checkout("lemon-tart", 1)
	h.fake.Settle(mine.Reference, mine.TotalMinor, mine.Currency)
	expectStatus(t, bob.do(http.MethodGet, "/api/v1/orders/"+mine.ID, nil), http.StatusNotFound)
	if list := bob.orders(); len(list) != 0 {
		t.Fatalf("bob's list: %+v", list)
	}
	if n := h.fake.Verifies(); n != 0 {
		t.Fatalf("verify calls for another customer's order = %d, want 0", n)
	}
	if got := h.orderStatus(mine.ID); got != "pending_payment" {
		t.Fatalf("alice's order changed to %s", got)
	}

	// Expired: left to the refund_required flow, even though it was paid.
	h.clock.Advance(31 * time.Minute)
	h.app.Sweeper.RunOnce(ctx)
	if got := alice.order(mine.ID).Status; got != "expired" {
		t.Fatalf("status = %s, want expired", got)
	}
	alice.orders()
	if n := h.fake.Verifies(); n != 0 {
		t.Fatalf("verify calls for an expired order = %d, want 0", n)
	}
	if n := paymentEvents(t, h); n != 0 {
		t.Fatalf("payment_events = %d, want 0", n)
	}

	// Paid: nothing left to confirm.
	paid := alice.checkout("lemon-tart", 1)
	expectStatus(t, alice.do(http.MethodPost, "/api/v1/dev/fake-payments/"+paid.ID+"/pay", nil), http.StatusOK)
	before := h.fake.Verifies()
	if got := alice.order(paid.ID).Status; got != "paid" {
		t.Fatalf("status = %s, want paid", got)
	}
	alice.orders()
	if n := h.fake.Verifies(); n != before {
		t.Fatalf("verify calls for a paid order: %d more, want 0", n-before)
	}
}

// (g) The order list checks at most the three newest pending orders per
// request.
func TestVerifyOnReadListChecksAtMostThree(t *testing.T) {
	h := newHarness(t, harnessOpts{provider: config.ProviderFake})
	c := h.registerClient("many@example.com")
	placed := make([]orderJSON, 5)
	for i := range placed {
		placed[i] = c.checkout("morning-bun", 1)
		h.fake.Settle(placed[i].Reference, placed[i].TotalMinor, placed[i].Currency)
	}

	statusByID := func(list []orderJSON) map[string]string {
		out := map[string]string{}
		for _, o := range list {
			out[o.ID] = o.Status
		}
		return out
	}

	first := statusByID(c.orders())
	if n := h.fake.Verifies(); n != 3 {
		t.Fatalf("verify calls for one list = %d, want 3", n)
	}
	for i, o := range placed {
		want := "pending_payment"
		if i >= 2 { // the three newest
			want = "paid"
		}
		if first[o.ID] != want {
			t.Fatalf("order %d is %s after the first list, want %s", i, first[o.ID], want)
		}
	}

	// The two older ones are now the newest pending orders.
	second := statusByID(c.orders())
	if n := h.fake.Verifies(); n != 5 {
		t.Fatalf("verify calls after two lists = %d, want 5", n)
	}
	for i, o := range placed {
		if second[o.ID] != "paid" {
			t.Fatalf("order %d is %s after the second list, want paid", i, second[o.ID])
		}
	}
	c.orders()
	if n := h.fake.Verifies(); n != 5 {
		t.Fatalf("verify calls with nothing pending = %d, want 5", n)
	}
}
