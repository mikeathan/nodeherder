/**
 * Top-level WebSocket envelope fields shared with the backend (spec 076).
 *
 * Requests may carry `id`; the hub answers a correlated request with `replyTo` on the
 * requesting socket only. Both fields are optional, so a request without `id` keeps the
 * legacy broadcast behaviour.
 */
export type HubRequestEnvelope = {
  type: string;
  payload?: unknown;
  id?: string;
};

/** Reply envelope: `replyTo` echoes the request `id` on a correlated answer. */
export type HubReplyEnvelope = {
  type: string;
  payload?: unknown;
  replyTo?: string;
};

/** Matches the backend request-id bound; longer values are not echoed. */
export const MAX_CORRELATION_ID_LENGTH = 128;

/**
 * Validates an untrusted `replyTo` before it is used as a pending-request key.
 * Returns the id when it is a bounded printable string, otherwise `null` so the frame
 * is treated as uncorrelated.
 */
export function parseCorrelationId(value: unknown): string | null {
  if (typeof value !== 'string' || value.length === 0 || value.length > MAX_CORRELATION_ID_LENGTH) return null;
  // Control characters are never valid in a correlation token and would not round-trip
  // through the backend's own validation.
  return /[\u0000-\u001f\u007f]/.test(value) ? null : value;
}
