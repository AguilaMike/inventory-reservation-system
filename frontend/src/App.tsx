// App is the root component of the Reservation System frontend. It composes
// the inventory grid (T051/T052) and the reservation sidebar (T053/T054) in
// a two-column dashboard. The grid is now WebSocket-reactive (T068), so it
// needs no external refresh. A reservation revision counter still drives
// the sidebar, which reads the non-reactive localStorage store: a reserve
// or release bumps it so the sidebar re-reads its list. A failed reserve
// with insufficient_stock raises the "Item Taken" toast (T069).
import { useState } from 'react';

import { ApiError } from './api/config';
import { InventoryGrid } from './components/InventoryGrid';
import { ReservationSidebar } from './components/ReservationSidebar';
import { Toast } from './components/Toast';
import styles from './App.module.css';

interface ToastState {
  title: string;
  message: string;
}

function App() {
  const [reservationRevision, setReservationRevision] = useState(0);
  const [toast, setToast] = useState<ToastState | null>(null);
  const bump = () => setReservationRevision((n) => n + 1);

  // handleReservation runs after every reserve attempt: it bumps the
  // sidebar (the local store changed on success) and, on a concurrent
  // sell-out (409 insufficient_stock for an item the dashboard showed as
  // available), raises the "Item Taken" toast (Edge Case 1, SC-006).
  const handleReservation = (itemName: string, error?: ApiError) => {
    bump();
    if (error?.code === 'insufficient_stock') {
      setToast({
        title: 'Item Taken',
        message: `Sorry, the ${itemName} was just reserved by another user.`,
      });
    }
  };

  return (
    <div className={styles.app}>
      {toast && (
        <Toast title={toast.title} message={toast.message} onDismiss={() => setToast(null)} />
      )}
      <header className={styles.topbar}>
        <h1 className={styles.brand}>Atomic Inventory</h1>
      </header>
      <main className={styles.layout}>
        <InventoryGrid onReservation={handleReservation} />
        <ReservationSidebar revision={reservationRevision} onReleased={bump} />
      </main>
    </div>
  );
}

export default App;
