package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/orders"
)

// Outcome records what processing an event did. It is stored on the
// payment_events row.
type Outcome string

const (
	OutcomePaid             Outcome = "paid"
	OutcomeDuplicate        Outcome = "duplicate"
	OutcomeAlreadyPaid      Outcome = "already_paid"
	OutcomeRefundRequired   Outcome = "refund_required"
	OutcomeAmountMismatch   Outcome = "amount_mismatch"
	OutcomeNotSuccessful    Outcome = "not_successful"
	OutcomeUnknownReference Outcome = "unknown_reference"
	OutcomeIgnored          Outcome = "ignored"
)

type Service struct {
	store *db.Store
	now   func() time.Time
}

func NewService(store *db.Store) *Service {
	return &Service{store: store, now: time.Now}
}

// Process handles one signed event exactly once:
//
//  1. record it under its unique (provider, reference, type) key;
//  2. stop if an earlier delivery already processed it;
//  3. ask the provider's verify endpoint for the transaction's real state;
//  4. in one transaction, lock the event and the order, apply the result
//     and mark the event processed.
//
// An error means the event could not be settled yet; the webhook handler
// answers 500 so the provider retries it later.
func (s *Service) Process(ctx context.Context, log *slog.Logger, p Provider, ev Event) (Outcome, error) {
	return s.process(ctx, log, p, ev, nil)
}

// ProcessVerified is Process for a charge.success event whose transaction
// the caller has just fetched with p.Verify itself, so step 3 does not ask
// the provider a second time. Every other step, and every check on the
// result, is the same. tx must be that Verify result, never anything taken
// from a webhook body.
func (s *Service) ProcessVerified(ctx context.Context, log *slog.Logger, p Provider, ev Event, tx Transaction) (Outcome, error) {
	return s.process(ctx, log, p, ev, &tx)
}

func (s *Service) process(ctx context.Context, log *slog.Logger, p Provider, ev Event, verified *Transaction) (Outcome, error) {
	key := db.GetPaymentEventParams{Provider: p.Name(), Reference: ev.Reference, EventType: ev.Type}
	log = log.With("provider", p.Name(), "reference", ev.Reference, "event_type", ev.Type, "provider_event_id", ev.ProviderEventID, "source", ev.Source)

	payload := ev.Payload
	if !json.Valid(payload) {
		payload = []byte("{}")
	}
	var eventID *string
	if ev.ProviderEventID != "" {
		eventID = &ev.ProviderEventID
	}
	if err := s.store.RecordPaymentEvent(ctx, db.RecordPaymentEventParams{
		Provider: key.Provider, Reference: key.Reference, EventType: key.EventType,
		ProviderEventID: eventID, Payload: payload,
	}); err != nil {
		return "", fmt.Errorf("record event: %w", err)
	}
	existing, err := s.store.GetPaymentEvent(ctx, key)
	if err != nil {
		return "", fmt.Errorf("load event: %w", err)
	}
	if existing.ProcessedAt != nil {
		log.Info("payment event already processed", "outcome", deref(existing.Outcome))
		return OutcomeDuplicate, nil
	}

	var tx Transaction
	switch {
	case ev.Type != EventChargeSuccess:
	case verified != nil:
		tx = *verified
	default:
		// Called outside any database transaction: no row stays locked
		// while we wait on the network.
		tx, err = p.Verify(ctx, ev.Reference)
		if err != nil {
			return "", fmt.Errorf("verify %s: %w", ev.Reference, err)
		}
	}

	var outcome Outcome
	err = s.store.InTx(ctx, func(q *db.Queries) error {
		pe, err := q.LockPaymentEvent(ctx, db.LockPaymentEventParams(key))
		if err != nil {
			return err
		}
		if pe.ProcessedAt != nil {
			outcome = OutcomeDuplicate
			return nil
		}
		if ev.Type != EventChargeSuccess {
			outcome = OutcomeIgnored
			return q.MarkPaymentEventProcessed(ctx, db.MarkPaymentEventProcessedParams{ID: pe.ID, Outcome: ptr(string(outcome))})
		}

		order, err := q.LockOrderByReference(ctx, db.LockOrderByReferenceParams{Provider: p.Name(), Reference: ev.Reference})
		if db.IsNoRows(err) {
			outcome = OutcomeUnknownReference
			return q.MarkPaymentEventProcessed(ctx, db.MarkPaymentEventProcessedParams{ID: pe.ID, Outcome: ptr(string(outcome))})
		}
		if err != nil {
			return err
		}

		switch {
		case tx.Status != TxSuccess || tx.Reference != ev.Reference:
			outcome = OutcomeNotSuccessful
		case tx.AmountMinor != order.TotalMinor || !strings.EqualFold(tx.Currency, order.Currency):
			outcome = OutcomeAmountMismatch
		case order.Status == orders.StatusPendingPayment:
			// Stock is still held while the order is pending, so a payment
			// that lands just before the sweeper runs is safe to accept.
			paidAt := s.now()
			if tx.PaidAt != nil {
				paidAt = *tx.PaidAt
			}
			n, err := q.MarkOrderPaid(ctx, db.MarkOrderPaidParams{ID: order.ID, PaidAt: &paidAt})
			if err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("order %s was not pending when marked paid", order.ID)
			}
			outcome = OutcomePaid
		case order.Status == orders.StatusExpired:
			// Its stock is already back on sale; the money must go back.
			outcome = OutcomeRefundRequired
		default:
			outcome = OutcomeAlreadyPaid
		}
		return q.MarkPaymentEventProcessed(ctx, db.MarkPaymentEventProcessedParams{
			ID: pe.ID, Outcome: ptr(string(outcome)), OrderID: &order.ID,
		})
	})
	if err != nil {
		return "", fmt.Errorf("apply event: %w", err)
	}

	switch outcome {
	case OutcomePaid:
		log.Info("order paid")
	case OutcomeRefundRequired:
		log.Warn("payment arrived after the order expired; refund it manually",
			"amount_minor", tx.AmountMinor, "currency", tx.Currency)
	case OutcomeAmountMismatch:
		log.Error("payment amount or currency does not match the order; not marking it paid",
			"amount_minor", tx.AmountMinor, "currency", tx.Currency)
	case OutcomeNotSuccessful:
		log.Warn("provider verify did not confirm a successful payment", "verify_status", tx.Status)
	default:
		log.Info("payment event processed", "outcome", string(outcome))
	}
	return outcome, nil
}

func ptr[T any](v T) *T { return &v }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
