-- name: CreateOrder :one
INSERT INTO orders (user_id, pickup_date, total_minor, currency, provider, provider_reference, expires_at)
VALUES (@user_id, @pickup_date, @total_minor, @currency, @provider, @provider_reference, @expires_at)
RETURNING *;

-- name: CreateOrderItem :one
INSERT INTO order_items (order_id, product_id, product_name, unit_price_minor, quantity)
VALUES (@order_id, @product_id, @product_name, @unit_price_minor, @quantity)
RETURNING *;

-- name: SetOrderPaymentSession :exec
UPDATE orders
SET payment_access_code = @access_code, payment_url = @payment_url, updated_at = now()
WHERE id = @id;

-- name: ListOrdersForUser :many
SELECT * FROM orders
WHERE user_id = @user_id
ORDER BY created_at DESC
LIMIT 100;

-- name: GetOrderForUser :one
-- Ownership is part of the query, so another customer's order id simply
-- does not exist for this user.
SELECT * FROM orders WHERE id = @id AND user_id = @user_id;

-- name: GetOrder :one
SELECT * FROM orders WHERE id = @id;

-- name: ListOrderItems :many
SELECT * FROM order_items
WHERE order_id = ANY(@order_ids::uuid[])
ORDER BY order_id, id;

-- name: LockOrderByReference :one
SELECT * FROM orders
WHERE provider = @provider AND provider_reference = @reference
FOR UPDATE;

-- name: MarkOrderPaid :execrows
UPDATE orders
SET status = 'paid', paid_at = @paid_at, updated_at = now()
WHERE id = @id AND status = 'pending_payment';

-- name: ExpireDueOrders :many
-- SKIP LOCKED lets the sweeper pass over an order a webhook is settling
-- right now; the next sweep sees its final state.
UPDATE orders
SET status = 'expired', updated_at = now()
WHERE id IN (
    SELECT o.id FROM orders o
    WHERE o.status = 'pending_payment' AND o.expires_at <= @now
    ORDER BY o.expires_at
    LIMIT @batch_size
    FOR UPDATE SKIP LOCKED
)
RETURNING id;

-- name: ExpireOrder :execrows
UPDATE orders
SET status = 'expired', updated_at = now()
WHERE id = @id AND status = 'pending_payment';

-- name: TransitionOrderStatus :one
-- The expected current status is part of the WHERE clause, so a change
-- made by someone else in the meantime makes this update match nothing.
UPDATE orders
SET status = @to_status, updated_at = now()
WHERE id = @id AND status = @from_status
RETURNING *;

-- name: ListOrdersForAdmin :many
SELECT sqlc.embed(o),
       u.name  AS customer_name,
       u.email AS customer_email,
       EXISTS (
           SELECT 1 FROM payment_events pe
           WHERE pe.provider = o.provider
             AND pe.reference = o.provider_reference
             AND pe.outcome = 'refund_required'
       )::bool AS refund_required
FROM orders o
JOIN users u ON u.id = o.user_id
WHERE (sqlc.narg(pickup_date)::date IS NULL OR o.pickup_date = sqlc.narg(pickup_date)::date)
  AND (sqlc.narg(status)::text IS NULL OR o.status = sqlc.narg(status)::text)
ORDER BY o.pickup_date, o.created_at
LIMIT 500;
