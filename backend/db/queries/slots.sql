-- name: CreateSlot :one
INSERT INTO pickup_slots (vendor_id, starts_at, ends_at, capacity)
VALUES ($1, $2, $3, $4)
ON CONFLICT (vendor_id, starts_at) DO NOTHING
RETURNING *;

-- name: ListSlots :many
SELECT * FROM pickup_slots
WHERE vendor_id = sqlc.arg('vendor_id')
  AND starts_at >= sqlc.arg('from_ts')
  AND starts_at < sqlc.arg('to_ts')
ORDER BY starts_at;

-- name: GetSlot :one
SELECT * FROM pickup_slots WHERE id = $1;

-- name: UpdateSlotCapacity :one
UPDATE pickup_slots SET capacity = sqlc.arg('capacity')
WHERE id = sqlc.arg('id') AND vendor_id = sqlc.arg('vendor_id') AND booked_count <= sqlc.arg('capacity')
RETURNING *;

-- name: ReserveSlot :one
-- The heart of the quota logic. A single conditional UPDATE: Postgres takes a
-- row lock, re-checks the WHERE clause against the latest committed row, and
-- only then increments. Fifty concurrent requests for a capacity-10 slot give
-- exactly ten successes. Ordering closes 10 minutes before the slot starts.
UPDATE pickup_slots
SET booked_count = booked_count + 1
WHERE id = sqlc.arg('id')
  AND booked_count < capacity
  AND starts_at > now() + interval '10 minutes'
  AND starts_at >= sqlc.arg('day_start')
  AND starts_at < sqlc.arg('day_end')
RETURNING *;

-- name: ReleaseSlot :exec
UPDATE pickup_slots SET booked_count = booked_count - 1
WHERE id = $1 AND booked_count > 0;
