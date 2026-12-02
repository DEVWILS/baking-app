# 3. Payments are confirmed only by a verified webhook

Status: accepted, 2026-11-27. Amended 2026-12-01: the older `X-Paystack-Signature` header is accepted too, for accounts with no webhook signing secret.

## Decision
Payments sit behind a `payments.Provider` interface (`Initialize`, `Verify`). Paystack test mode is the first adapter.

- The browser never sends a price: the server prices the cart from the database and sends Paystack an integer amount in kobo.
- The popup's success callback is only a hint. An order becomes paid only when a webhook passes a signature check **and** `GET /transaction/verify/:reference` agrees on status, amount and currency.
- Paystack signs webhooks in one of two ways, and the API accepts both:
  - `Paystack-Signature`: an HMAC-SHA512 of `timestamp.body`, keyed with the `whsec_` signing secret (`PAYSTACK_WEBHOOK_SECRET`), with the timestamp within 300 seconds. If this header is present it decides on its own: when it fails, the webhook is refused even if a valid `X-Paystack-Signature` comes with it, so the timestamp window cannot be dodged by adding the old header. Without a signing secret configured, a delivery carrying this header is refused.
  - `X-Paystack-Signature`, checked only when `Paystack-Signature` is absent: an HMAC-SHA512 of the raw body, keyed with the secret key (`PAYSTACK_SECRET_KEY`), compared in constant time. Paystack has deprecated it, but accounts whose dashboard offers no signing secret receive only this header, so `PAYSTACK_WEBHOOK_SECRET` is optional.
- Each event is recorded under a unique (provider, reference, event type) key and applied in one transaction with the order row locked, so a replay is a no-op.
- A payment for an expired order is stored as `refund_required` and shown to staff; it never revives the order.

## Consequences
- The 5-minute replay window applies only to `Paystack-Signature`; `X-Paystack-Signature` carries no timestamp. Replays are harmless either way: each event is processed once, and every payment is verified with Paystack before an order is marked paid.
- An HMAC keyed with an empty string is something anyone can compute, so an unset key never verifies anything.
- A Stripe adapter needs only the same two methods plus its own webhook signature check.
- Confirmation waits on Paystack's webhook, so the order page polls for a few seconds.
- The API refuses live keys (`sk_live_`) and the fake provider in production.

## Update, 2026-12-02: verify-on-read as a safety net

On a free-tier host a webhook can arrive late (Paystack's test mode retries about once an hour) or not at all, which left a customer who had paid looking at "Awaiting payment".

- The webhook stays the primary path, and nothing above changes for it.
- When customers view one of their own pending orders (`GET /orders/{id}`, or `GET /orders` for at most the three newest pending ones), the API also asks Paystack's verify endpoint itself, at most once per order every 10 seconds, with a 5-second timeout.
- The trust rule is the same: an order becomes paid only when this API's own verify call agrees on status, amount and currency. If the call fails or does not report a success, nothing is recorded and the order is left as it was. On a success, a `charge.success` event goes through the same processing as a webhook (amount and currency check, row locks, unique event key), so whichever comes first applies it and the other is answered as a duplicate.
- Expired, paid and other customers' orders are never checked.
- The gap that remains: an order that expires before any webhook or visit confirms it is still handled by the existing flow. Its payment is recorded as `refund_required` when the webhook arrives; if the webhook never arrives, only the Paystack dashboard shows the payment.
