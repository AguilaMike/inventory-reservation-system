// App is the root component of the Reservation System frontend. It renders
// the inventory grid (T051); the reservation sidebar (T053) and the
// WebSocket-driven reactive store (US3) are added by later tasks.
import { InventoryGrid } from './components/InventoryGrid';

function App() {
  return (
    <main>
      <h1>Atomic Inventory</h1>
      <InventoryGrid />
    </main>
  );
}

export default App;
