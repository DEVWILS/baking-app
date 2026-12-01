# 5. One origin: Vercel rewrites /api to Render

Status: accepted, 2026-11-27. Amended 2026-11-30: the API moved from Railway to Render. Amended 2026-12-01: Postgres runs on Neon.

## Decision
The React build is served by Vercel, the API runs on Render, and Postgres runs on Neon. `frontend/vercel.json` rewrites `/api/*` to the Render API, and Vite's dev server proxies `/api` the same way locally. Paystack's webhook URL points straight at Render.

## Consequences
- The browser talks to one origin, so there is no CORS and the session cookie is first-party.
- Vercel preview deployments get their own origins; add them to `ALLOWED_ORIGINS` with a wildcard such as `https://crumb-and-hearth-*.vercel.app`.
- The Render hostname is written in `vercel.json` (Vercel rewrites cannot read environment variables).
- Browser requests pass two proxies. Vercel replaces `X-Forwarded-For` with the visitor's address, then Render appends the address of the Vercel server that connected. Rate limits therefore read the address two entries from the right (`TRUST_PROXY=2`); the leftmost entry is never trusted, because Render keeps whatever a client sent. A request sent straight to the Render hostname can still choose its own rate-limit bucket, which is acceptable for a demo.
- Paystack's webhooks reach Render directly, so the optional webhook IP allowlist reads one entry from the right.
- The API connects to Neon with the **direct** connection string (the host without `-pooler`, with `sslmode=require`). On start it takes a session-level advisory lock so that only one instance runs migrations, and Neon's pooled connections, which share server sessions between clients, do not support session-level advisory locks.
- Fallback if this becomes awkward: serve the built app from the Go binary with `go:embed`.
