# Feature Specification: Reservation System

**Feature Branch**: `001-reservation-system`

**Created**: 2026-05-28

**Status**: Draft

**Input**: User description: "A high-traffic flash-sale stock reservation system. Anonymous shoppers browse an inventory dashboard, reserve N units of an item for a 60-second window, and either confirm or release the hold. The system must guarantee zero over-selling under concurrent load, support idempotent reserve and release operations, and reflect inventory changes in real time across all open browser sessions."

## Clarifications

### Session 2026-05-28

- Q: In an anonymous user model, how is `DELETE /reservations/:id` authorized so a third party cannot release someone else's reservation? → A: The reservation UUID is treated as an implicit bearer credential. Anyone in possession of the UUID may release the reservation. Enumeration is infeasible (~2^122 possible values), and the challenge scope is flash-sale anonymity rather than defense against determined attackers.
- Q: How is the short "#RES-NNN" code shown next to each reservation in the visual reference derived? → A: A separate auto-incrementing integer column (`reservation_code`) lives alongside the UUID primary key. The UUID remains the authoritative identifier and the bearer credential; the integer is for display only.
- Q: What observability surface does the backend expose so operators can verify health and trace concurrency-critical operations? → A: Structured key/value logging across handlers, use cases, and the unit of work, plus two HTTP endpoints: `/healthz` (liveness probe, no dependencies) and `/readyz` (readiness probe, pings the database). No metrics endpoint; no admin UI. Logger library and HTTP framework choices are deferred to plan.md.
- Q: What does the system do when a single client floods `POST /reservations` (no authentication, no per-user identity)? → A: Rate limiting and abuse protection are explicitly out of scope. The concurrency tests required by the constitution already validate correctness under 100 simultaneous requests regardless of origin distribution; declaring the protection out of scope acknowledges the production gap without overbuilding.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Browse and Reserve Stock Atomically (Priority: P1)

A shopper opens the dashboard, sees a grid of items with their current availability (total stock, available count, "Out of Stock" badge when applicable), picks a quantity, and reserves it. The reservation immediately appears in a sidebar panel showing the item name, quantity held, and a live countdown timer that starts at 00:60. If no further action is taken, the server reclaims the stock when the countdown expires.

**Why this priority**: This is the core value proposition — without atomic reservation the system is useless. Even with no manual release and no real-time sync, a single shopper can hold inventory for 60 seconds, which is the minimum viable behavior the challenge measures.

**Independent Test**: Seed three items with stock counts {20, 10, 0}. Open the dashboard in one browser, reserve 3 units of the first item, then reserve 5 units of the second. Verify: (a) the sidebar shows two reservations with countdowns running; (b) the dashboard reflects updated reserved counts; (c) the third item still shows "Out of Stock"; (d) attempting to reserve 11 units of the second item returns an "insufficient stock" error; (e) after 60 seconds elapse without action, the reservations disappear and the original stock counts are restored on the next dashboard read.

**Acceptance Scenarios**:

1. **Given** an item with total stock 20 and reserved 0, **When** the shopper reserves 3 units, **Then** the response contains a new reservation with status `active`, quantity 3, and an expiration timestamp 60 seconds in the future; the item's available count becomes 17.
2. **Given** an item with total stock 5 and reserved 5, **When** the shopper attempts to reserve 1 unit, **Then** the request is rejected with an "insufficient stock" error and the available count reported in the response equals 0.
3. **Given** the shopper holds an active reservation, **When** 60 seconds elapse with no release call, **Then** within 5 seconds the reservation transitions to `expired` and the item's reserved count decreases by the held quantity.
4. **Given** the shopper opens the dashboard, **When** an item has 0 available stock, **Then** the reserve action is disabled and a clearly visible "Out of Stock" indicator is shown.

---

### User Story 2 - Release a Reservation Manually (Priority: P2)

The shopper changes their mind and clicks "Release" on a reservation in the sidebar. The reservation is removed from the sidebar, the dashboard updates to reflect returned stock, and the release call is safe to invoke any number of times — including after the visible countdown has already shown 00:00 (the UI clock can drift slightly from the server clock).

**Why this priority**: Manual release is the standard "cancel" affordance every shopper expects. Without it, shoppers must wait the full 60 seconds even when they no longer want the item, which damages UX without affecting correctness. P2 because the system remains correct (auto-expiration still works) without it.

**Independent Test**: Reserve 2 units of an item. While the countdown is still running, click Release. Verify the sidebar entry disappears and the item's available count increases by 2. Then click Release a second time on the same (now-removed) reservation by replaying the DELETE call — the response is a well-defined success/no-op and the stock does not increase again.

**Acceptance Scenarios**:

1. **Given** an active reservation for 2 units, **When** the shopper triggers release, **Then** the reservation transitions to `released`, the item's reserved count decreases by 2, and the sidebar entry is removed.
2. **Given** a reservation that has already been released, **When** release is invoked again on the same identifier, **Then** the response is a success/no-op (the response payload makes the no-op nature explicit) and the item's reserved count is unchanged.
3. **Given** a reservation whose TTL has elapsed and the server has reclaimed the stock, **When** the shopper clicks Release (perhaps because the client clock lagged), **Then** the response is a success/no-op and the stock is not double-credited.

---

### User Story 3 - Real-Time Awareness Across Shoppers (Priority: P3)

When another shopper reserves, releases, or has a reservation expire, the dashboard updates within 1 second without a manual refresh. If a shopper attempts to reserve an item that was just taken by someone else, a visible "Item Taken" notification appears explaining what happened, without requiring the shopper to navigate away.

**Why this priority**: Flash-sale dynamics depend on shoppers reacting to live changes. Without real-time sync the experience degrades to "click and pray, then refresh"; competitive shoppers will lose to whoever happens to click at the right cached moment. P3 because the underlying atomic correctness is unaffected by sync delay — only the perceived experience.

**Independent Test**: Open the dashboard in two browser windows simultaneously. In window A, reserve 5 units of an item with total 5. In window B without refreshing, observe that the item updates to "Out of Stock" within 1 second. Then in window B click "Reserve Item" anyway — receive a clear "Item Taken" notification within 1 second of the click. Drop window B's network connection for 10 seconds, then restore it; window B should re-sync inventory state automatically without manual refresh.

**Acceptance Scenarios**:

1. **Given** two browser sessions A and B viewing the same dashboard, **When** session A successfully reserves the last available unit of an item, **Then** session B's display updates to show "Out of Stock" within 1 second without manual refresh.
2. **Given** session B sees stale stock (a network glitch caused it to miss an update), **When** session B attempts to reserve an item that is in fact unavailable, **Then** session B receives a clear "Item Taken" notification and the displayed stock corrects itself within 1 second.
3. **Given** session B loses connectivity, **When** session B reconnects, **Then** the dashboard and active reservations are reconciled with the server state automatically and no stale data persists.
4. **Given** any active reservation, **When** its TTL expires server-side, **Then** the originating session's sidebar entry transitions to a visibly expired state and the dashboard reflects the returned stock within 1 second.

---

### Edge Cases

Each edge case states the required system behavior, not just the scenario.

1. **Concurrent race for the last unit**: Two reserve requests arrive for the same item at the same instant when only 1 unit remains available. Required behavior: exactly one request is persisted as an active reservation; the losing request returns an "insufficient stock" conflict response. No request creates a partial state.
2. **Release while expiring**: The shopper clicks Release at the same instant the server is processing the TTL expiration. Required behavior: stock is returned to the pool exactly once. The release call returns a success/no-op regardless of which transition won.
3. **Idempotency-Key with divergent payload**: A second reserve request reuses the same `Idempotency-Key` but the payload (item or quantity) differs from the original. Required behavior: the request is rejected with a 409 Conflict and an error body that distinguishes this case from "insufficient stock".
4. **Idempotency-Key with identical payload (sequential or parallel)**: A second reserve request reuses the same `Idempotency-Key` with byte-identical payload. Required behavior: the original reservation identifier and response body are returned; no new reservation row is created; no stock is decremented a second time. This must hold both when the duplicate arrives after the first completes and when both arrive concurrently.
5. **Network retry of reserve**: The client retries POST `/reservations` because it never received the original response (timeout, connection reset). Required behavior: with the same `Idempotency-Key` and payload, the retried call returns the original outcome and stock is decremented exactly once across all retry attempts.
6. **Release of an already-released reservation**: DELETE `/reservations/:id` is called on a reservation whose status is already `released`. Required behavior: success/no-op response; stock is not returned again; the response payload makes the no-op nature explicit so clients can log it correctly.
7. **Release after TTL has elapsed**: DELETE is invoked after the server tick already reclaimed the stock and set status to `expired`. Required behavior: success/no-op response; the call is safe; stock counts remain consistent.
8. **Invalid quantity**: POST `/reservations` is submitted with quantity ≤ 0, non-integer, or missing. Required behavior: 400 Bad Request with a validation error body identifying the offending field.
9. **Insufficient stock**: POST `/reservations` requests more units than currently available. Required behavior: 409 Conflict, error body includes the current available count so the client can correct the user input without an extra round-trip.
10. **WebSocket reconnect with stale client state**: The client's WebSocket disconnects and reconnects after missing one or more events. Required behavior: on reconnect, the client refetches the full inventory and the list of its still-active reservations; no stale stock counts persist longer than 1 second after reconnect.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: System MUST expose a read-only inventory listing endpoint that returns every item with its identifier, display name, total stock, currently reserved stock, derived available stock (total − reserved), and a boolean out-of-stock flag.
- **FR-002**: System MUST expose a reservation creation endpoint accepting an item identifier and quantity; on success it returns the new reservation's identifier, item reference, quantity held, status `active`, creation timestamp, and expiration timestamp.
- **FR-003**: System MUST require an `Idempotency-Key` header on every reservation creation request; the header value is mandatory and rejected with a 400 if missing.
- **FR-004**: System MUST return the original reservation when a reservation creation request reuses an `Idempotency-Key` with byte-identical canonical payload, whether the duplicate is sequential or concurrent with the original.
- **FR-005**: System MUST reject a reservation creation request that reuses an `Idempotency-Key` with a divergent payload, with a 409 Conflict whose error code is distinct from the insufficient-stock conflict.
- **FR-006**: System MUST reject a reservation creation request with quantity ≤ 0, non-integer, or missing, with a 400 Bad Request whose error body identifies the offending field.
- **FR-007**: System MUST reject a reservation creation request whose quantity exceeds the current available stock, with a 409 Conflict whose response body reports the current available count.
- **FR-008**: System MUST guarantee that no concurrent reservation requests can collectively decrement an item's available stock below zero, regardless of request ordering or count.
- **FR-009**: System MUST expose a reservation release endpoint accepting a reservation identifier; on success it transitions the reservation to `released`, returns the held quantity to the item's available pool, and records the release timestamp.
- **FR-010**: System MUST treat reservation release as idempotent: subsequent release calls on the same reservation (already released or already expired) MUST return a success/no-op without returning stock a second time.
- **FR-011**: System MUST automatically expire any reservation whose 60-second window has elapsed without an explicit release; expired reservations return their held quantity to the item's available pool.
- **FR-012**: System MUST reclaim expired reservations within 5 seconds of the configured 60-second deadline; clients reading the inventory after the deadline see the returned stock even before the reclaim tick runs.
- **FR-013**: System MUST broadcast a real-time event when an item's reserved or available stock changes (`inventory.updated`), when a reservation expires (`reservation.expired`), and when a reservation is released (`reservation.released`). Subscribed clients receive these events within 1 second of the underlying state change.
- **FR-014**: System MUST publish an OpenAPI contract at `contracts/openapi.yaml` that fully describes the REST surface (endpoints, payloads, response codes, error codes); handler behavior MUST conform to the contract.
- **FR-015**: System MUST treat error response codes for "insufficient stock" and "idempotency-key payload mismatch" as distinct values within the error body so clients can disambiguate without parsing prose.
- **FR-016**: System MUST allow shoppers to participate without authentication; reservations are identified solely by their server-issued UUID. The system never receives or stores user identity.
- **FR-017**: Each shopper's client MUST remember the identifiers of reservations it created (browser-local persistence) so the sidebar list survives a page reload during the 60-second window.
- **FR-018**: System MUST reject any reservation operation referencing a non-existent item or reservation identifier with a 404 Not Found response.
- **FR-019**: System MUST treat the reservation UUID itself as the implicit bearer credential for `DELETE /reservations/:id`; no additional identity, session, or signature is required. Reservation identifiers MUST be generated by a cryptographically secure random source (UUID v4 or equivalent) so that enumeration by third parties is infeasible.
- **FR-020**: Every reservation MUST carry a human-readable short code (`reservation_code`) that is a monotonically increasing integer issued by the database at insert time. The UUID remains the primary key and the bearer credential; the short code is exposed in the reservation creation response and in inventory/reservation read APIs strictly for display purposes (the UI renders it as `#RES-<code>`).
- **FR-021**: System MUST emit structured logs (key/value attributes, ISO-8601 timestamps) for every reservation request: outcome (success or specific failure reason), reservation UUID when applicable, item identifier, requested quantity, idempotency key, and request duration. Concurrency-critical sections (row lock acquisition, idempotency check, stock update) MUST be observable through these logs.
- **FR-022**: System MUST expose `GET /healthz` (liveness — returns 200 OK if the process is running; no external dependencies checked) and `GET /readyz` (readiness — returns 200 OK only if a lightweight database round-trip succeeds; returns 503 otherwise). Neither endpoint emits WebSocket events or modifies state.

### Key Entities

- **Item**: Represents a stockable product. Carries an identifier, display name, total stock count, and currently reserved stock count. Available stock is derived as `total - reserved`. An item is "out of stock" when available reaches 0. Items are seeded; this feature does not include item creation or editing.
- **Reservation**: A held quantity of an item for a 60-second window. Carries a UUID identifier (also the bearer credential for release), a monotonic short display code, item reference, held quantity, status (`active`, `released`, or `expired`), creation timestamp, expiration timestamp (creation + 60s), and release timestamp (populated only on manual release). Lifecycle is strictly `active → released` (manual) or `active → expired` (TTL); no other transitions exist.
- **Idempotency Record**: Captures the side-effect outcome of a reservation creation request keyed by its `Idempotency-Key`. Carries the key, a fingerprint of the canonical request payload, the captured response body, and a link to the resulting reservation (when applicable). Used to make reserve requests idempotent across retries.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: When 100 reservation attempts are issued concurrently against an item with available stock 10, exactly 10 reservations succeed, 90 are rejected with the insufficient-stock error, and the item's reserved count never exceeds 10.
- **SC-002**: When two reservation attempts are issued concurrently with the same `Idempotency-Key` and the same payload, exactly one reservation row is persisted, the item's stock is decremented exactly once, and both responses return the same reservation identifier.
- **SC-003**: When the same reservation is released twice (whether sequentially, concurrently, or after TTL expiration), the item's reserved count decreases by the reservation's held quantity exactly once across all calls.
- **SC-004**: When any shopper successfully creates, releases, or has a reservation expire, every other connected shopper sees the updated inventory within 1 second without any manual refresh.
- **SC-005**: Every reservation that reaches its 60-second deadline without an explicit release transitions to `expired` and returns its held stock to the available pool within 5 seconds of that deadline.
- **SC-006**: A shopper attempting to reserve an item that became unavailable in the last 1 second receives a clear, visible "Item Taken" notification (or equivalent) without needing to navigate or refresh.
- **SC-007**: After a transient client network failure, a reconnected client reflects the current server inventory and its own still-active reservations within 1 second of reconnection.

## Assumptions

- Shoppers are anonymous. No authentication, session, or persistent user identity exists in scope. Reservations are identified only by their server-issued UUID; the "Your Reservations" sidebar is populated from a per-browser local store of identifiers created by that browser. The UUID itself functions as the implicit bearer credential for release operations (FR-019).
- The challenge is end-to-end concerned only with holding stock for 60 seconds. Pricing, checkout, payment, taxes, shipping, and order confirmation are out of scope. A "confirmed" reservation is not modeled; reservations only terminate via manual release or TTL expiration.
- A single shared inventory pool exists; multi-tenancy, regional warehouses, and per-channel stock allocation are out of scope.
- Items are pre-seeded at deployment time; this feature does not expose item creation, editing, or deletion to shoppers.
- TTL precision is best-effort: a reservation's effective lifetime is between 60 and 65 seconds from creation, given the 5-second reclaim cadence. The product owner accepts this precision band.
- Display-side countdown timers may drift from the server clock by small amounts. The system tolerates this by making release safe at any moment and by reconciling stock on every server read.
- The browser-local store of created reservation identifiers is best-effort: clearing browser data, switching browsers, or opening private windows will lose the "Your Reservations" view but does not affect server state or the user's ability to release a reservation by identifier through other means.
- Rate limiting, IP-based throttling, and abuse protection are explicitly out of scope. The concurrency tests required by the constitution validate correctness under load regardless of request origin distribution; production hardening is not part of this challenge.
- Seed data ships with six items matching the visual reference: Vintage Camera, Mechanical Watch, Acoustic Guitar, Smart Flask, Running Shoes, and Gaming Mouse. Quantities are chosen so the dashboard demonstrates "available", "partial", and "out of stock" states simultaneously.
- Throughput target: the system must remain correct under at least 100 concurrent reserve requests against a single item; absolute requests-per-second targets are not specified by the challenge.
- The visual reference in `docs/visual-reference.png` is authoritative for layout and informational density; minor cosmetic deviations (color palette, exact spacing, exact wording of secondary labels) are acceptable.
