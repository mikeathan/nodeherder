import { formatTimestamp } from '@/utils/date.utils';
import { AutomationHistoryCleared, AutomationOrigin, AutomationRun, AutomationRunSummary } from '@/types/automation.type';

const originLabels: Record<AutomationOrigin, string> = {
  device: 'Device',
  manual: 'Manual',
  sun: 'Sun',
  integration: 'Integration',
};

const HISTORY_ORIGINS = new Set(['device', 'manual', 'sun', 'integration']);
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
  if (typeof run.id !== 'number' || !Number.isFinite(run.id) || !Number.isInteger(run.id) || run.id <= 0) return false;
  if (typeof run.automationId !== 'string' || !run.automationId) return false;
  if (typeof run.triggerName !== 'string') return false;
  if (typeof run.at !== 'string' || !Number.isFinite(Date.parse(run.at))) return false;
  if (typeof run.origin !== 'string' || !HISTORY_ORIGINS.has(run.origin)) return false;
  if (typeof run.outcome !== 'string' || !HISTORY_OUTCOMES.has(run.outcome)) return false;
  if (run.error !== undefined && typeof run.error !== 'string') return false;
  if (run.generation !== undefined && (
    typeof run.generation !== 'number' ||
    !Number.isFinite(run.generation) ||
    !Number.isInteger(run.generation) ||
    run.generation < 0
  )) return false;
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

/**
 * Runtime guard for the additive inventory run summary (FE-02). Invalid counts,
 * non-finite values or malformed timestamps are ignored rather than rendered.
 *
 * @param value Untrusted inventory field.
 * @returns True when the value is a bounded summary safe to attach to state.
 */
export function isAutomationRunSummary(value: unknown): value is AutomationRunSummary {
  if (!value || typeof value !== 'object') return false;
  const summary = value as Partial<AutomationRunSummary>;
  if (typeof summary.total !== 'number' || !Number.isFinite(summary.total) || !Number.isInteger(summary.total) || summary.total < 0) return false;
  if (typeof summary.failures !== 'number' || !Number.isFinite(summary.failures) || !Number.isInteger(summary.failures) || summary.failures < 0 || summary.failures > summary.total) return false;
  if (summary.lastAt !== undefined && (typeof summary.lastAt !== 'string' || !Number.isFinite(Date.parse(summary.lastAt)))) return false;
  if (summary.lastOutcome !== undefined && !HISTORY_OUTCOMES.has(summary.lastOutcome)) return false;
  if (summary.generation !== undefined && (typeof summary.generation !== 'number' || !Number.isFinite(summary.generation) || !Number.isInteger(summary.generation) || summary.generation < 0)) return false;
  if (summary.recent !== undefined) {
    if (!Array.isArray(summary.recent) || summary.recent.length > 100 || summary.recent.length > summary.total) return false;
    for (const entry of summary.recent) {
      if (!entry || typeof entry !== 'object') return false;
      const recent = entry as { id?: unknown; outcome?: unknown; at?: unknown };
      if (typeof recent.id !== 'number' || !Number.isFinite(recent.id) || !Number.isInteger(recent.id) || recent.id <= 0) return false;
      if (typeof recent.outcome !== 'string' || !HISTORY_OUTCOMES.has(recent.outcome)) return false;
      if (typeof recent.at !== 'string' || !Number.isFinite(Date.parse(recent.at))) return false;
    }
  }
  return true;
}

/**
 * Runtime guard for the clear-all broadcast payload.
 *
 * @param value Untrusted WS event payload.
 * @returns True when counts and optional generation map are valid.
 */
export function isAutomationHistoryCleared(value: unknown): value is AutomationHistoryCleared {
  if (!value || typeof value !== 'object') return false;
  const payload = value as Partial<AutomationHistoryCleared>;
  if (typeof payload.runs !== 'number' || !Number.isFinite(payload.runs) || !Number.isInteger(payload.runs) || payload.runs < 0) return false;
  if (typeof payload.automations !== 'number' || !Number.isFinite(payload.automations) || !Number.isInteger(payload.automations) || payload.automations < 0) return false;
  if (payload.generations !== undefined) {
    if (!payload.generations || typeof payload.generations !== 'object' || Array.isArray(payload.generations)) return false;
    for (const generation of Object.values(payload.generations)) {
      if (typeof generation !== 'number' || !Number.isFinite(generation) || !Number.isInteger(generation) || generation < 0) return false;
    }
  }
  if (typeof payload.clearedThrough !== 'number' || !Number.isFinite(payload.clearedThrough) || !Number.isInteger(payload.clearedThrough) || payload.clearedThrough < 0) return false;
  return true;
}

/**
 * Derive the bounded row summary from retained run records.
 *
 * @param records Records ordered oldest to newest.
 * @returns Counts and newest outcome; zero total when no records exist.
 */
export function summarizeAutomationRuns(records: readonly AutomationRun[]): AutomationRunSummary {
  const valid = records.filter(isAutomationRun);
  if (!valid.length) return { total: 0, failures: 0 };
  const last = valid[valid.length - 1];
  return {
    total: valid.length,
    failures: valid.filter((run) => run.outcome === 'failure').length,
    lastAt: last.at,
    lastOutcome: last.outcome,
  };
}
