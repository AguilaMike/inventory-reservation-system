// reservationStore persists the current user's reservation IDs in
// localStorage (T050, FR-017). Only the UUID is stored — it is the bearer
// credential for DELETE (FR-019); the sidebar (T053) cross-references
// these IDs against the server's reservation data to render rows.
//
// All reads tolerate corruption: a missing, non-JSON, or
// wrong-shaped value yields an empty list rather than throwing, so a
// tampered or stale localStorage entry never breaks the dashboard
// (FR-017, spec.md Assumptions).

const STORAGE_KEY = 'reservation-ids';

// read returns the stored IDs, or [] on any corruption. It filters to
// strings so a malformed array (e.g. [1, null, "uuid"]) still yields a
// clean string[] instead of leaking bad values to callers.
function read(): string[] {
  const raw = localStorage.getItem(STORAGE_KEY);
  if (raw === null) {
    return [];
  }
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) {
      return [];
    }
    return parsed.filter((v): v is string => typeof v === 'string');
  } catch {
    return [];
  }
}

function write(ids: string[]): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(ids));
}

// list returns the current reservation IDs in insertion order.
export function list(): string[] {
  return read();
}

// append adds id if not already present (idempotent — a double Reserve
// click or a replay must not create duplicate sidebar rows).
export function append(id: string): void {
  const ids = read();
  if (ids.includes(id)) {
    return;
  }
  ids.push(id);
  write(ids);
}

// remove drops id if present (called after a successful release in US2,
// T061). A no-op when id is absent.
export function remove(id: string): void {
  const ids = read();
  const next = ids.filter((existing) => existing !== id);
  if (next.length !== ids.length) {
    write(next);
  }
}
