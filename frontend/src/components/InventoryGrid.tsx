// InventoryGrid renders the "Available Inventory" grid from the reactive
// useInventory store (T068) using ItemCard for each item (T052). Stock
// counts stay current from WebSocket inventory.updated pushes — a reserve
// here or a release in the sidebar fans back through the hub, so no manual
// refresh or poll is needed (the former useItems poll was removed in T068).
import type { ApiError } from '../api/config';
import { useInventory } from '../hooks/useInventory';
import { ItemCard } from './ItemCard';
import styles from './InventoryGrid.module.css';

interface InventoryGridProps {
  // onReservation fires after any reserve attempt (success or failure) so
  // the parent can refresh dependent views (the sidebar) and surface the
  // "Item Taken" toast (T069). itemName names the affected item; error is
  // set on failure. Optional so the grid stays usable standalone.
  onReservation?: (itemName: string, error?: ApiError) => void;
}

export function InventoryGrid({ onReservation }: InventoryGridProps) {
  const items = useInventory();

  if (items.length === 0) {
    return <p className={styles.empty}>Loading inventory…</p>;
  }

  return (
    <section className={styles.section}>
      <header className={styles.header}>
        <h2 className={styles.title}>Available Inventory</h2>
      </header>
      <div className={styles.grid}>
        {items.map((item) => (
          <ItemCard
            key={item.id}
            item={item}
            onReserved={(name, err) => onReservation?.(name, err)}
          />
        ))}
      </div>
    </section>
  );
}
