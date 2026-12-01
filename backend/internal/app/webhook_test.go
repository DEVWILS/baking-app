package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/devwils/baking-app/backend/internal/payments/paystack"
)

// Replaying a webhook changes the order once; a forged signature gets a
// 401.
func TestWebhookIsIdempotentAndSigned(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("payer@example.com")
	o := c.checkout("lemon-tart", 2)
	h.paystack.pay(o.Reference)
	body := chargeSuccess(o.Reference, o.TotalMinor)

	t.Run("forged signature is refused", func(t *testing.T) {
		forged := paystack.SignatureHeaderValue(h.clock.Now(), body, "whsec_wrong_secret")
		r := h.webhook(body, forged)
		expectStatus(t, r, http.StatusUnauthorized)
		if code := r.errorCode(t); code != "invalid_signature" {
			t.Fatalf("code = %q", code)
		}
	})
	t.Run("missing signature is refused", func(t *testing.T) {
		expectStatus(t, h.webhook(body, ""), http.StatusUnauthorized)
	})
	t.Run("stale timestamp is refused", func(t *testing.T) {
		old := paystack.SignatureHeaderValue(h.clock.Now().Add(-6*time.Minute), body, testWebhookSecret)
		expectStatus(t, h.webhook(body, old), http.StatusUnauthorized)
	})
	t.Run("tampered body is refused", func(t *testing.T) {
		sig := paystack.SignatureHeaderValue(h.clock.Now(), body, testWebhookSecret)
		tampered := chargeSuccess(o.Reference, 1)
		expectStatus(t, h.webhook(tampered, sig), http.StatusUnauthorized)
	})
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status after rejected webhooks = %s, want pending_payment", got)
	}
	if h.paystack.verifies() != 0 {
		t.Fatal("rejected webhooks must not reach the verify endpoint")
	}

	// The real delivery marks the order paid.
	r := h.signedWebhook(body)
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"paid"`) {
		t.Fatalf("first delivery: %s", r.body)
	}
	paid := c.order(o.ID)
	if paid.Status != "paid" || paid.Payment != nil {
		t.Fatalf("after webhook: %+v", paid)
	}

	// Replays, even freshly signed, change nothing.
	for i := 0; i < 3; i++ {
		r := h.signedWebhook(body)
		expectStatus(t, r, http.StatusOK)
		if !contains(string(r.body), `"outcome":"duplicate"`) {
			t.Fatalf("replay %d: %s", i, r.body)
		}
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM payment_events"); n != 1 {
		t.Fatalf("payment_events = %d, want 1", n)
	}
	if h.paystack.verifies() != 1 {
		t.Fatalf("verify calls = %d, want 1", h.paystack.verifies())
	}
	if inv := h.stock("lemon-tart", h.today()); inv.Reserved != 2 {
		t.Fatalf("reserved = %d, want 2", inv.Reserved)
	}
}

// A charge.success whose verify result disagrees with the order never
// marks it paid.
func TestWebhookChecksAmountWithVerify(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("short@example.com")
	o := c.checkout("sourdough", 1)
	h.paystack.pay(o.Reference)
	h.paystack.setAmount(o.Reference, o.TotalMinor-100)

	r := h.signedWebhook(chargeSuccess(o.Reference, o.TotalMinor))
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"amount_mismatch"`) {
		t.Fatalf("body: %s", r.body)
	}
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status = %s, want pending_payment", got)
	}
}

// The webhook claims success but Paystack's verify says otherwise.
func TestWebhookTrustsVerifyOverEvent(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("liar@example.com")
	o := c.checkout("sourdough", 1)
	// Not paid at Paystack: verify reports "abandoned".
	r := h.signedWebhook(chargeSuccess(o.Reference, o.TotalMinor))
	expectStatus(t, r, http.StatusOK)
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status = %s, want pending_payment", got)
	}
}

// An unpaid order expires and releases its stock; a payment that arrives
// afterwards is recorded for a manual refund and never revives the order.
func TestExpiryAndLatePayment(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	ctx := context.Background()
	c := h.registerClient("late@example.com")
	o := c.checkout("berry-galette", 3)
	if inv := h.stock("berry-galette", h.today()); inv.Reserved != 3 {
		t.Fatalf("reserved = %d, want 3", inv.Reserved)
	}

	// Not yet due.
	h.clock.Advance(29 * time.Minute)
	h.app.Sweeper.RunOnce(ctx)
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status at 29 minutes = %s", got)
	}

	h.clock.Advance(2 * time.Minute)
	h.app.Sweeper.RunOnce(ctx)
	if got := c.order(o.ID).Status; got != "expired" {
		t.Fatalf("status at 31 minutes = %s, want expired", got)
	}
	if inv := h.stock("berry-galette", h.today()); inv.Reserved != 0 {
		t.Fatalf("reserved after expiry = %d, want 0", inv.Reserved)
	}

	// The customer pays anyway.
	h.paystack.pay(o.Reference)
	r := h.signedWebhook(chargeSuccess(o.Reference, o.TotalMinor))
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"refund_required"`) {
		t.Fatalf("body: %s", r.body)
	}
	if got := c.order(o.ID).Status; got != "expired" {
		t.Fatalf("late payment revived the order: %s", got)
	}
	if inv := h.stock("berry-galette", h.today()); inv.Reserved != 0 {
		t.Fatalf("late payment re-reserved stock: %d", inv.Reserved)
	}

	// Staff see that it needs a refund.
	admin := h.adminClient()
	resp := admin.do(http.MethodGet, "/api/v1/admin/orders?status=expired", nil)
	expectStatus(t, resp, http.StatusOK)
	var board struct {
		Orders []orderJSON `json:"orders"`
	}
	resp.decode(t, &board)
	if len(board.Orders) != 1 || !board.Orders[0].RefundRequired {
		t.Fatalf("admin board: %s", resp.body)
	}
}

// Two expired orders for the same product release both quantities.
func TestExpiryReleasesEveryOrder(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	a := h.registerClient("a@example.com")
	b := h.registerClient("b@example.com")
	a.checkout("focaccia", 2)
	b.checkout("focaccia", 3)
	if inv := h.stock("focaccia", h.today()); inv.Reserved != 5 {
		t.Fatalf("reserved = %d", inv.Reserved)
	}
	h.clock.Advance(31 * time.Minute)
	n, err := h.app.Orders.ExpireDue(context.Background(), h.clock.Now())
	if err != nil || n != 2 {
		t.Fatalf("ExpireDue = %d, %v; want 2", n, err)
	}
	if inv := h.stock("focaccia", h.today()); inv.Reserved != 0 {
		t.Fatalf("reserved after expiry = %d, want 0", inv.Reserved)
	}
}

func TestWebhookIgnoresOtherEvents(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("other@example.com")
	o := c.checkout("sourdough", 1)
	body := []byte(`{"event":"charge.dispute.create","data":{"id":1,"reference":"` + o.Reference + `"}}`)
	r := h.signedWebhook(body)
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"ignored"`) {
		t.Fatalf("body: %s", r.body)
	}
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status = %s", got)
	}
}

// An account whose dashboard offers no signing secret (like the live
// demo's) is verified with the old X-Paystack-Signature header: the hex
// HMAC-SHA512 of the raw body, keyed with the secret key.
func TestWebhookOldSignatureWithoutSigningSecret(t *testing.T) {
	h := newHarness(t, harnessOpts{noWebhookSecret: true})
	c := h.registerClient("legacy@example.com")
	o := c.checkout("lemon-tart", 1)
	h.paystack.pay(o.Reference)
	body := chargeSuccess(o.Reference, o.TotalMinor)
	oldHeader := paystack.LegacySignatureHeader

	t.Run("no signature header is refused", func(t *testing.T) {
		expectStatus(t, h.webhookWith(body, nil), http.StatusUnauthorized)
	})
	t.Run("old header signed with the wrong key is refused", func(t *testing.T) {
		r := h.webhookWith(body, map[string]string{oldHeader: paystack.LegacySignatureHeaderValue(body, "sk_test_someone_else")})
		expectStatus(t, r, http.StatusUnauthorized)
		if code := r.errorCode(t); code != "invalid_signature" {
			t.Fatalf("code = %q", code)
		}
	})
	t.Run("old header for a different body is refused", func(t *testing.T) {
		r := h.webhookWith(chargeSuccess(o.Reference, 1), map[string]string{oldHeader: legacySignature(body)})
		expectStatus(t, r, http.StatusUnauthorized)
	})
	t.Run("new header is refused while no signing secret is set", func(t *testing.T) {
		// Signed with the empty key, which anyone can compute. It must not
		// pass, and the valid old header beside it must not rescue it.
		r := h.webhookWith(body, map[string]string{
			paystack.SignatureHeader: paystack.SignatureHeaderValue(h.clock.Now(), body, ""),
			oldHeader:                legacySignature(body),
		})
		expectStatus(t, r, http.StatusUnauthorized)
	})
	if got := c.order(o.ID).Status; got != "pending_payment" {
		t.Fatalf("status after rejected webhooks = %s, want pending_payment", got)
	}
	if h.paystack.verifies() != 0 {
		t.Fatal("rejected webhooks must not reach the verify endpoint")
	}

	r := h.webhookWith(body, map[string]string{oldHeader: legacySignature(body)})
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"paid"`) {
		t.Fatalf("old-style delivery: %s", r.body)
	}
	if got := c.order(o.ID).Status; got != "paid" {
		t.Fatalf("status = %s, want paid", got)
	}

	// Old-style signatures carry no timestamp, so a captured delivery can be
	// sent again at any time. It is processed once; the replay changes
	// nothing and does not even call Paystack again.
	r = h.webhookWith(body, map[string]string{oldHeader: legacySignature(body)})
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"duplicate"`) {
		t.Fatalf("replay: %s", r.body)
	}
	if n := countRows(t, h.store, "SELECT count(*) FROM payment_events"); n != 1 {
		t.Fatalf("payment_events = %d, want 1", n)
	}
	if h.paystack.verifies() != 1 {
		t.Fatalf("verify calls = %d, want 1", h.paystack.verifies())
	}
}

// With a signing secret set, a Paystack-Signature header decides on its own:
// when present it must pass, and a valid old header sent alongside cannot
// rescue it. A delivery with only the old header is still accepted.
func TestWebhookNewSignatureIsNeverBypassed(t *testing.T) {
	h := newHarness(t, harnessOpts{})
	c := h.registerClient("both@example.com")
	a := c.checkout("lemon-tart", 1)
	b := c.checkout("sourdough", 1)
	h.paystack.pay(a.Reference)
	h.paystack.pay(b.Reference)
	bodyA := chargeSuccess(a.Reference, a.TotalMinor)
	bodyB := chargeSuccess(b.Reference, b.TotalMinor)

	t.Run("invalid new header with a valid old header is refused", func(t *testing.T) {
		r := h.webhookWith(bodyA, map[string]string{
			paystack.SignatureHeader:       paystack.SignatureHeaderValue(h.clock.Now(), bodyA, "whsec_wrong_secret"),
			paystack.LegacySignatureHeader: legacySignature(bodyA),
		})
		expectStatus(t, r, http.StatusUnauthorized)
		if code := r.errorCode(t); code != "invalid_signature" {
			t.Fatalf("code = %q", code)
		}
	})
	t.Run("stale new header with a valid old header is refused", func(t *testing.T) {
		r := h.webhookWith(bodyA, map[string]string{
			paystack.SignatureHeader:       paystack.SignatureHeaderValue(h.clock.Now().Add(-6*time.Minute), bodyA, testWebhookSecret),
			paystack.LegacySignatureHeader: legacySignature(bodyA),
		})
		expectStatus(t, r, http.StatusUnauthorized)
	})
	if got := c.order(a.ID).Status; got != "pending_payment" {
		t.Fatalf("status after rejected webhooks = %s, want pending_payment", got)
	}
	if h.paystack.verifies() != 0 {
		t.Fatal("rejected webhooks must not reach the verify endpoint")
	}

	// The new header on its own still works.
	r := h.signedWebhook(bodyA)
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"paid"`) {
		t.Fatalf("new-style delivery: %s", r.body)
	}
	// So does the old header on its own, with a signing secret set.
	r = h.webhookWith(bodyB, map[string]string{paystack.LegacySignatureHeader: legacySignature(bodyB)})
	expectStatus(t, r, http.StatusOK)
	if !contains(string(r.body), `"outcome":"paid"`) {
		t.Fatalf("old-style delivery: %s", r.body)
	}
	for _, id := range []string{a.ID, b.ID} {
		if got := c.order(id).Status; got != "paid" {
			t.Fatalf("order %s status = %s, want paid", id, got)
		}
	}
}
