// Package fake is a stand-in payment provider for local development and
// end-to-end tests. It never runs in production: config refuses
// PAYMENT_PROVIDER=fake there.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
	"github.com/devwils/baking-app/backend/internal/payments"
)

const Name = "fake"

type transaction struct {
	amount   int64
	currency string
	paidAt   *time.Time
}

// Provider keeps its transactions in memory.
type Provider struct {
	mu  sync.Mutex
	txs map[string]*transaction
	// InitErr, when set, makes Initialize fail. Tests use it.
	InitErr error
	// verifyErr makes Verify fail, and verifies counts its calls; tests
	// use them through SetVerifyErr and Verifies.
	verifyErr error
	verifies  int
}

func New() *Provider {
	return &Provider{txs: make(map[string]*transaction)}
}

func (p *Provider) Name() string { return Name }

func (p *Provider) Initialize(_ context.Context, req payments.InitRequest) (payments.InitResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.InitErr != nil {
		return payments.InitResult{}, p.InitErr
	}
	p.txs[req.Reference] = &transaction{amount: req.AmountMinor, currency: req.Currency}
	return payments.InitResult{AccessCode: "fake_" + req.Reference}, nil
}

func (p *Provider) Verify(_ context.Context, reference string) (payments.Transaction, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.verifies++
	if p.verifyErr != nil {
		return payments.Transaction{}, p.verifyErr
	}
	tx, ok := p.txs[reference]
	if !ok {
		return payments.Transaction{}, errors.New("fake provider: unknown reference")
	}
	status := "pending"
	if tx.paidAt != nil {
		status = payments.TxSuccess
	}
	return payments.Transaction{
		Reference: reference, Status: status, AmountMinor: tx.amount, Currency: tx.currency, PaidAt: tx.paidAt,
	}, nil
}

// SetVerifyErr makes every later Verify call fail with err (nil restores
// normal answers).
func (p *Provider) SetVerifyErr(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.verifyErr = err
}

// Verifies reports how many times Verify has been called.
func (p *Provider) Verifies() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.verifies
}

// Settle records a successful payment of amount for reference.
func (p *Provider) Settle(reference string, amount int64, currency string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now().UTC()
	p.txs[reference] = &transaction{amount: amount, currency: currency, paidAt: &now}
}

// PayHandler serves POST /api/v1/dev/fake-payments/{id}/pay. It pays the
// signed-in customer's pending order and then feeds a charge.success event
// through the same Process path a real webhook uses.
func PayHandler(p *Provider, svc *payments.Service, store *db.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := auth.UserFrom(r.Context())
		if err != nil {
			httpx.WriteError(w, r, httpx.ErrUnauthenticated)
			return
		}
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			httpx.WriteError(w, r, httpx.ErrNotFound)
			return
		}
		order, err := store.GetOrderForUser(r.Context(), db.GetOrderForUserParams{ID: id, UserID: user.ID})
		if db.IsNoRows(err) {
			httpx.WriteError(w, r, httpx.ErrNotFound)
			return
		}
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if order.Provider != Name {
			httpx.WriteError(w, r, httpx.E(http.StatusConflict, "wrong_provider", "This order isn't paid through the test provider."))
			return
		}
		p.Settle(order.ProviderReference, order.TotalMinor, order.Currency)
		payload, _ := json.Marshal(map[string]any{
			"event": payments.EventChargeSuccess,
			"data":  map[string]any{"reference": order.ProviderReference, "amount": order.TotalMinor, "currency": order.Currency},
		})
		outcome, err := svc.Process(r.Context(), httpx.Logger(r.Context()), p, payments.Event{
			Type: payments.EventChargeSuccess, Reference: order.ProviderReference,
			ProviderEventID: "fake-" + order.ProviderReference, Payload: payload,
			Source: payments.SourceWebhook,
		})
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"outcome": outcome})
	})
}
