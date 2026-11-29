# 2. Server-side sessions, not JWTs

Status: accepted, 2026-11-27

## Decision
Login creates 32 random bytes, sent to the browser in a `ch_session` cookie (HttpOnly, Secure, SameSite=Lax, 14 days). Postgres stores only the token's SHA-256. Logout deletes the row; the sweeper prunes expired rows. Passwords use argon2id (19 MiB, 2 passes) with a per-user salt.

CSRF is covered by SameSite=Lax plus an Origin check on every state-changing request; the webhook is exempt because it authenticates by signature.

## Consequences
- Sessions are revocable at once, unreadable by JavaScript, and a database leak does not yield usable tokens.
- Each authenticated request costs one indexed lookup, which is fine at this size.
- This relies on one origin for the browser (see ADR 5).
- Rejected: a JWT in localStorage, which cannot be revoked and is readable by any injected script.
