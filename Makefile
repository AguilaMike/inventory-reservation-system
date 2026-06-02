# Reservation System — root Makefile
#
# Phase 1 (T003) ships the target surface. Bodies that depend on files
# arriving in later tasks are TODO[T###] placeholders — when that task
# lands, its commit replaces the placeholder with the real one-liner.
# This keeps every commit internally consistent: `make <target>` either
# does its real job or tells you exactly which task will wire it.
#
# Targets mirror the developer commands documented in
# specs/001-reservation-system/quickstart.md §3 and §5.

.PHONY: bootstrap up down migrate run test test-race cover cover-html openapi-lint clean

# Install backend and frontend dependencies. Idempotent.
# Backend deps land in T001 (go.mod); frontend deps in T002 (package*.json).
bootstrap:
	cd backend && go mod download
	cd frontend && npm ci

# Start the local Postgres container in the background.
up:
	docker compose up -d

# Stop and remove the local Postgres container (the named volume persists).
down:
	docker compose down

# Apply database migrations via the goose CLI as a manual escape hatch.
# This is schema-only; the server's startup path (`make run`) also
# applies db/seed.sql AFTER migrations. Use this target when you want
# to inspect schema state without launching the server.
#
# Requires goose CLI: go install github.com/pressly/goose/v3/cmd/goose@v3.27.1
# Honors DATABASE_URL if exported; falls back to the local docker compose default.
migrate:
	@command -v goose >/dev/null 2>&1 || { \
		echo "goose CLI not installed. Run:"; \
		echo "  go install github.com/pressly/goose/v3/cmd/goose@v3.27.1"; \
		exit 1; \
	}
	goose -dir db/migrations postgres "$${DATABASE_URL:-postgres://reservation:reservation@localhost:5432/reservation?sslmode=disable}" up

# Run the API server on $$HTTP_ADDR (default :8080).
# The server bootstrap (cmd/api/main.go T023) applies db/migrations/
# AND db/seed.sql at startup before listening, so `make migrate` is
# strictly optional. Phase 3+ tasks (T041, T057, T065) extend the
# composition root with business handlers and the WebSocket hub.
#
# DATABASE_URL falls back to the local docker compose default if not
# set in the environment.
run:
	cd backend && DATABASE_URL="$${DATABASE_URL:-postgres://reservation:reservation@localhost:5432/reservation?sslmode=disable}" go run ./cmd/api

# Backend tests, single pass, no race detector. Fast feedback loop.
# Works today — Go module exists since T001 (empty packages are valid).
test:
	cd backend && go test ./...

# Constitution Principle II green-gate: race detector + 10 invocations
# to surface intermittent races in the four mandatory concurrency tests
# (T043, T044, T045, T058).
test-race:
	cd backend && go test ./... -race -count=10

# Backend coverage: writes the profile to backend/coverage.out and prints
# a per-function breakdown (the final `total:` line is the headline number).
# data-model.md §7 holds the domain/ package to 100% branch coverage.
cover:
	cd backend && go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out

# Same profile, rendered as a navigable HTML report at backend/coverage.html.
# Open it in a browser to see line-by-line hit/miss highlighting.
cover-html: cover
	cd backend && go tool cover -html=coverage.out -o coverage.html
	@echo "report written to backend/coverage.html"

# Lint the OpenAPI contract AND check the spec-snapshot vs the repo-root
# copy do not drift (Constitution Technical Standards: OpenAPI is source
# of truth, drift is a blocker). Three checks: existence, no-drift, and a
# real schema lint via Redocly CLI (T074, configured by redocly.yaml).
# Redocly runs through npx so no permanent dependency is added; the first
# run downloads it (needs network), later runs hit the npx cache.
openapi-lint:
	@test -f contracts/openapi.yaml \
		|| (echo "contracts/openapi.yaml missing"; exit 1)
	@diff -q contracts/openapi.yaml specs/001-reservation-system/contracts/openapi.yaml \
		|| (echo "OpenAPI drift detected between repo-root copy and spec snapshot"; exit 1)
	@echo "openapi.yaml exists and matches spec snapshot"
	npx --yes @redocly/cli@latest lint contracts/openapi.yaml

# Sweep build artifacts. `rm -rf` and `rm -f` are no-ops on missing paths,
# so this works today even though some artifacts won't exist until later
# phases produce them.
clean:
	rm -rf frontend/dist frontend/.vite frontend/coverage
	rm -f backend/api backend/cmd/api/api backend/coverage.out backend/coverage.html
