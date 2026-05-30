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

.PHONY: bootstrap up down migrate run test test-race openapi-lint clean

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

# Apply database migrations. Wired by T010 (pool) + T023 (composition root
# embedding the goose Go API and running db/migrations/ at startup).
migrate:
	@echo "TODO[T010+T023]: invoke goose against db/migrations/ using DATABASE_URL"

# Run the API server on $$HTTP_ADDR (default :8080).
# Wired by T023 (composition root), extended by T041 (US1 wiring),
# T057 (US2 wiring), T065 (US3 broadcaster swap).
run:
	@echo "TODO[T023]: cd backend && go run ./cmd/api"

# Backend tests, single pass, no race detector. Fast feedback loop.
# Works today — Go module exists since T001 (empty packages are valid).
test:
	cd backend && go test ./...

# Constitution Principle II green-gate: race detector + 10 invocations
# to surface intermittent races in the four mandatory concurrency tests
# (T043, T044, T045, T058).
test-race:
	cd backend && go test ./... -race -count=10

# Lint the OpenAPI contract AND check the spec-snapshot vs the repo-root
# copy do not drift (Constitution Technical Standards: OpenAPI is source
# of truth, drift is a blocker). T007 wires the existence + drift check;
# T074 will plug in a real schema linter on top.
openapi-lint:
	@test -f contracts/openapi.yaml \
		|| (echo "contracts/openapi.yaml missing"; exit 1)
	@diff -q contracts/openapi.yaml specs/001-reservation-system/contracts/openapi.yaml \
		|| (echo "OpenAPI drift detected between repo-root copy and spec snapshot"; exit 1)
	@echo "openapi.yaml exists and matches spec snapshot"
	@echo "TODO[T074]: plug in redocly/openapi-cli or equivalent for schema lint"

# Sweep build artifacts. `rm -rf` and `rm -f` are no-ops on missing paths,
# so this works today even though some artifacts won't exist until later
# phases produce them.
clean:
	rm -rf frontend/dist frontend/.vite frontend/coverage
	rm -f backend/api backend/cmd/api/api coverage.out coverage.html
