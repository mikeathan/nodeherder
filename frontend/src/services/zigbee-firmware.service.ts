/*
 * Authenticated Zigbee2MQTT OTA action transport (specs 156/157). Each action
 * requests one bounded operation; the hub broadcasts resulting firmware and
 * overlay state over the device WebSocket. Nothing retries or queues offline.
 */
import { fetchWithAuth } from '@/contracts/api';
import { errorCategory } from '@/services/error-category';

/** Bounded failure carrying the hub's category (or a local transport category). */
export class FirmwareCheckError extends Error {
  constructor(
    public readonly category: string,
    message: string
  ) {
    super(message);
    this.name = 'FirmwareCheckError';
  }
}

const FAILURE_MESSAGES: Readonly<Record<string, string>> = {
  invalid_request: 'The firmware request was not understood. Reload the page and try again.',
  unauthorized: 'Sign in again to manage firmware updates.',
  csrf_rejected: 'Reload the page from the configured NodeHerder address and try again.',
  device_not_found: 'This device is no longer in the hub inventory.',
  not_zigbee_device: 'Firmware actions are available only for Zigbee2MQTT devices.',
  not_supported: 'Zigbee2MQTT has not reported OTA support for this device.',
  device_offline: 'The device is offline. Wake it and try again when it is online.',
  device_updating: 'An update is already in progress for this device.',
  check_in_progress: 'A firmware check is already running for this device.',
  rate_limited: 'Wait a few seconds before checking this device again.',
  too_many_requests: 'Too many firmware checks are running. Wait for one to finish and try again.',
  update_not_available: 'No firmware update is currently available for this device.',
  update_busy: 'Another firmware update is already in progress. Wait for it to finish.',
  battery_low: 'Battery-powered devices need a reported battery level of at least 70% before updating.',
  abort_not_allowed: 'This device is not currently updating firmware.',
  abort_in_progress: 'An abort request is already in progress for this device.',
  mqtt_unavailable: 'The MQTT broker is not connected, so the request was not sent.',
  service_unavailable: 'Firmware actions are unavailable. Restart the hub or check Zigbee2MQTT.',
  offline: 'Could not reach the hub. Check the connection and try again.',
  invalid_response: 'The hub returned an unreadable response. Check the connection and try again.',
};

function isAbortError(error: unknown): boolean {
  return (
    typeof error === 'object' &&
    error !== null &&
    'name' in error &&
    (error as { name?: unknown }).name === 'AbortError'
  );
}

async function postFirmwareAction(endpoint: string, deviceId: string, signal?: AbortSignal): Promise<void> {
  let response: Response;
  try {
    response = await fetchWithAuth(endpoint, {
      method: 'POST',
      headers: { 'X-NodeHerder-Request': '1' },
      body: JSON.stringify({ deviceId }),
      ...(signal ? { signal } : {}),
    });
  } catch (error) {
    if (isAbortError(error)) throw error;
    throw new FirmwareCheckError('offline', FAILURE_MESSAGES.offline);
  }
  if (response.status === 401) {
    throw new FirmwareCheckError('unauthorized', FAILURE_MESSAGES.unauthorized);
  }
  if (!response.ok) {
    const category = (await errorCategory(response)) || `http_${response.status}`;
    throw new FirmwareCheckError(
      category,
      FAILURE_MESSAGES[category] ?? 'Could not complete the firmware request. Try again.'
    );
  }
}

/**
 * Requests one Zigbee2MQTT OTA update check for a device. Resolves on 202
 * acceptance; progress/completion arrives through device updates.
 */
export async function checkDeviceFirmware(deviceId: string, signal?: AbortSignal): Promise<void> {
  await postFirmwareAction('zigbee/firmware/check', deviceId, signal);
}

/**
 * Requests installation of the available firmware update for a device. Resolves
 * on 202 acceptance; the confirmation, progress and errors arrive via device
 * updates and the transient firmware.updateRequest overlay.
 */
export async function requestDeviceFirmwareUpdate(deviceId: string, signal?: AbortSignal): Promise<void> {
  await postFirmwareAction('zigbee/firmware/update', deviceId, signal);
}

/**
 * Requests an abort of the in-progress firmware update for a device. Resolves
 * on 202 acceptance; success/failure arrives via device updates/overlay.
 */
export async function abortDeviceFirmwareUpdate(deviceId: string, signal?: AbortSignal): Promise<void> {
  await postFirmwareAction('zigbee/firmware/update/abort', deviceId, signal);
}
