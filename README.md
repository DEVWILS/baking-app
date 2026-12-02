# Crumb & Hearth

A pickup-only bakery shop. Customers order from a daily menu, pay in Paystack **test mode**, and follow the order until pickup. Staff run the order board, the menu and each day's stock.

> **Demo only.** Crumb & Hearth is a fictional bakery. Payments run in test mode, no real money moves, and every page says so.

It is deliberately small: one Go API, one Postgres database, one React app. There are no queues, caches or microservices, so every choice can be defended in a code review. The design is in [docs/adr](docs/adr).

## Architecture

```mermaid
flowchart LR
  B[Browser] -->|"/ and /api/*"| V[Vercel<br/>React app]
  V -->|"rewrite /api/*"| A[Render<br/>Go API]
  A --> P[(Postgres)]
  B -->|card details| PS[Paystack checkout]
  A -->|initialize, verify| PSA[Paystack API]
  PSA -->|signed webhook| A
```

- The browser sees **one origin**. Vercel rewrites `/api/*` to the API, so the session cookie is first-party and there is no CORS.
- **Card details never touch the API.** They go straight to Paystack's checkout.
- **Paystack calls the API directly** for webhooks (not through Vercel). An order moves to paid only when the API's own call to Paystack's verify endpoint agrees, prompted by a signed webhook or, as a safety net, by the customer viewing the pending order.

## How a payment is confirmed

```mermaid
sequenceDiagram
  participant B as Browser
  participant A as API
  participant DB as Postgres
  participant P as Paystack
  B->>A: POST /checkout {productIds, quantities, pickupDate}
  A->>DB: one transaction: price from DB, reserve stock (guarded UPDATE), create pending order
  A->>P: initialize transaction (amount in kobo)
  A-->>B: order + access code
  B->>P: pay in Paystack popup
  P-->>B: onSuccess (a hint only)
  B->>A: poll GET /orders/:id
  opt webhook late or lost (verify-on-read, once per order per 10 s)
    A->>P: GET /transaction/verify/:reference
    A->>DB: only on success, the same processing as a webhook
  end
  P->>A: webhook charge.success (Paystack-Signature or X-Paystack-Signature)
  A->>A: check the HMAC-SHA512 signature (and, for Paystack-Signature, the 300s timestamp window)
  A->>DB: record event once (unique provider+reference+type)
  A->>P: GET /transaction/verify/:reference
  A->>DB: lock order, check amount and currency, mark paid
  A-->>B: next poll shows "paid"
```

Paystack signs webhooks in one of two ways, and the API accepts both:

- **`Paystack-Signature`** (newer): an HMAC-SHA512 of `timestamp.body`, keyed with a `whsec_` signing secret, and refused if the timestamp is more than 5 minutes off. This is checked only when `PAYSTACK_WEBHOOK_SECRET` is set. If this header is present and fails, the webhook is refused, even when a valid old-style header comes with it.
- **`X-Paystack-Signature`** (older, still the only one on accounts whose dashboard offers no signing secret): an HMAC-SHA512 of the raw body, keyed with `PAYSTACK_SECRET_KEY`, compared in constant time. It carries no timestamp, so the 5-minute window does not apply.

Replaying a captured webhook of either kind is harmless. Each event is processed only once, and every payment is verified with Paystack's API before an order is marked paid.

**If the webhook is late or lost.** The webhook is the primary path, but on a free-tier host it can arrive late (test mode retries about once an hour) or not at all. So when customers view one of their own pending orders (`GET /orders/{id}`, or the three newest pending ones on `GET /orders`), the API asks Paystack's verify endpoint itself: at most once per order every 10 seconds, with a 5-second timeout. If that call fails or does not report a success, nothing is recorded and the page loads as usual. A success goes through the same processing as a webhook (amount and currency checked, the order row locked, the event recorded once), so whichever comes first marks the order paid and the other is answered as a duplicate. Expired, paid and other customers' orders are never checked.

An order unpaid after 30 minutes expires and a sweeper releases its stock. A payment that lands after that is recorded as `refund_required`, logged, and shown on the staff board. It never revives the order. This is also the gap that remains: an order that expires before any webhook or visit confirms it is handled this way when its webhook arrives, and if the webhook never arrives, only the Paystack dashboard shows the payment.

```mermaid
stateDiagram-v2
  [*] --> pending_payment
  pending_payment --> paid: verified payment (webhook or verify-on-read)
  pending_payment --> expired: 30 minutes unpaid
  paid --> preparing: staff
  preparing --> ready: staff
  ready --> picked_up: staff
```

## Run it locally

With Docker:

```sh
docker compose up --build
```

Open <http://localhost:5173>. With no Paystack keys set, the API uses a built-in **fake payment provider**: checkout opens a "test payment" dialog that pays through the same server-side confirmation path a webhook uses. Postgres is on host port 5433.

Without Docker you need Go 1.27+, Node 22+ and a Postgres database:

```sh
# API
cd backend
DATABASE_URL=postgres://user:pass@localhost:5432/crumb?sslmode=disable DEMO_MODE=true go run ./cmd/api

# Web app (proxies /api to localhost:8080)
cd frontend
npm install
npm run dev
```

Demo accounts (seeded when `DEMO_MODE=true`, and listed on the login page):

| Role | Email | Password |
| --- | --- | --- |
| Customer | `customer@example.com` | `demo-customer-pass` |
| Admin | `admin@example.com` | `demo-admin-pass` |

Sign-up refuses emails ending in `.test`, `.example`, `.invalid`, `.localhost`, `.local` or `.internal`: payment providers reject those addresses, so such an account could never pay.

To try real Paystack test mode, copy `.env.example` to `.env` and fill in your **test** keys. To receive webhooks locally, expose port 8080 with a tunnel and point the Paystack dashboard's webhook URL at `https://<tunnel>/api/v1/webhooks/paystack`.

## Tests

```sh
# API: unit tests run anywhere; database tests need a Postgres they may
# create and drop databases in, and are skipped without it.
cd backend
TEST_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable go test -race ./...

# Web app
cd frontend
npm run lint && npm run typecheck && npm test

# End to end (starts the API and Vite itself; needs a disposable database)
E2E_DATABASE_URL=postgres://postgres:postgres@localhost:5432/crumb_e2e?sslmode=disable npx playwright test
```

Instead of exporting those variables, you can put them in a `.env.test` file in the repository root (git ignores it). Set `PGPASSWORD` there and leave the password out of the URLs, so it needs no escaping. The Go database tests and the Playwright config both read the file, and variables already set in your shell take precedence:

```sh
PGPASSWORD=your-postgres-password
TEST_DATABASE_URL=postgres://postgres@localhost:5432/postgres?sslmode=disable
E2E_DATABASE_URL=postgres://postgres@localhost:5432/crumb_e2e?sslmode=disable
```

The tests aimed at what can fail quietly:

| What | Where |
| --- | --- |
| 50 concurrent checkouts against 10 units sell exactly 10 | `TestConcurrentCheckoutsNeverOversell` |
| A replayed webhook changes the order once; a forged or stale signature gets 401 | `TestWebhookIsIdempotentAndSigned` |
| With no signing secret, an old-style `X-Paystack-Signature` webhook is accepted; a wrong one, a missing one or a replay changes nothing | `TestWebhookOldSignatureWithoutSigningSecret` |
| A failing `Paystack-Signature` is refused even with a valid `X-Paystack-Signature` beside it | `TestWebhookNewSignatureIsNeverBypassed` |
| Paid at Paystack but no webhook yet: viewing the order marks it paid once, and the later webhook is a duplicate. A failed check, a wrong amount, an expired or another customer's order changes nothing; one check per order per 10 seconds, three per list | `TestVerifyOnRead*` |
| User B gets a 404 for user A's order | `TestCustomersSeeOnlyTheirOwnOrders` |
| Expiry releases stock; a late payment never revives the order | `TestExpiryAndLatePayment` |
| Staff can only move an order one step forward | `TestAdminStatusTransitions` |
| Menu to paid order in a real browser | `frontend/e2e/smoke.spec.ts` |

CI (GitHub Actions) runs golangci-lint, `sqlc diff`, `go test -race` against a Postgres service, ESLint, `tsc`, Vitest, a production build and the Playwright test on every push.

## API

JSON over HTTPS under `/api/v1`. Every error has the same shape, `{"code": "sold_out", "message": "…"}`, with the right HTTP status. Customer queries filter by `user_id` in SQL.

| Area | Endpoints | Who |
| --- | --- | --- |
| Health | `GET /healthz`, `GET /readyz` | Anyone |
| Menu | `GET /products?date=`, `GET /products/{slug}` | Anyone |
| Auth | `POST /auth/register`, `POST /auth/login`, `POST /auth/logout`, `GET /auth/me` | Anyone, then the session |
| Checkout | `POST /checkout` | Customer |
| Orders | `GET /orders`, `GET /orders/{id}` | Customer, own orders only; pending ones are checked with Paystack first (see above) |
| Webhook | `POST /webhooks/paystack` | Paystack, signature required |
| Admin | `GET /admin/orders`, `PATCH /admin/orders/{id}/status`, `GET`, `POST /admin/products`, `PATCH /admin/products/{id}`, `PUT /admin/inventory` | Admin |
| Dev only | `POST /dev/fake-payments/{id}/pay` | Customer, fake provider only; refused in production |

## Configuration

| Variable | Default | Notes |
| --- | --- | --- |
| `DATABASE_URL` | required | Postgres connection URL |
| `APP_ENV` | `development` | `development`, `test` or `production` |
| `PORT` | `8080` | Render sets this |
| `ALLOWED_ORIGINS` | `http://localhost:5173` | Comma-separated; one `*` allowed, e.g. `https://crumb-and-hearth-*.vercel.app` for previews |
| `APP_BASE_URL` | `http://localhost:5173` | Public web URL, used for Paystack's callback link |
| `COOKIE_SECURE` | `true` in production | Cannot be off in production |
| `TRUST_PROXY` | `0` | How many proxies in front of the API append to `X-Forwarded-For`, so rate limits see the client IP: `2` behind Vercel's rewrite to Render, `1` for Render alone (`true` also means 1). The address is read that many entries from the right, so a client can't forge it. Each access-log line records the address used |
| `PAYMENT_PROVIDER` | `paystack`, or `fake` in development without keys | `fake` is refused in production |
| `PAYSTACK_SECRET_KEY` | | Must be `sk_test_…`; live keys are refused. Also verifies webhooks signed with `X-Paystack-Signature` |
| `PAYSTACK_WEBHOOK_SECRET` | | Optional. The webhook signing secret, `whsec_…`, if your Paystack dashboard offers one; it verifies the newer `Paystack-Signature` header. Leave it unset otherwise |
| `PAYSTACK_WEBHOOK_IP_ALLOWLIST` | `false` | Also require Paystack's published IPs (`PAYSTACK_WEBHOOK_IPS` to override) |
| `BAKERY_TIMEZONE` | `Africa/Lagos` | Decides what "today" is |
| `CURRENCY` | `NGN` | Amounts are in its smallest unit |
| `PICKUP_WINDOW_DAYS` | `7` | Days open for orders, starting today |
| `ORDER_PAYMENT_WINDOW` | `30m` | How long stock is held for an unpaid order |
| `SWEEP_INTERVAL` | `1m` | How often unpaid orders are expired |
| `DEMO_MODE` | `false` | Seed the menu and demo accounts on start |
| `DEMO_*_EMAIL`, `DEMO_*_PASSWORD` | see above | Demo account credentials |

## Deploy

1. **Neon, database**: create a project and copy its **direct** connection string, the one whose host does *not* contain `-pooler` (turn off connection pooling in Neon's Connect dialog). Keep `sslmode=require` on it; if Neon also adds `channel_binding=require`, keep that too, because the driver supports it. Don't use the pooled string: the API takes a session-level advisory lock when it starts, to run migrations safely, and Neon's pooled connections do not support that.
2. **Render, API**: create a Web Service from this repo with root directory `backend`, then choose a runtime:
   - **Go**: build command `go build -tags netgo -ldflags '-s -w' -o app ./cmd/api`, start command `./app`.
   - **Docker**: it builds from `backend/Dockerfile`; leave the start command empty.

   Set the health check path to `/readyz`. The API runs its migrations on start under an advisory lock, and the binary carries them, so it needs no other files. Set `APP_ENV=production`, `DATABASE_URL` (Neon's direct connection string, with `sslmode=require`), `ALLOWED_ORIGINS` and `APP_BASE_URL` (your Vercel address), `TRUST_PROXY=2`, `DEMO_MODE=true` and `PAYSTACK_SECRET_KEY` (your **test** secret key), plus `PAYSTACK_WEBHOOK_SECRET` only if your Paystack dashboard offers a signing secret. Render sets `PORT` itself. In production the API refuses to start without `PAYSTACK_SECRET_KEY`.
3. **Vercel**: import the repo with root directory `frontend`. Edit the `/api` rewrite in `frontend/vercel.json` to point at your `onrender.com` address.
4. **Paystack** (test mode): set the webhook URL to `https://<your-service>.onrender.com/api/v1/webhooks/paystack`, straight to Render rather than through Vercel.

After the first deploy, open the site, then find your request in the Render logs: its `ip` field should be your own public address. If it shows an address of Vercel's instead, `TRUST_PROXY` is too low.

On Render's free plan the service sleeps when idle, so the first request after a quiet spell can take up to a minute. The sweeper catches up on overdue orders as soon as the service wakes.

## Repository layout

```
backend/
  cmd/api/            entry point: config, migrations, server, sweeper, graceful shutdown
  internal/db/        migrations, sqlc queries and generated code
  internal/auth/      argon2id passwords, sessions, middleware
  internal/menu/      daily menu, admin products and stock
  internal/checkout/  pricing, stock reservation, payment start
  internal/orders/    lifecycle rules, customer and admin order endpoints
  internal/payments/  provider interface, idempotent event processing,
                      paystack/ adapter and webhook, fake/ provider
  internal/jobs/      sweeper: expire orders, prune sessions, open bake days
  internal/httpx/     error shape, middleware, rate limits
frontend/
  src/api/            fetch client and TanStack Query hooks
  src/cart/           basket state
  src/pages/          menu, auth, orders, admin
  e2e/                Playwright smoke test
docs/adr/             decision records
```
