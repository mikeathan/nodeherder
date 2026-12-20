import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { fetchWithAuth } from '@/contracts/api';
import { getAutomationSignals } from '@/services/automation-signals.service';
import { parseAutomationSignalCatalog } from '@/contracts/integration-signals';

jest.mock('@/contracts/api', () => ({ fetchWithAuth: jest.fn() }));

const mockedFetch = fetchWithAuth as jest.MockedFunction<typeof fetchWithAuth>;

function response(init: { ok?: boolean; status?: number; json?: unknown; throws?: boolean }): Response {
  return {
    ok: init.ok ?? true,
    status: init.status ?? 200,
    json: async () => {
      if (init.throws) throw new Error('not json');
      return init.json;
    },
  } as Response;
}

const valid = {
  instances: [
    {
      id: 'inst-air',
      name: 'Home air',
      provider_key: 'air_quality/open_meteo',
      capability: 'air_quality/v1',
      enabled: true,
      status: 'ready',
      freshness: 'fresh',
      updated_at: '2026-12-19T12:00:00Z',
      signals: [
        {
          id: 'category',
          label: 'Air quality category',
          kind: 'enum',
          options: [{ value: 'poor', label: 'Poor' }],
          available: true,
          value: { kind: 'enum', text: 'poor' },
        },
      ],
    },
  ],
};

afterEach(() => {
  jest.clearAllMocks();
});

describe('automation-signals.service', () => {
  test('reads the protected catalog through fetchWithAuth and validates it', async () => {
    mockedFetch.mockResolvedValue(response({ json: valid }));
    await expect(getAutomationSignals()).resolves.toEqual(parseAutomationSignalCatalog(valid));
    expect(mockedFetch).toHaveBeenCalledWith('automations/integration-signals', { method: 'GET', signal: undefined });
  });

  test('maps authentication and availability failures to bounded messages', async () => {
    mockedFetch.mockResolvedValue(response({ ok: false, status: 401 }));
    await expect(getAutomationSignals()).rejects.toThrow('Sign in again');
    mockedFetch.mockResolvedValue(response({ ok: false, status: 503 }));
    await expect(getAutomationSignals()).rejects.toThrow('unavailable');
    mockedFetch.mockRejectedValue(new Error('network down'));
    await expect(getAutomationSignals()).rejects.toThrow('could not be loaded');
  });

  test('rejects unreadable or malformed payloads and rethrows aborts', async () => {
    mockedFetch.mockResolvedValue(response({ throws: true }));
    await expect(getAutomationSignals()).rejects.toThrow('unexpected integration signal list');
    mockedFetch.mockResolvedValue(response({ json: { instances: [{ id: 'broken' }] } }));
    await expect(getAutomationSignals()).rejects.toThrow('unexpected integration signal list');
    const abort = new DOMException('aborted', 'AbortError');
    mockedFetch.mockRejectedValue(abort);
    await expect(getAutomationSignals()).rejects.toBe(abort);
  });
});
