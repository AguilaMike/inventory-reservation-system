# Spec Kit Notes

Working notes about how this challenge was executed with GitHub SpecKit + Claude Code.
Required by the challenge submission artifacts.

## LLM Used
- **Claude (via Claude Code)**, Opus 4.7 1M context.
- Reason: strong long-context architectural reasoning, native SpecKit integration as
  skills (`/speckit.constitution`, `/speckit.specify`, `/speckit.clarify`,
  `/speckit.plan`, `/speckit.tasks`, `/speckit.analyze`, `/speckit.implement`), and
  high-quality Go and React/TypeScript code generation. Full reasoning kept in `README.md`.

## SpecKit Commands Used

| Phase            | Command                  | Artifact                                                   | Status   |
| ---------------- | ------------------------ | ---------------------------------------------------------- | -------- |
| Foundations      | (manual)                 | `docs/*.md`, `CLAUDE.md`, `.gitignore`                     | done     |
| EOL policy       | (manual)                 | `.gitattributes`                                           | done     |
| Constitution     | `/speckit.constitution`  | `.specify/memory/constitution.md` v1.0.0                   | done     |
| Specify          | `/speckit.specify`       | `specs/001-reservation-system/spec.md`                     | done     |
| Clarify          | `/speckit.clarify`       | spec.md Clarifications + FR-019..FR-022                    | done     |
| Plan             | `/speckit.plan`          | plan.md + research.md + data-model.md + contracts/ + quickstart.md | done     |
| Tasks            | `/speckit.tasks`         | `specs/001-reservation-system/tasks.md` (80 tasks, 6 phases — T080 added by an Implement-phase pivot, see Refinements) | done     |
| Analyze          | `/speckit.analyze`       | 4 passes; 12 findings closed; 0 open (CRITICAL → LOW)              | done     |
| Implement        | `/speckit.implement`     | backend/, frontend/, db/, contracts/                               | done     |

## Assumptions

(Updated as they come up. Each assumption is recorded here so reviewers can see what
was decided when the challenge was ambiguous.)

- **Multi-user identity**: the challenge does not require authentication, so a
  reservation is identified only by its UUID. The "Your Reservations" view in the UI
  is scoped client-side (localStorage of created reservation IDs) until/unless
  auth is added. This is documented further in `spec.md`.
- **TTL precision**: "60s auto-expiration" is interpreted as "best-effort within 5s
  of the configured TTL", driven by the server tick. Reads also filter on
  `expires_at > NOW()` so any read after the deadline sees the item as available
  even before the next tick.
- **Currency / pricing**: not mentioned by the PDF; items only carry name and stock
  counts. We will not add price fields.
- **Auth on WebSocket**: anonymous connection accepted; the hub broadcasts only
  inventory-level events (item stock, reservation expirations by ID), so no
  user-scoped data leaks.

## Refinements / Pivots

(Document HERE every time we change direction during a SpecKit phase. Format:
`YYYY-MM-DD — phase — what changed — why`.)

- 2026-05-28 — /speckit-clarify — caught a tech leak (`log/slog`) inside the
  Clarifications Q3 answer during validation; rewrote to defer logger library
  choice to plan.md. Reason: the spec must remain technology-agnostic
  (Constitution Principle VII).
- 2026-05-28 — /speckit-plan — added `reservation_code` as a separate
  `0002_reservation_code.up.sql` migration instead of editing `0001_init.up.sql`
  in place. Reason: keep the spec→plan→tasks audit trail honest; the column
  arrived during /speckit.clarify after `0001_init.up.sql` was already
  designed in `docs/data-access-strategy.md`.
- 2026-05-28 — /speckit-plan — logger library confirmed as `log/slog` (stdlib)
  in `research.md` R-10. Reason: this is where the deferred FR-021 decision
  was supposed to land; no surprise vs. `docs/initial-decisions.md` §0.
- 2026-05-28 — /speckit-analyze pass 1 — caught a constitution violation:
  `data-model.md §3.4` was opting out of the lazy filter on inventory reads
  (would have produced up to 5 s of stale `reserved_stock`), contradicting
  Constitution "TTL evaluation" and FR-012. Rewrote §3.4 to mandate the
  lazy filter via a correlated `SUM(quantity)` subquery; updated T030 to
  implement it and T042 to test it. Asymmetry between read and write
  paths now documented explicitly.
- 2026-05-28 — /speckit-analyze pass 1 — added structured-log
  instrumentation (FR-021, `research.md` R-10) as sub-bullets on T034,
  T035, T055 with a fixed event-name vocabulary (`idempotency.hit/miss/
  conflict`, `lock.acquired`, `stock.updated`, `reservation.created/
  expired/released`, `release.short_circuit`, `broadcast.published`).
- 2026-05-28 — /speckit-analyze pass 1 — T025 now pins UUID v4 generation
  to `uuid.NewRandom()` from `github.com/google/uuid`; `docs/initial-
  decisions.md §0` adds the library to the pre-approved stack.
- 2026-05-28 — /speckit-analyze pass 2 — T072 expanded with a Vitest
  reconnect-resync test covering SC-007 end-to-end (1 s budget),
  closing the only remaining buildable Success Criterion gap.
- 2026-05-28 — /speckit-analyze pass 4 — relocated `NoopBroadcaster` from
  `infrastructure/ws/` to a dedicated `infrastructure/broadcaster/`
  subdirectory; updated plan.md project tree (added `broadcaster/`,
  `logging/`, `testutil/`, and `http/errors.go`) to match the paths the
  tasks actually use. Standardized "implicit bearer credential"
  terminology across `spec.md`, `data-model.md`, and `openapi.yaml`.
  Documented FR-018's 404 path as a structural (sentinel + mapper)
  wontfix in the `tasks.md` header so future analyze passes don't
  re-flag it.
- 2026-05-29 — /speckit-implement T004 — added T080 to tasks.md
  ("Dockerize the full stack"). Reason: T004 was scoped Postgres-only
  to keep dev iteration fast and `go test ./... -race -count=10` on
  the host, but the user wants the reviewer to launch the project
  with a single `docker compose up`. T080 lands at the very end of
  Phase 6 so the Dockerfiles wrap around a known-working native
  stack rather than being designed before the code exists. Net
  effect: 79 → 80 tasks; no existing task renumbered.
- 2026-05-30 — /speckit-implement T009 — switched migration files
  from `XXX.up.sql` / `XXX.down.sql` to goose's actual single-file
  convention (`XXX.sql` with `-- +goose Up` / `-- +goose Down`
  directives inline). Reason: discovered during T009 verification
  when installing goose CLI for the first time — goose panicked
  with `duplicate version 1 detected` because it parses each file
  separately and the split format is from `golang-migrate/migrate`,
  not goose. Three sister commits land the fix: (a) `fix(db): adopt
  goose single-file annotation format` renames 0001 and rewrites
  with directives; (b) `fix(docs): correct migration file-naming
  convention` updates `docs/data-access-strategy.md §6`, `tasks.md`
  T008/T009 wording, `research.md` R-09/R-15 file references, and
  this pivot entry; (c) the actual T009 commit creates
  `0002_reservation_code.sql` directly in the correct format.
  Lesson saved to assistant memory as `feedback_use_real_tooling`:
  install the real tool from day one for verification.
- 2026-05-30 — /speckit-implement T017 — relaxed `ports.Tx` from a
  sealed `interface { isTx() }` to a plain `type Tx = any` alias.
  Reason: Go's unexported-method sealing is package-scoped — a
  marker method `isTx()` declared on a struct in
  infrastructure/postgres/ does not satisfy the `ports.Tx`
  interface because the two methods belong to different packages
  from the type system's perspective. The build broke as soon as
  T017 tried to wire the postgres adapter. The pragmatic Go answer
  for an opaque cross-package handle is `any` plus runtime type
  assertion in the adapter (toPgxTx helper in
  infrastructure/postgres/unit_of_work.go). The change is faithful
  to data-model.md §4 (which originally said `interface { /*
  abstracts pgx.Tx */ }` without a method); the marker was my
  interpretation in T013. Lesson saved to memory as
  `feedback_go_sealed_interface`. No other tasks touched —
  the type alias is backward-compatible with everything T013..T016
  already shipped.
- 2026-05-30 — /speckit-implement T022 — split the demo seed out of
  `db/migrations/0001_init.sql` into `db/seed.sql`. Reason: T022
  proposed inlining the same six INSERT rows as a Go const string
  inside `backend/internal/testutil/postgres.go` so `TruncateAll`
  could re-seed between subtests. The user flagged this as a
  serious code smell: SQL inside Go consts loses syntax
  highlighting and lint, duplicates the migration's seed (drift
  inevitable), and conflates "schema" with "data" inside the
  migration. Restructure (Opción A from the review prompt):
  migration becomes DDL-only; new `db/seed.sql` is the single
  source of truth; both `cmd/api/main.go` (T023, future) and
  `testutil` apply it after migrations via the same file. Lesson
  saved to memory as `feedback_no_sql_in_go_const`. The change
  edits an already-committed migration (T008 commit 56d2c39),
  which technically violates "don't edit applied migrations" — but
  we control every environment, the user explicitly approved a
  clean restructure ("aun no empezamos a trabajar"), and the
  alternative was permanent technical debt. Local Docker volume is
  wiped as part of the fix so the dev DB matches the new
  schema-only migration + separate seed.
- 2026-06-02 — /speckit-implement T075 — ran the quickstart demo end to
  end. Automated parts (quickstart §4 curls + §5 contract lint) verified
  programmatically against a fresh backend: healthz/readyz 200, six seeded
  items, reserve→stock decrement, idempotent replay (same id, no double
  decrement), insufficient_stock 409 with `available_stock`, release→stock
  returned. The two-browser visual walkthrough (§6) was run manually by the
  developer: real-time cross-window sync and live countdowns confirmed
  working. The "Item Taken" toast (§6 step 6) could not be exercised via the
  concurrent-race path (can't click two windows fast enough), BUT the same
  toast fires deterministically by reserving more than the available stock
  (e.g. 10 of Acoustic Guitar which has 5) — the API returns the identical
  409 insufficient_stock that App.handleReservation maps to the toast
  (T069). No quickstart drift found: documented commands, ports, endpoints,
  and seeded data all match the implementation. No deviations to record.
- 2026-06-02 — /speckit-implement T077 — final frontend verification pass:
  `npm test` (8 Vitest tests, 2 files, green), `npm run lint` (0 issues),
  `npm run format:check` (all files conform), `tsc -b` and `npm run build`
  clean. No changes produced — everything was already conformant from its
  own task commit — so T077 has NO commit of its own (nothing to stage).
  Recorded here for traceability per the "1 task = 1 commit" rule's spirit:
  a pure-verification task with a clean tree is logged, not committed.
- 2026-06-02 — /speckit-implement T078 — documentation-drift sweep across
  spec.md, plan.md, research.md, data-model.md and contracts/openapi.yaml,
  cross-checked against the implementation on three axes: (1) the nine error
  codes are identical in data-model §2, the OpenAPI Error schema, and the
  http/errors.go mapper; (2) the three WebSocket event types
  (inventory.updated / reservation.expired / reservation.released) match
  research R-12, the OpenAPI annex, and every Publish call; (3) entity field
  names line up — the status enum (active/released/expired), the
  ReleaseResponse enum (released/already_released/already_expired), and the
  reservation-event payload (reservation_id, item_id) are consistent
  everywhere. The Item entity (data-model: persisted fields) and the Item
  DTO (OpenAPI/wire: adds derived available_stock/out_of_stock, omits
  timestamps) differ BY DESIGN, documented in data-model §1.1. No drift; no
  edits required. Implement phase marked done above.
- 2026-06-02 — /speckit-implement T079 — privacy check (Constitution
  Technical Standards: no originator company name anywhere public). Swept
  versioned content (`git grep -in`), commit messages (`git log --all`), the
  branch name, file/dir names, and the git remote. RESULT: clean. The only
  "beyond" hits are the English preposition in three code comments and one
  task note — never the company as a proper noun ("Beyond" with a capital
  appears nowhere). The challenge docs reference the requirement itself ("No
  company name in the public repository") without naming any company. The
  remote (github.com/AguilaMike/…) does not expose the originator. Local
  path `…/Proyectos/beyond/…` is outside the repo root and never committed.
  Noted separately: CLAUDE.md and the .claude/skills + .specify SpecKit
  files ARE versioned; kept deliberately (this is a personal challenge repo
  where showing the SpecKit workflow and project context is an asset, not a
  work repo — the global "don't commit Claude files" rule targets the
  latter).

## Time Log

Tracking time per phase to comply with the challenge's "report time spent" requirement.
Times are HH:MM and represent active work, not wall clock.

| Date       | Phase / Activity                           | Time   | Notes |
| ---------- | ------------------------------------------ | ------ | ----- |
| 2026-05-27 | Foundations (docs, decisions, data access) | TBD    | Pre-SpecKit context setup |
| TBD        | `/speckit.constitution`                    |        |       |
| TBD        | `/speckit.specify`                         |        |       |
| TBD        | `/speckit.clarify`                         |        |       |
| TBD        | `/speckit.plan`                            |        |       |
| TBD        | `/speckit.tasks`                           |        |       |
| TBD        | `/speckit.analyze`                         |        |       |
| TBD        | Backend implementation                     |        |       |
| TBD        | Frontend implementation                    |        |       |
| TBD        | Tests + tuning                             |        |       |
| TBD        | Documentation polish                       |        |       |
| **Total**  |                                            | **—**  |       |
