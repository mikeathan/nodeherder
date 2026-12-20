import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { fetchWithAuth } from '@/contracts/api';
import { getNotifyStatus, saveNotifyConfig, sendNotifyTest } from '@/services/notify.service';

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

const config = {
  enabled: true,
  serverUrl: 'https://ntfy.example.com',
  topic: 'home-alerts',
  healthAlerts: true,
  deviceOfflineAlerts: true,
  deviceBatteryAlerts: false,
};

afterEach(() => {
  jest.clearAllMocks();
});

describe('notify.service', () => {
  test('reads and validates delivery status', async () => {
    mockedFetch.mockResolvedValue(
      fakeResponse({ json: { configured: true, lastSentAt: '2026-12-09T12:00:00Z', lastError: '', sentCount: 3, suppressedCount: 1 } })
    );
    await expect(getNotifyStatus()).resolves.toEqual({
      configured: true,
      lastSentAt: '2026-12-09T12:00:00Z',
      lastError: '',
      sentCount: 3,
      suppressedCount: 1,
    });
  });

  test('rejects malformed status payloads', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { configured: 'yes' } }));
    await expect(getNotifyStatus()).rejects.toThrow('unexpected notification status');
  });

  test('saves config and returns the hub projection including device alerts', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: config }));
    await expect(saveNotifyConfig(config)).resolves.toEqual(config);
    expect(mockedFetch).toHaveBeenCalledWith('system/notify/config', {
      method: 'POST',
      body: JSON.stringify(config),
    });
  });

  test('normalizes legacy projections missing device alert fields to off', async () => {
    const legacy = { enabled: true, serverUrl: 'https://ntfy.example.com', topic: 'home-alerts', healthAlerts: true };
    mockedFetch.mockResolvedValue(fakeResponse({ json: legacy }));
    await expect(saveNotifyConfig({ ...config, deviceOfflineAlerts: false, deviceBatteryAlerts: false })).resolves.toEqual({
      ...legacy,
      deviceOfflineAlerts: false,
      deviceBatteryAlerts: false,
    });
  });

  test('rejects malformed device alert fields', async () => {
    for (const field of ['deviceOfflineAlerts', 'deviceBatteryAlerts']) {
      mockedFetch.mockResolvedValue(fakeResponse({ json: { ...config, [field]: 'yes' } }));
      await expect(saveNotifyConfig(config)).rejects.toThrow('unexpected notification configuration');
    }
  });

  test('maps save failures from bounded categories', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 400, json: { error: 'invalid_notify_config' } }));
    await expect(saveNotifyConfig(config)).rejects.toThrow('Check the server URL and topic');
  });

  test('status tolerates omitted optional timestamps (fresh hub)', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { configured: false, sentCount: 0, suppressedCount: 0 } }));
    await expect(getNotifyStatus()).resolves.toEqual({
      configured: false,
      lastSentAt: null,
      lastError: '',
      sentCount: 0,
      suppressedCount: 0,
    });
  });

  test('test send resolves only on hub success and maps the failure categories', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { sent: true } }));
    await expect(sendNotifyTest()).resolves.toEqual({ sent: true, suppressed: false });
    mockedFetch.mockResolvedValue(fakeResponse({ json: { sent: false, suppressed: true } }));
    await expect(sendNotifyTest()).resolves.toEqual({ sent: false, suppressed: true });

    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 409, json: { error: 'disabled' } }));
    await expect(sendNotifyTest()).rejects.toThrow('turned off');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 409, json: { error: 'not_configured' } }));
    await expect(sendNotifyTest()).rejects.toThrow('Add a topic first');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 502, json: { error: 'send_failed' } }));
    await expect(sendNotifyTest()).rejects.toThrow('could not be delivered');
  });
});
