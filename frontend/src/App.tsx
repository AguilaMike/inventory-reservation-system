// App is the root component of the Reservation System frontend. It composes
// the inventory grid (T051/T052) and the reservation sidebar (T053/T054) in
// a two-column dashboard. A reservation revision counter links the two: a
// reserve in the grid or a release in the sidebar bumps it, which re-reads
// the sidebar's localStorage list and refreshes the grid's stock. US3
// replaces this poll-and-bump model with WebSocket-driven reactivity.
import { useState } from 'react';

import { InventoryGrid } from './components/InventoryGrid';
import { ReservationSidebar } from './components/ReservationSidebar';
import styles from './App.module.css';

function App() {
  const [reservationRevision, setReservationRevision] = useState(0);
  const bump = () => setReservationRevision((n) => n + 1);

  return (
    <div className={styles.app}>
      <header className={styles.topbar}>
        <h1 className={styles.brand}>Atomic Inventory</h1>
      </header>
      <main className={styles.layout}>
        <InventoryGrid onReservation={bump} refreshSignal={reservationRevision} />
        <ReservationSidebar revision={reservationRevision} onReleased={bump} />
      </main>
    </div>
  );
}

export default App;
