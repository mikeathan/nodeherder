/*
 * Hub place search (spec 104). The picker sends a town or UK postcode to the
 * hub, which resolves it server-side; the browser only ever receives labelled
 * places with coordinates to store back on save — users never type numbers.
 * Payloads are validated at this boundary before they reach the draft state.
 */
import { fetchWithAuth } from '@/contracts/api';
import { errorCategory } from '@/services/error-category';
import type { HubLocationType } from '@/types/settings.type';

/** One pickable place from a search: display label plus resolved coordinates. */
export type PlaceOption = HubLocationType;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function isPlace(value: unknown): value is PlaceOption {
  return (
    isRecord(value) &&
    typeof value.label === 'string' &&
    value.label.trim() !== '' &&
    typeof value.latitude === 'number' &&
    Number.isFinite(value.latitude) &&
    value.latitude >= -90 &&
    value.latitude <= 90 &&
    typeof value.longitude === 'number' &&
    Number.isFinite(value.longitude) &&
    value.longitude >= -180 &&
    value.longitude <= 180
  );
}

/**
 * Searches places for the hub-location picker via the hub endpoint.
 * `signal` cancels an in-flight request when the picker unmounts or a new
 * search supersedes it. Resolves with validated places (possibly empty);
 * rejects with a user-facing message for invalid queries, rate limits,
 * hub-unreachable and malformed responses.
 */
export async function searchPlaces(query: string, signal?: AbortSignal): Promise<PlaceOption[]> {
  let response: Response;
  try {
    response = await fetchWithAuth('system/hub/location/search', {
      method: 'POST',
      body: JSON.stringify({ query }),
      ...(signal ? { signal } : {}),
    });
  } catch {
    throw new Error('Location search could not reach the hub. Check the connection and try again.');
  }
  if (!response.ok) {
    const category = await errorCategory(response);
    if (category === 'invalid_query') throw new Error('Enter a town or postcode of at least 2 characters.');
    if (category === 'too_many_requests') throw new Error('Too many searches. Wait a moment and try again.');
    throw new Error('Location search is unavailable right now. Try again in a moment.');
  }
  const payload: unknown = await response.json();
  if (!isRecord(payload) || !Array.isArray(payload.places) || !payload.places.every(isPlace)) {
    throw new Error('The hub returned an unexpected location result.');
  }
  return payload.places.map((place) => ({
    label: place.label,
    latitude: place.latitude,
    longitude: place.longitude,
  }));
}
