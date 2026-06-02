// Vitest suite for the WebSocket client (T072, research.md R-12, SC-007).
// Covers the reconnect backoff schedule, the reconnect re-sync, and the
// client's event dispatch/parsing. A FakeSocket injected via socketFactory
// stands in for the browser WebSocket so connection lifecycle is driven
// deterministically; fake timers verify the backoff delays without waiting.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { WSClient, type WSEvent } from './client';

// FakeSocket implements just enough of the WebSocket surface the client
// uses. Tests drive it via emitOpen/emitMessage/emitClose.
class FakeSocket {
  static instances: FakeSocket[] = [];
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  closed = false;
  url: string;

  constructor(url: string) {
    this.url = url;
    FakeSocket.instances.push(this);
  }
  close() {
    this.closed = true;
    this.onclose?.();
  }
  emitOpen() {
    this.onopen?.();
  }
  emitMessage(data: unknown) {
    this.onmessage?.({ data });
  }
  emitClose() {
    this.onclose?.();
  }
}

const factory = (url: string) => new FakeSocket(url) as unknown as WebSocket;
const latest = () => FakeSocket.instances[FakeSocket.instances.length - 1];

beforeEach(() => {
  FakeSocket.instances = [];
});

describe('WSClient backoff schedule', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('reconnects on the 500/1000/2000/5000/10000ms schedule, capped at 10s', () => {
    // Deterministic delays: stub Math.random to 0.5 so jitter resolves to
    // exactly the base step (delay - spread + spread = delay).
    vi.spyOn(Math, 'random').mockReturnValue(0.5);

    const steps = [500, 1000, 2000, 5000, 10000];
    const client = new WSClient({
      url: 'ws://x/ws',
      backoffStepsMs: steps,
      socketFactory: factory,
    });
    client.connect();

    const expected = [500, 1000, 2000, 5000, 10000, 10000]; // 6th stays at cap
    for (let i = 0; i < expected.length; i++) {
      const before = FakeSocket.instances.length;
      // Drop the current socket -> schedules a reconnect at expected[i].
      latest().emitClose();
      // Not yet: one ms short of the delay must NOT have reconnected.
      vi.advanceTimersByTime(expected[i] - 1);
      expect(FakeSocket.instances.length).toBe(before);
      // Crossing the delay opens a new socket.
      vi.advanceTimersByTime(1);
      expect(FakeSocket.instances.length).toBe(before + 1);
    }
    client.close();
  });

  it('resets the backoff after a successful open', () => {
    vi.spyOn(Math, 'random').mockReturnValue(0.5);
    const steps = [500, 1000, 2000];
    const client = new WSClient({
      url: 'ws://x/ws',
      backoffStepsMs: steps,
      socketFactory: factory,
    });
    client.connect();

    latest().emitClose(); // schedule at 500
    vi.advanceTimersByTime(500);
    latest().emitOpen(); // healthy -> attempt resets
    const before = FakeSocket.instances.length;
    latest().emitClose(); // next reconnect should be 500 again, not 1000
    vi.advanceTimersByTime(499);
    expect(FakeSocket.instances.length).toBe(before);
    vi.advanceTimersByTime(1);
    expect(FakeSocket.instances.length).toBe(before + 1);
    client.close();
  });
});

describe('WSClient event dispatch', () => {
  it('dispatches each known event type to listeners', () => {
    const client = new WSClient({ url: 'ws://x/ws', socketFactory: factory });
    const received: WSEvent[] = [];
    client.on((e) => received.push(e));
    client.connect();
    latest().emitOpen();

    latest().emitMessage(JSON.stringify({ type: 'inventory.updated', ts: 't', data: { id: 'a' } }));
    latest().emitMessage(
      JSON.stringify({
        type: 'reservation.expired',
        ts: 't',
        data: { reservation_id: 'r', item_id: 'i' },
      }),
    );

    expect(received).toHaveLength(2);
    expect(received[0].type).toBe('inventory.updated');
    expect(received[1].type).toBe('reservation.expired');
    client.close();
  });

  it('ignores non-JSON frames and unknown event types', () => {
    const client = new WSClient({ url: 'ws://x/ws', socketFactory: factory });
    const received: WSEvent[] = [];
    client.on((e) => received.push(e));
    client.connect();
    latest().emitOpen();

    latest().emitMessage('not json');
    latest().emitMessage(JSON.stringify({ type: 'something.else', data: {} }));
    latest().emitMessage(42);

    expect(received).toHaveLength(0);
    client.close();
  });

  it('on() returns an unsubscribe that stops further delivery', () => {
    const client = new WSClient({ url: 'ws://x/ws', socketFactory: factory });
    const received: WSEvent[] = [];
    const off = client.on((e) => received.push(e));
    client.connect();
    latest().emitOpen();

    latest().emitMessage(JSON.stringify({ type: 'inventory.updated', ts: 't', data: { id: 'a' } }));
    off();
    latest().emitMessage(JSON.stringify({ type: 'inventory.updated', ts: 't', data: { id: 'b' } }));

    expect(received).toHaveLength(1);
    client.close();
  });

  it('fires onOpen on every (re)connection', () => {
    const client = new WSClient({ url: 'ws://x/ws', backoffStepsMs: [10], socketFactory: factory });
    let opens = 0;
    client.onOpen(() => opens++);
    client.connect();

    latest().emitOpen();
    expect(opens).toBe(1);
    // a drop + reconnect fires onOpen again
    vi.useFakeTimers();
    latest().emitClose();
    vi.advanceTimersByTime(10);
    vi.useRealTimers();
    latest().emitOpen();
    expect(opens).toBe(2);
    client.close();
  });
});
