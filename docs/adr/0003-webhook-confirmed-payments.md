# 3. Payments are confirmed only by a verified webhook

Status: accepted, 2026-11-27

## Decision
Payments sit behind a `payments.Provider` interface (`Initialize`, `Verify`). Paystack test mode is the first adapter.

- The browser never sends a price: the server prices the cart from the database and sends Paystack an integer amount in kobo.
- The popup's success callback is only a hint. An order becomes paid only when a webhook passes the `Paystack-Signature` check (HMAC-SHA512 of `timestamp.body` with the `whsec_` signing secret, timestamp within 300 seconds) **and** `GET /transaction/verify/:reference` agrees on status, amount and currency.
- Each event is recorded under a unique (provider, reference, event type) key and applied in one transaction with the order row locked, so a replay is a no-op.
- A payment for an expired order is stored as `refund_required` and shown to staff; it never revives the order.

## Consequences
- A Stripe adapter needs only the same two methods plus its own webhook signature check.
- Confirmation waits on Paystack's webhook, so the order page polls for a few seconds.
- The API refuses live keys (`sk_live_`) and the fake provider in production.
