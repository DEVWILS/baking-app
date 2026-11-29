-- name: ReserveStock :one
-- The guard in the WHERE clause is what stops two buyers taking the last
-- loaf: concurrent updates to one row serialize on its row lock, and the
-- second re-checks the condition against the first one's result.
UPDATE inventory
SET reserved = reserved + @qty::int
WHERE product_id = @product_id
  AND bake_date = @bake_date
  AND reserved + @qty::int <= capacity
RETURNING reserved;

-- name: ReleaseStockForOrders :exec
-- Quantities are summed per product and day first: UPDATE ... FROM applies
-- only one matching source row per target row, so two expired orders for
-- the same loaf would otherwise release only one of them.
UPDATE inventory i
SET reserved = i.reserved - r.qty
FROM (
    SELECT oi.product_id, o.pickup_date, SUM(oi.quantity)::int AS qty
    FROM order_items oi
    JOIN orders o ON o.id = oi.order_id
    WHERE oi.order_id = ANY(@order_ids::uuid[])
    GROUP BY oi.product_id, o.pickup_date
) r
WHERE i.product_id = r.product_id AND i.bake_date = r.pickup_date;

-- name: SetInventoryCapacity :one
INSERT INTO inventory (product_id, bake_date, capacity)
VALUES (@product_id, @bake_date, @capacity)
ON CONFLICT (product_id, bake_date) DO UPDATE SET capacity = EXCLUDED.capacity
RETURNING *;

-- name: OpenBakeDay :execrows
-- Opens a bake day for sale using each active product's daily batch size.
-- Days that already exist keep whatever capacity an admin set.
INSERT INTO inventory (product_id, bake_date, capacity)
SELECT p.id, @bake_date::date, p.daily_capacity
FROM products p
WHERE p.active
ON CONFLICT (product_id, bake_date) DO NOTHING;

-- name: GetInventory :one
SELECT * FROM inventory WHERE product_id = @product_id AND bake_date = @bake_date;
