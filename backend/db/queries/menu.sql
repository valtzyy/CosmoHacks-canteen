-- name: ListMenuItems :many
SELECT * FROM menu_items WHERE vendor_id = $1 ORDER BY name;

-- name: GetMenuItem :one
SELECT * FROM menu_items WHERE id = $1;

-- name: CreateMenuItem :one
INSERT INTO menu_items (vendor_id, name, description, price, daily_stock, stock_left, stock_date, is_available)
VALUES ($1, $2, $3, $4, $5, $5, $6, $7)
RETURNING *;

-- name: UpdateMenuItem :one
-- Changing daily_stock re-sets today's remaining allocation, minus what was
-- already pre-ordered today (never below zero).
UPDATE menu_items SET
    name         = COALESCE(sqlc.narg('name'), name),
    description  = COALESCE(sqlc.narg('description'), description),
    price        = COALESCE(sqlc.narg('price'), price),
    stock_left   = CASE
                     WHEN sqlc.narg('daily_stock')::int IS NULL THEN stock_left
                     ELSE GREATEST(sqlc.narg('daily_stock')::int - (daily_stock - stock_left), 0)
                   END,
    daily_stock  = COALESCE(sqlc.narg('daily_stock'), daily_stock),
    is_available = COALESCE(sqlc.narg('is_available'), is_available),
    updated_at   = now()
WHERE id = sqlc.arg('id') AND vendor_id = sqlc.arg('vendor_id')
RETURNING *;

-- name: DeleteMenuItem :execrows
DELETE FROM menu_items m
WHERE m.id = sqlc.arg('id') AND m.vendor_id = sqlc.arg('vendor_id')
  AND NOT EXISTS (SELECT 1 FROM order_items oi WHERE oi.menu_item_id = m.id);

-- name: DecrementStock :one
-- Atomic conditional update: succeeds only if the item is open for pre-order,
-- belongs to the vendor, and has enough of today's allocation left.
UPDATE menu_items
SET stock_left = stock_left - sqlc.arg('qty')::int, updated_at = now()
WHERE id = sqlc.arg('id')
  AND vendor_id = sqlc.arg('vendor_id')
  AND is_available
  AND stock_left >= sqlc.arg('qty')::int
RETURNING id, price;

-- name: RestoreStock :exec
-- Only restores stock that belongs to today's allocation.
UPDATE menu_items
SET stock_left = LEAST(stock_left + sqlc.arg('qty')::int, daily_stock), updated_at = now()
WHERE id = sqlc.arg('id') AND stock_date = sqlc.arg('today')::date;

-- name: ResetDailyStock :execrows
UPDATE menu_items
SET stock_left = daily_stock, stock_date = sqlc.arg('today')::date, updated_at = now()
WHERE stock_date < sqlc.arg('today')::date;
