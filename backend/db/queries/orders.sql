-- name: CreateOrder :one
-- The id is chosen by the application because the pickup code is derived from it.
INSERT INTO orders (
    id, user_id, vendor_id, slot_id, total_price, note, idempotency_key,
    request_hash, pickup_code_hash, pickup_short, pickup_code_expires_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: CreateOrderItem :one
INSERT INTO order_items (order_id, menu_item_id, quantity, unit_price)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetOrder :one
SELECT * FROM orders WHERE id = $1;

-- name: GetOrderForUpdate :one
SELECT * FROM orders WHERE id = $1 FOR UPDATE;

-- name: GetOrderByIdempotencyKey :one
SELECT * FROM orders WHERE user_id = $1 AND idempotency_key = $2;

-- name: ListOrderItems :many
SELECT oi.*, mi.name AS menu_item_name
FROM order_items oi
JOIN menu_items mi ON mi.id = oi.menu_item_id
WHERE oi.order_id = $1
ORDER BY mi.name;

-- name: ListOrderItemsForOrders :many
SELECT oi.*, mi.name AS menu_item_name
FROM order_items oi
JOIN menu_items mi ON mi.id = oi.menu_item_id
WHERE oi.order_id = ANY(sqlc.arg('order_ids')::uuid[])
ORDER BY oi.order_id, mi.name;

-- name: ListUserOrders :many
SELECT o.*, v.name AS vendor_name, s.starts_at AS slot_starts_at, s.ends_at AS slot_ends_at
FROM orders o
JOIN vendors v ON v.id = o.vendor_id
JOIN pickup_slots s ON s.id = o.slot_id
WHERE o.user_id = sqlc.arg('user_id')
  AND (sqlc.narg('status')::order_status IS NULL OR o.status = sqlc.narg('status'))
ORDER BY o.created_at DESC
LIMIT 100;

-- name: ListVendorOrders :many
SELECT o.*, u.name AS customer_name, s.starts_at AS slot_starts_at, s.ends_at AS slot_ends_at
FROM orders o
JOIN users u ON u.id = o.user_id
JOIN pickup_slots s ON s.id = o.slot_id
WHERE o.vendor_id = sqlc.arg('vendor_id')
  AND (sqlc.narg('slot_id')::uuid IS NULL OR o.slot_id = sqlc.narg('slot_id'))
  AND (sqlc.narg('status')::order_status IS NULL OR o.status = sqlc.narg('status'))
  AND s.starts_at >= sqlc.arg('from_ts')
  AND s.starts_at < sqlc.arg('to_ts')
ORDER BY s.starts_at, o.created_at;

-- name: TransitionOrder :one
-- Conditional status change: only succeeds from the expected current status,
-- so two concurrent actors can never both move the same order.
UPDATE orders SET status = sqlc.arg('to_status'), updated_at = now()
WHERE id = sqlc.arg('id') AND status = sqlc.arg('from_status')
RETURNING *;

-- name: PickUpByCodeHash :one
-- Verifies and consumes a pickup code in one statement. A code works once.
UPDATE orders SET status = 'PICKED_UP', updated_at = now()
WHERE pickup_code_hash = sqlc.arg('code_hash')
  AND vendor_id = sqlc.arg('vendor_id')
  AND status = 'READY'
  AND pickup_code_expires_at > now()
RETURNING *;

-- name: FindReadyByShortCode :many
SELECT * FROM orders
WHERE vendor_id = $1 AND pickup_short = $2 AND status = 'READY' AND pickup_code_expires_at > now();

-- name: GetOrderByCodeHash :one
SELECT * FROM orders WHERE pickup_code_hash = $1;

-- name: InsertOrderEvent :one
INSERT INTO order_events (order_id, from_status, to_status, actor_user_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListOrderEvents :many
SELECT * FROM order_events WHERE order_id = $1 ORDER BY id;

-- name: ExpireReadyOrders :many
-- READY orders not collected 30 minutes after the slot ends. The food was
-- already cooked, so stock is not returned.
UPDATE orders o SET status = 'EXPIRED', updated_at = now()
FROM pickup_slots s
WHERE s.id = o.slot_id AND o.status = 'READY' AND s.ends_at + interval '30 minutes' < now()
RETURNING o.id, o.vendor_id, o.user_id;

-- name: CancelStalePlacedOrders :many
-- PLACED orders whose slot has already ended were never started by the vendor.
-- Running twice is safe: the second run matches nothing.
UPDATE orders o SET status = 'CANCELLED', updated_at = now()
FROM pickup_slots s
WHERE s.id = o.slot_id AND o.status = 'PLACED' AND s.ends_at < now()
RETURNING o.id, o.vendor_id, o.user_id, o.slot_id;

-- name: AdminStats :one
SELECT
    count(*)::bigint                                              AS total_orders,
    count(*) FILTER (WHERE status = 'PICKED_UP')::bigint          AS picked_up,
    count(*) FILTER (WHERE status = 'CANCELLED')::bigint          AS cancelled,
    count(*) FILTER (WHERE status = 'EXPIRED')::bigint            AS expired,
    COALESCE(sum(total_price) FILTER (WHERE status = 'PICKED_UP'), 0)::bigint AS revenue
FROM orders
WHERE created_at >= sqlc.arg('from_ts') AND created_at < sqlc.arg('to_ts');

-- name: AdminBusiestSlots :many
SELECT s.id, s.starts_at, s.ends_at, s.capacity, s.booked_count, v.name AS vendor_name
FROM pickup_slots s
JOIN vendors v ON v.id = s.vendor_id
WHERE s.starts_at >= sqlc.arg('from_ts') AND s.starts_at < sqlc.arg('to_ts') AND s.booked_count > 0
ORDER BY s.booked_count DESC, s.starts_at
LIMIT 5;
