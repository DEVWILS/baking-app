# 4. Stock is reserved with a guarded UPDATE in the checkout transaction

Status: accepted, 2026-11-27

## Decision
`inventory` has one row per product per bake day with `capacity` and `reserved`, and a CHECK that `reserved <= capacity`. Checkout reserves with

```sql
UPDATE inventory SET reserved = reserved + $qty
WHERE product_id = $1 AND bake_date = $2 AND reserved + $qty <= capacity
```

in the same transaction that creates the order. No matching row means sold out. Lines are reserved in product-id order so concurrent checkouts cannot deadlock.

Unpaid orders expire after 30 minutes; the release sums quantities per product before updating, because `UPDATE … FROM` applies only one source row per target row.

## Consequences
- Concurrent updates to one row serialize on its row lock and the second re-checks the condition, so the last loaf cannot be sold twice (tested with 50 buyers for 10 units).
- An unpaid order holds stock for up to 30 minutes.
- Rejected: checking stock with a SELECT first (racy), and SERIALIZABLE isolation with retries (more moving parts for the same result).
