// WebSocket client for real-time dashboard updates (T066, research.md
// R-12). It owns a single connection to /ws, auto-reconnects with
// exponential backoff + jitter, and dispatches the three server event
// types to typed listeners. The client is a passive subscriber — it never
// sends application messages (R-12).
import { API_BASE_URL } from '../api/config';
import type { Item } from '../api/items';

// Event types and their data payloads, mirroring research.md R-12.
export interface InventoryUpdatedEvent {
  type: 'inventory.updated';
  data: Item;
}
export interface ReservationEvent {
  type: 'reservation.expired' | 'reservation.released';
  data: { reservation_id: string; item_id: string };
}
export type WSEvent = InventoryUpdatedEvent | ReservationEvent;

type Listener = (event: WSEvent) => void;
type OpenListener = () => void;

// Backoff schedule (R-12): 500 ms, 1 s, 2 s, 5 s, capped at 10 s. Each
// reconnect attempt advances through the steps and stays at the cap.
const BACKOFF_STEPS_MS = [500, 1000, 2000, 5000, 10000];

// wsURL derives the ws:// (or wss://) endpoint from the REST base URL, so
// a single VITE_API_BASE_URL drives both transports.
function wsURL(): string {
  const base = API_BASE_URL.replace(/^http/, 'ws');
  return `${base}/ws`;
}

// jittered returns delay ± up to 30% so reconnecting clients don't
// thunder-herd the server after a shared outage.
function jittered(delayMs: number): number {
  const spread = delayMs * 0.3;
  return delayMs - spread + Math.random() * spread * 2;
}

export interface WSClientOptions {
  // url override (tests inject a mock server URL); defaults to wsURL().
  url?: string;
  // backoff override for deterministic tests; defaults to BACKOFF_STEPS_MS.
  backoffStepsMs?: number[];
  // WebSocket implementation override for tests; defaults to global.
  socketFactory?: (url: string) => WebSocket;
}

// WSClient manages one resilient connection. connect() opens it and keeps
// it open across drops; close() stops reconnecting and tears it down.
// Subscribe with on()/onOpen() before connect() to avoid missing events.
export class WSClient {
  private readonly url: string;
  private readonly backoffSteps: number[];
  private readonly makeSocket: (url: string) => WebSocket;

  private socket: WebSocket | null = null;
  private attempt = 0;
  private closedByUser = false;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;

  private readonly listeners = new Set<Listener>();
  private readonly openListeners = new Set<OpenListener>();

  constructor(opts: WSClientOptions = {}) {
    this.url = opts.url ?? wsURL();
    this.backoffSteps = opts.backoffStepsMs ?? BACKOFF_STEPS_MS;
    this.makeSocket = opts.socketFactory ?? ((u) => new WebSocket(u));
  }

  // on registers an event listener; returns an unsubscribe function.
  on(listener: Listener): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  // onOpen fires on every successful (re)connection — the hook the
  // reconnect re-sync (T067) uses to refetch GET /items.
  onOpen(listener: OpenListener): () => void {
    this.openListeners.add(listener);
    return () => this.openListeners.delete(listener);
  }

  connect(): void {
    this.closedByUser = false;
    this.open();
  }

  // close stops reconnection and closes the socket. Idempotent.
  close(): void {
    this.closedByUser = true;
    if (this.reconnectTimer !== null) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    this.socket?.close();
    this.socket = null;
  }

  private open(): void {
    const socket = this.makeSocket(this.url);
    this.socket = socket;

    socket.onopen = () => {
      this.attempt = 0; // reset backoff on a healthy connection
      this.openListeners.forEach((l) => l());
    };

    socket.onmessage = (ev: MessageEvent) => {
      this.dispatch(ev.data);
    };

    socket.onclose = () => {
      this.socket = null;
      if (!this.closedByUser) {
        this.scheduleReconnect();
      }
    };

    // onerror precedes onclose for most failures; let onclose drive the
    // reconnect so the schedule isn't advanced twice.
    socket.onerror = () => {
      socket.close();
    };
  }

  private scheduleReconnect(): void {
    const step = this.backoffSteps[Math.min(this.attempt, this.backoffSteps.length - 1)];
    this.attempt += 1;
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null;
      if (!this.closedByUser) {
        this.open();
      }
    }, jittered(step));
  }

  private dispatch(raw: unknown): void {
    if (typeof raw !== 'string') {
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(raw);
    } catch {
      return; // ignore non-JSON frames
    }
    if (!isWSEvent(parsed)) {
      return; // ignore envelopes we don't recognize
    }
    this.listeners.forEach((l) => l(parsed));
  }
}

// isWSEvent narrows an unknown parsed envelope to a known WSEvent by its
// type discriminator.
function isWSEvent(v: unknown): v is WSEvent {
  if (typeof v !== 'object' || v === null) {
    return false;
  }
  const t = (v as { type?: unknown }).type;
  return t === 'inventory.updated' || t === 'reservation.expired' || t === 'reservation.released';
}
