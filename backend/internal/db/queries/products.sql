-- name: ListMenu :many
-- Active products with their stock for one bake day. A product with no
-- inventory row for the day is not being baked and shows as sold out.
SELECT p.id, p.slug, p.name, p.description, p.category, p.price_minor, p.accent,
       COALESCE(i.capacity, 0)::int AS capacity,
       COALESCE(i.reserved, 0)::int AS reserved
FROM products p
LEFT JOIN inventory i ON i.product_id = p.id AND i.bake_date = @bake_date
WHERE p.active
ORDER BY p.id;

-- name: GetMenuProduct :one
SELECT p.id, p.slug, p.name, p.description, p.category, p.price_minor, p.accent,
       COALESCE(i.capacity, 0)::int AS capacity,
       COALESCE(i.reserved, 0)::int AS reserved
FROM products p
LEFT JOIN inventory i ON i.product_id = p.id AND i.bake_date = @bake_date
WHERE p.active AND p.slug = @slug;

-- name: ListProductsForAdmin :many
SELECT sqlc.embed(p),
       COALESCE(i.capacity, 0)::int AS capacity,
       COALESCE(i.reserved, 0)::int AS reserved,
       (i.product_id IS NOT NULL)::bool AS has_inventory
FROM products p
LEFT JOIN inventory i ON i.product_id = p.id AND i.bake_date = @bake_date
ORDER BY p.id;

-- name: GetProductsByIDs :many
SELECT * FROM products WHERE id = ANY(@ids::bigint[]) AND active;

-- name: GetProduct :one
SELECT * FROM products WHERE id = @id;

-- name: CreateProduct :one
INSERT INTO products (slug, name, description, category, price_minor, accent, daily_capacity, active)
VALUES (@slug, @name, @description, @category, @price_minor, @accent, @daily_capacity, @active)
RETURNING *;

-- name: InsertProductIfMissing :exec
-- Used by the demo seed: never overwrites edits an admin has made.
INSERT INTO products (slug, name, description, category, price_minor, accent, daily_capacity, active)
VALUES (@slug, @name, @description, @category, @price_minor, @accent, @daily_capacity, true)
ON CONFLICT (slug) DO NOTHING;

-- name: UpdateProduct :one
UPDATE products SET
    name           = COALESCE(sqlc.narg(name), name),
    description    = COALESCE(sqlc.narg(description), description),
    category       = COALESCE(sqlc.narg(category), category),
    price_minor    = COALESCE(sqlc.narg(price_minor), price_minor),
    accent         = COALESCE(sqlc.narg(accent), accent),
    daily_capacity = COALESCE(sqlc.narg(daily_capacity), daily_capacity),
    active         = COALESCE(sqlc.narg(active), active),
    updated_at     = now()
WHERE id = @id
RETURNING *;
