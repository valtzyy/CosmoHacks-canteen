-- Campus canteen pre-order: initial schema.
-- All ids are UUIDs, all times are timestamptz, all prices are whole rupiah (integer).

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TYPE user_role AS ENUM ('student', 'vendor', 'admin');

CREATE TYPE order_status AS ENUM (
    'PLACED', 'PREPARING', 'READY', 'PICKED_UP', 'CANCELLED', 'EXPIRED'
);

CREATE TABLE users (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name          text NOT NULL,
    email         text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    role          user_role NOT NULL DEFAULT 'student',
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE canteens (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    location   text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE vendors (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    canteen_id    uuid NOT NULL REFERENCES canteens (id) ON DELETE CASCADE,
    owner_user_id uuid NOT NULL UNIQUE REFERENCES users (id) ON DELETE RESTRICT,
    name          text NOT NULL,
    is_open       boolean NOT NULL DEFAULT true,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX vendors_canteen_idx ON vendors (canteen_id);

-- daily_stock is the vendor's pre-order allocation for the day, not the whole
-- kitchen stock. Walk-in (offline) sales are never recorded here.
-- is_available is the "close pre-order" switch for one menu item.
CREATE TABLE menu_items (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vendor_id    uuid NOT NULL REFERENCES vendors (id) ON DELETE CASCADE,
    name         text NOT NULL,
    description  text NOT NULL DEFAULT '',
    price        integer NOT NULL CHECK (price > 0),
    daily_stock  integer NOT NULL DEFAULT 0 CHECK (daily_stock >= 0),
    stock_left   integer NOT NULL DEFAULT 0 CHECK (stock_left >= 0),
    stock_date   date NOT NULL DEFAULT CURRENT_DATE,
    is_available boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX menu_items_vendor_idx ON menu_items (vendor_id);

CREATE TABLE pickup_slots (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    vendor_id    uuid NOT NULL REFERENCES vendors (id) ON DELETE CASCADE,
    starts_at    timestamptz NOT NULL,
    ends_at      timestamptz NOT NULL,
    capacity     integer NOT NULL CHECK (capacity > 0),
    booked_count integer NOT NULL DEFAULT 0,
    -- Last line of defence: even buggy application code can never overbook.
    CHECK (booked_count BETWEEN 0 AND capacity),
    CHECK (ends_at > starts_at),
    UNIQUE (vendor_id, starts_at)
);

CREATE TABLE orders (
    id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id                uuid NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    vendor_id              uuid NOT NULL REFERENCES vendors (id) ON DELETE RESTRICT,
    slot_id                uuid NOT NULL REFERENCES pickup_slots (id) ON DELETE RESTRICT,
    status                 order_status NOT NULL DEFAULT 'PLACED',
    total_price            integer NOT NULL CHECK (total_price > 0),
    note                   text NOT NULL DEFAULT '',
    idempotency_key        text NOT NULL,
    -- sha256 of the canonical request body, to detect a reused key with a different body.
    request_hash           bytea NOT NULL,
    -- Only a hash of the pickup code is stored; see internal/pickup.
    pickup_code_hash       bytea NOT NULL UNIQUE,
    -- Last 6 characters of the code, for typing by hand when the camera fails.
    pickup_short           text NOT NULL,
    pickup_code_expires_at timestamptz NOT NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX orders_vendor_slot_status_idx ON orders (vendor_id, slot_id, status);
CREATE INDEX orders_user_created_idx ON orders (user_id, created_at DESC);
CREATE INDEX orders_vendor_short_idx ON orders (vendor_id, pickup_short) WHERE status = 'READY';

CREATE TABLE order_items (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id     uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    menu_item_id uuid NOT NULL REFERENCES menu_items (id) ON DELETE RESTRICT,
    quantity     integer NOT NULL CHECK (quantity BETWEEN 1 AND 10),
    -- Copied at order time so old totals never change when the menu price changes.
    unit_price   integer NOT NULL CHECK (unit_price > 0)
);

CREATE INDEX order_items_order_idx ON order_items (order_id);

-- Append-only audit trail of every status change.
CREATE TABLE order_events (
    id            bigserial PRIMARY KEY,
    order_id      uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    from_status   order_status,
    to_status     order_status NOT NULL,
    actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX order_events_order_idx ON order_events (order_id, id);
