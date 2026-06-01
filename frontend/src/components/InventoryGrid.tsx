// InventoryGrid renders the "Available Inventory" grid from the useItems
// hook (T051). Each item is shown with a minimal inline marker for now;
// T052 replaces the marker with the full ItemCard (avatar, stock meter,
// quantity input, Reserve button) per docs/visual-reference.png.
import { useItems } from '../hooks/useItems';

export function InventoryGrid() {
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
    <section>
      <header>
        <h2>Available Inventory</h2>
        <button onClick={refresh}>Refresh</button>
      </header>
      <div>
        {items.map((item) => (
          // Placeholder marker (T052 swaps in <ItemCard item={item} />).
          <article key={item.id}>
            <strong>{item.name}</strong>{' '}
            <span>
              {item.out_of_stock
                ? 'Out of Stock'
                : `${item.available_stock} / ${item.total_stock} Available`}
            </span>
          </article>
        ))}
      </div>
    </section>
  );
}
