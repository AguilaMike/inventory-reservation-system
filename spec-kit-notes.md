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
| Tasks            | `/speckit.tasks`         | `specs/001-reservation-system/tasks.md` (79 tasks, 6 phases)       | done     |
| Analyze          | `/speckit.analyze`       | consistency report                                                 | next     |
| Implement        | `/speckit.implement`     | backend/, frontend/, db/, contracts/                       | pending  |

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
