/*
 * Portable automation device references and import mapping (spec 154).
 * Framework-free: callers own file reading, UI state and save transport.
 */
import type { Automation } from '@/types/automation.type';
import type { Device } from '@/types/device';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';
import { cloneAutomation, validateAutomation, type DeviceLookup, type Validation } from './automation';
import { isNotifyAction, isStepAction } from '@/contracts/automations';

/** Whether a referenced device starts the recipe or is controlled by an action. */
export type AutomationDeviceRole = 'source' | 'target';

/** One device id referenced by a recipe and the roles it plays. */
export type AutomationDeviceReference = {
  id: string;
  roles: AutomationDeviceRole[];
};

/** Non-operative metadata stored in an export to help map old device ids. */
export type AutomationDeviceHint = {
  id: string;
  friendly_name: string;
};

/** Merged unique device references across a set of automations, preserving discovery order. */
export function collectAutomationDeviceReferences(automations: readonly Automation[]): AutomationDeviceReference[] {
  const byId = new Map<string, AutomationDeviceReference>();
  for (const automation of automations) {
    for (const reference of automationDeviceReferences(automation)) {
      const existing = byId.get(reference.id);
      if (!existing) {
        byId.set(reference.id, { id: reference.id, roles: [...reference.roles] });
        continue;
      }
      for (const role of reference.roles) {
        if (!existing.roles.includes(role)) existing.roles.push(role);
      }
    }
  }
  return [...byId.values()];
}

/** Unique host, action and step device ids referenced by one recipe, in first-seen order. */
export function automationDeviceReferences(automation: Automation): AutomationDeviceReference[] {
  const byId = new Map<string, AutomationDeviceReference>();
  const add = (id: unknown, role: AutomationDeviceRole) => {
    if (typeof id !== 'string' || !id) return;
    const existing = byId.get(id);
    if (existing) {
      if (!existing.roles.includes(role)) existing.roles.push(role);
      return;
    }
    byId.set(id, { id, roles: [role] });
  };
  add(automation.id, 'source');
  for (const trigger of automation.triggers ?? []) {
    for (const action of trigger.actions ?? []) {
      if (isNotifyAction(action)) continue;
      add(action.id, 'target');
      if (isStepAction(action)) {
        for (const step of action.steps ?? []) add(step.id, 'target');
      }
    }
  }
  return [...byId.values()];
}

/**
 * Suggests local mappings for imported references: the same device id first, otherwise a
 * unique exact (case-insensitive, trimmed) friendly-name match against the export hint.
 */
export function suggestImportedDeviceMappings(
  references: readonly AutomationDeviceReference[],
  hints: readonly AutomationDeviceHint[],
  devices: readonly Device[]
): Record<string, string> {
  const mappings: Record<string, string> = {};
  const hintById = new Map(hints.map((hint) => [hint.id, hint.friendly_name.trim().toLowerCase()]));
  for (const reference of references) {
    if (devices.some((device) => device.id === reference.id)) {
      mappings[reference.id] = reference.id;
      continue;
    }
    const wantedName = hintById.get(reference.id);
    if (!wantedName) continue;
    const matches = devices.filter((device) => device.friendly_name.trim().toLowerCase() === wantedName);
    if (matches.length === 1) mappings[reference.id] = matches[0].id;
  }
  return mappings;
}

/**
 * Rewrites a recipe's host, action and step ids through a non-empty mapping, names it after
 * the mapped host when supplied, and forces it off so an imported recipe never acts before
 * the user reviews and enables it.
 */
export function prepareImportedAutomation(
  automation: Automation,
  mapping: Readonly<Record<string, string>>,
  host?: Pick<Device, 'friendly_name'>
): Automation {
  const mapped = cloneAutomation(automation);
  mapped.enabled = false;
  if (host) mapped.friendlyname = host.friendly_name;
  if (mapped.id && mapping[mapped.id]) mapped.id = mapping[mapped.id];
  for (const trigger of mapped.triggers ?? []) {
    for (const action of trigger.actions ?? []) {
      if (isNotifyAction(action)) continue;
      if (action.id && mapping[action.id]) action.id = mapping[action.id];
      if (isStepAction(action)) {
        for (const step of action.steps ?? []) {
          if (step.id && mapping[step.id]) step.id = mapping[step.id];
        }
      }
    }
  }
  return mapped;
}

/** Validation used by import review: host/action targets and their expose names must fit. */
export function validateImportedAutomation(
  automation: Automation,
  lookup: DeviceLookup,
  options: { occupiedIds?: readonly string[]; integrationCatalog?: AutomationSignalCatalog | null } = {}
): Validation {
  return validateAutomation(automation, lookup, {
    requireSource: true,
    checkSourceProperties: true,
    checkActionProperties: true,
    occupiedIds: options.occupiedIds,
    integrationCatalog: options.integrationCatalog,
  });
}
