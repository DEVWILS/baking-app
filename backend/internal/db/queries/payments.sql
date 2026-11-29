-- name: RecordPaymentEvent :exec
-- The unique key (provider, reference, event_type) makes a replayed
-- delivery a no-op here.
INSERT INTO payment_events (provider, reference, event_type, provider_event_id, payload)
VALUES (@provider, @reference, @event_type, @provider_event_id, @payload)
ON CONFLICT (provider, reference, event_type) DO NOTHING;

-- name: GetPaymentEvent :one
SELECT * FROM payment_events
WHERE provider = @provider AND reference = @reference AND event_type = @event_type;

-- name: LockPaymentEvent :one
SELECT * FROM payment_events
WHERE provider = @provider AND reference = @reference AND event_type = @event_type
FOR UPDATE;

-- name: MarkPaymentEventProcessed :exec
UPDATE payment_events
SET processed_at = now(), outcome = @outcome, order_id = sqlc.narg(order_id)
WHERE id = @id;

-- name: ListRefundsRequired :many
SELECT * FROM payment_events
WHERE outcome = 'refund_required'
ORDER BY received_at DESC
LIMIT 100;
