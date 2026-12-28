import type { HistorySeries } from '@/domain/history/types';
import type { EnergyTariffType } from '@/types/settings.type';
import type { EnergySeriesInput } from '@/domain/power/overview';
import type { PowerSensor } from '@/domain/power/sensors';
import { buildUkPriceCapTariff } from '@/domain/power/uk-price-cap';
import {
  counterCost,
  energyTariffError,
  formatEnergyCost,
  formatRateInput,
  formatRatePerKwh,
  formatStandingCharge,
  parseEnergyTariff,
  parseRateInput,
  summarizeTariffCost,
  tariffDaysLabel,
  tariffRatesSummary,
} from '@/domain/power/tariff';

function tariff(overrides: Partial<EnergyTariffType> = {}): EnergyTariffType {
  return {
    currency: 'GBP',
    unitRate: 0.3,
    standingChargePerDay: 0.5,
    source: { kind: 'manual', label: 'Manual' },
    ...overrides,
  };
}

function sensor(id = 'meter'): PowerSensor {
  return {
    key: JSON.stringify([id, 'energy']),
    deviceId: id,
    deviceName: id,
    exposeName: 'energy',
    expose: { name: 'energy' } as never,
    label: 'Energy',
    quantity: 'energy',
    role: 'counter',
    originalUnit: 'kWh',
    factor: 1,
  };
}

function series(
  points: Array<{ timestamp: number; value: number | null }>,
  extra: Partial<HistorySeries> = {}
): HistorySeries {
  return {
    name: 'energy',
    type: 'numeric',
    unit: 'kWh',
    from: points[0]?.timestamp ?? 0,
    to: points[points.length - 1]?.timestamp ?? 0,
    partial: false,
    resolution: 'raw',
    data: points,
    ...extra,
  };
}

function input(deviceId: string, data: HistorySeries | null, extra: Partial<EnergySeriesInput> = {}): EnergySeriesInput {
  return { sensor: sensor(deviceId), series: data, ...extra };
}

const HOUR = 3_600_000;

describe('energy tariff validation and parsing', () => {
  test('accepts flat, time-of-use and bundled UK price-cap tariffs', () => {
    expect(energyTariffError(tariff())).toBeNull();
    expect(
      energyTariffError(
        tariff({
          bands: [{ days: [1, 2, 3, 4, 5], start: '00:30', end: '04:30', rate: 0.075 }],
        })
      )
    ).toBeNull();
    const preset = buildUkPriceCapTariff('2027-01-01', 'yorkshire', 'direct_debit')!;
    expect(energyTariffError(preset)).toBeNull();
  });

  test('rejects invalid currency, rates, times, overlap and source provenance', () => {
    const invalid = [
      { ...tariff(), currency: 'GB' },
      { ...tariff(), currency: 'GB1' },
      { ...tariff(), unitRate: -0.1 },
      { ...tariff(), standingChargePerDay: Number.NaN },
      { ...tariff(), bands: 'no' },
      { ...tariff(), bands: [{ days: [], start: '00:00', end: '01:00', rate: 0.1 }] },
      { ...tariff(), bands: [{ days: [0], start: '00:00', end: '01:00', rate: 0.1 }] },
      { ...tariff(), bands: [{ days: [1, 1], start: '00:00', end: '01:00', rate: 0.1 }] },
      { ...tariff(), bands: [{ days: [1], start: '0:00', end: '01:00', rate: 0.1 }] },
      { ...tariff(), bands: [{ days: [1], start: '01:00', end: '01:00', rate: 0.1 }] },
      { ...tariff(), bands: [{ days: [1], start: '00:00', end: '01:00', rate: -1 }] },
      {
        ...tariff(),
        bands: [
          { days: [1], start: '00:00', end: '02:00', rate: 0.1 },
          { days: [1], start: '01:00', end: '03:00', rate: 0.2 },
        ],
      },
      {
        ...tariff(),
        bands: [
          { days: [1], start: '23:00', end: '02:00', rate: 0.1 },
          { days: [2], start: '01:00', end: '03:00', rate: 0.2 },
        ],
      },
      { ...tariff(), source: { kind: 'manual', label: '' } },
      { ...tariff(), source: { kind: 'other' as never, label: 'Bad' } },
      {
        ...tariff(),
        source: { kind: 'uk-price-cap', label: 'Cap', region: 'london', paymentMethod: 'direct_debit' },
      },
      {
        ...tariff(),
        source: {
          kind: 'uk-price-cap',
          label: 'Cap',
          region: 'london',
          paymentMethod: 'direct_debit',
          effectiveFrom: '2027-02-30',
          effectiveTo: '2027-03-31',
        },
      },
      {
        ...tariff(),
        source: {
          kind: 'uk-price-cap',
          label: 'Cap',
          region: 'london',
          paymentMethod: 'direct_debit',
          effectiveFrom: '2027-03-31',
          effectiveTo: '2027-01-01',
        },
      },
    ];
    for (const candidate of invalid) {
      expect(energyTariffError(candidate)).not.toBeNull();
      expect(parseEnergyTariff(candidate)).toBeNull();
    }
  });

  test('parses and normalizes an owned tariff copy', () => {
    const parsed = parseEnergyTariff({
      currency: ' gbp ',
      unitRate: 0.3,
      standingChargePerDay: 0.5,
      bands: [{ days: [7, 1], start: ' 00:30 ', end: ' 04:30 ', rate: 0.1 }],
      source: { kind: 'manual', label: '  Manual  ' },
    });
    expect(parsed).toEqual({
      currency: 'GBP',
      unitRate: 0.3,
      standingChargePerDay: 0.5,
      bands: [{ days: [1, 7], start: '00:30', end: '04:30', rate: 0.1 }],
      source: { kind: 'manual', label: 'Manual' },
    });
  });
});

describe('tariff cost calculation', () => {
  const base = Date.UTC(2027, 0, 1, 0, 0, 0);
  const zone = 'Europe/London';

  test('flat tariff prices deltas and standing charge without inventing missing data', () => {
    const flat = tariff({ unitRate: 0.3, standingChargePerDay: 0.5 });
    const complete = series([
      { timestamp: base, value: 10 },
      { timestamp: base + 24 * HOUR, value: 20 },
    ]);
    const result = summarizeTariffCost([input('a', complete)], flat, { from: base, to: base + 24 * HOUR }, zone);
    expect(result.energyCost).toBeCloseTo(3);
    expect(result.standingCharge).toBeCloseTo(0.5);
    expect(result.totalCost).toBeCloseTo(3.5);
    expect(result.partial).toBe(false);
    expect(result.mixed).toBe(false);
    expect(result.results.get(sensor('a').key)).toEqual({ cost: 3, partial: false, mixed: false });

    const missingBoundary = series(
      [
        { timestamp: base + HOUR, value: 10 },
        { timestamp: base + 24 * HOUR, value: 20 },
      ],
      { from: base, to: base + 24 * HOUR }
    );
    const partial = summarizeTariffCost([input('a', missingBoundary)], flat, { from: base, to: base + 24 * HOUR }, zone);
    expect(partial.energyCost).toBeCloseTo(3);
    expect(partial.partial).toBe(true);

    const reset = series([
      { timestamp: base, value: 10 },
      { timestamp: base + HOUR, value: 2 },
      { timestamp: base + 2 * HOUR, value: 5 },
    ]);
    const resetCost = counterCost(reset, flat, zone);
    expect(resetCost.cost).toBeCloseTo(0.9);
    expect(resetCost.partial).toBe(true);
    expect(resetCost.mixed).toBe(false);

    const failed = summarizeTariffCost(
      [input('a', null, { failed: true }), input('b', null, { loading: true })],
      flat,
      { from: base, to: base + 24 * HOUR },
      zone
    );
    expect(failed.energyCost).toBeNull();
    expect(failed.totalCost).toBeNull();
    expect(failed.standingCharge).toBeCloseTo(0.5);
    expect(failed.partial).toBe(true);
  });

  test('time-of-use tariff prices matched deltas and splits crossing intervals by duration', () => {
    const tou = tariff({
      unitRate: 0.3,
      standingChargePerDay: 0.5,
      bands: [{ days: [1, 2, 3, 4, 5, 6, 7], start: '00:30', end: '04:30', rate: 0.1 }],
    });
    const matched = series([
      { timestamp: base, value: 0 },
      { timestamp: base + 0.5 * HOUR, value: 0.5 },
      { timestamp: base + 4.5 * HOUR, value: 4.5 },
      { timestamp: base + 5 * HOUR, value: 5 },
    ]);
    const matchedCost = counterCost(matched, tou, zone);
    expect(matchedCost.cost).toBeCloseTo(0.7);
    expect(matchedCost.partial).toBe(false);
    expect(matchedCost.mixed).toBe(false);

    // One delta spanning 30 minutes at 30p and 4 hours at 10p: duration-weighted average.
    const spanning = series([
      { timestamp: base, value: 0 },
      { timestamp: base + 4.5 * HOUR, value: 4.5 },
    ]);
    const mixed = counterCost(spanning, tou, zone);
    expect(mixed.cost).toBeCloseTo(0.55);
    expect(mixed.mixed).toBe(true);

    // Wrapping band stays in effect past midnight into the next local day.
    const wrap = tariff({
      unitRate: 0.4,
      standingChargePerDay: 0,
      bands: [{ days: [1], start: '23:00', end: '02:00', rate: 0.1 }],
    });
    const monday = Date.UTC(2027, 0, 4, 22, 0, 0); // Monday 22:00 London
    const wrapSeries = series([
      { timestamp: monday, value: 0 },
      { timestamp: monday + HOUR, value: 1 }, // 22-23 at 40p
      { timestamp: monday + 4 * HOUR, value: 4 }, // 23-02 at 10p (wraps to Tuesday)
      { timestamp: monday + 5 * HOUR, value: 5 }, // 02-03 at 40p
    ]);
    const wrapCost = counterCost(wrapSeries, wrap, zone);
    expect(wrapCost.cost).toBeCloseTo(1.1);
    expect(wrapCost.partial).toBe(false);
    expect(wrapCost.mixed).toBe(false);
  });

  test('time-of-use days restrict the off-peak window', () => {
    const weekdayOnly = tariff({
      unitRate: 0.4,
      standingChargePerDay: 0,
      bands: [{ days: [1, 2, 3, 4, 5], start: '00:30', end: '04:30', rate: 0.1 }],
    });
    const saturday = Date.UTC(2027, 0, 2, 0, 0, 0); // Saturday 00:00 London
    const data = series([
      { timestamp: saturday, value: 0 },
      { timestamp: saturday + 4 * HOUR, value: 4 },
    ]);
    expect(counterCost(data, weekdayOnly, zone)).toEqual({ cost: 1.6, partial: false, mixed: false });
  });

  test('periodic and failed counters stay excluded from cost summary results', () => {
    const flat = tariff();
    const summary = summarizeTariffCost([], flat, { from: 0, to: 24 * HOUR }, zone);
    expect(summary.energyCost).toBeNull();
    expect(summary.totalCost).toBeNull();
    expect(summary.partial).toBe(true);
    expect(summary.results.size).toBe(0);
  });
});

describe('tariff formatting and rate input conversion', () => {
  test('formats GBP in pence and other currencies with a safe currency formatter', () => {
    expect(formatRatePerKwh(0.3269, 'GBP')).toBe('32.69p/kWh');
    expect(formatStandingCharge(0.5477, 'GBP')).toBe('54.77p/day');
    expect(formatEnergyCost(12.345, 'GBP')).toContain('12.35');
    expect(formatEnergyCost(null, 'GBP')).toBe('—');
    expect(formatRatePerKwh(0.3, 'USD')).toMatch(/0\.3000.*\/kWh/);
  });

  test('converts GBP input pence to stored major units and rejects invalid text', () => {
    expect(parseRateInput('32.11', 'GBP')).toBeCloseTo(0.3211);
    expect(parseRateInput('0.32', 'USD')).toBeCloseTo(0.32);
    expect(formatRateInput(0.3211, 'GBP')).toBe('32.11');
    expect(formatRateInput(0.32, 'USD')).toBe('0.32');
    expect(parseRateInput('', 'GBP')).toBeNull();
    expect(parseRateInput('-1', 'GBP')).toBeNull();
    expect(parseRateInput('abc', 'GBP')).toBeNull();
  });

  test('summarizes rate structure and weekdays', () => {
    expect(tariffDaysLabel([1, 2, 3, 4, 5, 6, 7])).toBe('Every day');
    expect(tariffDaysLabel([1, 2, 3, 4, 5])).toBe('Mon–Fri');
    expect(tariffDaysLabel([6, 7])).toBe('Weekend');
    expect(tariffDaysLabel([1, 3])).toBe('Mon, Wed');
    expect(tariffRatesSummary(tariff())).toBe('30.00p/kWh · standing charge 50.00p/day');
    expect(
      tariffRatesSummary(
        tariff({ bands: [{ days: [1, 7], start: '00:30', end: '04:30', rate: 0.1 }] })
      )
    ).toContain('Off-peak 10.00p/kWh Mon, Sun 00:30–04:30');
  });
});
