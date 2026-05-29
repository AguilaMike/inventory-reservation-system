# Inventory Reservation System

## Project Overview
High-concurrency stock reservation system for Flash Sale environments. Users reserve N units of inventory items for a limited time window (60s TTL). System must prevent over-selling under high concurrent load.

## Tech Stack
- **Backend**: Go 1.26 + Chi router (`go-chi/chi/v5`) + PostgreSQL (latest stable) + `pgx/v5` driver with `pgxpool`
- **Migrations**: `pressly/goose` (SQL files in `db/migrations/`)
- **Frontend**: React + Vite + TypeScript (latest stable)
- **Real-time**: WebSockets (`gorilla/websocket`, hub pattern)
- **Testing**: Go standard testing + `testify` + `testcontainers-go` for integration; Vitest + React Testing Library

## Architecture
**Onion Architecture** (suitable for this project size):

```
backend/
├── cmd/api/              # Entry point
├── internal/
│   ├── domain/           # Entities, value objects, domain errors (zero deps)
│   ├── application/      # Use cases, ports (interfaces)
│   ├── infrastructure/   # PostgreSQL adapters, WebSocket hub
│   └── interfaces/http/  # HTTP handlers, middleware, DTOs
└── pkg/                  # Shared utilities (if needed)
```

## Coding Principles
- Clean Code: self-explanatory names, small functions, single responsibility
- SOLID, especially Dependency Inversion (domain depends on nothing)
- Errors are values: return errors explicitly; no panics in domain
- Test what matters: concurrency, idempotency, edge cases (not trivial getters)

## Communication Rules
- The user's working language is Spanish; all explanations to the user must be in Spanish
- All code, identifiers, comments, commit messages, and documentation files (spec.md, plan.md, tasks.md, README.md) must be in English
- Be concise unless detail is explicitly requested

## Key Technical Decisions (already approved)
See `docs/initial-decisions.md` for full reasoning and `docs/data-access-strategy.md`
for the persistence design:
- Concurrency: PostgreSQL row-level locking (`SELECT ... FOR UPDATE`) + `CHECK` constraints
- TTL: Lazy expiration (evaluated on each read) + server tick every 5s
- Idempotency: Dedicated table storing `(idempotency_key, request_hash, response_body)`
- Real-time: WebSockets via gorilla/websocket, hub pattern for fanout
- Persistence: Repository pattern + Unit of Work; pgx queries (no ORM); goose migrations

## Workflow (Strict)
This project follows **Spec-Driven Development** using GitHub SpecKit.
**No application code is written before `tasks.md` is approved.**
See `docs/sdd-workflow.md` for the strict phase order.

## References
- `docs/challenge-brief.md`: Structured summary of the challenge requirements
- `docs/constraints.md`: Hard constraints and evaluation criteria
- `docs/sdd-workflow.md`: SpecKit workflow rules
- `docs/initial-decisions.md`: Pre-approved technical decisions
- `docs/data-access-strategy.md`: Persistence layer design (pgx, repos, UoW, schema, migrations, tests)
- `docs/visual-reference.png`: UI mockup extracted from the challenge PDF

<!-- SPECKIT START -->
## Active SpecKit Feature

- **Branch**: `001-reservation-system`
- **Spec**: `specs/001-reservation-system/spec.md`
- **Plan**: `specs/001-reservation-system/plan.md`
- **Research**: `specs/001-reservation-system/research.md`
- **Data Model**: `specs/001-reservation-system/data-model.md`
- **API Contract**: `specs/001-reservation-system/contracts/openapi.yaml`
- **Quickstart**: `specs/001-reservation-system/quickstart.md`

Read the plan first for any implementation question; it links downward to the
contract and data-model artifacts.
<!-- SPECKIT END -->
