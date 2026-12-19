/*
 * Authenticated read of configured integration signals for the automation editor (spec 131).
 * The route performs no provider I/O; every payload is validated at ingress before state use.
 */
import { fetchWithAuth } from '@/contracts/api';
import { parseAutomationSignalCatalog } from '@/contracts/integration-signals';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';

/**
 * Reads the sanitized integration signal catalog from the hub.
 * Rejects with a user-facing message on transport, authentication or malformed payloads.
 */
export async function getAutomationSignals(signal?: AbortSignal): Promise<AutomationSignalCatalog> {
  let response: Response;
  try {
    response = await fetchWithAuth('automations/integration-signals', { method: 'GET', signal });
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    if (error instanceof Error && error.name === 'AbortError') throw error;
    throw new Error('Integration values could not be loaded. Check the connection and try again.');
  }
  if (response.status === 401) {
    throw new Error('Sign in again to use integration values.');
  }
  if (!response.ok) {
    throw new Error('Integration values are unavailable. Check the Integrations page and retry.');
  }
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new Error('The hub returned an unexpected integration signal list.');
  }
  try {
    return parseAutomationSignalCatalog(payload);
  } catch {
    throw new Error('The hub returned an unexpected integration signal list.');
  }
}
