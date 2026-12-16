.PHONY: check-configurations build lint lint-go lint-frontend typecheck test-unit test-db test-integration test migrate migrate-extensions seed server frontend check check-extensions check-all changelog

# Default environment variables for local development
export TENANT_DB_USER ?= metapus
export TENANT_DB_PASSWORD ?= metapus
VERSION ?= dev
LDFLAGS := -ldflags="-X main.Version=$(VERSION) -X main.BuildTime=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)"

# Build
build:
	go build $(LDFLAGS) -o bin/ ./cmd/server ./cmd/worker ./cmd/tenant ./cmd/seed ./cmd/crypto-server ./cmd/crypto-worker ./cmd/crypto-tenant ./cmd/crypto-seed ./cmd/trade-server ./cmd/trade-worker ./cmd/trade-tenant ./cmd/trade-seed ./cmd/automotive-server ./cmd/automotive-worker ./cmd/automotive-tenant ./cmd/automotive-seed

# Lint
lint:
	golangci-lint run ./...
	cd frontend && npm run lint

lint-go:
	golangci-lint run ./...

lint-frontend:
	cd frontend && npm run lint

# Type-check frontend
typecheck:
	cd frontend && npx tsc --noEmit

# Tests
test-unit:
	go test -short -race ./...

# Disposable in-memory PostgreSQL for integration tests (drops every database in it)
test-db:
	bash scripts/dev/test-postgres.sh

test-integration: export METAPUS_TEST_ADMIN_DSN ?= postgres://postgres:postgres@localhost:55432/postgres?sslmode=disable
test-integration:
	go run ./cmd/integration-test

.PHONY: test-pdf
test-pdf:
	go run ./cmd/pdf-renderer-smoke

test: test-unit

# Database (crypto tenants: the platform's, the crypto and the extensions' migrations)
migrate:
	go run ./cmd/crypto-tenant migrate --all

# Extension migrations (db/extensions/) are applied by every tenant migration
migrate-extensions: migrate

seed:
	go run ./cmd/crypto-seed

# Run
server:
	go run ./cmd/crypto-server

frontend:
	cd frontend && npm run configure -- crypto && npm run dev

# Extension compatibility check
check-extensions:
	@echo "=== Checking extension compatibility ==="
	@if [ -n "$$(find extensions -name '*.go' 2>/dev/null)" ]; then \
		go build ./extensions/... && \
		go vet ./extensions/... && \
		echo "=== Extensions OK ==="; \
	else \
		echo "=== No extensions found, skipping ==="; \
	fi

# Full check (CI-style)
check: build lint typecheck test-unit test-http-contracts

.PHONY: generate-http-contracts test-http-contracts
generate-http-contracts:
	go run ./cmd/http-contracts

test-http-contracts:
	go run ./cmd/http-contracts -check

# Full check including extensions
# Build every configuration (none, crypto, trade, the automotive add-on): Go commands and frontend
check-configurations:
	bash scripts/ci/check-configurations.sh

check-all: check check-extensions check-configurations

# Show changes of the public platform API (pkg/sdk) since the last commit;
# record them in docs/sdk/CHANGELOG.md and bump sdk.APIVersion
changelog:
	@echo "=== Changes in the platform API (pkg/sdk) ==="
	@git diff HEAD~1 -- pkg/sdk/ | grep "^[+-].*interface\|^[+-].*func\|^[+-].*type\|^[+-].*= " || echo "No API changes detected"
