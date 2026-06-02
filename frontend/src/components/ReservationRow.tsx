// ReservationRow renders one sidebar entry (T054): the #RES-NNN display
// code (R-09, 3-digit zero-pad) and a live countdown derived from
// expires_at - Date.now(), ticking every second.
//
// When the visible counter reaches 00:00 the row enters an `expiring`
// visual state but is NOT removed locally (R-14): the client clock may
// drift from the server, and the authoritative removal happens on release
// (US2) or when the server's reclaim is reflected on the next read. Showing
// 00:00 in a dimmed state — rather than deleting — keeps the UI honest
// about "the server will reclaim this" without lying that it already did.
import { useEffect, useState } from 'react';

import { ApiError } from '../api/config';
import { releaseReservation } from '../api/reservations';
import { remove, type StoredReservation } from '../state/reservationStore';
import styles from './ReservationRow.module.css';

interface ReservationRowProps {
  reservation: StoredReservation;
  // onReleased fires after a release attempt resolves so the parent can
  // re-read the store (dropping this row) and refresh the inventory. The
  // error arg is set only when the release failed for an unexpected reason
  // (not a 404/no-op, which are treated as success).
  onReleased: (error?: ApiError) => void;
}

// remainingSeconds returns whole seconds until expiry, floored at 0.
function remainingSeconds(expiresAt: string): number {
  const ms = new Date(expiresAt).getTime() - Date.now();
  return Math.max(0, Math.floor(ms / 1000));
}

// formatMMSS renders seconds as MM:SS (e.g. 41 -> "00:41", 75 -> "01:15").
function formatMMSS(totalSeconds: number): string {
  const mm = Math.floor(totalSeconds / 60);
  const ss = totalSeconds % 60;
  return `${String(mm).padStart(2, '0')}:${String(ss).padStart(2, '0')}`;
}

export function ReservationRow({ reservation, onReleased }: ReservationRowProps) {
  const [seconds, setSeconds] = useState(() => remainingSeconds(reservation.expires_at));
  const [releasing, setReleasing] = useState(false);

  useEffect(() => {
    // Recompute from the absolute deadline each tick (not seconds-1) so the
    // display self-corrects after a tab is backgrounded and setInterval is
    // throttled.
    const timer = setInterval(() => {
      setSeconds(remainingSeconds(reservation.expires_at));
    }, 1000);
    return () => clearInterval(timer);
  }, [reservation.expires_at]);

  const release = () => {
    setReleasing(true);
    releaseReservation(reservation.id)
      .then(() => {
        // released / already_released / already_expired all mean the
        // reservation no longer holds stock: drop it from the local store.
        remove(reservation.id);
        onReleased();
      })
      .catch((err: unknown) => {
        // A 404 means the server has no such reservation, so the local
        // entry is stale — drop it too. Anything else is surfaced.
        if (err instanceof ApiError && err.status === 404) {
          remove(reservation.id);
          onReleased();
          return;
        }
        setReleasing(false);
        onReleased(err instanceof ApiError ? err : undefined);
      });
  };

  const expiring = seconds === 0;
  const code = `#RES-${String(reservation.reservation_code).padStart(3, '0')}`;

  return (
    <li className={`${styles.row} ${expiring ? styles.expiring : ''}`}>
      <div className={styles.top}>
        <span className={styles.label}>Countdown</span>
        <span className={styles.code}>{code}</span>
      </div>
      <span className={styles.timer}>{formatMMSS(seconds)}</span>
      <div className={styles.bottom}>
        <span className={styles.held}>{reservation.quantity} Unit(s) Held</span>
        <button type="button" className={styles.release} onClick={release} disabled={releasing}>
          {releasing ? 'Releasing…' : 'Release'}
        </button>
      </div>
    </li>
  );
}
