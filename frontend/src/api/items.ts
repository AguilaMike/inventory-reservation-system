// Typed client for GET /items (T048). The Item shape mirrors
// contracts/openapi.yaml #/components/schemas/Item exactly; field names are
// snake_case to match the wire format without a mapping layer.
import { API_BASE_URL, parseError } from './config';

export interface Item {
  id: string;
  name: string;
  total_stock: number;
  reserved_stock: number;
  available_stock: number;
  out_of_stock: boolean;
}

interface ListItemsResponse {
  items: Item[];
}

// fetchItems returns the inventory snapshot. The server computes
// available_stock / out_of_stock and lazy-expires stale reservations
// (FR-012), so the client renders the response verbatim. Pass an
// AbortSignal to cancel an in-flight request (e.g. on unmount or a
// WebSocket-reconnect refetch in US3).
export async function fetchItems(signal?: AbortSignal): Promise<Item[]> {
  const res = await fetch(`${API_BASE_URL}/items`, { signal });
  if (!res.ok) {
    throw await parseError(res);
  }
  const body: ListItemsResponse = await res.json();
  return body.items;
}
