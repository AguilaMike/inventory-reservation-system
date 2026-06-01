// InventoryGrid renders the "Available Inventory" grid from the useItems
// hook (T051) using ItemCard for each item (T052). A successful — or
// failed — reserve triggers a refresh so the stock counts stay current;
// US3 (T068) will replace the poll-and-refresh model with WebSocket push.
import type { ApiError } from '../api/config';
import { useItems } from '../hooks/useItems';
import { ItemCard } from './ItemCard';
import styles from './InventoryGrid.module.css';

interface InventoryGridProps {
  // onReservation fires after any reserve attempt (success or failure) so
  // the parent can refresh dependent views — e.g. re-read the sidebar from
  // localStorage. Optional so the grid stays usable standalone.
  onReservation?: (error?: ApiError) => void;
}

export function InventoryGrid({ onReservation }: InventoryGridProps) {
  const { items, loading, error, refresh } = useItems();

  if (loading) {
    return <p>Loading inventory…</p>;
  }
  if (error) {
    return (
      <div>
        <p>Could not load inventory: {error.message}</p>
        <button onClick={refresh}>Retry</button>
      </div>
    );
  }

  return (
    <section className={styles.section}>
      <header className={styles.header}>
        <h2 className={styles.title}>Available Inventory</h2>
        <button className={styles.refresh} onClick={refresh}>
          Refresh
        </button>
      </header>
      <div className={styles.grid}>
        {items.map((item) => (
          <ItemCard
            key={item.id}
            item={item}
            onReserved={(err) => {
              refresh();
              onReservation?.(err);
            }}
          />
        ))}
      </div>
    </section>
  );
}
