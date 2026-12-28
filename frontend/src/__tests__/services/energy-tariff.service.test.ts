import { afterEach, describe, expect, jest, test } from '@jest/globals';
import { fetchWithAuth } from '@/contracts/api';
import { removeEnergyTariff, saveEnergyTariff } from '@/services/energy-tariff.service';

jest.mock('@/contracts/api', () => ({ fetchWithAuth: jest.fn() }));
const mockedFetch = fetchWithAuth as jest.MockedFunction<typeof fetchWithAuth>;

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

const tariff = {
  currency: 'GBP',
  unitRate: 0.3211,
  standingChargePerDay: 0.6159,
  source: { kind: 'manual' as const, label: 'Manual' },
};

afterEach(() => {
  jest.clearAllMocks();
});

describe('energy-tariff.service', () => {
  test('saves the tariff and returns the normalized hub projection', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: tariff }));
    await expect(saveEnergyTariff(tariff)).resolves.toEqual(tariff);
    expect(mockedFetch).toHaveBeenCalledWith('system/energy-tariff', {
      method: 'POST',
      body: JSON.stringify(tariff),
    });
  });

  test('rejects malformed save responses and maps bounded error categories', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ json: { ...tariff, currency: '12' } }));
    await expect(saveEnergyTariff(tariff)).rejects.toThrow('unexpected energy tariff');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 400, json: { error: 'invalid_energy_tariff' } }));
    await expect(saveEnergyTariff(tariff)).rejects.toThrow('Check the currency, rates and off-peak times');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 429, json: { error: 'too_many_requests' } }));
    await expect(saveEnergyTariff(tariff)).rejects.toThrow('Too many attempts');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 500, json: { error: 'energy_tariff_save_failed' } }));
    await expect(saveEnergyTariff(tariff)).rejects.toThrow('Previous settings remain active');
  });

  test('removes the tariff and reports transport or hub failures', async () => {
    mockedFetch.mockResolvedValue(fakeResponse({ status: 204 }));
    await expect(removeEnergyTariff()).resolves.toBeUndefined();
    expect(mockedFetch).toHaveBeenCalledWith('system/energy-tariff', { method: 'DELETE' });
    mockedFetch.mockRejectedValue(new Error('offline'));
    await expect(removeEnergyTariff()).rejects.toThrow('The hub could not be reached');
    mockedFetch.mockResolvedValue(fakeResponse({ ok: false, status: 503, json: { error: 'energy_tariff_unavailable' } }));
    await expect(removeEnergyTariff()).rejects.toThrow('temporarily unavailable');
  });
});
