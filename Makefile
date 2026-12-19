.PHONY: up down test test-concurrency sqlc api web

up:            ## run everything (Postgres, API, web) with demo data
	docker compose up --build

down:          ## stop and delete the demo database
	docker compose down -v

test:          ## all backend tests (needs Docker for the Postgres container)
	cd backend && go test -race -count=1 ./...

test-concurrency: ## the headline tests, with their output
	cd backend && go test -race -count=1 -v -run 'Concurrent' ./internal/order/

sqlc:          ## regenerate Go code from db/queries/*.sql
	cd backend && sqlc generate

api:           ## run the API locally against the compose database (port 5433)
	cd backend && DATABASE_URL=postgres://canteen:canteen@localhost:5433/canteen?sslmode=disable SEED_DEMO=true go run ./cmd/api

web:           ## run the frontend dev server on :5173
	cd frontend && npm run dev
