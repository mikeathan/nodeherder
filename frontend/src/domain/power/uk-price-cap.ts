/*
 * Bundled Ofgem default-tariff price-cap estimates for single-rate electricity in Great
 * Britain (spec 153). These are editable starting values, not supplier quotes or live
 * feeds. Values are in pence per kWh and pence per day as published, rounded to two
 * decimals; electricity had a temporary 0% VAT rate from 1 Oct 2026 to 30 Jun 2027.
 *
 * Sources (retrieved 2026-12-28):
 * - 1 Jan – 31 Mar 2027: Ofgem default-tariff cap levels for single-rate electricity by
 *   region and payment method, published 25 Nov 2026 (GB average plus 14 regions).
 * - 1 Oct – 31 Dec 2026: Ofgem default-tariff cap levels for single-rate electricity by
 *   region and payment method, published 26 Aug 2026 (GB average plus 14 regions).
 * The table is static so the hub makes no external requests; refresh it with a future
 * release when Ofgem publishes the next cap period.
 */
import type { EnergyTariffType } from '@/types/settings.type';

/** One bundled UK price-cap period; dates are inclusive ISO calendar dates. */
export type UkPriceCapPeriod = {
  id: string;
  label: string;
  effectiveFrom: string;
  effectiveTo: string;
};

/** Payment method identifiers used by the bundled Ofgem tables. */
export type UkPriceCapPaymentMethodId = 'direct_debit' | 'standard_credit' | 'prepayment';

/** One region row in a bundled Ofgem table; GB average is included as a region id. */
export type UkPriceCapRegion = { id: string; label: string };

/** Published single-rate electricity rates for one region/payment/period row. */
export type UkPriceCapRate = { unitRatePence: number; standingChargePence: number };

/** Periods bundled in this build, oldest first. */
export const UK_PRICE_CAP_PERIODS: readonly UkPriceCapPeriod[] = [
  { id: '2026-10-01', label: '1 Oct – 31 Dec 2026', effectiveFrom: '2026-10-01', effectiveTo: '2026-12-31' },
  { id: '2027-01-01', label: '1 Jan – 31 Mar 2027', effectiveFrom: '2027-01-01', effectiveTo: '2027-03-31' },
];

/** Payment method choices shown beside the UK preset selector. */
export const UK_PRICE_CAP_PAYMENT_METHODS: readonly { id: UkPriceCapPaymentMethodId; label: string }[] = [
  { id: 'direct_debit', label: 'Direct Debit' },
  { id: 'standard_credit', label: 'Standard credit' },
  { id: 'prepayment', label: 'Prepayment' },
];

/** Regions offered by the UK preset selector; GB average is the safe default. */
export const UK_PRICE_CAP_REGIONS: readonly UkPriceCapRegion[] = [
  { id: 'great_britain', label: 'Great Britain average' },
  { id: 'north_west', label: 'North Western England' },
  { id: 'north_east', label: 'North Eastern England' },
  { id: 'yorkshire', label: 'Yorkshire' },
  { id: 'northern_scotland', label: 'Northern Scotland' },
  { id: 'southern', label: 'Southern England' },
  { id: 'southern_scotland', label: 'Southern Scotland' },
  { id: 'merseyside_north_wales', label: 'Merseyside and Northern Wales' },
  { id: 'london', label: 'London' },
  { id: 'south_east', label: 'South Eastern England' },
  { id: 'eastern', label: 'Eastern England' },
  { id: 'east_midlands', label: 'East Midlands' },
  { id: 'west_midlands', label: 'West Midlands' },
  { id: 'south_west', label: 'South Western England' },
  { id: 'south_wales', label: 'Southern Wales' },
];

type UkPriceCapPaymentRates = Readonly<Record<UkPriceCapPaymentMethodId, Readonly<Record<string, UkPriceCapRate>>>>;
type UkPriceCapRatesByPeriod = Readonly<Record<string, UkPriceCapPaymentRates>>;

/** Bundled pence rates keyed by period id → payment method → region id. */
export const UK_PRICE_CAP_RATES: UkPriceCapRatesByPeriod = {
  '2026-10-01': {
    direct_debit: {
      great_britain: { unitRatePence: 26.32, standingChargePence: 54.83 },
      north_west: { unitRatePence: 26.49, standingChargePence: 45.68 },
      north_east: { unitRatePence: 25.46, standingChargePence: 61.58 },
      yorkshire: { unitRatePence: 25.60, standingChargePence: 61.67 },
      northern_scotland: { unitRatePence: 26.35, standingChargePence: 55.14 },
      southern: { unitRatePence: 26.47, standingChargePence: 47.81 },
      southern_scotland: { unitRatePence: 26.11, standingChargePence: 61.41 },
      merseyside_north_wales: { unitRatePence: 27.86, standingChargePence: 67.66 },
      london: { unitRatePence: 26.60, standingChargePence: 42.92 },
      south_east: { unitRatePence: 26.88, standingChargePence: 52.32 },
      eastern: { unitRatePence: 26.61, standingChargePence: 51.84 },
      east_midlands: { unitRatePence: 25.36, standingChargePence: 51.45 },
      west_midlands: { unitRatePence: 25.60, standingChargePence: 57.23 },
      south_west: { unitRatePence: 26.58, standingChargePence: 55.58 },
      south_wales: { unitRatePence: 26.55, standingChargePence: 55.41 },
    },
    standard_credit: {
      great_britain: { unitRatePence: 27.80, standingChargePence: 63.49 },
      north_west: { unitRatePence: 27.98, standingChargePence: 53.73 },
      north_east: { unitRatePence: 26.89, standingChargePence: 70.61 },
      yorkshire: { unitRatePence: 27.05, standingChargePence: 70.67 },
      northern_scotland: { unitRatePence: 27.83, standingChargePence: 63.67 },
      southern: { unitRatePence: 27.95, standingChargePence: 56.41 },
      southern_scotland: { unitRatePence: 27.58, standingChargePence: 70.19 },
      merseyside_north_wales: { unitRatePence: 29.43, standingChargePence: 76.72 },
      london: { unitRatePence: 28.09, standingChargePence: 50.51 },
      south_east: { unitRatePence: 28.39, standingChargePence: 61.19 },
      eastern: { unitRatePence: 28.11, standingChargePence: 60.62 },
      east_midlands: { unitRatePence: 26.78, standingChargePence: 60.05 },
      west_midlands: { unitRatePence: 27.04, standingChargePence: 65.99 },
      south_west: { unitRatePence: 28.08, standingChargePence: 64.55 },
      south_wales: { unitRatePence: 28.05, standingChargePence: 63.93 },
    },
    prepayment: {
      great_britain: { unitRatePence: 25.52, standingChargePence: 54.83 },
      north_west: { unitRatePence: 25.68, standingChargePence: 45.68 },
      north_east: { unitRatePence: 24.68, standingChargePence: 61.58 },
      yorkshire: { unitRatePence: 24.82, standingChargePence: 61.67 },
      northern_scotland: { unitRatePence: 25.54, standingChargePence: 55.14 },
      southern: { unitRatePence: 25.66, standingChargePence: 47.81 },
      southern_scotland: { unitRatePence: 25.31, standingChargePence: 61.41 },
      merseyside_north_wales: { unitRatePence: 27.01, standingChargePence: 67.66 },
      london: { unitRatePence: 25.78, standingChargePence: 42.92 },
      south_east: { unitRatePence: 26.06, standingChargePence: 52.32 },
      eastern: { unitRatePence: 25.80, standingChargePence: 51.84 },
      east_midlands: { unitRatePence: 24.58, standingChargePence: 51.45 },
      west_midlands: { unitRatePence: 24.82, standingChargePence: 57.23 },
      south_west: { unitRatePence: 25.77, standingChargePence: 55.58 },
      south_wales: { unitRatePence: 25.74, standingChargePence: 55.41 },
    },  },
  '2027-01-01': {
    direct_debit: {
      great_britain: { unitRatePence: 32.69, standingChargePence: 54.77 },
      north_west: { unitRatePence: 32.85, standingChargePence: 45.62 },
      north_east: { unitRatePence: 31.69, standingChargePence: 61.51 },
      yorkshire: { unitRatePence: 32.11, standingChargePence: 61.59 },
      northern_scotland: { unitRatePence: 32.40, standingChargePence: 55.07 },
      southern: { unitRatePence: 32.78, standingChargePence: 47.74 },
      southern_scotland: { unitRatePence: 32.57, standingChargePence: 61.33 },
      merseyside_north_wales: { unitRatePence: 34.44, standingChargePence: 67.59 },
      london: { unitRatePence: 33.08, standingChargePence: 42.88 },
      south_east: { unitRatePence: 33.29, standingChargePence: 52.25 },
      eastern: { unitRatePence: 33.05, standingChargePence: 51.76 },
      east_midlands: { unitRatePence: 31.65, standingChargePence: 51.38 },
      west_midlands: { unitRatePence: 32.00, standingChargePence: 57.16 },
      south_west: { unitRatePence: 32.86, standingChargePence: 55.51 },
      south_wales: { unitRatePence: 32.92, standingChargePence: 55.35 },
    },
    standard_credit: {
      great_britain: { unitRatePence: 34.52, standingChargePence: 63.37 },
      north_west: { unitRatePence: 34.68, standingChargePence: 53.62 },
      north_east: { unitRatePence: 33.46, standingChargePence: 70.48 },
      yorkshire: { unitRatePence: 33.90, standingChargePence: 70.54 },
      northern_scotland: { unitRatePence: 34.21, standingChargePence: 63.55 },
      southern: { unitRatePence: 34.61, standingChargePence: 56.30 },
      southern_scotland: { unitRatePence: 34.39, standingChargePence: 70.06 },
      merseyside_north_wales: { unitRatePence: 36.36, standingChargePence: 76.60 },
      london: { unitRatePence: 34.92, standingChargePence: 50.40 },
      south_east: { unitRatePence: 35.15, standingChargePence: 61.07 },
      eastern: { unitRatePence: 34.90, standingChargePence: 60.50 },
      east_midlands: { unitRatePence: 33.42, standingChargePence: 59.92 },
      west_midlands: { unitRatePence: 33.78, standingChargePence: 65.87 },
      south_west: { unitRatePence: 34.69, standingChargePence: 64.43 },
      south_wales: { unitRatePence: 34.76, standingChargePence: 63.81 },
    },
    prepayment: {
      great_britain: { unitRatePence: 31.70, standingChargePence: 54.77 },
      north_west: { unitRatePence: 31.85, standingChargePence: 45.62 },
      north_east: { unitRatePence: 30.72, standingChargePence: 61.51 },
      yorkshire: { unitRatePence: 31.13, standingChargePence: 61.59 },
      northern_scotland: { unitRatePence: 31.41, standingChargePence: 55.07 },
      southern: { unitRatePence: 31.78, standingChargePence: 47.74 },
      southern_scotland: { unitRatePence: 31.58, standingChargePence: 61.33 },
      merseyside_north_wales: { unitRatePence: 33.39, standingChargePence: 67.59 },
      london: { unitRatePence: 32.07, standingChargePence: 42.88 },
      south_east: { unitRatePence: 32.28, standingChargePence: 52.25 },
      eastern: { unitRatePence: 32.05, standingChargePence: 51.76 },
      east_midlands: { unitRatePence: 30.69, standingChargePence: 51.38 },
      west_midlands: { unitRatePence: 31.02, standingChargePence: 57.16 },
      south_west: { unitRatePence: 31.86, standingChargePence: 55.51 },
      south_wales: { unitRatePence: 31.92, standingChargePence: 55.35 },
    },  },

};

/** Rate row used for a preset combination, or null when any identifier is unknown. */
function presetRate(
  periodId: string,
  regionId: string,
  paymentMethodId: UkPriceCapPaymentMethodId
): UkPriceCapRate | null {
  return UK_PRICE_CAP_RATES[periodId]?.[paymentMethodId]?.[regionId] ?? null;
}

/**
 * Picks the period to preselect for the current date: the active effective window when
 * one matches, otherwise the latest period that has started, otherwise the earliest
 * bundled period. Comparison uses the UTC calendar date so the default is deterministic.
 *
 * @param now Epoch milliseconds used for the date; defaults to the current time.
 * @returns Id of a bundled period.
 */
export function defaultUkPriceCapPeriod(now = Date.now()): string {
  const today = new Date(now).toISOString().slice(0, 10);
  const active = UK_PRICE_CAP_PERIODS.find((period) => period.effectiveFrom <= today && today <= period.effectiveTo);
  if (active) return active.id;
  const started = [...UK_PRICE_CAP_PERIODS].reverse().find((period) => period.effectiveFrom <= today);
  return (started ?? UK_PRICE_CAP_PERIODS[0]).id;
}

/** Finds a bundled period by id, falling back to the first period for stale form state. */
export function ukPriceCapPeriod(id: string): UkPriceCapPeriod {
  return UK_PRICE_CAP_PERIODS.find((period) => period.id === id) ?? UK_PRICE_CAP_PERIODS[0];
}

/**
 * Builds the editable tariff payload for a bundled UK price-cap selection. The source
 * keeps period/region/payment provenance so the Power lens can show what the estimate
 * is based on; the user may edit the rates afterwards, which the settings form turns
 * into a Manual source.
 *
 * @param periodId Bundled period id.
 * @param regionId Bundled region id (including `great_britain`).
 * @param paymentMethodId Payment method id.
 * @returns Tariff in major currency units, or null for unknown identifiers.
 */
export function buildUkPriceCapTariff(
  periodId: string,
  regionId: string,
  paymentMethodId: UkPriceCapPaymentMethodId
): EnergyTariffType | null {
  const period = UK_PRICE_CAP_PERIODS.find((candidate) => candidate.id === periodId);
  const region = UK_PRICE_CAP_REGIONS.find((candidate) => candidate.id === regionId);
  const method = UK_PRICE_CAP_PAYMENT_METHODS.find((candidate) => candidate.id === paymentMethodId);
  const rate = presetRate(periodId, regionId, paymentMethodId);
  if (!period || !region || !method || !rate) return null;
  return {
    currency: 'GBP',
    unitRate: Number((rate.unitRatePence / 100).toFixed(4)),
    standingChargePerDay: Number((rate.standingChargePence / 100).toFixed(4)),
    source: {
      kind: 'uk-price-cap',
      label: `UK price cap estimate · ${region.label}, ${method.label} · ${period.label}`,
      region: region.id,
      paymentMethod: method.id,
      effectiveFrom: period.effectiveFrom,
      effectiveTo: period.effectiveTo,
    },
  };
}
