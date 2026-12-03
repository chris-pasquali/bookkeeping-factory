.PHONY: deps up down migrate generate test scorecard run-api run-console demo lint ci console-install

export GOFLAGS ?=
DATABASE_URL ?= postgres://factory:factory@localhost:5432/bookkeeping?sslmode=disable

deps:
	go mod tidy
	cd apps/console && npm install

up:
	docker compose up -d

down:
	docker compose down

migrate:
	@command -v psql >/dev/null 2>&1 || { echo "psql required for migrate"; exit 1; }
	psql "$(DATABASE_URL)" -f migrations/001_init.sql

generate:
	go run ./cmd/generate-fixtures

test:
	go test ./...
	cd apps/console && npm test --if-present

scorecard:
	go run ./cmd/scorecard -fixtures fixtures/invoices

run-api:
	go run ./cmd/factory serve

# Generate the synthetic corpus and serve the API with that queue loaded.
demo: generate
	go run ./cmd/factory serve -seed-fixtures fixtures/invoices

run-console:
	cd apps/console && npm run dev

lint:
	go vet ./...

ci: deps test scorecard lint
	@echo "CI OK"

console-install:
	cd apps/console && npm install
