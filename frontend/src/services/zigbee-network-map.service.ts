/*
 * Authenticated mesh-map transport (spec 137). GET reads the hub's in-memory state;
 * POST requests one fresh map from Zigbee2MQTT. Payloads are validated before
 * entering state and failures carry bounded user-facing messages.
 */
import { fetchWithAuth } from '@/contracts/api';
import { parseZigbeeNetworkMapState } from '@/contracts/zigbee-network-map';
import { errorCategory } from '@/services/error-category';
import type { ZigbeeNetworkMapState } from '@/types/zigbee-network-map';

/** Bounded failure carrying the hub's category (or a local transport category). */
export class ZigbeeNetworkMapError extends Error {
  constructor(
    public readonly category: string,
    message: string
  ) {
    super(message);
    this.name = 'ZigbeeNetworkMapError';
  }
}

const REFRESH_FAILURES: Readonly<Record<string, string>> = {
  request_in_progress: 'A network map request is already in progress. Wait for it to finish.',
  too_many_requests: 'Wait a few seconds before requesting another map.',
  mqtt_unavailable: 'The MQTT broker is not connected, so the map was not requested.',
  csrf_rejected: 'Reload the page from the configured NodeHerder address and try again.',
  service_unavailable: 'Network map requests are unavailable. Restart the hub or check Zigbee2MQTT.',
  invalid_request: 'The map request was not understood. Reload the page and try again.',
  unauthorized: 'Sign in again to request a network map.',
};

const STATE_FAILURES: Readonly<Record<string, string>> = {
  unauthorized: 'Sign in again to view the Zigbee network map.',
  service_unavailable: 'The Zigbee network map is unavailable on this hub.',
};

function isAbortError(error: unknown): boolean {
  return typeof error === 'object' && error !== null && 'name' in error && (error as { name?: unknown }).name === 'AbortError';
}

async function parseStateResponse(
  response: Response,
  failureMessages: Readonly<Record<string, string>>,
  fallback: string
): Promise<ZigbeeNetworkMapState> {
  if (response.status === 401) {
    throw new ZigbeeNetworkMapError('unauthorized', failureMessages.unauthorized ?? fallback);
  }
  if (!response.ok) {
    const category = (await errorCategory(response)) || `http_${response.status}`;
    throw new ZigbeeNetworkMapError(category, failureMessages[category] ?? fallback);
  }
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new ZigbeeNetworkMapError('invalid_response', 'The hub returned an unreadable network map state.');
  }
  const state = parseZigbeeNetworkMapState(payload);
  if (!state) throw new ZigbeeNetworkMapError('invalid_response', 'The hub returned an invalid network map state.');
  return state;
}

/** Stateless mesh-map API. Callers own cancellation; nothing enters browser storage. */
export const zigbeeNetworkMapApi = {
  /** Read the current in-memory map state without triggering radio work. */
  async read(signal?: AbortSignal): Promise<ZigbeeNetworkMapState> {
    let response: Response;
    try {
      response = await fetchWithAuth('zigbee/network-map', { method: 'GET', ...(signal ? { signal } : {}) });
    } catch (error) {
      if (isAbortError(error)) throw error;
      throw new ZigbeeNetworkMapError('offline', 'Could not reach the hub to load the network map. Check the connection and try again.');
    }
    return parseStateResponse(response, STATE_FAILURES, 'Could not load the Zigbee network map state. Try again.');
  },

  /** Request one fresh raw map from Zigbee2MQTT. */
  async refresh(signal?: AbortSignal): Promise<ZigbeeNetworkMapState> {
    let response: Response;
    try {
      response = await fetchWithAuth('zigbee/network-map/refresh', {
        method: 'POST',
        headers: { 'X-NodeHerder-Request': '1' },
        ...(signal ? { signal } : {}),
      });
    } catch (error) {
      if (isAbortError(error)) throw error;
      throw new ZigbeeNetworkMapError('offline', 'Could not reach the hub to request a map. Check the connection and try again.');
    }
    return parseStateResponse(response, REFRESH_FAILURES, 'Could not request a network map. Try again.');
  },
};
