// Typed client for POST /reservations (T049). The Reservation shape
// mirrors contracts/openapi.yaml #/components/schemas/Reservation exactly.
import { API_BASE_URL, parseError } from './config';

export interface Reservation {
  id: string;
  reservation_code: number;
  item_id: string;
  quantity: number;
  status: 'active' | 'released' | 'expired';
  created_at: string;
  expires_at: string;
  released_at: string | null;
}

// createReservation reserves `quantity` units of `itemId`. It generates a
// fresh UUID v4 Idempotency-Key per call (crypto.randomUUID, the Web Crypto
// standard — no dependency needed): the key anchors the server's replay
// semantics, so a network retry of THIS call would have to reuse the same
// key to dedupe. Callers that implement retry should capture the key; for
// a first attempt a per-call key is correct.
//
// On a non-2xx response the rejection is an ApiError carrying the stable
// `code` (e.g. 'insufficient_stock' with availableStock for the US3 "Item
// Taken" toast, or 'idempotency_conflict').
export async function createReservation(
  itemId: string,
  quantity: number,
  signal?: AbortSignal,
): Promise<Reservation> {
  const res = await fetch(`${API_BASE_URL}/reservations`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      'Idempotency-Key': crypto.randomUUID(),
    },
    body: JSON.stringify({ item_id: itemId, quantity }),
    signal,
  });
  if (!res.ok) {
    throw await parseError(res);
  }
  return (await res.json()) as Reservation;
}

// ReleaseOutcome is the DELETE /reservations/{id} 200 body
// (contracts/openapi.yaml #/components/schemas/ReleaseResponse). All three
// status values are successes — only `released` actually moved stock; the
// `already_*` values are idempotent no-ops (FR-010).
export interface ReleaseOutcome {
  id: string;
  item_id: string;
  status: 'released' | 'already_released' | 'already_expired';
  released_at: string | null;
}

// releaseReservation releases the reservation identified by id. The UUID is
// the bearer credential (FR-019), so no other auth is sent. A 200 (any of
// the three statuses) resolves; a 404 (unknown id) rejects with an
// ApiError. The caller (T061) removes the id from the local store on any
// 200 outcome, since all three mean "this reservation no longer holds
// stock".
export async function releaseReservation(
  id: string,
  signal?: AbortSignal,
): Promise<ReleaseOutcome> {
  const res = await fetch(`${API_BASE_URL}/reservations/${id}`, {
    method: 'DELETE',
    signal,
  });
  if (!res.ok) {
    throw await parseError(res);
  }
  return (await res.json()) as ReleaseOutcome;
}
