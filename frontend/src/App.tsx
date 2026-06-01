// App is the root component of the Reservation System frontend. It composes
// the inventory grid (T051/T052) and the reservation sidebar (T053) in a
// two-column dashboard. A reservation revision counter lets a successful
// reserve in the grid trigger a sidebar re-read from localStorage; US3
// replaces this poll-and-bump model with WebSocket-driven reactivity.
import { useState } from 'react';

import { InventoryGrid } from './components/InventoryGrid';
import { ReservationSidebar } from './components/ReservationSidebar';
import styles from './App.module.css';

function App() {
  const [reservationRevision, setReservationRevision] = useState(0);

  return (
    <div className={styles.app}>
      <header className={styles.topbar}>
        <h1 className={styles.brand}>Atomic Inventory</h1>
      </header>
      <main className={styles.layout}>
        <InventoryGrid onReservation={() => setReservationRevision((n) => n + 1)} />
        <ReservationSidebar revision={reservationRevision} />
      </main>
    </div>
  );
}

export default App;
