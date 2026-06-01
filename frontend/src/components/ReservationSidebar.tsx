// ReservationSidebar renders the "Your Reservations" panel (T053) from the
// localStorage store (T050). There is no GET /reservations endpoint, so the
// store IS the source of truth for the user's reservation list; it survives
// reloads (FR-017). Rows are shown with a minimal inline marker for now;
// T054 swaps in ReservationRow with the #RES-NNN code and the live
// countdown. The Release button arrives in US2 (T061).
//
// The `revision` prop lets the parent force a re-render after a reserve
// (the store is plain localStorage, not reactive): changing it re-runs this
// component, which re-reads the store. list() is a cheap synchronous read,
// so calling it every render is fine — no memoization needed.
import { list } from '../state/reservationStore';
import styles from './ReservationSidebar.module.css';

interface ReservationSidebarProps {
  revision: number;
}

export function ReservationSidebar({ revision }: ReservationSidebarProps) {
  void revision; // re-render trigger only; the read below reflects the change
  const reservations = list();

  return (
    <aside className={styles.sidebar}>
      <h2 className={styles.title}>Your Reservations</h2>
      {reservations.length === 0 ? (
        <p className={styles.empty}>No active reservations.</p>
      ) : (
        <ul className={styles.list}>
          {reservations.map((r) => (
            // Placeholder marker (T054 swaps in <ReservationRow />).
            <li key={r.id} className={styles.row}>
              <span className={styles.code}>
                #RES-{String(r.reservation_code).padStart(3, '0')}
              </span>
              <span className={styles.held}>{r.quantity} Unit(s) Held</span>
            </li>
          ))}
        </ul>
      )}
    </aside>
  );
}
