// inventoryStore is the reactive inventory source for US3 (T068,
// research.md R-12/R-13). It replaces the 5-second poll (former
// useItems): the dashboard now loads once via GET /items, then stays
// current from WebSocket inventory.updated pushes — zero requests at rest,
// sub-second updates. A reconnect re-syncs via GET /items (T067) so no
// stale state survives a dropped connection (Edge Case 10).
//
// It is a single module-level external store consumed through
// useInventory() (a useSyncExternalStore hook), per R-13: no Redux/Zustand
// — the state surface is just "the list of items", so a tiny event-emitter
// store is enough.
import { fetchItems, type Item } from '../api/items';
import { WSClient } from '../ws/client';
import { onReconnectResync } from '../ws/reconnect';

type Snapshot = readonly Item[];

let items: Snapshot = [];
const subscribers = new Set<() => void>();

// connection state: a single shared WSClient and the teardown handles for
// its listeners. started guards against double-initialization (the first
// useInventory mount starts it; later mounts just subscribe).
let client: WSClient | null = null;
let detachResync: (() => void) | null = null;
let detachEvents: (() => void) | null = null;
let started = false;

function emit(): void {
  for (const notify of subscribers) {
    notify();
  }
}

// setItems replaces the whole snapshot (initial load and reconnect resync).
// A new array reference is stored so useSyncExternalStore sees the change.
function setItems(next: Item[]): void {
  items = next;
  emit();
}

// applyItemUpdate replaces one item in place from an inventory.updated
// event. The server sends the full Item (R-12), so this is a straight
// swap by id — no delta math, no drift. An update for an unknown id is
// appended (defensive: should not happen for the seeded set).
function applyItemUpdate(updated: Item): void {
  let found = false;
  const next = items.map((it) => {
    if (it.id === updated.id) {
      found = true;
      return updated;
    }
    return it;
  });
  items = found ? next : [...next, updated];
  emit();
}

// start performs the initial load, opens the WebSocket, and wires the
// event + reconnect-resync listeners. Idempotent: only the first call does
// the work. Called lazily by the first useInventory subscriber.
function start(): void {
  if (started) {
    return;
  }
  started = true;

  // Initial snapshot. Errors are swallowed here; the WS resync on connect
  // will retry the fetch, and the UI renders an empty grid until then.
  fetchItems()
    .then(setItems)
    .catch(() => {
      /* resync on open will recover */
    });

  client = new WSClient();
  detachEvents = client.on((event) => {
    if (event.type === 'inventory.updated') {
      applyItemUpdate(event.data);
    }
    // reservation.expired / reservation.released carry no Item payload;
    // the accompanying inventory.updated event refreshes the stock counts.
  });
  // Re-fetch the full inventory on every (re)connect, including the first.
  detachResync = onReconnectResync(client, setItems);
  client.connect();
}

// subscribe is the useSyncExternalStore subscribe function. The first
// subscriber boots the store; the returned cleanup removes the listener
// (the connection stays open for the app's lifetime — a dashboard always
// wants live data).
function subscribe(onStoreChange: () => void): () => void {
  start();
  subscribers.add(onStoreChange);
  return () => {
    subscribers.delete(onStoreChange);
  };
}

function getSnapshot(): Snapshot {
  return items;
}

// stopInventoryStore tears down the connection and resets state. Intended
// for tests; the app itself keeps the store alive for its whole lifetime.
export function stopInventoryStore(): void {
  detachEvents?.();
  detachResync?.();
  client?.close();
  client = null;
  detachEvents = null;
  detachResync = null;
  started = false;
  items = [];
  subscribers.clear();
}

// useInventory exposes the reactive item list to components via
// useSyncExternalStore. The export is a thin re-export of the store
// primitives so the hook file (or a component) can call it.
export const inventoryStore = { subscribe, getSnapshot };
