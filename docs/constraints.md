# Hard Constraints

## Tech Stack (Mandatory)

| Component        | Requirement                             |
| ---------------- | --------------------------------------- |
| Backend language | Go (latest stable)                      |
| Backend router   | Standard library OR Chi OR Gin (latest) |
| Database         | PostgreSQL (latest stable)              |
| Database driver  | pgx (preferred) or database/sql         |
| Frontend         | React + Vite + TypeScript (latest)      |
| Real-time        | WebSockets                              |

## Forbidden
- Mentioning the company name anywhere in the public repo.
- Writing application code before `tasks.md` is finalized and committed.
- Using ORMs that hide SQL (must control row-level locking explicitly).
- Skipping any of the required tests.
- Producing artifacts that only describe the "happy path" — the rubric explicitly penalizes this.

## Required Documentation Files
- `README.md`: How to run, concurrency strategy, test instructions, LLM choice rationale.
- `spec-kit-notes.md`: Commands used, assumptions, refinements, pivots.
- `specs/<feature>/spec.md`, `plan.md`, `tasks.md`: Generated via SpecKit.
- `contracts/openapi.yaml`: REST API contract.
- PostgreSQL seed file (e.g., `db/seed.sql`).

## Repository Structure

```
inventory-reservation-system/
├── .specify/                  # SpecKit internals
├── specs/001-reservation/     # SpecKit artifacts (spec, plan, tasks)
├── backend/                   # Go service
├── frontend/                  # React + Vite + TS
├── db/                        # SQL migrations + seed
├── docs/                      # Context files
├── contracts/                 # OpenAPI
├── README.md
├── spec-kit-notes.md
└── CLAUDE.md
```

## Quality Gates
- Every implementation commit references a task ID from `tasks.md`.
- Commit messages explain the WHY, not only the WHAT.
- All concurrency tests must pass deterministically (run with `-race` and `-count=10`).
