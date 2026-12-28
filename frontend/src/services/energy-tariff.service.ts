/*
 * Hub-wide electricity tariff access (spec 153). Both requests are protected by the hub
 * session; payloads are validated at this boundary and bounded hub error categories are
 * mapped to user-facing text without echoing server detail.
 */
import { fetchWithAuth } from '@/contracts/api';
import { parseEnergyTariff } from '@/contracts/energy-tariff';
import { errorCategory } from '@/services/error-category';
import type { EnergyTariffType } from '@/types/settings.type';

const ENERGY_TARIFF_ENDPOINT = 'system/energy-tariff';

/** Maps a failed tariff request to a bounded user-facing message. */
async function failureMessage(response: Response, fallback: string): Promise<string> {
  const category = await errorCategory(response);
  if (category === 'invalid_energy_tariff') return 'Check the currency, rates and off-peak times, then try again.';
  if (category === 'too_many_requests') return 'Too many attempts. Wait a moment and try again.';
  if (category === 'energy_tariff_unavailable') return 'Tariff settings are temporarily unavailable.';
  if (category === 'energy_tariff_save_failed') return 'The tariff could not be saved. Previous settings remain active.';
  return `${fallback} (${response.status})`;
}

/** fetchWithAuth with transport failures mapped to a connection message. */
async function fetchEnergyTariff(endpoint: string, options: Parameters<typeof fetchWithAuth>[1]): Promise<Response> {
  try {
    return await fetchWithAuth(endpoint, options);
  } catch {
    throw new Error('The hub could not be reached. Check the connection and try again.');
  }
}

/**
 * Saves the tariff and returns the hub's normalized projection.
 *
 * @param tariff Validated candidate from the settings form.
 * @returns Saved normalized tariff echoed by the hub.
 * @throws Error with a user-facing message on rejection, malformed response or transport failure.
 */
export async function saveEnergyTariff(tariff: EnergyTariffType): Promise<EnergyTariffType> {
  const response = await fetchEnergyTariff(ENERGY_TARIFF_ENDPOINT, {
    method: 'POST',
    body: JSON.stringify(tariff),
  });
  if (!response.ok) throw new Error(await failureMessage(response, 'The tariff could not be saved.'));
  const payload: unknown = await response.json();
  const parsed = parseEnergyTariff(payload);
  if (!parsed) throw new Error('The hub returned an unexpected energy tariff.');
  return parsed;
}

/**
 * Removes the saved tariff. The hub confirms success with 204 No Content.
 *
 * @throws Error with a user-facing message on rejection or transport failure.
 */
export async function removeEnergyTariff(): Promise<void> {
  const response = await fetchEnergyTariff(ENERGY_TARIFF_ENDPOINT, { method: 'DELETE' });
  if (!response.ok) throw new Error(await failureMessage(response, 'The tariff could not be removed.'));
}
