# SDD Workflow Rules

This project strictly follows Spec-Driven Development using GitHub SpecKit.
Evaluators inspect the Git history. Violating the order is grounds for failure.

## Phase Order (Strict)
1. `/speckit.constitution` → Generates `.specify/memory/constitution.md` (project non-negotiables).
2. `/speckit.specify` → Generates `specs/NNN-name/spec.md` (WHAT to build).
3. `/speckit.clarify` → Resolves ambiguities. Must run before plan.
4. `/speckit.plan` → Generates `plan.md` (HOW: tech decisions, architecture, data model).
5. `/speckit.tasks` → Generates `tasks.md` (granular ordered steps).
6. `/speckit.analyze` → Cross-artifact consistency check.
7. `/speckit.implement` → Code generation. Only after all above are approved and committed.

## Hard Rules
- No application code (`.go`, `.tsx`, `.ts`, SQL migrations) before `tasks.md` is committed.
- Each phase produces a commit before moving to the next.
- Pivots are documented in `spec-kit-notes.md`. Example: "during /plan I realized X wouldn't work, switched to Y".
- Edge cases must be enumerated in `spec.md`, never deferred to implementation.

## Edge Cases That Must Appear in spec.md (Minimum)
- Race between two reservations for the last available unit.
- Reservation expires while the user clicks "release".
- Same `Idempotency-Key` reused with a different payload.
- Same `Idempotency-Key` reused with the same payload (parallel and sequential).
- Network retry during reserve (at-least-once delivery).
- Release of an already-released reservation.
- Release after TTL has expired (stock already returned).
- Reserve with quantity ≤ 0 or non-integer.
- Reserve when item has insufficient available stock.
- WebSocket reconnection mid-reservation; stale client state.

## Commit Convention

```
<type>(<scope>): <message> [task-id]

Types: feat, fix, docs, test, refactor, chore, spec, plan, tasks
Example: feat(reservation): add idempotency table [T-014]
Example: spec(reservation): enumerate concurrency edge cases
```

## Branch Strategy
- SpecKit creates a feature branch automatically (e.g., `001-reservation-system`).
- All implementation happens in that branch.
- Merge to `main` only after the feature is complete and tested.
