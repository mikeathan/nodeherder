import { formatTimestamp } from '@/utils/date.utils';
import { AutomationOrigin, AutomationRun } from '@/types/automation.type';

const originLabels: Record<AutomationOrigin, string> = {
  device: 'Device',
  manual: 'Manual',
  sun: 'Sun',
};

const HISTORY_ORIGINS = new Set(['device', 'manual', 'sun']);
const HISTORY_OUTCOMES = new Set(['success', 'failure']);

/**
 * Runtime guard for untrusted automation run frames at the WS ingress (FE-02).
 * Validates the bounded record shape emitted by automationRun; unknown origins,
 * outcomes or malformed identifiers are rejected rather than reaching state or
 * notification producers.
 */
export function isAutomationRun(value: unknown): value is AutomationRun {
  if (!value || typeof value !== 'object') return false;
  const run = value as Partial<AutomationRun>;
  if (typeof run.id !== 'number' || !Number.isFinite(run.id)) return false;
  if (typeof run.automationId !== 'string' || !run.automationId) return false;
  if (typeof run.triggerName !== 'string') return false;
  if (typeof run.at !== 'string' || !Number.isFinite(Date.parse(run.at))) return false;
  if (typeof run.origin !== 'string' || !HISTORY_ORIGINS.has(run.origin)) return false;
  if (typeof run.outcome !== 'string' || !HISTORY_OUTCOMES.has(run.outcome)) return false;
  if (run.error !== undefined && typeof run.error !== 'string') return false;
  if (run.generation !== undefined && (typeof run.generation !== 'number' || !Number.isFinite(run.generation))) return false;
  return true;
}

/** Human label for one run origin; unknown values stay visible instead of blank. */
export function automationOriginLabel(origin: string): string {
  return originLabels[origin as AutomationOrigin] ?? 'Unknown';
}

/** Run timestamp at second precision; milliseconds are noise in a history list. */
export function formatAutomationRunTime(at: string): string {
  return formatTimestamp(Date.parse(at)).replace(/\.\d{3}$/, '');
}
