/*
 * Runtime contract for the hub-wide electricity tariff (spec 153). The parser validates
 * structure and rate/band rules before data enters store state and after a settings save.
 */
import { parseEnergyTariff } from '@/domain/power/tariff';
import type { EnergyTariffType } from '@/types/settings.type';

export { parseEnergyTariff };

/** True when an app-config value is absent (older hubs) or a valid saved tariff. */
export function validOptionalEnergyTariff(value: unknown): value is EnergyTariffType | null | undefined {
  return value === undefined || value === null || parseEnergyTariff(value) !== null;
}
