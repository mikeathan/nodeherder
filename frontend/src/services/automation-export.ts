import type { Automation } from '@/types/automation.type';
import { AutomationActionTypes, AutomationConditionTypes, TriggerTypes } from '@/types/automation.type';
import type { Device } from '@/types/device';
import { automationPayload } from '@/contracts/automations';
import {
  collectAutomationDeviceReferences,
  type AutomationDeviceHint,
} from '@/domain/automation-portability';
import { downloadTextFile } from '@/services/logs';

/** Versioned export envelope (spec 154): v2 adds device hints for portable import. */
export const AUTOMATION_EXPORT_VERSION = 2 as const;
/** Maximum accepted import file size in bytes. */
export const MAX_AUTOMATION_IMPORT_BYTES = 2 * 1024 * 1024;
/** Maximum number of automations accepted in one import file. */
export const MAX_AUTOMATION_IMPORT_COUNT = 200;

const MAX_AUTOMATION_ID_LENGTH = 256;
const TRIGGER_TYPES = new Set<string>(Object.values(TriggerTypes));
const ACTION_TYPES = new Set<string>(Object.values(AutomationActionTypes));
const CONDITION_TYPES = new Set<string>(Object.values(AutomationConditionTypes));

/** Version 2 export envelope with referenced device hints. */
export type AutomationExport = {
  version: typeof AUTOMATION_EXPORT_VERSION;
  exportedAt: string;
  automations: Automation[];
  devices: AutomationDeviceHint[];
};

/** Parsed, normalized import bundle from a version 1 or version 2 export. */
export type AutomationImportBundle = {
  version: 1 | 2;
  exportedAt: string;
  automations: Automation[];
  devices: AutomationDeviceHint[];
};

/** Result of parsing an untrusted export file; errors are user-facing. */
export type AutomationImportParseResult =
  | { ok: true; bundle: AutomationImportBundle }
  | { ok: false; error: string };

/** Download options for one or more automations. */
export type AutomationDownloadOptions = {
  name?: string;
  devices?: readonly Device[];
};

type UnknownRecord = Record<string, unknown>;

function isRecord(value: unknown): value is UnknownRecord {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/** Collects one hint per referenced device, preserving first-seen reference order. */
function deviceHintsFor(automations: readonly Automation[], devices: readonly Device[]): AutomationDeviceHint[] {
  const byId = new Map(devices.map((device) => [device.id, device]));
  return collectAutomationDeviceReferences(automations).map(({ id }) => ({
    id,
    friendly_name: byId.get(id)?.friendly_name ?? '',
  }));
}

/**
 * Creates a version 2 portable envelope for the supplied automations, including only
 * hints for devices those automations reference.
 *
 * @param automations Recipes to export; inventory-only fields are stripped.
 * @param devices Current hub devices used to attach friendly-name hints.
 * @param exportedAt Export timestamp, injectable for deterministic tests.
 * @returns The versioned envelope object.
 */
export function createAutomationExport(
  automations: readonly Automation[],
  devices: readonly Device[] = [],
  exportedAt: Date = new Date()
): AutomationExport {
  const payloads = automations.map((automation) => automationPayload(automation));
  return {
    version: AUTOMATION_EXPORT_VERSION,
    exportedAt: exportedAt.toISOString(),
    automations: payloads,
    devices: deviceHintsFor(payloads, devices),
  };
}

/**
 * Serializes automations and their referenced-device hints as pretty-printed JSON.
 *
 * @param automations Recipes to export.
 * @param devices Current hub devices used for hints.
 * @param exportedAt Export timestamp, injectable for tests.
 * @returns JSON text of the version 2 envelope.
 */
export function serializeAutomations(
  automations: readonly Automation[],
  devices: readonly Device[] = [],
  exportedAt: Date = new Date()
): string {
  return JSON.stringify(createAutomationExport(automations, devices, exportedAt), null, 2);
}

/**
 * Downloads automations as a versioned JSON file named from `name`.
 *
 * @param automations Recipes to export.
 * @param options Safe download filename and current devices for hints.
 */
export function downloadAutomations(
  automations: readonly Automation[],
  options: AutomationDownloadOptions = {}
): void {
  const safeName = (options.name ?? 'nodeherder-automations').replace(/[^a-z0-9-_]+/gi, '-').toLowerCase();
  downloadTextFile(`${safeName}.json`, serializeAutomations(automations, options.devices ?? []), 'application/json;charset=utf-8');
}

/**
 * Convenience wrapper for exporting the complete inventory with device hints.
 *
 * @param automations Full automation list.
 * @param devices Current hub devices used for hints.
 */
export function downloadAllAutomations(automations: readonly Automation[], devices: readonly Device[] = []): void {
  downloadAutomations(automations, { devices });
}

function validSchedules(value: unknown): boolean {
  if (value === undefined) return true;
  if (!Array.isArray(value)) return false;
  return value.every(
    (schedule) =>
      isRecord(schedule) &&
      typeof schedule.startAt === 'string' &&
      typeof schedule.type === 'string'
  );
}

function validTriggerAction(action: UnknownRecord): boolean {
  return (
    Array.isArray(action.exposes) &&
    action.exposes.every((row) => isRecord(row) && typeof row.name === 'string' && 'data' in row)
  );
}

function validStepAction(action: UnknownRecord): boolean {
  return (
    typeof action.property === 'string' &&
    Array.isArray(action.steps) &&
    action.steps.every(
      (step) =>
        isRecord(step) &&
        typeof step.id === 'string' &&
        typeof step.property === 'string' &&
        typeof step.operator === 'string'
    )
  );
}

function validCondition(condition: UnknownRecord): boolean {
  if (typeof condition.type !== 'string' || !CONDITION_TYPES.has(condition.type)) return false;
  if (condition.type === AutomationConditionTypes.Time) {
    const timeRange = condition.timeRange;
    return (
      isRecord(timeRange) &&
      typeof timeRange.startAt === 'string' &&
      typeof timeRange.endAt === 'string'
    );
  }
  if (condition.type === AutomationConditionTypes.Expose) {
    return typeof condition.name === 'string' && typeof condition.equality === 'string' && 'value' in condition;
  }
  return typeof condition.instanceId === 'string' && typeof condition.signal === 'string' && typeof condition.equality === 'string';
}

function validAction(action: UnknownRecord): boolean {
  if (typeof action.type !== 'string' || !ACTION_TYPES.has(action.type)) return false;
  if (action.type === AutomationActionTypes.Notify) return typeof action.message === 'string';
  if (typeof action.id !== 'string') return false;
  if (action.type === AutomationActionTypes.Trigger) return validTriggerAction(action);
  if (action.type === AutomationActionTypes.Step) return validStepAction(action);
  return typeof action.property === 'string';
}

function validTrigger(trigger: UnknownRecord): boolean {
  if (typeof trigger.type !== 'string' || !TRIGGER_TYPES.has(trigger.type)) return false;
  if (typeof trigger.name !== 'string') return false;
  if (!Array.isArray(trigger.conditions) || !Array.isArray(trigger.actions)) return false;
  return (
    trigger.conditions.every((condition) => isRecord(condition) && validCondition(condition)) &&
    trigger.actions.every((action) => isRecord(action) && validAction(action))
  );
}

/** Validates and normalizes one untrusted recipe; returns null when it cannot be read safely. */
function normalizeImportedAutomation(value: unknown): Automation | null {
  if (!isRecord(value)) return null;
  if (typeof value.type !== 'string' || value.type !== 'device') return null;
  if (typeof value.id !== 'string' || !value.id.trim() || value.id.length > MAX_AUTOMATION_ID_LENGTH) return null;
  if (typeof value.friendlyname !== 'string' || typeof value.enabled !== 'boolean') return null;
  if (value.description !== undefined && typeof value.description !== 'string') return null;
  if (!validSchedules(value.schedules)) return null;
  if (!Array.isArray(value.triggers) || !value.triggers.every((trigger) => isRecord(trigger) && validTrigger(trigger))) {
    return null;
  }
  const cloned = JSON.parse(JSON.stringify(value)) as Automation;
  cloned.description = cloned.description ?? '';
  cloned.schedules = cloned.schedules ?? [];
  return automationPayload(cloned);
}

function parseDeviceHints(value: unknown): AutomationDeviceHint[] | null {
  if (value === undefined) return [];
  if (!Array.isArray(value)) return null;
  const hints: AutomationDeviceHint[] = [];
  for (const hint of value) {
    if (!isRecord(hint) || typeof hint.id !== 'string' || !hint.id || typeof hint.friendly_name !== 'string') {
      return null;
    }
    hints.push({ id: hint.id, friendly_name: hint.friendly_name });
  }
  return hints;
}

/**
 * Parses an untrusted export file. Accepts version 1 (no device hints) and version 2
 * envelopes and rejects oversized, structurally invalid or unknown-version files.
 *
 * @param text Raw file contents.
 * @returns Normalized bundle or a user-facing error; never throws on malformed input.
 */
export function parseAutomationExport(text: string): AutomationImportParseResult {
  if (typeof text !== 'string' || text.length > MAX_AUTOMATION_IMPORT_BYTES) {
    return { ok: false, error: 'That export is too large (maximum 2 MB).' };
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return { ok: false, error: 'That file is not valid JSON.' };
  }
  if (!isRecord(parsed)) return { ok: false, error: 'That file is not a NodeHerder automation export.' };
  if (parsed.version !== 1 && parsed.version !== 2) {
    return { ok: false, error: 'Unsupported automation export version. Choose a NodeHerder export (version 1 or 2).' };
  }
  if (typeof parsed.exportedAt !== 'string' || Number.isNaN(Date.parse(parsed.exportedAt))) {
    return { ok: false, error: 'The export is missing a valid export date.' };
  }
  if (!Array.isArray(parsed.automations)) {
    return { ok: false, error: 'The export does not contain an automation list.' };
  }
  if (!parsed.automations.length) {
    return { ok: false, error: 'This export contains no automations.' };
  }
  if (parsed.automations.length > MAX_AUTOMATION_IMPORT_COUNT) {
    return { ok: false, error: `This export contains more than ${MAX_AUTOMATION_IMPORT_COUNT} automations.` };
  }
  const hints = parseDeviceHints(parsed.devices);
  if (!hints) {
    return { ok: false, error: 'The export has an invalid device list.' };
  }
  const automations: Automation[] = [];
  for (let index = 0; index < parsed.automations.length; index += 1) {
    const automation = normalizeImportedAutomation(parsed.automations[index]);
    if (!automation) {
      return { ok: false, error: `Automation ${index + 1} in this export is not a valid recipe.` };
    }
    automations.push(automation);
  }
  return {
    ok: true,
    bundle: {
      version: parsed.version,
      exportedAt: parsed.exportedAt,
      automations,
      devices: hints,
    },
  };
}
