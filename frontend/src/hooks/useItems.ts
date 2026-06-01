// useItems loads the inventory from GET /items and keeps it fresh by
// polling every 5 seconds (T051). US1 does not require WebSocket push —
// the spec explicitly allows a 5-second poll — so this hook is the US1
// data source; US3 (T068) replaces polling with a WebSocket-driven
// reactive store, but the component contract (items/loading/error) stays
// the same.
import { useCallback, useEffect, useState } from 'react';

import { fetchItems, type Item } from '../api/items';

const POLL_INTERVAL_MS = 5000;

export interface UseItemsResult {
  items: Item[];
  loading: boolean;
  error: Error | null;
  refresh: () => void;
}

export function useItems(): UseItemsResult {
  const [items, setItems] = useState<Item[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<Error | null>(null);

  // apply runs one fetch and commits the result via promise continuations,
  // so every setState lands in a .then/.catch/.finally callback (deferred)
  // rather than in the synchronous effect body. An aborted request (an
  // unmount) is ignored. Reused by the initial load, the poll, and refresh.
  const apply = useCallback((signal?: AbortSignal) => {
    fetchItems(signal)
      .then((next) => {
        setItems(next);
        setError(null);
      })
      .catch((err: unknown) => {
        if (signal?.aborted) {
          return;
        }
        setError(err instanceof Error ? err : new Error(String(err)));
      })
      .finally(() => {
        if (!signal?.aborted) {
          setLoading(false);
        }
      });
  }, []);

  useEffect(() => {
    const controller = new AbortController();
    apply(controller.signal);
    const timer = setInterval(() => apply(controller.signal), POLL_INTERVAL_MS);
    return () => {
      controller.abort();
      clearInterval(timer);
    };
  }, [apply]);

  const refresh = useCallback(() => apply(), [apply]);

  return { items, loading, error, refresh };
}
