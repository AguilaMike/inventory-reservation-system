// App is the root component of the Reservation System frontend. It composes
// the inventory grid (T051/T052) and the reservation sidebar (T053/T054) in
// a two-column dashboard. The grid is now WebSocket-reactive (T068), so it
// needs no external refresh. A reservation revision counter still drives
// the sidebar, which reads the non-reactive localStorage store: a reserve
// or release bumps it so the sidebar re-reads its list.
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
        <InventoryGrid onReservation={bump} />
        <ReservationSidebar revision={reservationRevision} onReleased={bump} />
      </main>
    </div>
  );
}

export default App;
