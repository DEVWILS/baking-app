// Package payments confirms orders as paid. The browser's "payment done"
// callback is only a hint: an order becomes paid only when a signed
// provider event arrives and the provider's own verify endpoint agrees on
// status, amount and currency.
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

// Event is a webhook delivery whose signature has already been checked.
type Event struct {
	Type            string
	Reference       string
	ProviderEventID string
	Payload         []byte
}
