-- name: CreateCanteen :one
INSERT INTO canteens (name, location) VALUES ($1, $2) RETURNING *;

-- name: ListCanteens :many
SELECT * FROM canteens ORDER BY name;

-- name: GetCanteenByName :one
SELECT * FROM canteens WHERE name = $1 LIMIT 1;

-- name: CreateVendor :one
INSERT INTO vendors (canteen_id, owner_user_id, name)
VALUES ($1, $2, $3)
RETURNING *;

-- name: ListVendors :many
SELECT * FROM vendors
WHERE (sqlc.narg('canteen_id')::uuid IS NULL OR canteen_id = sqlc.narg('canteen_id'))
ORDER BY name;

-- name: GetVendor :one
SELECT * FROM vendors WHERE id = $1;

-- name: GetVendorByOwner :one
SELECT * FROM vendors WHERE owner_user_id = $1;

-- name: SetVendorOpen :one
UPDATE vendors SET is_open = $2 WHERE id = $1 RETURNING *;
