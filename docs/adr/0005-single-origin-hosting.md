# 5. One origin: Vercel rewrites /api to Railway

Status: accepted, 2026-11-27

## Decision
The React build is served by Vercel; the API and Postgres run on Railway. `frontend/vercel.json` rewrites `/api/*` to the Railway API, and Vite's dev server proxies `/api` the same way locally. Paystack's webhook URL points straight at Railway.

## Consequences
- The browser talks to one origin, so there is no CORS and the session cookie is first-party.
- Vercel preview deployments get their own origins; add them to `ALLOWED_ORIGINS` with a wildcard such as `https://crumb-and-hearth-*.vercel.app`.
- The Railway hostname is written in `vercel.json` (Vercel rewrites cannot read environment variables).
- Fallback if this becomes awkward: serve the built app from the Go binary with `go:embed`.
