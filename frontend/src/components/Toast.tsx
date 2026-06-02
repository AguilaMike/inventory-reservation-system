// Toast is a transient notification banner (T069), used for the "Item
// Taken" message when a reserve loses a concurrent race (Edge Case 1,
// SC-006): the dashboard showed the item as available, but another shopper
// reserved it first, so POST /reservations returned 409 insufficient_stock.
// It auto-dismisses after a few seconds and can be closed manually.
import { useEffect } from 'react';

import styles from './Toast.module.css';

const AUTO_DISMISS_MS = 5000;

interface ToastProps {
  title: string;
  message: string;
  onDismiss: () => void;
}

export function Toast({ title, message, onDismiss }: ToastProps) {
  useEffect(() => {
    const timer = setTimeout(onDismiss, AUTO_DISMISS_MS);
    return () => clearTimeout(timer);
  }, [onDismiss]);

  return (
    <div className={styles.toast} role="alert">
      <span className={styles.icon} aria-hidden="true">
        !
      </span>
      <div className={styles.body}>
        <strong className={styles.title}>{title}</strong>
        <span className={styles.message}>{message}</span>
      </div>
      <button
        type="button"
        className={styles.close}
        onClick={onDismiss}
        aria-label="Dismiss notification"
      >
        ×
      </button>
    </div>
  );
}
