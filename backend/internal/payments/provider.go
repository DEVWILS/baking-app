// Package payments confirms orders as paid. The browser's "payment done"
// callback is only a hint: an order becomes paid only when this API's own
// call to the provider's verify endpoint agrees on status, amount and
// currency.
//
// Two things prompt that call. The primary one is a signed webhook from the
// provider. The other is a safety net for a webhook that is late or never
// arrives: when customers view their own pending order, the API asks the
// provider directly (verify-on-read, at most once per order every 10
// seconds; see orders.Settler). Both paths settle through Service, so an
// event is applied once, whichever arrives first.
//
// The gap that remains: verify-on-read never touches an expired order. If
// an order expires before its webhook or a visit confirms it, the payment
// is recorded as refund_required when the webhook does arrive, as before;
// if the webhook never arrives, only the provider's dashboard shows it.
package payments

import (
	"context"
	"time"
)

// Provider is a payment service the API can start and verify payments
// with. Paystack is the first adapter; a Stripe one would add the same
// three methods.
type Provider interface {
	Name() string
	// Initialize starts a payment and returns what the browser needs to
	// open the provider's checkout.
	Initialize(ctx context.Context, req InitRequest) (InitResult, error)
	// Verify asks the provider directly for a transaction's state.
	Verify(ctx context.Context, reference string) (Transaction, error)
}

type InitRequest struct {
	Reference   string
	Email       string
	AmountMinor int64
	Currency    string
	CallbackURL string
	Metadata    map[string]string
}

type InitResult struct {
	AccessCode       string
	AuthorizationURL string
}

const TxSuccess = "success"

type Transaction struct {
	Reference   string
	Status      string
	AmountMinor int64
	Currency    string
	PaidAt      *time.Time
}

// EventChargeSuccess is the provider-neutral name for a completed charge.
const EventChargeSuccess = "charge.success"

// Event is a payment event to settle: a webhook delivery whose signature
// has already been checked, or a charge.success built from this API's own
// verify call.
type Event struct {
	Type            string
	Reference       string
	ProviderEventID string
	Payload         []byte
	// Source says how the event reached the API (SourceWebhook or
	// SourceVerifyOnRead). It is logged, not trusted for anything.
	Source string
}

// Event sources, for the logs.
const (
	SourceWebhook      = "webhook"
	SourceVerifyOnRead = "verify-on-read"
)
