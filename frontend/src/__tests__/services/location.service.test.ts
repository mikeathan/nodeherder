import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { fetchWithAuth } from '@/contracts/api';
import { searchPlaces } from '@/services/location.service';

jest.mock('@/contracts/api', () => ({ fetchWithAuth: jest.fn() }));

const mockedFetch = fetchWithAuth as jest.MockedFunction<typeof fetchWithAuth>;

/** Minimal Response double covering the surface the service uses. */
function fakeResponse(init: { ok?: boolean; status?: number; json?: unknown }): Response {
  const body = {
    ok: init.ok ?? true,
    status: init.status ?? 200,
    headers: new Headers(),
    json: async () => {
      if (init.json === undefined) throw new Error('no json body');
      return init.json;
    },
    clone: () => body,
  };
  return body as unknown as Response;
}

afterEach(() => {
  jest.clearAllMocks();
});

describe('searchPlaces', () => {
  test('returns validated places from the hub endpoint', async () => {
    mockedFetch.mockResolvedValue(
      fakeResponse({ json: { places: [{ label: 'Sheffield, England', latitude: 53.3811, longitude: -1.4701 }] } })
    );
    await expect(searchPlaces('Sheffield')).resolves.toEqual([
      { label: 'Sheffield, England', latitude: 53.3811, longitude: -1.4701 },
    ]);
    expect(mockedFetch).toHaveBeenCalledWith('system/hub/location/search', {
      method: 'POST',
      body: JSON.stringify({ query: 'Sheffield' }),
    });
  });

  test('rejects malformed places instead of handing them to the draft', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { places: [{ label: 'X', latitude: '53', longitude: 0 }] } }));
    await expect(searchPlaces('Sheffield')).rejects.toThrow('unexpected location result');
    mockedFetch.mockResolvedValue(fakeResponse({ json: { places: 'nope' } }));
    await expect(searchPlaces('Sheffield')).rejects.toThrow('unexpected location result');
  });

  test('maps bounded hub error categories to guidance', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 400, json: { error: 'invalid_query' } }));
    await expect(searchPlaces('a')).rejects.toThrow('at least 2 characters');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 429, json: { error: 'too_many_requests' } }));
    await expect(searchPlaces('Sheffield')).rejects.toThrow('Too many searches');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 502, json: { error: 'location_search_unavailable' } }));
    await expect(searchPlaces('Sheffield')).rejects.toThrow('unavailable right now');
  });

  test('maps transport failures to a connection message', async () => {
    mockedFetch.mockRejectedValue(new Error('network down'));
    await expect(searchPlaces('Sheffield')).rejects.toThrow('could not reach the hub');
  });
});
