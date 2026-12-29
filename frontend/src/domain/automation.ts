/*
 * Automation editor logic (spec 007 US-04, AC-10…AC-15). Framework-free.
 * Paths use dot notation into the automation payload, e.g. "triggers.0.actions.1.id",
 * so the editor can attach messages to the exact field.
 */
import { Device, Expose } from '@/types/device';
import { ExposeAccessModes } from '@/types/device.type';
import {
  Automation,
  AutomationAction,
  AutomationCondition,
  AutomationStepAction,
  AutomationTrigger,
  ExposeCondition,
  IntegrationCondition,
  SunEventType,
  SunEventTypes,
  isExposeCondition,
  isIntegrationCondition,
  isIntegrationTrigger,
  isSunTrigger,
  isTimeCondition,
} from '@/types/automation.type';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';
import {
  findIntegrationSignalMatch,
  formatIntegrationTarget,
  integrationComparatorLabel,
  integrationTriggerName,
  validateIntegrationTarget,
  validateIntegrationTemplate,
} from './integration-signals';
import {
  DeviceAutomation,
  isNotifyAction,
  isPresetCyclingAction,
  isStepAction,
  isTriggerAction,
} from '@/contracts/automations';
import { exposeDisplayLabel, exposeLabel, formatExposeCommandValue, formatExposeValue } from './exposes';

export type DeviceLookup = (id: string) => Device | undefined;
export type Issue = { path: string; message: string };
export type Validation = { errors: Issue[]; warnings: Issue[] };

/** Extra checks used when editing an orphan or re-targeting its host (spec 107). */
export type ValidationOptions = {
  /** Require the recipe's id to resolve to a current host device. */
  requireSource?: boolean;
  /** Verify device-trigger and expose-condition names against the host exposes. */
  checkSourceProperties?: boolean;
  /** Ids that already own an automation; the edited id is excluded by the caller. */
  occupiedIds?: readonly string[];
  /** Sanitized integration catalog once loaded; absent skips only reference-specific checks. */
  integrationCatalog?: AutomationSignalCatalog | null;
  /** Verify action, step and preset exposes exist and are writable on mapped targets. */
  checkActionProperties?: boolean;
};

const HH_MM = /^([01]\d|2[0-3]):[0-5]\d$/;
const blank = (v: unknown) => v === null || v === undefined || v === '';

const valueText = (device: Device | undefined, exposeName: string, value: unknown, command = false): string => {
  const e: Expose | undefined = device?.exposes[exposeName];
  if (blank(value)) return '…';
  return e ? (command ? formatExposeCommandValue(e, value) : formatExposeValue(e, value)) : String(value);
};
const lower = (name: string) => (name ? exposeLabel(name).toLowerCase() : '…');

/**
 * Describes one condition in plain language. Integration conditions use the loaded catalog for
 * instance/signal labels and units; absent references fall back to stable ids for correction.
 */
export function describeCondition(
  automation: Automation,
  c: AutomationCondition,
  lookup: DeviceLookup,
  catalog?: AutomationSignalCatalog | null
): string {
  if (isIntegrationCondition(c)) {
    const match = findIntegrationSignalMatch(catalog, c.instanceId, c.signal);
    const instance = match?.instance.name ?? (c.instanceId || 'Integration');
    const signal = match?.signal.label ?? (c.signal || 'signal');
    return `integration “${instance}” ${signal.toLowerCase()} ${integrationComparatorLabel(c.equality)} ${formatIntegrationTarget(match?.signal, c.value)}`;
  }
  if (isTimeCondition(c)) {
    const { startAt, endAt } = c.timeRange;
    const overnight = startAt && endAt && startAt > endAt ? ' (overnight)' : '';
    return `the time is between ${startAt || '…'} and ${endAt || '…'}${overnight}`;
  }
  if (isExposeCondition(c)) {
    return `${lower(c.name)} ${c.equality} ${valueText(lookup(automation.id), c.name, c.value)}`;
  }
  return 'an unknown condition';
}

const OPERATOR_SYMBOL: Record<string, string> = { '+': '+', '-': '−', '*': '×' };

/**
 * Step actions compute property = step0 op0 (step1 op1 (… amount)), evaluated from the last
 * step (backend operations.go stepOperation.CreatePayload).
 */
export function stepFormula(a: AutomationStepAction): string {
  let acc = blank(a.data) ? '…' : String(a.data);
  for (let i = a.steps.length - 1; i >= 0; i--) {
    const step = a.steps[i];
    const inner = i === a.steps.length - 1 ? acc : `(${acc})`;
    acc = `${lower(step.property)} ${OPERATOR_SYMBOL[step.operator] ?? step.operator} ${inner}`;
  }
  return acc;
}

/** Describes requested device actions as text, including stateless buttons; never implies confirmed execution. */
export function describeAction(a: AutomationAction, lookup: DeviceLookup): string {
  const device = a.id ? lookup(a.id) : undefined;
  const target = device?.friendly_name ?? (a.id ? a.id : '…');
  if (isTriggerAction(a)) {
    const describeValue = (row: { name: string; data: unknown }): string => {
      const entity = device?.exposes[row.name];
      if (entity?.type === 'button') return `run ${exposeDisplayLabel(entity)}`;
      return `${lower(row.name)} to ${valueText(device, row.name, row.data, true)}`;
    };
    const values = a.exposes.length ? a.exposes.map(describeValue).join(', ') : '…';
    const wait = a.delay && a.delay.value > 0 ? ` after ${a.delay.value} ${a.delay.unit}` : '';
    return `set ${target} ${values}${wait}`;
  }
  if (isStepAction(a)) return `set ${target} ${lower(a.property)} to ${stepFormula(a)}`;
  if (isPresetCyclingAction(a)) return `cycle ${target} ${lower(a.property)} presets`;
  // Notify text is user-authored; describe it as requested, never as confirmed delivery.
  if (isNotifyAction(a)) return a.title ? `send a notification “${a.title}”` : 'send a notification';
  return 'do something unknown';
}

/** Plain-language WHEN clause for sun events (spec 104); dawn/dusk are civil twilight. */
export function describeSunEvent(event: SunEventType | undefined): string {
  switch (event) {
    case 'sunrise':
      return 'the sun rises';
    case 'sunset':
      return 'the sun sets';
    case 'dawn':
      return 'civil dawn begins (first light)';
    case 'dusk':
      return 'civil dusk falls (last light)';
    default:
      return 'the sun event';
  }
}

/**
 * Parses the sun-offset draft. Blank text and incomplete input ("-", "1e")
 * yield NaN so domain validation reports the problem instead of silently
 * coerced values; a valid entry yields the signed number of minutes.
 */
export function parseSunOffsetDraft(raw: string): number {
  const trimmed = raw.trim();
  return trimmed === '' ? Number.NaN : Number(trimmed);
}

/**
 * Whether an external offset value must replace the user's draft text.
 * Non-finite values never overwrite it: the user is mid-keystroke (for
 * example a lone "-"), and writing NaN into a number input clears it.
 */
export function shouldSyncSunOffsetDraft(draft: string, value: number | undefined): boolean {
  if (value === undefined) return true;
  if (!Number.isFinite(value)) return false;
  return parseSunOffsetDraft(draft) !== value;
}

const sunOffsetText = (offset: number | undefined): string => {
  const minutes = offset ?? 0;
  if (minutes === 0) return '';
  const unit = Math.abs(minutes) === 1 ? 'minute' : 'minutes';
  return minutes > 0 ? `, ${minutes} ${unit} later` : `, ${Math.abs(minutes)} ${unit} earlier`;
};

const EVENT_COMPARISON_WORDS: Record<string, string> = {
  '=': 'is',
  '<': 'is below',
  '<=': 'is at most',
  '>': 'is above',
  '>=': 'is at least',
};

/**
 * Sentence summary shown on the editor rule summary and used by tests (AC-10). Text only
 * (FE-05). A device trigger's matching event condition is folded into the WHEN clause so
 * the value is stated once; other conditions remain in the IF clause. Sun triggers select
 * by timer, never by device payload (spec 104 ADR-001).
 */
export function describeTrigger(
  automation: Automation,
  t: AutomationTrigger | undefined,
  lookup: DeviceLookup,
  catalog?: AutomationSignalCatalog | null
): string {
  if (!t) return 'No triggers yet.';
  const source = lookup(automation.id)?.friendly_name ?? automation.friendlyname;
  const event = isSunTrigger(t) || isIntegrationTrigger(t) ? undefined : matchingEventCondition(t);
  let when: string;
  let conditions = t.conditions;
  if (isIntegrationTrigger(t)) {
    const match = findIntegrationSignalMatch(catalog, t.instanceId ?? '', t.signal ?? '');
    const instance = match?.instance.name ?? (t.instanceId || 'Integration');
    const signal = match?.signal.label ?? (t.signal || 'signal');
    const eventMatch = matchingIntegrationCondition(t);
    if (eventMatch) {
      when = `When integration “${instance}” ${signal.toLowerCase()} ${integrationComparatorLabel(eventMatch.condition.equality)} ${formatIntegrationTarget(match?.signal, eventMatch.condition.value)}`;
      conditions = t.conditions.filter((_, index) => index !== eventMatch.index);
    } else {
      when = `When integration “${instance}” ${signal.toLowerCase()} changes`;
    }
  } else if (isSunTrigger(t)) {
    when = `When ${describeSunEvent(t.event)}${sunOffsetText(t.offsetMinutes)}`;
  } else if (event) {
    const comparator = EVENT_COMPARISON_WORDS[event.condition.equality] ?? event.condition.equality;
    when = `When ${source} ${lower(event.condition.name)} ${comparator} ${valueText(lookup(automation.id), event.condition.name, event.condition.value)}`;
    conditions = t.conditions.filter((_, index) => index !== event.index);
  } else {
    when = `When ${source} ${lower(t.name)} changes`;
  }
  const ifs = conditions.length
    ? `, if ${conditions.map((c) => describeCondition(automation, c, lookup, catalog)).join(' and ')}`
    : '';
  const thens = t.actions.length ? `, then ${t.actions.map((a) => describeAction(a, lookup)).join(', then ')}` : ', then …';
  return `${when}${ifs}${thens}.`;
}

/** Compact WHEN/THEN text for automation list cards; empty `then` when there is no trigger. */
export type AutomationTriggerParts = { when: string; then: string };

/** Formats an action for a list card, keeping the target explicit unless it is the automation's own device. */
function describeActionCompact(automation: Automation, a: AutomationAction, lookup: DeviceLookup): string {
  const device = a.id ? lookup(a.id) : undefined;
  const target = device?.friendly_name ?? (a.id ? a.id : '…');
  // Compare ids: friendly names can be changed or duplicated while the source device
  // identity is what makes the card title and target the same thing.
  const targetPrefix = a.id && a.id === automation.id ? '' : `${target} · `;
  if (isNotifyAction(a)) return a.title ? `send a notification “${a.title}”` : 'send a notification';
  if (isTriggerAction(a)) {
    const describeValue = (row: { name: string; data: unknown }): string => {
      const entity = device?.exposes[row.name];
      if (entity?.type === 'button') return `run ${exposeDisplayLabel(entity)}`;
      return `${lower(row.name)} to ${valueText(device, row.name, row.data, true)}`;
    };
    const values = a.exposes.length ? a.exposes.map(describeValue).join(', ') : '…';
    const wait = a.delay && a.delay.value > 0 ? ` after ${a.delay.value} ${a.delay.unit}` : '';
    return `${targetPrefix}${values}${wait}`;
  }
  if (isStepAction(a)) return `${targetPrefix}${lower(a.property)} to ${stepFormula(a)}`;
  if (isPresetCyclingAction(a)) return `${targetPrefix}cycle ${lower(a.property)} presets`;
  return 'do something unknown';
}

/**
 * Compact WHEN/THEN summary for list cards. Uses the same condition and value
 * formatting as the editor sentence but drops repeated trigger property names and
 * the leading "set target" wording; a matching expose condition becomes the leading
 * WHEN clause with any remaining conditions after it. The full sentence remains
 * available through `describeTrigger`.
 */
export function describeTriggerParts(
  automation: Automation,
  t: AutomationTrigger | undefined,
  lookup: DeviceLookup,
  catalog?: AutomationSignalCatalog | null
): AutomationTriggerParts {
  if (!t) return { when: 'No triggers yet', then: '' };
  if (isIntegrationTrigger(t)) {
    const match = findIntegrationSignalMatch(catalog, t.instanceId ?? '', t.signal ?? '');
    const instance = match?.instance.name ?? (t.instanceId || 'Integration');
    const signal = match?.signal.label ?? (t.signal || 'signal');
    const event = matchingIntegrationCondition(t);
    const base = event
      ? `integration “${instance}” ${signal.toLowerCase()} ${integrationComparatorLabel(event.condition.equality)} ${formatIntegrationTarget(match?.signal, event.condition.value)}`
      : `integration “${instance}” ${signal.toLowerCase()} changes`;
    const otherConditions = event ? t.conditions.filter((_, index) => index !== event.index) : t.conditions;
    const conditions = otherConditions.map((c) => describeCondition(automation, c, lookup, catalog));
    const when = conditions.length ? `${base} if ${conditions.join(' and ')}` : base;
    const then = t.actions.length ? t.actions.map((a) => describeActionCompact(automation, a, lookup)).join(', then ') : '…';
    return { when, then };
  }
  if (isSunTrigger(t)) {
    const base = `${describeSunEvent(t.event)}${sunOffsetText(t.offsetMinutes)}`;
    const conditions = t.conditions.map((c) => describeCondition(automation, c, lookup, catalog));
    const when = conditions.length ? `${base}, if ${conditions.join(' and ')}` : base;
    const then = t.actions.length ? t.actions.map((a) => describeActionCompact(automation, a, lookup)).join(', then ') : '…';
    return { when, then };
  }
  const event = matchingEventCondition(t);
  const otherConditions = event
    ? t.conditions.filter((_, index) => index !== event.index)
    : t.conditions;
  const conditions = otherConditions.map((c) => describeCondition(automation, c, lookup, catalog));
  const base = event ? describeCondition(automation, event.condition, lookup) : `${lower(t.name)} changes`;
  const when = !conditions.length ? base : `${base} if ${conditions.join(' and ')}`;
  const then = t.actions.length ? t.actions.map((a) => describeActionCompact(automation, a, lookup)).join(', then ') : '…';
  return { when, then };
}

/**
 * Locates the expose condition that represents a device trigger's event value:
 * the first condition whose property equals the trigger property. Empty trigger
 * names never match. Returned objects are live references into the trigger so the
 * editor can update the condition in place; callers must not call this on load and
 * write the result back.
 *
 * @param trigger Device trigger to inspect.
 * @returns The matching condition, its array index and reference, or undefined for
 * legacy triggers whose conditions cover different properties.
 */
export function matchingEventCondition(trigger: AutomationTrigger): { condition: ExposeCondition; index: number } | undefined {
  if (!trigger.name) return undefined;
  const index = trigger.conditions.findIndex((condition) => isExposeCondition(condition) && condition.name === trigger.name);
  if (index < 0) return undefined;
  return { index, condition: trigger.conditions[index] as ExposeCondition };
}

/**
 * Locates the integration condition representing an integration trigger's WHEN comparison.
 * Matches by shown instance and signal ids; returned references stay live for in-place edits.
 *
 * @param trigger Trigger to inspect.
 * @returns Matching condition with its array index, or undefined when absent/incomplete.
 */
export function matchingIntegrationCondition(
  trigger: AutomationTrigger
): { condition: IntegrationCondition; index: number } | undefined {
  if (!isIntegrationTrigger(trigger) || !trigger.instanceId || !trigger.signal) return undefined;
  const index = trigger.conditions.findIndex(
    (condition) =>
      isIntegrationCondition(condition) &&
      condition.instanceId === trigger.instanceId &&
      condition.signal === trigger.signal
  );
  if (index < 0) return undefined;
  return { index, condition: trigger.conditions[index] as IntegrationCondition };
}

/** Partial patch emitted by the shared integration signal fields. */
export type IntegrationSignalPatch = {
  instanceId?: string;
  signal?: string;
  equality?: string;
  value?: string | number | null;
};

/**
 * Applies a signal/field patch to an integration trigger, keeping its stable composite name and
 * inline WHEN condition aligned. Incomplete sources remove the matching condition; selecting a
 * complete source creates/updates it in place without disturbing other conditions.
 *
 * @param trigger Integration trigger being edited (mutated in place).
 * @param patch Field values from the shared integration signal controls.
 * @returns The same trigger for convenient chaining in tests.
 */
export function applyIntegrationTriggerPatch(
  trigger: AutomationTrigger,
  patch: IntegrationSignalPatch
): AutomationTrigger {
  if (!isIntegrationTrigger(trigger)) return trigger;
  const previous = matchingIntegrationCondition(trigger);
  const oldInstance = trigger.instanceId ?? '';
  const oldSignal = trigger.signal ?? '';
  const instanceId = patch.instanceId ?? oldInstance;
  const signal = patch.signal ?? oldSignal;
  const sourceChanged = instanceId !== oldInstance || signal !== oldSignal;
  trigger.instanceId = instanceId;
  trigger.signal = signal;
  trigger.name = integrationTriggerName(instanceId, signal);
  if (!instanceId || !signal) {
    if (previous) trigger.conditions.splice(previous.index, 1);
    return trigger;
  }
  if (previous) {
    previous.condition.instanceId = instanceId;
    previous.condition.signal = signal;
    if (patch.equality !== undefined) previous.condition.equality = patch.equality;
    else if (sourceChanged) previous.condition.equality = '=';
    if (Object.prototype.hasOwnProperty.call(patch, 'value')) previous.condition.value = patch.value ?? null;
    else if (sourceChanged) previous.condition.value = null;
    return trigger;
  }
  trigger.conditions.push({
    type: 'integration',
    instanceId,
    signal,
    equality: patch.equality ?? '=',
    value: Object.prototype.hasOwnProperty.call(patch, 'value') ? patch.value ?? null : null,
  } as IntegrationCondition);
  return trigger;
}

/**
 * Aligns a device trigger's primary property with its event-value condition after
 * an explicit user edit. If a condition already exists for the new property, it
 * becomes the event condition without creating a duplicate; the previous matching
 * condition (if any) stays as an unrelated condition. Otherwise an existing
 * matching condition is renamed/reset in place (preserving condition order). With
 * no matching or target condition, a new expose condition is appended only when
 * the trigger has no conditions at all; legacy triggers with other conditions keep
 * them and keep "changes" semantics. Clearing the property never renames or
 * removes conditions.
 *
 * @param trigger Device trigger being edited (mutated in place).
 * @param property Newly selected expose name, or empty when cleared.
 * @returns The trigger that was mutated, for convenient chaining in tests.
 */
export function setDeviceTriggerProperty(trigger: AutomationTrigger, property: string): AutomationTrigger {
  if (trigger.name === property) return trigger;
  const previous = matchingEventCondition(trigger);
  trigger.name = property;
  if (!property) return trigger;
  const targetExists = trigger.conditions.some((condition) => isExposeCondition(condition) && condition.name === property);
  if (targetExists) return trigger;
  if (previous) {
    previous.condition.name = property;
    previous.condition.equality = '=';
    previous.condition.value = null;
    return trigger;
  }
  if (!trigger.conditions.length) {
    trigger.conditions.push({ type: 'expose', name: property, value: null, equality: '=' } as ExposeCondition);
  }
  return trigger;
}

/** Whether an inventory entry cannot execute (spec 107). */
export function isAutomationUnready(a: Automation): boolean {
  return a.status === 'missing-device' || a.status === 'unavailable';
}

/** Short status label for an inventory row. */
export function automationStatusLabel(a: Automation): string {
  return a.status === 'missing-device' ? 'Device missing' : 'Unavailable';
}

/** Count automations that are both enabled and runnable. */
export function enabledRunnableCount(automations: readonly Automation[]): number {
  return automations.filter((a) => a.enabled && !isAutomationUnready(a)).length;
}

/** Validates editor payloads against current targets, including null-only stateless buttons; returns field errors without mutation. */
export function validateAutomation(a: Automation, lookup: DeviceLookup, options: ValidationOptions = {}): Validation {
  const errors: Issue[] = [];
  const warnings: Issue[] = [];
  const err = (path: string, message: string) => errors.push({ path, message });
  const warn = (path: string, message: string) => warnings.push({ path, message });
  const source = lookup(a.id);
  const catalog = options.integrationCatalog ?? null;

  if (options.requireSource && !source) {
    err('id', 'Choose a replacement device for this automation.');
  }
  if (options.occupiedIds?.includes(a.id)) {
    err('id', 'This device already has an automation.');
  }

  if (!a.triggers.length) warn('triggers', 'This automation has no triggers, so it never runs.');
  a.triggers.forEach((t, i) => {
    const tp = `triggers.${i}`;
    if (isIntegrationTrigger(t)) {
      if (!t.instanceId) err(`${tp}.instanceId`, 'Choose an integration.');
      else if (catalog && !catalog.instances.some((entry) => entry.id === t.instanceId)) {
        err(`${tp}.instanceId`, 'This integration is no longer available.');
      }
      if (!t.signal) err(`${tp}.signal`, 'Choose a signal.');
      else if (catalog && t.instanceId && catalog.instances.some((entry) => entry.id === t.instanceId)) {
        const match = findIntegrationSignalMatch(catalog, t.instanceId, t.signal);
        if (!match) err(`${tp}.signal`, 'This integration signal is no longer available.');
      }
      if (t.instanceId && t.signal && t.name !== integrationTriggerName(t.instanceId, t.signal)) {
        err(`${tp}.name`, 'This trigger reference is inconsistent. Choose the signal again.');
      }
    } else if (isSunTrigger(t)) {
      // Sun triggers start from the hub's computed solar instant (spec 104);
      // no device property is involved, so no property-name requirement.
      if (!t.event || !SunEventTypes.includes(t.event)) err(`${tp}.event`, 'Choose a sun event.');
      const offset = t.offsetMinutes ?? 0;
      if (!Number.isInteger(offset) || offset < -720 || offset > 720) {
        err(`${tp}.offsetMinutes`, 'Enter an offset between −720 and 720 minutes.');
      }
    } else if (!t.name) {
      err(`${tp}.name`, 'Choose which property starts this trigger.');
    } else if (options.checkSourceProperties && source && !source.exposes[t.name]) {
      err(`${tp}.name`, 'This property is not available on the selected device.');
    }
    if (t.conditions.length === 0 && !isSunTrigger(t) && !isIntegrationTrigger(t)) {
      // backend/internal/automations/trigger.go: device-triggered runs without conditions are blocked
      warn(tp, 'No conditions yet: the hub will only run this trigger when you run it by hand.');
    }
    t.conditions.forEach((c, j) => {
      const cp = `${tp}.conditions.${j}`;
      if (isTimeCondition(c)) {
        if (!HH_MM.test(c.timeRange.startAt)) err(`${cp}.timeRange.startAt`, 'Enter a start time.');
        if (!HH_MM.test(c.timeRange.endAt)) err(`${cp}.timeRange.endAt`, 'Enter an end time.');
      } else if (isExposeCondition(c)) {
        if (!c.name) err(`${cp}.name`, 'Choose a property to compare.');
        else if (options.checkSourceProperties && source && !source.exposes[c.name]) {
          err(`${cp}.name`, 'This property is not available on the selected device.');
        } else if (blank(c.value)) err(`${cp}.value`, 'Choose a value to compare with.');
      } else if (isIntegrationCondition(c)) {
        if (!c.instanceId) err(`${cp}.instanceId`, 'Choose an integration.');
        if (!c.signal) err(`${cp}.signal`, 'Choose a signal.');
        if (catalog && c.instanceId) {
          const match = findIntegrationSignalMatch(catalog, c.instanceId, c.signal);
          if (!catalog.instances.some((entry) => entry.id === c.instanceId)) {
            err(`${cp}.instanceId`, 'This integration is no longer available.');
          } else if (c.signal && !match) {
            err(`${cp}.signal`, 'This integration signal is no longer available.');
          } else if (match) {
            const targetError = validateIntegrationTarget(match.signal, c.equality, c.value);
            if (targetError) err(`${cp}.value`, targetError);
          }
        } else if (!catalog && blank(c.value)) {
          err(`${cp}.value`, 'Choose a value to compare with.');
        }
      }
    });
    if (!t.actions.length) err(`${tp}.actions`, 'Add at least one action.');
    t.actions.forEach((x, k) => {
      const ap = `${tp}.actions.${k}`;
      if (isNotifyAction(x)) {
        // Notify actions target the hub channel, not a device (spec 105).
        // Priority 0 is the hub's "unset = default" and stays valid here;
        // lengths count code points, matching the hub's rune bounds.
        if (!x.message?.trim()) err(`${ap}.message`, 'Write the notification message.');
        else if ([...x.message].length > 1000) err(`${ap}.message`, 'Keep the message to 1000 characters or fewer.');
        if ([...(x.title ?? '')].length > 120) err(`${ap}.title`, 'Keep the title to 120 characters or fewer.');
        const messageTemplate = validateIntegrationTemplate(x.message ?? '', catalog);
        if (messageTemplate && x.message?.trim()) err(`${ap}.message`, messageTemplate);
        const titleTemplate = validateIntegrationTemplate(x.title ?? '', catalog);
        if (titleTemplate) err(`${ap}.title`, titleTemplate);
        if (!Number.isInteger(x.priority) || x.priority < 0 || x.priority > 5) {
          err(`${ap}.priority`, 'Choose a priority.');
        }
        return;
      }
      if (!x.id) return err(`${ap}.id`, 'Choose a device to control.');
      const target = lookup(x.id);
      if (!target) err(`${ap}.id`, 'This device no longer exists.');
      else if (target.availability === 'offline') warn(ap, `${target.friendly_name} is offline; commands fail until it reconnects.`);
      if (isTriggerAction(x)) {
        if (!x.exposes.length) err(`${ap}.exposes`, 'Add a value to set.');
        x.exposes.forEach((row, n) => {
          if (!row.name) {
            err(`${ap}.exposes.${n}.name`, 'Choose a property.');
            return;
          }
          const expose = target?.exposes[row.name];
          if (options.checkActionProperties && target) {
            if (!expose) err(`${ap}.exposes.${n}.name`, 'This property is not available on the selected device.');
            else if (expose.access_mode === ExposeAccessModes.Read) {
              err(`${ap}.exposes.${n}.name`, 'This property is read-only on the selected device.');
            }
          }
          if (expose?.type === 'button') {
            if (row.data !== null) err(`${ap}.exposes.${n}.data`, 'Button actions must have no value.');
          } else if (blank(row.data)) err(`${ap}.exposes.${n}.data`, 'Enter a value.');
          if (x.id === a.id && row.name === t.name) warn(ap, 'This sets the property that starts the trigger. The hub prevents loops, but check it is intended.');
        });
        if (x.delay && (!Number.isFinite(x.delay.value) || x.delay.value < 0)) err(`${ap}.delay.value`, 'Enter a wait of 0 or more; 0 means no wait.');
      } else if (isStepAction(x)) {
        if (!x.property) err(`${ap}.property`, 'Choose a number property.');
        else if (options.checkActionProperties && target) {
          const expose = target.exposes[x.property];
          if (!expose) err(`${ap}.property`, 'This property is not available on the selected device.');
          else if (expose.access_mode === ExposeAccessModes.Read) {
            err(`${ap}.property`, 'This property is read-only on the selected device.');
          }
        }
        // the hub reads the amount as a JSON number (operations.go), never a string
        if (typeof x.data !== 'number' || !Number.isFinite(x.data)) err(`${ap}.data`, 'Enter an amount.');
        if (!x.steps.length) err(`${ap}.steps`, 'Add at least one step.');
        x.steps.forEach((step, n) => {
          if (!step.id || !step.property) err(`${ap}.steps.${n}`, 'Choose the device and value for this step.');
          else if (options.checkActionProperties) {
            const stepTarget = lookup(step.id);
            if (!stepTarget) err(`${ap}.steps.${n}.id`, 'This device no longer exists.');
            else if (!stepTarget.exposes[step.property]) {
              err(`${ap}.steps.${n}.property`, 'This property is not available on the selected device.');
            }
          }
        });
      } else if (isPresetCyclingAction(x)) {
        if (!x.property) err(`${ap}.property`, 'Choose a property with presets.');
        else if (options.checkActionProperties && target) {
          const expose = target.exposes[x.property];
          if (!expose) err(`${ap}.property`, 'This property is not available on the selected device.');
          else if (expose.access_mode === ExposeAccessModes.Read) {
            err(`${ap}.property`, 'This property is read-only on the selected device.');
          }
        }
      }
    });
  });
  return { errors, warnings };
}

export const issuesUnder = (issues: Issue[], prefix: string): Issue[] =>
  issues.filter((x) => x.path === prefix || x.path.startsWith(`${prefix}.`));

/** A new, empty automation for a device (automations are keyed by the device that triggers them). */
export function newAutomation(device: Pick<Device, 'id' | 'friendly_name'>): Automation {
  const a = new DeviceAutomation();
  a.id = device.id;
  a.friendlyname = device.friendly_name;
  return { ...a, triggers: [newTrigger()] };
}

/** A new device-property trigger (the hub's original trigger kind). */
export function newTrigger(): AutomationTrigger {
  return { name: '', type: 'deviceTrigger', conditions: [], actions: [] };
}

/** A new sun trigger defaulting to sunset (spec 104); name mirrors the event for manual runs. */
export function newSunTrigger(event: SunEventType = 'sunset'): AutomationTrigger {
  return { name: event, type: 'sun', event, offsetMinutes: 0, conditions: [], actions: [] };
}

/** A new integration trigger with an empty source (spec 131). */
export function newIntegrationTrigger(instanceId = '', signal = ''): AutomationTrigger {
  return {
    name: integrationTriggerName(instanceId, signal),
    type: 'integration',
    instanceId,
    signal,
    conditions: [],
    actions: [],
  };
}

/** Deep copy through JSON, which is exactly what is sent to the hub. */
export const cloneAutomation = (a: Automation): Automation => JSON.parse(JSON.stringify(a));
export const sameAutomation = (a: Automation, b: Automation): boolean => JSON.stringify(a) === JSON.stringify(b);
