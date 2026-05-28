<!--
Sync Impact Report
==================
Version change: (none) → 1.0.0  (initial ratification)
Modified principles: N/A (initial document)
Added sections:
  - Core Principles (I–VII)
  - Technical Standards
  - Development Workflow
  - Governance
Removed sections: N/A
Templates requiring updates:
  - .specify/templates/plan-template.md       ⚠ pending (Constitution Check gates to be aligned in /speckit.plan)
  - .specify/templates/spec-template.md       ✅ aligned as-is (no constitution-driven slots)
  - .specify/templates/tasks-template.md      ⚠ pending (task IDs must match commit references; verified at /speckit.tasks)
  - .specify/templates/checklist-template.md  ✅ aligned as-is
Follow-up TODOs: none
-->

# Inventory Reservation System Constitution

This document records the non-negotiable principles that govern the Inventory
Reservation System code challenge. Every SpecKit phase — `/speckit.specify`,
`/speckit.clarify`, `/speckit.plan`, `/speckit.tasks`, `/speckit.analyze`,
`/speckit.implement` — MUST check its output against the rules below.

## Core Principles

### I. Spec-Driven Development is Mandatory (NON-NEGOTIABLE)

Application code (`*.go`, `*.ts`, `*.tsx`, SQL migrations, configuration that
shapes behavior) MUST NOT be written before `tasks.md` is finalized and
committed. The strict phase order is: constitution → spec → clarify → plan →
tasks → analyze → implement. Each phase produces a commit before the next
phase starts. Pivots are documented in `spec-kit-notes.md` with the format
`YYYY-MM-DD — phase — change — reason`.

Rationale: The challenge rubric explicitly evaluates the Git history for
"Architecture First" discipline. Skipping or reordering phases is a fail
signal regardless of code quality.

### II. Concurrency Correctness Over Performance (NON-NEGOTIABLE)

Zero over-selling is required under any concurrent load. Every reservation
write path MUST use PostgreSQL row-level pessimistic locking
(`SELECT ... FOR UPDATE` inside a transaction) AND the database MUST carry a
`CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)` constraint as
an independent safety net. Optimistic locking, application-level mutexes, and
distributed locks (Redis, etc.) are rejected.

The four mandatory concurrency/idempotency tests MUST pass deterministically
under `go test ./... -race -count=10`:
1. 50+ simultaneous reservations on the last available unit;
2. 100 concurrent reservations for 10 units → exactly 10 succeed, 90 fail,
   stock never goes negative;
3. Same `Idempotency-Key` issued twice in parallel → one reservation, one
   decrement;
4. `DELETE /reservations/:id` invoked twice → stock returned exactly once.

Rationale: The locking layer and the CHECK constraint are independent
defenses. A logic bug in one cannot cause overselling because the other
catches it.

### III. Idempotency is a First-Class Concern (NON-NEGOTIABLE)

`POST /reservations` MUST accept an `Idempotency-Key` header. The
`idempotency_keys` table stores `(key, request_hash, response_body,
reservation_id)`; identical key + identical canonical-JSON payload returns
the stored response, identical key + different payload returns 409 Conflict.
`DELETE /reservations/:id` MUST be safe to invoke repeatedly: subsequent
calls observe the `released`/`expired` state and short-circuit before
touching stock.

Rationale: Network retries, double-clicks, and at-least-once delivery are
guaranteed to happen during a flash sale. Idempotency converts those into
no-ops instead of duplicate state changes.

### IV. No ORMs; Explicit SQL Control (NON-NEGOTIABLE)

Database access MUST go through `jackc/pgx/v5` with plain parameterized SQL
strings. ORMs that hide query generation (GORM, Ent, etc.) are prohibited
because they obscure the row-locking semantics this system depends on.
`sqlc` and similar code generators are also rejected for this project to
keep concurrency-critical code visible at the call site.

Rationale: Reviewers must be able to read every lock acquisition, every
transaction boundary, and every `FOR UPDATE` in source without indirection.

### V. Onion Architecture with Strict Dependency Inversion

The backend is structured in concentric layers, each depending only inward:
1. `internal/domain/` — entities, value objects, domain errors. ZERO
   external dependencies.
2. `internal/application/` — use cases and ports (interfaces). Depends only
   on `domain/`.
3. `internal/infrastructure/` — PostgreSQL adapters, WebSocket hub.
   Implements ports defined in `application/`.
4. `internal/interfaces/http/` — Chi handlers, middleware, DTOs.
   Wires everything via the composition root in `cmd/api/main.go`.

The reserve and release flows MUST go through the `Repository + Unit of
Work` pattern so the entire transaction (idempotency check → row lock →
stock update → reservation insert → idempotency record) lives in one
`pgx.Tx`.

Rationale: Inversion of dependencies keeps the domain testable in isolation
and makes the choice of router or driver replaceable without touching
business rules.

### VI. Edge Cases are Enumerated in `spec.md`, Never Deferred

`spec.md` MUST enumerate at least the following edge cases before
`/speckit.plan` runs, each with the system's required behavior:
race for the last unit; release-while-expiring; same `Idempotency-Key` with
divergent payload; sequential and parallel reuse of the same key with the
same payload; network retry of reserve (at-least-once); release of an
already-released reservation; release after TTL expiry; invalid quantity
(≤0 or non-integer); insufficient stock; WebSocket reconnect with stale
client state.

Rationale: The rubric penalizes "happy-path-only" artifacts explicitly.
Catching these cases at spec time prevents late-stage rework.

### VII. Language Discipline: English Artifacts, Spanish Conversation

All code, identifiers, comments, commit messages, branch names, OpenAPI
contracts, and SpecKit artifacts (`spec.md`, `plan.md`, `tasks.md`,
`research.md`, `data-model.md`, `quickstart.md`, `README.md`,
`spec-kit-notes.md`) MUST be written in English. User-facing conversation
with the project owner remains in Spanish.

Rationale: The repository is reviewed by an English-speaking technical
panel; the project owner works in Spanish. Both audiences must be served.

## Technical Standards

These are concrete, testable rules that any SpecKit phase or PR review MUST
verify.

- **Stack lock**: Go 1.26 + `go-chi/chi/v5`; PostgreSQL latest stable;
  `jackc/pgx/v5` + `pgxpool`; `pressly/goose/v3` for migrations;
  `gorilla/websocket` with the hub pattern; React + Vite + TypeScript on
  the frontend; `testcontainers-go` for integration tests.
- **Real-time UI sync**: every successful reservation, release, or
  expiration MUST broadcast a corresponding WebSocket event
  (`inventory.updated`, `reservation.expired`, `reservation.released`).
  The UI MUST NOT require a manual refresh to reflect stock changes.
- **TTL evaluation**: read queries filter `WHERE expires_at > NOW() AND
  status = 'active'` (lazy expiration). A server tick every 5 seconds
  reclaims expired stock and emits the WebSocket events.
- **Privacy of company name**: no public artifact (code, doc, README,
  commit message, branch name) may contain the originator company's name
  or any direct identifier of it.
- **OpenAPI**: `contracts/openapi.yaml` is the source of truth for the REST
  surface. Handlers MUST conform to it; drift is a blocker.

## Development Workflow

- **Commit traceability**: every implementation commit MUST reference a
  task ID from `tasks.md` (e.g., `feat(reservation): persist idempotency
  record [T-014]`). Pre-SpecKit foundation commits (this constitution,
  context docs, repo policy) use the `<type>(<scope>): <subject>` form
  without a task ID.
- **Commit hygiene**: commit messages explain WHY, not only WHAT. Commit
  messages MUST NOT reference the LLM used to author the changes.
- **Branching**: SpecKit creates a feature branch automatically at
  `/speckit.specify` (e.g., `001-reservation-system`). Implementation
  happens in that branch; merge to `main` only after all required tests
  pass.
- **Test discipline**: backend integration tests use real PostgreSQL via
  `testcontainers-go` (no SQL mocks); frontend tests use Vitest + React
  Testing Library. Required tests are enumerated in Principle II.
- **Documentation drift**: when a principle, decision, or constraint
  changes, the corresponding doc in `docs/`, `spec.md`, `plan.md`, or
  `tasks.md` MUST be updated in the same commit.

## Governance

- **Authority**: this constitution supersedes any conflicting guidance in
  `CLAUDE.md`, `docs/*.md`, or templates. If a SpecKit-generated artifact
  contradicts a principle here, the artifact loses.
- **Amendments**: changes to this file follow semantic versioning:
  - **MAJOR**: a principle is removed or its meaning materially reversed;
  - **MINOR**: a new principle or major guidance is added;
  - **PATCH**: clarifications, typo fixes, non-semantic refinements.
  Each amendment updates the version line below, appends a Sync Impact
  Report entry at the top, and propagates changes to dependent templates
  in the same commit.
- **Compliance review**: `/speckit.analyze` MUST flag any artifact that
  conflicts with this constitution. PR reviewers MUST verify the
  flagged-issues list is empty before approving an implementation merge.
- **Runtime guidance**: see `CLAUDE.md` for the working agreement with the
  LLM and `docs/initial-decisions.md` for the rationale behind the
  technical choices encoded above.

**Version**: 1.0.0 | **Ratified**: 2026-05-28 | **Last Amended**: 2026-05-28
