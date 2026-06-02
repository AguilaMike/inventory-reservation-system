// Reconnect re-sync (T067, research.md R-12, SC-007 / Edge Case 10).
//
// A WebSocket can miss events while disconnected: if the socket drops for
// 10 s and another shopper reserves the last unit during that gap, the
// client never sees that inventory.updated. So on EVERY successful
// (re)connection — which WSClient.onOpen fires for both the first connect
// and each reconnect — the client unconditionally refetches GET /items and
// re-hydrates its inventory. The full snapshot replaces any drifted state,
// and SC-007 requires this to complete within 1 s of reconnect.
//
// This module is the wiring only; the store it hydrates is provided by the
// caller (useInventory, T068).
import { fetchItems, type Item } from '../api/items';
import type { WSClient } from './client';

// onReconnectResync subscribes to the client's open events and, on each
// one, fetches the inventory and hands it to hydrate. Returns the
// unsubscribe function so the caller can detach on teardown.
//
// Errors are reported to onError (if provided) rather than thrown: a failed
// resync must not crash the app — the next event or the next reconnect will
// recover. A resync already in flight is abandoned via its AbortController
// when a newer reconnect supersedes it, so only the latest snapshot wins.
export function onReconnectResync(
  client: WSClient,
  hydrate: (items: Item[]) => void,
  onError?: (err: unknown) => void,
): () => void {
  let inFlight: AbortController | null = null;

  const unsubscribe = client.onOpen(() => {
    inFlight?.abort(); // a newer reconnect supersedes any pending resync
    const controller = new AbortController();
    inFlight = controller;

    fetchItems(controller.signal)
      .then((items) => {
        if (!controller.signal.aborted) {
          hydrate(items);
        }
      })
      .catch((err: unknown) => {
        if (!controller.signal.aborted) {
          onError?.(err);
        }
      });
  });

  return () => {
    inFlight?.abort();
    unsubscribe();
  };
}
