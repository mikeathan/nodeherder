import { parseEnergyTariff, validOptionalEnergyTariff } from '@/contracts/energy-tariff';

const valid = {
  currency: 'GBP',
  unitRate: 0.3211,
  standingChargePerDay: 0.6159,
  source: { kind: 'manual', label: 'Manual' },
};

test('energy tariff contract accepts absent and valid values and rejects malformed payloads', () => {
  expect(validOptionalEnergyTariff(undefined)).toBe(true);
  expect(validOptionalEnergyTariff(null)).toBe(true);
  expect(validOptionalEnergyTariff(valid)).toBe(true);
  expect(parseEnergyTariff(valid)).toEqual(valid);
  expect(validOptionalEnergyTariff({ ...valid, currency: 'GBP1' })).toBe(false);
  expect(validOptionalEnergyTariff({ ...valid, unitRate: '0.3' })).toBe(false);
  expect(parseEnergyTariff({ ...valid, source: { kind: 'manual', label: '' } })).toBeNull();
});
