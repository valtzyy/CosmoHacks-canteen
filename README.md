# Campus Canteen Pre-order

**Order campus canteen food from class, pick a 15-minute pickup slot, and collect it with a QR code instead of queueing.**

Built for **Cosmo Hacks 2026**, theme *Tech for Student and Community Life*.

| Student: order is ready | Vendor: live order queue |
|---|---|
| <img src="docs/screenshots/student-order-ready.png" width="300"> | <img src="docs/screenshots/vendor-queue.png" width="520"> |

## The problem

Lunch breaks between classes are short. Most of that time goes to standing in the canteen queue, and students often come late to their next class or skip the meal. Canteen stalls have the opposite problem: everyone arrives at once, then the stall is quiet.

## What it does

**Students**
- Browse stalls and menus with the number of pre-order portions left today.
- Pick a pickup slot (15 minutes). Every slot has a capacity, so the stall never gets more orders than it can cook for that slot.
- Get a QR code, and follow the order status live (Placed, Preparing, Ready, Picked up) without refreshing.
- Cancel while the order is still Placed. Pay cash at pickup.

**Vendors (canteen stalls)**
- A live order queue grouped by pickup slot, with one-tap *Start preparing* and *Mark ready*.
- Scan the student's QR code with the phone or laptop camera (or type the 6-character backup code) to hand over the order. A code works only once.
- Set today's pre-order portions per item, and close pre-order for an item with one switch.
- Create a day of pickup slots in one go (for example 10:00 to 14:00, every 15 minutes, 10 orders each) and adjust capacity per slot.
- Pause all pre-orders for the stall.

**Campus admin**
- Register canteens and vendors, and see orders, cancellation rate, sales collected and the busiest slots.

### How stock works with walk-in customers

Stalls keep selling to walk-in customers, and the app does not try to track that. The number a vendor enters is only the **pre-order allocation**: if a stall cooks 40 portions and sets aside 15 for pre-orders, it enters 15. That number goes down automatically with each order and resets every morning. If walk-in customers buy the rest first, the vendor switches the item's pre-order off; orders already placed are still served, new ones are refused.

## Quick start

You need Docker.

```bash
docker compose up --build
```

- App: http://localhost:3000
- API docs (Swagger UI): http://localhost:8080/docs

The first start creates demo data: one canteen, two stalls with menus, and pickup slots from 07:00 to 22:00 for the next 7 days.

| Role | Email | Password |
|---|---|---|
| Student | `andi@student.test` | `student12345` |
| Student | `sinta@student.test` | `student12345` |
| Vendor (Warung Bu Sri) | `sri@canteen.test` | `vendor12345` |
| Vendor (Kedai Pak Budi) | `budi@canteen.test` | `vendor12345` |
| Admin | `admin@campus.test` | `admin12345` |

The login page also has one-tap demo buttons. A good demo is two browser windows side by side: a student places an order, the vendor marks it ready, and the student's screen changes by itself.

> Orders are for **today's** slots only, and ordering closes 10 minutes before a slot starts. The last demo slot starts at 21:45, so after 21:35 local time nothing is left to order today; log in as a vendor and create later slots under *Pickup slots*, or try again the next morning. The time zone is `APP_TZ` (default `Asia/Jakarta`).

> The camera scanner needs camera permission and a secure origin. `localhost` counts as secure; on another device use HTTPS or type the 6-character code.

## Architecture

```mermaid
flowchart LR
    S[Student browser] -- REST + SSE --> W
    V[Vendor browser] -- REST + SSE --> W
    W[nginx<br/>React build] -- /api --> A[Go API<br/>chi]
    A -- pgx --> P[(PostgreSQL)]
    A -. in-process .-> H[SSE hub]
    A -. every 5 min .-> J[Expiry job]
```

- **Backend:** Go, [chi](https://github.com/go-chi/chi) router, [pgx v5](https://github.com/jackc/pgx), SQL written by hand and turned into type-safe Go with [sqlc](https://sqlc.dev), [golang-migrate](https://github.com/golang-migrate/migrate) migrations embedded in the binary, JWT auth with bcrypt passwords.
- **Realtime:** Server-Sent Events using only the standard library (`http.Flusher`).
- **Background job:** a `time.Ticker` inside the API process, no separate worker.
- **Frontend:** React + Vite + TypeScript, `qrcode.react` to draw the QR, `html5-qrcode` for the camera scanner.
- **Deploy:** multi-stage Docker images (the API image is about 30 MB) and Docker Compose.

Handlers only read the request and write the response. All business rules live in `internal/order` and `internal/catalog`, so they are tested directly against a real Postgres.

## Design decisions

### 1. A slot can never be overbooked

When 50 students tap *Place order* at the same moment for a slot that holds 10, the naive "read remaining, then write" approach lets more than 10 through. Instead the API reserves the seat with one conditional `UPDATE`:

```sql
UPDATE pickup_slots
SET booked_count = booked_count + 1
WHERE id = $1
  AND booked_count < capacity
  AND starts_at > now() + interval '10 minutes'
RETURNING *;
```

Postgres locks the row and re-checks the `WHERE` clause against the latest committed value, so exactly 10 requests get a row back and the other 40 get `409 SLOT_FULL`. A `CHECK (booked_count BETWEEN 0 AND capacity)` constraint is the last line of defence even if the code had a bug.

Stock uses the same pattern (`stock_left >= qty AND is_available`). The seat, the stock and the order rows are written in **one transaction**, so a sold-out item rolls back the seat too. Items are locked in a fixed order (sorted by id) so two orders for the same items cannot deadlock. See [`db/queries/slots.sql`](backend/db/queries/slots.sql) and [`internal/order/service.go`](backend/internal/order/service.go).

### 2. A retried request never creates a second order

Campus Wi-Fi drops. If the app resends *Place order*, the student must not get two orders. The client creates one UUID per checkout attempt and sends it as the `Idempotency-Key` header.

- The key is stored with `UNIQUE (user_id, idempotency_key)`.
- Same key and same body: the API returns the existing order with `200` instead of `201`.
- Same key but a different body: `409 IDEMPOTENCY_CONFLICT`. The body is compared through a SHA-256 hash of the normalized request (`orders.request_hash`).
- Two identical requests at the exact same moment: one wins, the other hits the unique constraint, rolls back, and returns the winner's order.

### 3. Pickup codes are safe even if the database leaks

The pickup code is `HMAC-SHA256(server secret, order id)`, cut to 128 bits and written in base32 (26 characters). The database stores only `SHA-256(code)`, so a database dump cannot be used to collect anyone's food. Because the code is derived from the secret, the server can show it again to the order's owner after a page refresh without ever storing it.

Verification is one conditional update: the code's hash must match, the order must belong to this stall, be `READY` and not past its pickup window (30 minutes after the slot ends). It then becomes `PICKED_UP`, so the same QR cannot be used twice. The last 6 characters work as a typed backup when the camera fails.

### 4. A state machine with an audit trail

Order statuses are a Postgres enum: `PLACED → PREPARING → READY → PICKED_UP`, plus `CANCELLED` and `EXPIRED`. Which moves are allowed depends on who asks (a student may cancel only while `PLACED`), see [`internal/order/status.go`](backend/internal/order/status.go). Every change is written to `order_events`, which is append-only. Moves are conditional updates (`WHERE status = <expected>`), so two people acting on the same order at once cannot both succeed.

### 5. Clean-up runs itself

Every 5 minutes a job:
- resets each item's pre-order stock at the start of a new day,
- cancels `PLACED` orders whose slot has already ended (seat and stock are returned),
- expires `READY` orders not collected within 30 minutes (stock is not returned, the food was cooked).

Each step is an `UPDATE ... WHERE status = ... RETURNING`, so running it twice is harmless.

### Data model

| Table | Purpose |
|---|---|
| `users` | students, vendors and admins (`role` enum, bcrypt hash) |
| `canteens` | a canteen building |
| `vendors` | a stall in a canteen, owned by one vendor account; `is_open` pauses all pre-orders |
| `menu_items` | price in whole rupiah, `daily_stock` (pre-order allocation), `stock_left`, `is_available` (pre-order switch) |
| `pickup_slots` | `capacity`, `booked_count`, unique per stall and start time |
| `orders` | status, total, `idempotency_key`, `request_hash`, `pickup_code_hash` |
| `order_items` | quantity and `unit_price` copied at order time, so old totals never change |
| `order_events` | append-only status history |

The full schema is in [`backend/db/migrations`](backend/db/migrations).

## API

All endpoints are under `/api/v1` and documented in [`backend/api/openapi.yaml`](backend/api/openapi.yaml), served as Swagger UI at `/docs`. Errors have one shape:

```json
{ "error": { "code": "SLOT_FULL", "message": "this pickup slot is already full" } }
```

| Role | Endpoints |
|---|---|
| Public | `POST /auth/register`, `POST /auth/login`, `POST /auth/refresh` |
| Any user | `GET /me`, `GET /canteens`, `GET /vendors`, `GET /vendors/{id}/menu`, `GET /vendors/{id}/slots?date=` |
| Student | `POST /orders` (needs `Idempotency-Key`), `GET /orders`, `GET /orders/{id}`, `POST /orders/{id}/cancel`, `GET /orders/{id}/events` (SSE) |
| Vendor | `GET/PATCH /vendor/profile`, `GET/POST /vendor/menu-items`, `PATCH/DELETE /vendor/menu-items/{id}`, `GET /vendor/slots`, `POST /vendor/slots/bulk`, `PATCH /vendor/slots/{id}`, `GET /vendor/orders`, `POST /vendor/orders/{id}/status`, `POST /vendor/pickup/verify`, `GET /vendor/events` (SSE) |
| Admin | `POST /admin/canteens`, `POST /admin/vendors`, `GET /admin/stats` |

Order creation is rate limited per student (`429 RATE_LIMITED`). Browsers cannot set headers on an `EventSource`, so the two SSE endpoints also accept the token as `?access_token=`.

## Tests

The tests run against a real PostgreSQL that [testcontainers-go](https://golang.testcontainers.org) starts in Docker, so the concurrency tests exercise real row locks, not mocks.

```bash
make test               # everything, with the race detector
make test-concurrency   # just the headline tests, verbose
```

Output of the concurrency tests:

```
=== RUN   TestConcurrentOrdersNeverOverbookSlot
    service_integration_test.go:148: 50 concurrent orders for capacity 10: 10 placed, 40 SLOT_FULL, booked_count=10
--- PASS: TestConcurrentOrdersNeverOverbookSlot (0.34s)
=== RUN   TestConcurrentOrdersNeverOversellStock
    service_integration_test.go:192: 30 concurrent orders for 7 portions: 7 placed, 23 OUT_OF_STOCK
--- PASS: TestConcurrentOrdersNeverOversellStock (0.14s)
=== RUN   TestConcurrentRetriesCreateOneOrder
--- PASS: TestConcurrentRetriesCreateOneOrder (0.05s)
```

What is covered:
- slot quota and stock under 50 and 30 parallel requests,
- idempotent retries, including 10 identical requests at once,
- closed pre-order, closed slot, cancel returning seat and stock,
- the full vendor flow and pickup verification (wrong stall, not ready, used twice, typed short code),
- the clean-up job (and that running it twice changes nothing),
- an HTTP-level test of auth, roles, `201`/`200`/`409` responses and pickup,
- unit tests for tokens, pickup codes, status rules, request hashing and slot generation.

To use an existing empty database instead of Docker, set `TEST_DATABASE_URL`. GitHub Actions runs `sqlc diff`, `go vet`, all tests and the frontend build on every push.

## Running without Docker Compose

```bash
docker compose up -d db        # Postgres on localhost:5433 (or use any PostgreSQL 14+)
make api                       # API on :8080, migrates and seeds itself
make web                       # frontend on :5173, proxies /api to :8080
```

| Variable | Default | Meaning |
|---|---|---|
| `DATABASE_URL` | `postgres://canteen:canteen@localhost:5432/canteen?sslmode=disable` | PostgreSQL connection |
| `JWT_SECRET` | dev value | signs access and refresh tokens (16+ characters) |
| `PICKUP_SECRET` | dev value | derives pickup codes (16+ characters) |
| `APP_TZ` | `Asia/Jakarta` | campus time zone for "today" and slot times |
| `SEED_DEMO` | `false` (`true` in compose) | create demo data and keep demo slots topped up |
| `ACCESS_TTL` / `REFRESH_TTL` | `2h` / `168h` | token lifetimes |
| `JOB_INTERVAL` | `5m` | how often the clean-up job runs |
| `CORS_ORIGIN` | `*` | allowed origin when the frontend is served elsewhere |

Change both secrets and turn `SEED_DEMO` off for any real deployment.

## Project structure

```
backend/
  cmd/api/            entrypoint: config, migrations, jobs, HTTP server
  db/migrations/      SQL schema (golang-migrate)
  db/queries/         hand-written SQL, input for sqlc
  api/openapi.yaml    API description served at /docs
  internal/
    order/            ordering rules: quota, stock, idempotency, status, pickup, clean-up
    catalog/          menu items and pickup slots
    httpapi/          routes, auth middleware, handlers, SSE
    pickup/           pickup code generation and hashing
    auth/             JWT and passwords
    realtime/         in-process pub/sub for SSE
    db/               sqlc-generated code (do not edit)
    seed/, jobs/, clock/, config/, apperr/, dbmigrate/, testdb/
frontend/
  src/pages/student/  stall list, menu and checkout, my orders, order with QR
  src/pages/vendor/   order queue, scanner, menu and stock, slots
  nginx.conf          serves the build and proxies /api to the Go service
```

## Limitations and next steps

- Payment is cash at pickup. QRIS payment is the natural next step.
- The SSE hub lives in one API process. Running several replicas would need Postgres `LISTEN/NOTIFY` or Redis to fan events out.
- Push notifications (Web Push) so students hear about *Ready* even with the tab closed.
- Per-stall opening hours and slot templates, so vendors do not create slots by day.
