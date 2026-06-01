// reservationStore persists the current user's reservations in
// localStorage (T050, FR-017). It stores the display-relevant fields of
// each reservation — not just the id — because the API has no
// GET /reservations endpoint: the only place the reservation_code and
// expires_at survive a page reload is the local store. The sidebar (T053)
// renders rows straight from here, and the countdown (T054) derives from
// expires_at. The UUID id remains the bearer credential for DELETE
// (FR-019).
//
// All reads tolerate corruption: a missing, non-JSON, or wrong-shaped
// value yields an empty list rather than throwing, so a tampered or stale
// localStorage entry never breaks the dashboard (FR-017, spec.md
// Assumptions).

const STORAGE_KEY = 'reservations';

// StoredReservation is the subset of the POST /reservations response the
// sidebar needs. Kept deliberately small: the source of truth for stock is
// always the server; this is just enough to render a row and its countdown.
export interface StoredReservation {
  id: string;
  reservation_code: number;
  item_id: string;
  quantity: number;
  expires_at: string; // RFC3339, drives the client-side countdown
}

// isStoredReservation validates one parsed entry. A row missing any field
// or with a wrong type is dropped, so a partially-corrupt store still
// yields a clean list of well-formed reservations.
function isStoredReservation(v: unknown): v is StoredReservation {
  if (typeof v !== 'object' || v === null) {
    return false;
  }
  const r = v as Record<string, unknown>;
  return (
    typeof r.id === 'string' &&
    typeof r.reservation_code === 'number' &&
    typeof r.item_id === 'string' &&
    typeof r.quantity === 'number' &&
    typeof r.expires_at === 'string'
  );
}

// read returns the stored reservations, or [] on any corruption.
function read(): StoredReservation[] {
  const raw = localStorage.getItem(STORAGE_KEY);
  if (raw === null) {
    return [];
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed.filter(isStoredReservation);
  } catch {
    return [];
  }
}

function write(reservations: StoredReservation[]): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(reservations));
}

// list returns the current reservations in insertion order.
export function list(): StoredReservation[] {
  return read();
}

// append adds a reservation if its id is not already present (idempotent —
// a double Reserve click or a replay must not create duplicate rows).
export function append(reservation: StoredReservation): void {
  const reservations = read();
  if (reservations.some((r) => r.id === reservation.id)) {
    return;
  }
  reservations.push(reservation);
  write(reservations);
}

// remove drops the reservation with the given id if present (called after
// a successful release in US2, T061). A no-op when id is absent.
export function remove(id: string): void {
  const reservations = read();
  const next = reservations.filter((r) => r.id !== id);
  if (next.length !== reservations.length) {
    write(next);
  }
}
