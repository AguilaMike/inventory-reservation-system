// ReservationSidebar renders the "Your Reservations" panel (T053) from the
// localStorage store (T050) using ReservationRow for each entry (T054).
// There is no GET /reservations endpoint, so the store IS the source of
// truth for the user's reservation list; it survives reloads (FR-017). The
// Release button arrives in US2 (T061).
//
// The `revision` prop lets the parent force a re-render after a reserve
// (the store is plain localStorage, not reactive): changing it re-runs this
// component, which re-reads the store. list() is a cheap synchronous read,
// so calling it every render is fine — no memoization needed.
import { list } from '../state/reservationStore';
import { ReservationRow } from './ReservationRow';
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
            <ReservationRow key={r.id} reservation={r} />
          ))}
        </ul>
      )}
    </aside>
  );
}
