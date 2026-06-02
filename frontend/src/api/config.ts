// Shared HTTP client configuration for the typed API clients
// (items.ts T048, reservations.ts T049). The base URL points at the Go
// backend; in development the Vite dev server runs on a different origin,
// which the backend's CORS middleware (T018) allows. Override via the
// VITE_API_BASE_URL env var for non-default deployments.
export const API_BASE_URL = import.meta.env.VITE_API_BASE_URL ?? 'http://localhost:8080';

// ApiError carries the backend's error envelope (contracts/openapi.yaml
// #/components/schemas/Error) so callers can branch on the stable `code`
// rather than parsing the human message. The extra fields are present only
// on specific errors: availableStock on insufficient_stock (FR-007),
// field on invalid_quantity / invalid_payload (FR-006).
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly availableStock?: number;
  readonly field?: string;

  constructor(
    status: number,
    body: { code?: string; message?: string; available_stock?: number; field?: string },
  ) {
    super(body.message ?? `request failed with status ${status}`);
    this.name = 'ApiError';
    this.status = status;
    this.code = body.code ?? 'unknown';
    this.availableStock = body.available_stock;
    this.field = body.field;
  }
}

// parseError reads a non-OK response into an ApiError. A body that is not
// the expected JSON envelope still yields a usable ApiError keyed off the
// HTTP status.
export async function parseError(res: Response): Promise<ApiError> {
  try {
    const body = await res.json();
    return new ApiError(res.status, body);
  } catch {
    return new ApiError(res.status, {});
  }
}
