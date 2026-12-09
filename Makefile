.PHONY: deps up down migrate generate test scorecard eval run-api run-console demo lint ci console-install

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
	@set -a; [ -f .env ] && . ./.env; set +a; \
	url="$${DATABASE_URL:-$(DATABASE_URL)}"; \
	for f in migrations/*.sql; do echo "migrate $$f"; psql "$$url" -v ON_ERROR_STOP=1 -f "$$f" || exit 1; done

generate:
	go run ./cmd/generate-fixtures

test:
	go test ./...
	cd apps/console && npm test --if-present

scorecard:
	go run ./cmd/scorecard -fixtures fixtures/invoices

# Golden eval. Exits non-zero when field, check, or fraud accuracy is below
# the thresholds in fixtures/golden/v1/manifest.json. No model keys required.
eval:
	go run ./cmd/eval -dir fixtures/golden/v1

run-api:
	@set -a; [ -f .env ] && . ./.env; set +a; go run ./cmd/factory serve

# Generate the synthetic corpus and serve the API with that queue loaded.
demo: generate
	@set -a; [ -f .env ] && . ./.env; set +a; go run ./cmd/factory serve -seed-fixtures fixtures/invoices

run-console:
	@set -a; [ -f .env ] && . ./.env; set +a; cd apps/console && npm run dev

lint:
	go vet ./...

ci: deps test scorecard eval lint
	@echo "CI OK"

console-install:
	cd apps/console && npm install
