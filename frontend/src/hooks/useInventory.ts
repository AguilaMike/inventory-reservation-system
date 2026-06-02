// useInventory is the reactive replacement for the old useItems poll
// (T068, R-13). It subscribes the component to the WebSocket-driven
// inventoryStore via useSyncExternalStore, so the grid re-renders the
// instant an inventory.updated event arrives — no polling.
import { useSyncExternalStore } from 'react';

import type { Item } from '../api/items';
import { inventoryStore } from '../state/inventoryStore';

export function useInventory(): Item[] {
  return useSyncExternalStore(inventoryStore.subscribe, inventoryStore.getSnapshot) as Item[];
}
