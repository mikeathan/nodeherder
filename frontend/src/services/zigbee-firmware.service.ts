/*
 * Authenticated Zigbee2MQTT OTA check transport (spec 156). The hub broadcasts
 * the resulting firmware state over the device WebSocket; this service only
 * requests one per-device check and maps bounded failure categories.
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
  invalid_request: 'The device check request was not understood. Reload the page and try again.',
  unauthorized: 'Sign in again to check for firmware updates.',
  csrf_rejected: 'Reload the page from the configured NodeHerder address and try again.',
  device_not_found: 'This device is no longer in the hub inventory.',
  not_zigbee_device: 'Firmware checks are available only for Zigbee2MQTT devices.',
  not_supported: 'Zigbee2MQTT has not reported OTA support for this device.',
  device_offline: 'The device is offline. Wake it and try again when it is online.',
  device_updating: 'An update is already in progress for this device.',
  check_in_progress: 'A firmware check is already running for this device.',
  rate_limited: 'Wait a few seconds before checking this device again.',
  too_many_requests: 'Too many firmware checks are running. Wait for one to finish and try again.',
  mqtt_unavailable: 'The MQTT broker is not connected, so the check was not sent.',
  service_unavailable: 'Firmware checks are unavailable. Restart the hub or check Zigbee2MQTT.',
  offline: 'Could not reach the hub to start the check. Check the connection and try again.',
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

/**
 * Requests one Zigbee2MQTT OTA update check for a device. Resolves on the
 * hub's 202 acceptance; progress/completion arrives through device updates and
 * failures throw a FirmwareCheckError with a bounded category. Never retries
 * automatically or queues work while offline.
 */
export async function checkDeviceFirmware(deviceId: string, signal?: AbortSignal): Promise<void> {
  let response: Response;
  try {
    response = await fetchWithAuth('zigbee/firmware/check', {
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
      FAILURE_MESSAGES[category] ?? 'Could not start the firmware check. Try again.'
    );
  }
}
