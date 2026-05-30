---
description: "Task list for the Reservation System feature implementation"
---

# Tasks: Reservation System

**Input**: Design documents from `/specs/001-reservation-system/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/openapi.yaml

**Tests**: Tests are **REQUIRED** for this feature. Constitution Principle II
mandates four concurrency / idempotency integration tests that must pass under
`go test ./... -race -count=10`. Domain-level unit tests are also required
(data-model.md §7). Tests that go beyond those two surfaces (e.g., handler
tests for trivial validation paths) are explicitly out of scope.

**Coverage note for FR-018 (404 on unknown identifiers)**: the 404 path is
covered *structurally* by the chain `domain.ErrItemNotFound` /
`domain.ErrReservationNotFound` (T012) → `interfaces/http/errors.go`
`WriteError` mapper (T019) → use-case branches (T034 for items, T055/T056
for reservations). No dedicated handler-level 404 integration test is
included; this is consistent with the rule above (trivial validation
paths are out of scope) and with the project's "test what matters" stance
(CLAUDE.md "Coding Principles").

**Organization**: Tasks are grouped by user story so each story can be shipped
as an independent increment. Phase 1 (Setup) and Phase 2 (Foundational) are
shared prerequisites; Phases 3–5 map to the three user stories from `spec.md`
(P1 → P2 → P3); Phase 6 closes the project.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: Maps to the user story in `spec.md` (US1, US2, US3)
- Exact file paths are included in every task

## Path Conventions

Web-app layout (see `plan.md` "Project Structure"):

- Backend Go module under `backend/`
- Frontend React app under `frontend/`
- Migrations at `db/migrations/` (repo root)
- OpenAPI authoritative copy at `contracts/openapi.yaml` (repo root), kept in
  sync with `specs/001-reservation-system/contracts/openapi.yaml`

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Bootstrap the build, lint, and local-dev surface for both
backend and frontend.

- [ ] T001 Create Go module and Onion directory skeleton: initialize `backend/go.mod` (module path, Go 1.26), create empty package directories under `backend/cmd/api/`, `backend/internal/domain/`, `backend/internal/application/{ports,usecases}/`, `backend/internal/infrastructure/{postgres,ws,ticker,logging}/`, `backend/internal/interfaces/http/{handlers,middleware,dto}/`, and `backend/internal/testutil/`. Add a placeholder `backend/cmd/api/main.go` that compiles to a no-op.
- [ ] T002 [P] Scaffold the React + Vite + TypeScript app under `frontend/` (`npm create vite@latest -- --template react-ts`); commit `frontend/package.json`, `vite.config.ts`, `tsconfig.json`, and the default `index.html` / `src/main.tsx` only; leave the example component empty.
- [ ] T003 [P] Add the root `Makefile` with targets `bootstrap`, `up`, `down`, `migrate`, `run`, `test`, `test-race`, `openapi-lint`, `clean` (one-line bodies are fine; later tasks will fill them in).
- [ ] T004 [P] Add `docker-compose.yml` at the repo root with a single `postgres:16` service (named volume, port 5432, user/password/database `reservation`).
- [ ] T005 [P] Add backend tooling configs: `backend/.golangci.yml` (govet, staticcheck, errcheck, gosec, gofmt, gocyclo cap 15) and `.editorconfig` at the repo root.
- [ ] T006 [P] Add frontend tooling configs: `frontend/.eslintrc.cjs`, `frontend/.prettierrc`, and the `lint` / `format` npm scripts.
- [ ] T007 [P] Copy the spec snapshot of the API contract to the repo-root canonical path: create `contracts/openapi.yaml` as a verbatim copy of `specs/001-reservation-system/contracts/openapi.yaml`, and document in the `Makefile`'s `openapi-lint` target that drift between the two is a blocker (Constitution Technical Standards).

**Checkpoint**: `make bootstrap` succeeds in a fresh clone; both backend and frontend compile to empty placeholders.

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Persistence, transactions, logging, HTTP scaffolding, error mapping,
and the health endpoints — none of which belong to a single user story.

**⚠️ CRITICAL**: No user story work begins until this phase is complete.

- [ ] T008 Write `db/migrations/0001_init.sql` with goose `-- +goose Up` / `-- +goose Down` directives inline (single-file convention; the `XXX.up.sql` / `XXX.down.sql` split is `golang-migrate/migrate` and panics under goose). Up creates the `items`, `reservations`, and `idempotency_keys` tables with all `CHECK` constraints, the two partial indexes on `reservations`, and the deterministic six-item seed exactly as listed in `data-model.md §5`. Down drops the three tables in FK-reverse order.
- [ ] T009 [P] Write `db/migrations/0002_reservation_code.sql` (same single-file goose convention) adding `reservation_code BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE` to `reservations` (see `research.md` R-09); Down drops the column.
- [ ] T010 Implement the pgx connection pool factory in `backend/internal/infrastructure/postgres/pool.go`: reads `DATABASE_URL`, `DB_MAX_CONNS`, `DB_MIN_CONNS`, `DB_MAX_CONN_LIFETIME` from the environment with the defaults from `docs/data-access-strategy.md §9`.
- [ ] T011 [P] Implement the structured logger factory in `backend/internal/infrastructure/logging/logger.go`: `slog.NewJSONHandler(os.Stdout, ...)`, level controlled by `LOG_LEVEL`, ISO-8601 timestamps, default attrs (`service`, `version`). Matches the envelope in `research.md` R-10.
- [ ] T012 [P] Declare sentinel domain errors in `backend/internal/domain/errors.go`: the nine values listed in `data-model.md §2` (`ErrItemNotFound`, `ErrReservationNotFound`, `ErrInvalidQuantity`, `ErrInvalidPayload`, `ErrInsufficientStock`, `ErrIdempotencyConflict`, `ErrMissingIdempotencyKey`, `ErrInvalidIdempotencyKey`, `ErrInvariantViolation`). No methods; just typed sentinel errors.
- [ ] T013 Define the `Tx` and `UnitOfWork` ports in `backend/internal/application/ports/unit_of_work.go` exactly as shown in `data-model.md §4`; `Tx` stays an opaque marker.
- [ ] T014 [P] Define the three repository ports (`ItemRepository`, `ReservationRepository`, `IdempotencyRepository`) in `backend/internal/application/ports/repositories.go` with the signatures in `data-model.md §4`.
- [ ] T015 [P] Define the `Broadcaster` port in `backend/internal/application/ports/broadcaster.go`, plus a no-op implementation `NoopBroadcaster` in `backend/internal/infrastructure/broadcaster/noop.go` (dedicated subdirectory — `infrastructure/ws/` is reserved for the real WebSocket hub, T062–T064) so the use cases can be wired before Phase 5 lands the real hub.
- [ ] T016 [P] Define the `Clock` port in `backend/internal/application/ports/clock.go` plus a `RealClock` in the same file (returns `time.Now().UTC()`).
- [ ] T017 Implement the PostgreSQL `UnitOfWork` adapter in `backend/internal/infrastructure/postgres/unit_of_work.go`: opens a `pgx.Tx` with `pgx.TxOptions{IsoLevel: pgx.ReadCommitted}`, commits on success, rolls back on any returned error, and exposes the underlying `pgx.Tx` via a private concrete struct that satisfies `ports.Tx`.
- [ ] T018 Build the Chi router skeleton in `backend/internal/interfaces/http/router.go` and wire the cross-cutting middleware in `backend/internal/interfaces/http/middleware/`: `request_id.go` (generate if missing, echo in `X-Request-ID`), `recovery.go` (panic → 500 with `internal_error` envelope), `logging.go` (slog access log keyed by request_id), and `cors.go` (allow the Vite dev origin in development).
- [ ] T019 Implement the HTTP error envelope mapper in `backend/internal/interfaces/http/errors.go`: a single `WriteError(w, r, err)` function that maps each sentinel domain error from T012 to the `code`/`status` pair declared in `data-model.md §2` and `contracts/openapi.yaml`. Handlers MUST go through this function instead of writing status codes directly.
- [ ] T020 [P] Implement `GET /healthz` in `backend/internal/interfaces/http/handlers/health.go`: returns `200 {"status":"ok"}` unconditionally; no DB call (FR-022, `research.md` R-11).
- [ ] T021 Implement `GET /readyz` in the same `health.go`: runs `pool.Ping(ctx)` with a 500 ms timeout; `200` on success, `503` with `internal_error` envelope on failure (FR-022).
- [ ] T022 [P] Build the test-DB helper in `backend/internal/testutil/postgres.go`: a `StartPostgres(t *testing.T)` function using `testcontainers-go` (`postgres:16` image), runs `db/migrations/` via the goose Go API, returns a connected `*pgxpool.Pool` and registers a `t.Cleanup` that truncates `items`, `reservations`, `idempotency_keys` with `RESTART IDENTITY CASCADE`.
- [ ] T023 Wire the composition root in `backend/cmd/api/main.go`: load env, build logger (T011), open pool (T010), run goose-embedded migrations against `db/migrations/`, build the Chi router (T018) with the health handlers (T020, T021), and start the HTTP server on `HTTP_ADDR` (default `:8080`). Use-case wiring is added by later phases.

**Checkpoint**: `make up && make migrate && make run` starts the backend; `curl /healthz` returns `200`, `curl /readyz` returns `200` once the pool is warm. No business endpoint exists yet.

---

## Phase 3: User Story 1 — Browse and Reserve Stock Atomically (Priority: P1) 🎯 MVP

**Goal**: A shopper can `GET /items`, `POST /reservations` against any seeded
item, see the new reservation appear in their sidebar with a 60-second countdown,
and watch the server reclaim stock automatically when the timer expires —
including under 100 concurrent requests against the same item.

**Independent Test**: `spec.md` User Story 1 "Independent Test" runs end-to-end
without any release button and without WebSocket. Real-time sync is NOT required
for US1 (that's US3); the frontend can fetch `/items` on a 5-second poll or
require a manual refresh — the *server* correctness is what's being tested.

### Domain layer (zero deps)

- [ ] T024 [P] [US1] Implement `domain.Item` in `backend/internal/domain/item.go`: fields (`ID`, `Name`, `TotalStock`, `ReservedStock`, `CreatedAt`, `UpdatedAt`) and methods `Reserve(qty int) error` (returns `ErrInvalidQuantity` / `ErrInsufficientStock`) and `Release(qty int) error` (returns `ErrInvariantViolation` if qty > reserved_stock). Derived `AvailableStock()` and `OutOfStock()` are methods, never persisted (data-model.md §1.1).
- [ ] T025 [P] [US1] Implement `domain.Reservation` in `backend/internal/domain/reservation.go`: fields per `data-model.md §1.2`, a `NewReservation(itemID, qty, now)` constructor that:
  - generates `id` via `uuid.NewRandom()` from `github.com/google/uuid` (UUID v4, reads from `crypto/rand` — the cryptographically secure path required by FR-019). The constructor returns `(*Reservation, error)`; an RNG failure is propagated, never swallowed.
  - sets `expires_at = now.Add(60 * time.Second)`,
  - sets `status = "active"`.

  Add a `Status` type with the three valid values (`active`, `released`, `expired`). No status mutators on the struct — status transitions happen through repository updates so the transaction owns the change. The `reservation_code` is left zero-valued by `NewReservation`; it is populated by `Insert` (T031) from the DB-issued `GENERATED ALWAYS AS IDENTITY` column.
- [ ] T026 [P] [US1] Implement `domain.IdempotencyRecord` and the canonical-JSON SHA-256 hashing helper in `backend/internal/domain/idempotency.go`: `CanonicalSHA256(payload []byte) string` sorts JSON object keys lexicographically and re-serializes before hashing. This is the function `POST /reservations` uses to compute `request_hash` (data-model.md §1.3, research.md R-07).

### Domain unit tests (Constitution Principle V; required)

- [ ] T027 [P] [US1] Unit tests for `domain.Item.Reserve` and `domain.Item.Release` in `backend/internal/domain/item_test.go`: happy path, `ErrInvalidQuantity` for `qty <= 0`, `ErrInsufficientStock` at the boundary (`available == 0` and `available == qty - 1`), `ErrInvariantViolation` for over-release. Pure Go, no DB.
- [ ] T028 [P] [US1] Unit tests for `NewReservation` and the lifecycle invariants in `backend/internal/domain/reservation_test.go`: `expires_at = created_at + 60s`, initial status is `active`, status enum is closed.
- [ ] T029 [P] [US1] Unit tests for `CanonicalSHA256` in `backend/internal/domain/idempotency_test.go`: identical payloads with re-ordered keys hash to the same value; whitespace-only changes do not affect the hash; semantically different payloads hash differently.

### Persistence adapters

- [ ] T030 [P] [US1] Implement `postgres.ItemRepository` in `backend/internal/infrastructure/postgres/item_repository.go`:
  - `List(ctx)` — pool-backed read; runs the lazy-filter SQL from `data-model.md §3.4` (SELECT items joined with `COALESCE(SUM(quantity)` from active reservations where `expires_at > NOW()`, else 0)). The persisted `items.reserved_stock` column is NOT read by this query (FR-012 + Constitution "TTL evaluation": lazy expiration is mandatory on reads).
  - `LockForUpdate(ctx, tx, id)` — `SELECT ... FROM items WHERE id=$1 FOR UPDATE` inside the supplied `ports.Tx`; reads the persisted `reserved_stock` column for the write path.
  - `UpdateReservedStock(ctx, tx, id, reserved)` — UPDATE inside the supplied `ports.Tx`.

  The struct holds the `*pgxpool.Pool` injected at construction (used only by `List`); write methods always go through the `ports.Tx` parameter.
- [ ] T031 [P] [US1] Implement `postgres.ReservationRepository` in `backend/internal/infrastructure/postgres/reservation_repository.go`: `Insert` (returns the DB-issued `reservation_code`), `GetByID`, `UpdateStatus`, `ListExpired` (filters `status='active' AND expires_at <= NOW()`).
- [ ] T032 [P] [US1] Implement `postgres.IdempotencyRepository` in `backend/internal/infrastructure/postgres/idempotency_repository.go`: `Find` (returns `nil, nil` when no row; nil-and-nil deliberately, callers branch on the returned pointer), `Store` (inserts with `(key, request_hash, response_body, response_status, reservation_id)`).

### Application use cases

- [ ] T033 [P] [US1] Implement `usecases.ListInventory` in `backend/internal/application/usecases/list_inventory.go`: calls `ItemRepo.List(ctx)` outside any transaction and returns DTOs.
- [ ] T034 [US1] Implement `usecases.ReserveItem` in `backend/internal/application/usecases/reserve_item.go`: the full UoW transaction described in `data-model.md §3.1` (idempotency `Find` → branch on hash → `LockForUpdate` → `Item.Reserve` → persist item & reservation → idempotency `Store`). The replay branch returns a typed `ReplayResponse{status, body}` so the handler can write the original status code verbatim. On commit success the use case calls `Broadcaster.Publish("inventory.updated", item)` — wired to `NoopBroadcaster` until Phase 5. **Logging (FR-021, `research.md` R-10)**: the constructor accepts a `*slog.Logger`; the use case emits structured events keyed by `msg`: `idempotency.hit` / `idempotency.miss` / `idempotency.conflict` on the `Find` branches, `lock.acquired` after `LockForUpdate` succeeds, `stock.updated` after `UpdateReservedStock`, `reservation.created` after commit, `broadcast.published` after the publish call. Each line carries `request_id`, `idempotency_key`, `item_id`, `reservation_id` (when known), `quantity`, and `duration_ms`.
- [ ] T035 [US1] Implement `usecases.ReclaimExpired` in `backend/internal/application/usecases/reclaim_expired.go`: the loop described in `data-model.md §3.3`. Returns the set of `(affected items, expired reservations)` so the caller can broadcast post-commit. **Logging (FR-021, R-10)**: the constructor accepts a `*slog.Logger`. Emit `lock.acquired` per affected item, `stock.updated` per item, `reservation.expired` per row. Same envelope and attrs as T034.
- [ ] T036 [US1] Implement the 5-second server tick in `backend/internal/infrastructure/ticker/ticker.go`: a `Start(ctx, interval)` function that runs `ReclaimExpired` on a `time.Ticker`, logs a single line per tick (count of items affected, count of reservations expired), and broadcasts `inventory.updated` + `reservation.expired` post-commit. Interval is `EXPIRATION_TICK_INTERVAL` (default `5s`).

### HTTP layer

- [ ] T037 [P] [US1] DTOs for the inventory and reservation responses in `backend/internal/interfaces/http/dto/`: `Item`, `Reservation`, `CreateReservationRequest`, `ReleaseResponse`, `ErrorEnvelope`. JSON tags MUST match `contracts/openapi.yaml` exactly.
- [ ] T038 [US1] Implement the `Idempotency-Key` extractor middleware in `backend/internal/interfaces/http/middleware/idempotency_key.go`: presence check (→ `ErrMissingIdempotencyKey`), format check (ASCII printable, 1..255 chars → `ErrInvalidIdempotencyKey`). Stores the key in the request context.
- [ ] T039 [US1] Implement `GET /items` in `backend/internal/interfaces/http/handlers/inventory.go`: calls `usecases.ListInventory`, returns the response shape from `contracts/openapi.yaml`.
- [ ] T040 [US1] Implement `POST /reservations` in `backend/internal/interfaces/http/handlers/reservations.go`: reads body, computes canonical SHA-256, calls `usecases.ReserveItem`, handles both `ReplayResponse` (write stored status + body) and the normal success path (`201` with DTO). All errors flow through the mapper from T019.
- [ ] T041 [US1] Wire the US1 endpoints, middleware, ticker, and use-case constructors in `backend/cmd/api/main.go`: inject the real repositories (T030–T032), `RealClock` (T016), `NoopBroadcaster` (T015), and the `*slog.Logger` built in T011 into the use cases. Register `GET /items` and `POST /reservations` on the router (T018). Start the ticker goroutine (T036) with a context tied to the server lifecycle.

### Integration tests (Constitution Principle II; required)

- [ ] T042 [US1] Integration tests for `GET /items` in `backend/internal/interfaces/http/handlers/inventory_test.go` (`testcontainers` Postgres, migrations applied). Two cases:
  - **Baseline**: verifies six seeded items and the derived fields (`available_stock`, `out_of_stock`).
  - **Lazy filter (FR-012, "clients reading the inventory after the deadline see the returned stock even before the reclaim tick runs")**: insert a reservation with `status='active'` and `expires_at` already in the past (i.e., the 5 s tick has not run yet); call `GET /items`; assert the response reports the stock as released — the lazy SQL excludes the expired reservation even before reclaim. Persisted `items.reserved_stock` is NOT touched by this test.
- [ ] T043 [US1] **Concurrency test 1** — `TestReserve_LastUnit_Concurrent` in `backend/internal/infrastructure/postgres/concurrency_reserve_test.go`: seed an item with `total_stock=1`, fire 50 goroutines calling `usecases.ReserveItem` concurrently, assert exactly one returns success and 49 return `ErrInsufficientStock`; `items.reserved_stock` MUST equal 1 at end.
- [ ] T044 [US1] **Concurrency test 2** — `TestReserve_TenSlots_HundredRequests` in the same package: seed an item with `total_stock=10`, fire 100 goroutines, assert exactly 10 succeed, 90 fail, no CHECK-constraint violation, `reserved_stock=10` at end.
- [ ] T045 [US1] **Concurrency test 3** — `TestReserve_SameIdempotencyKey_Parallel` in the same package: two goroutines race with the same `Idempotency-Key` and the same payload; both responses MUST contain the same reservation UUID and `reservation_code`; `items.reserved_stock` decrements exactly once.
- [ ] T046 [US1] Integration test for the divergent-payload idempotency case (`Edge Case 3`, FR-005) in the same package: same key, different payloads → second call returns `409 idempotency_conflict`.
- [ ] T047 [US1] Integration test for the ticker `ReclaimExpired` in `backend/internal/application/usecases/reclaim_expired_test.go`: seed an item, insert a reservation with `expires_at` already in the past, run `ReclaimExpired`, assert the reservation flips to `expired`, the item's `reserved_stock` is restored, and the `inventory.updated` / `reservation.expired` payloads are captured by a fake broadcaster.

### Frontend

- [ ] T048 [P] [US1] Typed API client for `GET /items` in `frontend/src/api/items.ts`; types generated or hand-mirrored from `contracts/openapi.yaml`.
- [ ] T049 [P] [US1] Typed API client for `POST /reservations` in `frontend/src/api/reservations.ts`; client-side generates the `Idempotency-Key` as a UUID v4 per request.
- [ ] T050 [P] [US1] `localStorage`-backed reservation-ID store in `frontend/src/state/reservationStore.ts`: append, list, remove, scoped under a single key; handles JSON-corruption gracefully (FR-017, spec.md Assumptions).
- [ ] T051 [US1] `InventoryGrid` component in `frontend/src/components/InventoryGrid.tsx` that renders a grid of `ItemCard`s from a `useItems()` hook.
- [ ] T052 [US1] `ItemCard` component in `frontend/src/components/ItemCard.tsx` showing name, available count, "Out of Stock" badge, a quantity input, and a Reserve button (disabled when out of stock). Calls the POST client (T049) and appends the returned reservation ID to the localStorage store (T050).
- [ ] T053 [US1] `ReservationSidebar` in `frontend/src/components/ReservationSidebar.tsx` listing the rows for IDs in the localStorage store, fetched from `/items` (server returns full inventory; sidebar derives status from it). No Release button yet (that's US2).
- [ ] T054 [US1] `ReservationRow` in `frontend/src/components/ReservationRow.tsx` rendering `#RES-NNN` (3-digit zero-pad per `research.md` R-09) and a live countdown derived from `expires_at - Date.now()`. When the visible counter reaches 00:00 the row enters an `expiring` visual state but is NOT removed locally (R-14).

**Checkpoint US1 complete**: a single browser can reserve up to total_stock units of any seeded item, see the reservation in the sidebar with a working countdown, and watch the dashboard refresh on its next poll to reflect the returned stock after 60 s. The four `go test ./... -race -count=10` concurrency invariants from the constitution are green for the reserve and reclaim paths.

---

## Phase 4: User Story 2 — Release a Reservation Manually (Priority: P2)

**Goal**: A shopper can click Release on any active reservation; the held
stock returns to the pool. Releasing the same reservation twice (or after
TTL expiry) is a safe no-op.

**Independent Test**: spec.md US2 "Independent Test" — reserve 2 units, click
Release before the timer expires, verify the sidebar row disappears and the
available count increases by 2; replay the DELETE → same response, no second
stock increase.

- [ ] T055 [US2] Implement `usecases.ReleaseReservation` in `backend/internal/application/usecases/release_reservation.go`: the UoW transaction described in `data-model.md §3.2`, including the short-circuit branches that return `already_released` / `already_expired` `ReleaseResponse` values without touching stock. Post-commit broadcast of `reservation.released` + `inventory.updated` when state actually changed. **Logging (FR-021, R-10)**: the constructor accepts a `*slog.Logger`. On the short-circuit branches emit `release.short_circuit` with `prior_status`; on the active branch emit `lock.acquired`, `stock.updated`, `reservation.released`, `broadcast.published`. Carry `request_id`, `reservation_id`, `item_id`, `quantity`, `duration_ms`.
- [ ] T056 [US2] Implement `DELETE /reservations/{id}` in `backend/internal/interfaces/http/handlers/reservations.go` (same file as `POST`): calls the use case, maps the three `status` values (`released`, `already_released`, `already_expired`) to `200` per the OpenAPI contract, maps `ErrReservationNotFound` to `404`.
- [ ] T057 [US2] Wire the new use case and route in `backend/cmd/api/main.go`: inject the shared repositories, `RealClock`, `NoopBroadcaster`, and the `*slog.Logger` into `usecases.ReleaseReservation`; register `DELETE /reservations/{id}` on the router.
- [ ] T058 [US2] **Concurrency test 4** — `TestRelease_TwiceIdempotent` in `backend/internal/infrastructure/postgres/concurrency_release_test.go`: sequential variant (release, then release again) and parallel variant (two goroutines releasing the same reservation). Both MUST return success; `items.reserved_stock` MUST decrement exactly once.
- [ ] T059 [US2] Integration test for the release-while-expiring race (`Edge Case 2`) in the same package: reservation reaches `expires_at`, the ticker runs and the handler runs nearly simultaneously; assert stock is returned exactly once and both calls observe a consistent end state.
- [ ] T060 [P] [US2] Typed API client for `DELETE /reservations/{id}` in `frontend/src/api/reservations.ts`.
- [ ] T061 [US2] Add the Release button to `frontend/src/components/ReservationRow.tsx`: calls the DELETE client (T060), removes the ID from the localStorage store on a `released`/`already_released`/`already_expired` response, surfaces any other error as a toast.

**Checkpoint US2 complete**: shoppers can manually release; double-clicks and replayed DELETE calls are no-ops; the four constitutional concurrency tests are now all four green.

---

## Phase 5: User Story 3 — Real-Time Awareness Across Shoppers (Priority: P3)

**Goal**: Within 1 second of any reserve, release, or expiration anywhere,
every other connected dashboard reflects the new state without a manual
refresh. After a transient disconnect, the client re-syncs within 1 second
of reconnect.

**Independent Test**: spec.md US3 "Independent Test" — two browsers, reserve
the last unit in window A, verify window B updates to "Out of Stock" within
1 s; drop window B's network for 10 s, restore, verify it re-syncs.

- [ ] T062 [US3] Implement the WebSocket hub in `backend/internal/infrastructure/ws/hub.go`: connection registry (`map[*Client]struct{}` behind a mutex), `Publish(eventType string, payload any)` non-blocking fanout (per-client send buffer; slow clients are evicted), and a `Run(ctx)` goroutine that handles register / unregister / broadcast on three internal channels.
- [ ] T063 [P] [US3] Implement the per-connection client in `backend/internal/infrastructure/ws/client.go`: `readPump` (drops anything inbound — the client is a passive subscriber per `research.md` R-12) and `writePump` (writes from a buffered channel; closes on context cancel or write timeout).
- [ ] T064 [US3] Implement the WebSocket upgrade handler in `backend/internal/interfaces/http/handlers/websocket.go`: `GET /ws`, anonymous accept, registers a new `Client` with the hub.
- [ ] T065 [US3] Replace `NoopBroadcaster` with the real hub in `backend/cmd/api/main.go`: the hub implements the `Broadcaster` port; the same instance is shared by the use cases (T034, T055), the ticker (T036), and the WebSocket handler (T064). The router gets the `GET /ws` route.
- [ ] T066 [P] [US3] Frontend WebSocket client in `frontend/src/ws/client.ts`: opens `ws://<host>/ws`, exponential-backoff reconnect with jitter (500 ms → 1 s → 2 s → 5 s, capped 10 s per `research.md` R-12), exposes a typed event emitter for the three event types from the OpenAPI annex.
- [ ] T067 [US3] On every successful reconnect the client calls `GET /items` and re-hydrates the inventory store within 1 s of reconnect (SC-007). Hook in `frontend/src/ws/reconnect.ts`.
- [ ] T068 [P] [US3] Reactive `useInventory()` hook backed by `useSyncExternalStore` in `frontend/src/state/inventoryStore.ts`: merges initial `GET /items` results with subsequent `inventory.updated` events.
- [ ] T069 [P] [US3] `Toast` component and an "Item Taken" toast trigger in `frontend/src/components/Toast.tsx`: shown when the user's `POST /reservations` returns `409 insufficient_stock` for an item the dashboard had shown as available (Edge Case 1, SC-006).
- [ ] T070 [US3] Hub fanout integration test in `backend/internal/infrastructure/ws/hub_test.go`: register N in-process clients, publish an event, assert all N receive it within 100 ms; assert that a slow client (never reads) does not block the others and is eventually evicted.
- [ ] T071 [US3] End-to-end WebSocket round-trip integration test in `backend/internal/interfaces/http/handlers/websocket_test.go`: start the server with `testcontainers` Postgres, connect a real `gorilla/websocket` client, fire a `POST /reservations` via HTTP, assert the client receives `inventory.updated` within 1 second containing the updated `Item` DTO.
- [ ] T072 [P] [US3] Vitest tests in `frontend/src/ws/client.test.ts`:
  - **Backoff schedule**: fake timers verify the 500 / 1000 / 2000 / 5000 / 10000 ms cap of the reconnect backoff (`research.md` R-12).
  - **Reconnect re-sync (SC-007, Edge Case 10)**: with MSW mocking `GET /items` and a fake WebSocket, simulate a 10 s disconnect during which the mocked inventory changes (e.g., the last unit of one item is reserved by another client); restore the WebSocket; assert the inventory store reflects the new state within 1 simulated second of reconnect.

**Checkpoint US3 complete**: opening two browsers shows real-time sync; the User Story 3 "Independent Test" in spec.md passes end-to-end.

---

## Phase 6: Polish & Cross-Cutting Concerns

**Purpose**: Final consolidation, documentation, and the green-gate run.

- [ ] T073 [P] Author the project `README.md` at the repo root: project overview, the LLM used (Claude Code, Opus 4.7 — required by the challenge), tech stack, how to run (delegates to `quickstart.md`), how to run the four concurrency tests, link to `spec.md` / `plan.md` / `tasks.md`, and the time log totals.
- [ ] T074 [P] Run `make openapi-lint` against `contracts/openapi.yaml` (and verify it byte-matches `specs/001-reservation-system/contracts/openapi.yaml` — Technical Standards: OpenAPI is source of truth).
- [ ] T075 Execute the full `quickstart.md` demo (sections 5 and 6) from a clean checkout: bootstrap, up, migrate, run, two browsers, the nine-step demo. Capture any deviation in `spec-kit-notes.md` "Refinements / Pivots".
- [ ] T076 Run `go test ./... -race -count=10` from `backend/`; the green result is the Constitution II gate. Fix any race the detector flags — never disable `-race` or reduce `-count` to make it pass.
- [ ] T077 [P] Run `frontend` tests (`npm test`) and `lint` / `format` once more; commit any formatting changes separately.
- [ ] T078 [P] Final documentation-drift sweep: confirm `spec.md`, `plan.md`, `research.md`, `data-model.md`, and `contracts/openapi.yaml` all agree on entity field names, error codes, and event payloads. Update `spec-kit-notes.md` time log and mark Implement as `done`.
- [ ] T079 Final privacy check (Constitution Technical Standards): grep the entire repo (code, docs, commit messages, branch names) for the originator company name and any obvious variants; the result MUST be empty.
- [ ] T080 Dockerize the full stack so the reviewer can launch everything with one command. Add `backend/Dockerfile` (multi-stage: `golang:1.26-alpine` builder → distroless or alpine runtime carrying only the compiled binary + `db/migrations/`). Add `frontend/Dockerfile` (`node:24-alpine` builder → `nginx:alpine` serving `frontend/dist` with a SPA fallback). Extend `docker-compose.yml` with `backend` and `frontend` services that depend on `postgres` via `condition: service_healthy`; the backend service receives `DATABASE_URL`, `HTTP_ADDR`, and `LOG_LEVEL` via compose-level env defaults; the frontend service exposes the SPA on `:5173` (or `:80` if cleaner). Update `README.md` (T073) and `quickstart.md` §3 to document the one-command path (`docker compose up`) as the reviewer-friendly entrypoint, with the existing native-dev path (`make run` + `npm run dev`) preserved as the recommended workflow during active development. The full `go test ./... -race -count=10` gate (T076) remains a host-side step — the Docker image is for runtime, not for the concurrency rubric.

**Checkpoint complete**: all four constitutional concurrency tests are green under `-race -count=10`, the OpenAPI contract has not drifted, the quickstart demo runs end-to-end, and the README is ready for the reviewer.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Phase 1 (Setup)**: no dependencies.
- **Phase 2 (Foundational)**: depends on Phase 1. **Blocks every user story.**
- **Phase 3 (US1, MVP)**: depends on Phase 2.
- **Phase 4 (US2)**: depends on Phase 2; integrates with the use cases and DTOs from Phase 3 but does not block US1's "MVP done" milestone.
- **Phase 5 (US3)**: depends on Phase 2 and on the `Broadcaster` port being wired into the use cases (T034, T055). It can begin as soon as US1 lands `T034`; landing US2's `T055` is required before US3 can broadcast `reservation.released`.
- **Phase 6 (Polish)**: depends on every user story being complete.

### Task-Level Dependencies (key examples)

- T008 (`0001_init.sql`) blocks every Postgres adapter (T017, T030, T031, T032) and every integration test.
- T009 (`0002_reservation_code.sql`) blocks T031 (`ReservationRepository.Insert` reads back the generated code) and the DTO in T037.
- T010 (pool) blocks T017 (UoW), T021 (`/readyz`), T022 (testutil), T023 (main), and every integration test.
- T013 + T014 + T015 + T016 (ports) block T017 (UoW), T030–T032 (repos), T034–T036 (use cases). They can run in parallel with each other.
- T024–T026 (domain entities) block their unit tests (T027–T029) and the use cases (T034–T036).
- T034 (`ReserveItem`) blocks T040 (POST handler), T043–T047 (concurrency + reclaim tests), and T065 (broadcaster swap).
- T055 (`ReleaseReservation`) blocks T056 (DELETE handler) and T058–T059 (release tests).
- T062–T065 (WS hub + wire-up) block T071 (round-trip test).

### Within Each User Story

- Domain entities before use cases before HTTP handlers before integration tests.
- Constitution Principle II tests (T043, T044, T045, T058) MUST be green before that phase's checkpoint.

### Parallel Opportunities

- All of Phase 1 except T001 can run in parallel after T001 lands.
- In Phase 2, the four ports (T013, T014, T015, T016) and the two cross-cutting tasks (T011 logger, T012 errors, T022 testutil) are mutually parallel.
- In Phase 3, the three domain entities and their unit tests are six parallel tasks (T024–T029).
- The three Postgres adapters (T030–T032) are parallel (different files, all depend on T008/T013/T014).
- The four concurrency tests (T043–T046) are parallel (different test functions in the same package; Go test parallelism is fine).
- Frontend tasks for US1 (T048–T050) and the WS client tasks for US3 (T066, T068, T069, T072) parallelize independently of the backend ones.

---

## Parallel Example: Domain Layer for User Story 1

```text
# After Phase 2 completes, launch the six US1 domain tasks together:
Task T024 [P] [US1] Implement domain.Item       (backend/internal/domain/item.go)
Task T025 [P] [US1] Implement domain.Reservation (backend/internal/domain/reservation.go)
Task T026 [P] [US1] Implement domain.IdempotencyRecord + hashing (backend/internal/domain/idempotency.go)
Task T027 [P] [US1] Unit tests for Item         (backend/internal/domain/item_test.go)
Task T028 [P] [US1] Unit tests for Reservation  (backend/internal/domain/reservation_test.go)
Task T029 [P] [US1] Unit tests for hashing      (backend/internal/domain/idempotency_test.go)
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Phase 1 (Setup) → green.
2. Phase 2 (Foundational) → green; `/healthz` + `/readyz` respond.
3. Phase 3 (US1) → green; `go test ./... -race -count=10` passes T043/T044/T045 and the reclaim test; a single-browser walkthrough of `spec.md` US1 succeeds.
4. **STOP and VALIDATE**: this is a shippable MVP. The dashboard is correct under load even though there's no Release button and no real-time sync yet.

### Incremental Delivery

1. Setup + Foundational → foundation ready.
2. US1 → demo: "reserve, watch the countdown, watch stock return after 60 s, 100-concurrent stress test green".
3. US2 → demo: "release safely, double-click is a no-op, all four concurrency tests green".
4. US3 → demo: "two browsers, real-time sync, network drop and reconnect re-syncs within 1 s".

### Sequential Single-Developer Strategy (this project)

This challenge is a single-developer submission. Execute phases strictly in
order; within a phase, take the `[P]` annotations as "these can be written in
any order" rather than "these must be parallelized".

---

## Notes

- `[P]` tasks = different files, no dependencies on incomplete tasks.
- `[Story]` label maps each task to a user story for commit traceability (Constitution Development Workflow §"Commit traceability").
- Every implementation commit message MUST reference the task ID it implements, e.g. `feat(reservation): persist idempotency record [T034]`.
- Constitution Principle II tests are required, not optional; they ARE the rubric.
- Verify domain unit tests fail before the implementation is written (TDD discipline is enforced in spirit, not by tooling).
- Avoid: editing `spec.md` from implementation phases (file is frozen after `/speckit.clarify`), introducing an ORM (Principle IV), and adding any rate-limiting code (out of scope per spec.md Clarifications).
