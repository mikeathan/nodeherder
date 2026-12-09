/*
 * Outbound notification settings access (spec 105). Every route is protected
 * by the hub session. Payloads are validated at this boundary; failures are
 * mapped from the hub's bounded error categories to user-facing text, and
 * the topic is never included in error messages constructed here.
 */
import { fetchWithAuth } from '@/contracts/api';
import { errorCategory } from '@/services/error-category';
import type { NotifyConfigType } from '@/types/settings.type';

/** Hub notification settings as saved (mirrors `hub.notify`). */
export type NotifySettings = NotifyConfigType;

/** Delivery counters/status from `GET /api/system/notify/status`. */
export interface NotifyStatus {
  configured: boolean;
  lastSentAt: string | null;
  /** Bounded category such as `send_failed`; empty when the last send worked. */
  lastError: string;
  sentCount: number;
  suppressedCount: number;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function isNotifySettings(value: unknown): value is NotifySettings {
  return (
    isRecord(value) &&
    typeof value.enabled === 'boolean' &&
    typeof value.serverUrl === 'string' &&
    typeof value.topic === 'string' &&
    typeof value.healthAlerts === 'boolean'
  );
}

function isNotifyStatus(value: unknown): value is NotifyStatus {
  // lastSentAt/lastError are omitempty on the hub: absent (undefined) is a
  // healthy fresh hub, normalized to null/'' by getNotifyStatus (spec 105).
  return (
    isRecord(value) &&
    typeof value.configured === 'boolean' &&
    (value.lastSentAt === undefined || value.lastSentAt === null || typeof value.lastSentAt === 'string') &&
    (value.lastError === undefined || typeof value.lastError === 'string') &&
    typeof value.sentCount === 'number' &&
    typeof value.suppressedCount === 'number'
  );
}

/** Builds the user-facing message for a failed notify request. */
async function failureMessage(response: Response, fallback: string): Promise<string> {
  const category = await errorCategory(response);
  if (category === 'invalid_notify_config') return 'Check the server URL and topic, then try again.';
  if (category === 'disabled') return 'Notifications are turned off. Enable them and save first.';
  if (category === 'not_configured') return 'Add a topic first, then send the test again.';
  if (category === 'send_failed') return 'The notification could not be delivered. Check the server URL and your connection.';
  if (category === 'too_many_requests') return 'Too many attempts. Wait a moment and try again.';
  return `${fallback} (${response.status})`;
}

/** fetchWithAuth with transport failures mapped to a connection message. */
async function fetchNotify(endpoint: string, options: Parameters<typeof fetchWithAuth>[1]): Promise<Response> {
  try {
    return await fetchWithAuth(endpoint, options);
  } catch {
    throw new Error('The hub could not be reached. Check the connection and try again.');
  }
}

/**
 * Reads delivery status (last sent/error categories and counters).
 * Rejects with a user-facing message on transport or malformed payloads.
 */
export async function getNotifyStatus(): Promise<NotifyStatus> {
  const response = await fetchNotify('system/notify/status', { method: 'GET' });
  if (!response.ok) throw new Error(await failureMessage(response, 'Notification status could not be read.'));
  const payload: unknown = await response.json();
  if (!isNotifyStatus(payload)) throw new Error('The hub returned an unexpected notification status.');
  return {
    configured: payload.configured,
    lastSentAt: payload.lastSentAt ?? null,
    lastError: payload.lastError ?? '',
    sentCount: payload.sentCount,
    suppressedCount: payload.suppressedCount,
  };
}

/**
 * Persists notification settings and returns the saved projection. The
 * caller validates for inline field errors first; the hub re-validates.
 */
export async function saveNotifyConfig(config: NotifySettings): Promise<NotifySettings> {
  const response = await fetchNotify('system/notify/config', {
    method: 'POST',
    body: JSON.stringify(config),
  });
  if (!response.ok) throw new Error(await failureMessage(response, 'Notification settings could not be saved.'));
  const payload: unknown = await response.json();
  if (!isNotifySettings(payload)) throw new Error('The hub returned an unexpected notification configuration.');
  return {
    enabled: payload.enabled,
    serverUrl: payload.serverUrl,
    topic: payload.topic,
    healthAlerts: payload.healthAlerts,
  };
}

/** Outcome of a test send: delivered now, or suppressed as a within-window duplicate. */
export interface NotifyTestOutcome {
  sent: boolean;
  suppressed: boolean;
}

/**
 * Asks the hub to send one real test notification through the saved
 * channel. Resolves with the hub-reported outcome (a duplicate inside the
 * dedupe window resolves `suppressed: true` — nothing was transmitted);
 * disabled, unconfigured and delivery failures reject with guidance.
 */
export async function sendNotifyTest(): Promise<NotifyTestOutcome> {
  const response = await fetchNotify('system/notify/test', {
    method: 'POST',
    body: JSON.stringify({}),
  });
  if (!response.ok) throw new Error(await failureMessage(response, 'The test notification could not be sent.'));
  const payload: unknown = await response.json();
  if (!isRecord(payload) || typeof payload.sent !== 'boolean') {
    throw new Error('The hub returned an unexpected test result.');
  }
  return { sent: payload.sent, suppressed: payload.suppressed === true };
}
