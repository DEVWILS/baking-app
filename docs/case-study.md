# Case study: from a bakery mock-up to a shop that can't oversell

Crumb & Hearth started as a one-page React mock-up over an in-memory Go API. It looked finished, but it could not take an order safely. This is what changed, and why.

## What the prototype got wrong

- **The browser set the price.** Totals were computed in JavaScript from floating-point dollars, and the server accepted any product id and any quantity.
- **"Order confirmed" was shown even when the request failed.** The response status was never checked and the error was swallowed.
- **Nothing persisted.** Orders were a counter in memory, so a restart lost them and stock did not exist.
- **It only worked on one laptop.** The API address was hard-coded to `localhost:8080`, CORS allowed every origin, and the server had no timeouts.

## The three problems worth solving well

**1. Never sell the last loaf twice.** Stock is a row per product per day. Checkout reserves it with one guarded statement, `UPDATE … WHERE reserved + qty <= capacity`, inside the transaction that creates the order. Postgres serializes the competing updates on the row lock and re-checks the condition, so the database itself refuses the oversell. A test fires 50 checkouts at 10 units and expects exactly 10 orders.

**2. Only real money marks an order paid.** The payment popup's "success" is treated as a hint. An order turns paid only when the API's own call to Paystack's verify endpoint confirms a success for the same amount and currency. The usual prompt for that call is Paystack's webhook, whose HMAC-SHA512 signature is always checked, with a 5-minute timestamp window when Paystack sends its newer signature header. A webhook can be late or lost on a free-tier host, so the API also asks Paystack when customers view their own pending order, at most once every 10 seconds per order. Each event is stored once under a unique key, so retries, replays and a webhook that arrives after that check change nothing. A payment that arrives after the 30-minute hold has expired is flagged for a refund when its webhook comes, instead of reviving an order whose stock was already resold; if that webhook never comes, only Paystack's dashboard shows the payment.

**3. Customers see only their own orders.** Ownership is part of every customer query (`WHERE id = $1 AND user_id = $2`), so another customer's order simply does not exist for you, which a test checks with a 404.

## Choices kept deliberately boring

Go's standard library router, plain SQL through sqlc, server-side sessions in an HttpOnly cookie, one Postgres database and one origin for the browser. Each is the simplest thing that holds the rule it is responsible for. The decision records in [`adr/`](adr) explain what was rejected.

## Results

- Money is an integer in kobo end to end.
- The hard rules are covered by tests that run in CI against a real Postgres, plus a browser test from menu to paid order.
- The live demo runs in Paystack test mode and says so on every page.

The live demo is at <https://baking-app-five.vercel.app>. It runs in Paystack test mode, so no real money moves. To try it, use the "Fill in the demo customer" button on the log-in page, then check out and pay in Paystack's test checkout. The API runs on a free plan that sleeps when idle, so the first load after a quiet spell can take up to a minute.
