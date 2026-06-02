// ItemCard renders one inventory item (T052): avatar, name, stock meter,
// available count, a quantity input, and a Reserve button. On a successful
// reserve it appends the new reservation id to the localStorage store
// (T050) and notifies the parent via onReserved so the grid can refresh
// the inventory. The Reserve button is disabled when the item is out of
// stock. Layout follows docs/visual-reference.png.
import { useState } from 'react';

import { ApiError } from '../api/config';
import type { Item } from '../api/items';
import { createReservation } from '../api/reservations';
import { append } from '../state/reservationStore';
import styles from './ItemCard.module.css';

interface ItemCardProps {
  item: Item;
  // onReserved fires after a reserve attempt. itemName lets the parent
  // build a contextual message (the "Item Taken" toast, T069); error is set
  // when the reserve failed (e.g. the item was taken concurrently), nil on
  // success.
  onReserved: (itemName: string, error?: ApiError) => void;
}

export function ItemCard({ item, onReserved }: ItemCardProps) {
  const [quantity, setQuantity] = useState(1);
  const [submitting, setSubmitting] = useState(false);

  const pct =
    item.total_stock === 0 ? 0 : Math.round((item.available_stock / item.total_stock) * 100);

  const reserve = () => {
    setSubmitting(true);
    createReservation(item.id, quantity)
      .then((reservation) => {
        append({
          id: reservation.id,
          reservation_code: reservation.reservation_code,
          item_id: reservation.item_id,
          quantity: reservation.quantity,
          expires_at: reservation.expires_at,
        });
        onReserved(item.name);
      })
      .catch((err: unknown) => {
        onReserved(item.name, err instanceof ApiError ? err : undefined);
      })
      .finally(() => {
        setSubmitting(false);
      });
  };

  return (
    <article className={styles.card}>
      <div className={styles.head}>
        <span className={styles.avatar} aria-hidden="true">
          {item.name.charAt(0)}
        </span>
        <h3 className={styles.name}>{item.name}</h3>
      </div>

      <p className={styles.meterLabel}>Total Stock Meter</p>
      <div className={styles.meter}>
        <div className={styles.meterFill} style={{ width: `${pct}%` }} />
      </div>

      <p className={styles.available}>
        {item.out_of_stock ? (
          <span className={styles.outOfStock}>Out of Stock</span>
        ) : (
          <>
            {item.available_stock} / {item.total_stock} Available
          </>
        )}
      </p>

      <div className={styles.actions}>
        <input
          type="number"
          min={1}
          max={item.available_stock || 1}
          value={quantity}
          onChange={(e) => setQuantity(Math.max(1, Number(e.target.value)))}
          disabled={item.out_of_stock || submitting}
          className={styles.qty}
          aria-label={`Quantity for ${item.name}`}
        />
        <button
          type="button"
          onClick={reserve}
          disabled={item.out_of_stock || submitting}
          className={styles.reserve}
        >
          {item.out_of_stock ? 'Out of Stock' : submitting ? 'Reserving…' : 'Reserve Item'}
        </button>
      </div>
    </article>
  );
}
