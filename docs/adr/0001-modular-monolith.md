# 1. A modular Go monolith over Postgres

Status: accepted, 2026-11-27

## Context
The prototype was an in-memory Go API with float prices and a React page. It needs accounts, stock limits and real (test) payments, built and explained by one person.

## Decision
One Go API with the standard library's `net/http` router (method and path patterns since Go 1.22), one Postgres database, one React app. Modules live in `internal/` packages (auth, menu, checkout, orders, payments) that share the database but not each other's handlers. Data access is plain SQL through sqlc and pgx; migrations are goose files embedded in the binary.

## Consequences
- Every money and stock rule is a SQL statement a reviewer can read, and transactions are explicit.
- No queues or caches: background work (expiring orders) is one goroutine. Running a second API instance is safe (migrations take an advisory lock, the sweeper uses `SKIP LOCKED`) but rate limits are per instance.
- Rejected: chi (not needed), GORM (hides the locking this project exists to show), SQLite (one writer, needs a persistent disk on the host).
