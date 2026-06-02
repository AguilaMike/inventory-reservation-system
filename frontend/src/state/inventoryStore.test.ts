// Vitest suite for the reconnect re-sync path (T072, SC-007 / Edge Case
// 10). It uses MSW to mock GET /items and a fake WebSocket (injected into
// the store's WSClient is not possible directly, so this exercises the
// onReconnectResync wiring against the real fetch through MSW): a reconnect
// must refetch the inventory and the store must reflect the changed stock
// within one (simulated) tick.
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { setupServer } from 'msw/node';
import { http, HttpResponse } from 'msw';

import { fetchItems, type Item } from '../api/items';
import { onReconnectResync } from '../ws/reconnect';
import type { WSClient } from '../ws/client';

// A minimal WSClient stand-in exposing just onOpen, so we can fire a
// "reconnect" on demand and assert the resync refetches.
class FakeClient {
  private openListeners = new Set<() => void>();
  onOpen(l: () => void) {
    this.openListeners.add(l);
    return () => this.openListeners.delete(l);
  }
  fireOpen() {
    this.openListeners.forEach((l) => l());
  }
}

const initialItems: Item[] = [
  {
    id: 'i1',
    name: 'Widget',
    total_stock: 5,
    reserved_stock: 0,
    available_stock: 5,
    out_of_stock: false,
  },
];
const afterReserveItems: Item[] = [
  {
    id: 'i1',
    name: 'Widget',
    total_stock: 5,
    reserved_stock: 5,
    available_stock: 0,
    out_of_stock: true,
  },
];

let itemsResponse: Item[] = initialItems;

const server = setupServer(http.get('*/items', () => HttpResponse.json({ items: itemsResponse })));

beforeAll(() => server.listen());
afterEach(() => {
  server.resetHandlers();
  itemsResponse = initialItems;
});
afterAll(() => server.close());

describe('reconnect re-sync (T067/T072)', () => {
  it('refetches GET /items on every WS open and hydrates the new state', async () => {
    const client = new FakeClient() as unknown as WSClient;
    const hydrated: Item[][] = [];
    const detach = onReconnectResync(client, (items) => hydrated.push(items));

    // First connect: hydrates with the initial inventory.
    (client as unknown as FakeClient).fireOpen();
    await vi.waitFor(() => expect(hydrated).toHaveLength(1));
    expect(hydrated[0][0].available_stock).toBe(5);

    // Simulate a 10s disconnect during which another shopper took the last
    // unit: the mocked inventory now reports the item sold out.
    itemsResponse = afterReserveItems;

    // Reconnect: the resync must pull the changed state.
    (client as unknown as FakeClient).fireOpen();
    await vi.waitFor(() => expect(hydrated).toHaveLength(2));
    expect(hydrated[1][0].available_stock).toBe(0);
    expect(hydrated[1][0].out_of_stock).toBe(true);

    detach();
  });

  it('fetchItems surfaces server errors as ApiError', async () => {
    server.use(
      http.get('*/items', () =>
        HttpResponse.json({ code: 'internal_error', message: 'boom' }, { status: 500 }),
      ),
    );
    await expect(fetchItems()).rejects.toMatchObject({ status: 500, code: 'internal_error' });
  });
});
