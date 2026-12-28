import type { EnergyTariffType } from '@/types/settings.type';
import { energyTariffError } from '@/domain/power/tariff';
import {
  UK_PRICE_CAP_PAYMENT_METHODS,
  UK_PRICE_CAP_PERIODS,
  UK_PRICE_CAP_REGIONS,
  buildUkPriceCapTariff,
  defaultUkPriceCapPeriod,
  ukPriceCapPeriod,
} from '@/domain/power/uk-price-cap';

describe('UK price-cap presets', () => {
  test('bundle dated single-rate estimates for every region and payment method', () => {
    expect(UK_PRICE_CAP_PERIODS.map((period) => period.id)).toEqual(['2026-10-01', '2027-01-01']);
    expect(UK_PRICE_CAP_REGIONS).toHaveLength(15);
    expect(UK_PRICE_CAP_PAYMENT_METHODS).toHaveLength(3);
    for (const period of UK_PRICE_CAP_PERIODS) {
      for (const region of UK_PRICE_CAP_REGIONS) {
        for (const method of UK_PRICE_CAP_PAYMENT_METHODS) {
          const built = buildUkPriceCapTariff(period.id, region.id, method.id);
          expect(built).not.toBeNull();
          expect(built?.currency).toBe('GBP');
          expect(built?.unitRate).toBeGreaterThan(0);
          expect(built?.standingChargePerDay).toBeGreaterThan(0);
          expect(built?.source.effectiveFrom).toBe(period.effectiveFrom);
          expect(energyTariffError(built)).toBeNull();
        }
      }
    }
    expect(buildUkPriceCapTariff('2027-01-01', 'great_britain', 'direct_debit')).toMatchObject({
      unitRate: 0.3269,
      standingChargePerDay: 0.5477,
      source: {
        kind: 'uk-price-cap',
        region: 'great_britain',
        paymentMethod: 'direct_debit',
        effectiveFrom: '2027-01-01',
        effectiveTo: '2027-03-31',
        label: 'UK price cap estimate · Great Britain average, Direct Debit · 1 Jan – 31 Mar 2027',
      },
    });
    expect(buildUkPriceCapTariff('2026-10-01', 'london', 'prepayment')).toMatchObject({
      unitRate: 0.2578,
      standingChargePerDay: 0.4292,
    });
    expect(buildUkPriceCapTariff('2027-01-01', 'unknown', 'direct_debit')).toBeNull();
  });

  test('chooses the active period for the date, falls back safely and resolves period ids', () => {
    expect(defaultUkPriceCapPeriod(Date.parse('2026-12-28T12:00:00Z'))).toBe('2026-10-01');
    expect(defaultUkPriceCapPeriod(Date.parse('2027-01-01T00:00:00Z'))).toBe('2027-01-01');
    expect(defaultUkPriceCapPeriod(Date.parse('2027-05-01T00:00:00Z'))).toBe('2027-01-01');
    expect(defaultUkPriceCapPeriod(Date.parse('2025-01-01T00:00:00Z'))).toBe('2026-10-01');
    expect(ukPriceCapPeriod('2027-01-01').effectiveTo).toBe('2027-03-31');
    expect(ukPriceCapPeriod('unknown').id).toBe('2026-10-01');
  });

  test('built preset satisfies the shared tariff contract', () => {
    const preset = buildUkPriceCapTariff('2027-01-01', 'yorkshire', 'standard_credit') as EnergyTariffType;
    expect(preset.source.kind).toBe('uk-price-cap');
    expect(energyTariffError(preset)).toBeNull();
  });
});
