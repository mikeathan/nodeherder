/*
 * Built-in automation templates (spec 154). Framework-free metadata, capability
 * matching and builders return normal device-automation payloads so the existing
 * editor, validation and save path remain authoritative.
 */
import type { Automation, AutomationTrigger, AutomationTriggerAction, AutomationNotifyAction } from '@/types/automation.type';
import { PublishModes } from '@/types/automation.type';
import type { Device, Expose } from '@/types/device';
import { ExposeCategories, ExposeTypes } from '@/types/device.type';
import type { SelectOption } from '@/types/select.type';
import { formatWithUnit } from '@/utils/units';
import {
  binaryOffValue,
  binaryOnValue,
  exposeSemanticName,
  formatExposeValue,
  isWritable,
  stateExposeOf,
} from './exposes';

export type TemplateSlotKey = 'motion' | 'contact' | 'temperature' | 'button' | 'light';

/** Devices currently chosen for a template's slots. */
export type TemplateSlots = Partial<Record<TemplateSlotKey, Device>>;

/** Provider-supplied parameter values; select fields resolve their first valid option when absent. */
export type TemplateValues = Record<string, unknown>;

export type TemplateSlot = {
  key: TemplateSlotKey;
  label: string;
  help: string;
};

export type TemplateField = {
  key: string;
  kind: 'number' | 'select';
  label: string;
  help?: string;
  defaultValue?: number | string;
  min?: number;
  max?: number;
  step?: number;
  options?: (slots: TemplateSlots) => SelectOption[];
};

export type AutomationTemplate = {
  id: 'motion-light' | 'button-light' | 'sunset-light' | 'door-notify' | 'temperature-alert';
  name: string;
  summary: string;
  /** Slot that becomes the automation's host device (the recipe id). */
  host: TemplateSlotKey;
  slots: readonly TemplateSlotKey[];
  fields?: readonly TemplateField[];
  build: (slots: TemplateSlots, values: TemplateValues) => Automation | null;
};

/** Metadata for each device role a template can request. */
export const TEMPLATE_SLOTS: Record<TemplateSlotKey, TemplateSlot> = {
  motion: {
    key: 'motion',
    label: 'Motion sensor',
    help: 'A device that reports occupancy, presence or motion.',
  },
  contact: {
    key: 'contact',
    label: 'Door or window sensor',
    help: 'A contact sensor that reports open and closed.',
  },
  temperature: {
    key: 'temperature',
    label: 'Temperature sensor',
    help: 'A device that reports a temperature reading.',
  },
  button: {
    key: 'button',
    label: 'Button or remote',
    help: 'A device with button, switch or dial actions.',
  },
  light: {
    key: 'light',
    label: 'Light or smart plug',
    help: 'A device with a writable on/off state.',
  },
};

function exposesOf(device: Device | undefined): Expose[] {
  return device ? Object.values(device.exposes ?? {}) : [];
}

/** Find the preferred binary measurement expose by name/semantic name and ordered aliases. */
function binaryExpose(device: Device | undefined, aliases: readonly string[]): Expose | undefined {
  let best: Expose | undefined;
  let bestRank = Number.POSITIVE_INFINITY;
  for (const expose of exposesOf(device)) {
    if (expose.type !== ExposeTypes.Binary || expose.category === ExposeCategories.Config) continue;
    const names = [expose.name, exposeSemanticName(expose)];
    const rank = aliases.findIndex((alias) => names.includes(alias));
    if (rank >= 0 && rank < bestRank) {
      best = expose;
      bestRank = rank;
    }
  }
  return best;
}

function motionExpose(device: Device | undefined): Expose | undefined {
  return binaryExpose(device, ['occupancy', 'presence', 'motion', 'vibration']);
}

function contactExpose(device: Device | undefined): Expose | undefined {
  return binaryExpose(device, ['contact', 'opening']);
}

function temperatureExpose(device: Device | undefined): Expose | undefined {
  let best: Expose | undefined;
  let bestRank = Number.POSITIVE_INFINITY;
  for (const expose of exposesOf(device)) {
    if (expose.type !== ExposeTypes.Numeric || expose.category === ExposeCategories.Config) continue;
    const names = [expose.name, exposeSemanticName(expose)];
    const rank = ['temperature', 'local_temperature'].findIndex((alias) => names.includes(alias));
    if (rank >= 0 && rank < bestRank) {
      best = expose;
      bestRank = rank;
    }
  }
  return best;
}

function buttonExpose(device: Device | undefined): Expose | undefined {
  return exposesOf(device).find((expose) => {
    if (expose.category === ExposeCategories.Config) return false;
    if (!(expose.name === 'action' || exposeSemanticName(expose) === 'action')) return false;
    return Boolean(expose.values && Object.keys(expose.values).length);
  });
}

function lightExpose(device: Device | undefined): Expose | undefined {
  if (!device) return undefined;
  const namedState = exposesOf(device).find(
    (expose) =>
      (expose.name === 'state' || exposeSemanticName(expose) === 'state') &&
      isWritable(expose) &&
      (expose.type === ExposeTypes.Binary || expose.type === ExposeTypes.Enum) &&
      expose.category === ExposeCategories.Measurement
  );
  return namedState ?? stateExposeOf(device);
}

/** Whether a device offers the capability required by a template slot. */
export function deviceMatchesCapability(device: Device, capability: TemplateSlotKey): boolean {
  switch (capability) {
    case 'motion':
      return Boolean(motionExpose(device));
    case 'contact':
      return Boolean(contactExpose(device));
    case 'temperature':
      return Boolean(temperatureExpose(device));
    case 'button':
      return Boolean(buttonExpose(device));
    case 'light':
      return Boolean(lightExpose(device));
  }
}

/** Label/value options for a selected button device's action expose (empty without a device). */
export function buttonActionOptions(device: Device | undefined): SelectOption[] {
  const expose = buttonExpose(device);
  if (!expose?.values) return [];
  const seen = new Set<string>();
  const options: SelectOption[] = [];
  for (const value of Object.values(expose.values)) {
    if (value === null || value === undefined) continue;
    const key = JSON.stringify(value);
    if (seen.has(key)) continue;
    seen.add(key);
    options.push({ value, label: formatExposeValue(expose, value) });
  }
  return options;
}

/**
 * Devices offered for one template slot. Disabled devices are excluded; the host slot also
 * excludes devices that already own an automation.
 */
export function templateSlotDeviceOptions(
  devices: readonly Device[],
  template: AutomationTemplate,
  slotKey: TemplateSlotKey,
  options: { occupiedIds?: readonly string[]; isDisabled?: (id: string) => boolean } = {}
): Device[] {
  return devices.filter((device) => {
    if (options.isDisabled?.(device.id)) return false;
    if (template.host === slotKey && options.occupiedIds?.includes(device.id)) return false;
    return deviceMatchesCapability(device, slotKey);
  });
}

/** Resolves one template field against the selected slots and user-entered values. */
export function resolveTemplateFieldValue(
  field: TemplateField,
  slots: TemplateSlots,
  values: TemplateValues
): unknown {
  const raw = values[field.key];
  if (field.kind === 'select') {
    const options = field.options?.(slots) ?? [];
    if (options.some((option) => option.value === raw)) return raw;
    return options[0]?.value;
  }
  if (raw === undefined) return field.defaultValue;
  const parsed = typeof raw === 'number' ? raw : Number(raw);
  return raw !== '' && Number.isFinite(parsed) ? parsed : Number.NaN;
}

/** Resolves every field for display and instantiation. */
export function resolveTemplateValues(
  template: AutomationTemplate,
  slots: TemplateSlots,
  values: TemplateValues
): TemplateValues {
  const resolved: TemplateValues = {};
  for (const field of template.fields ?? []) {
    resolved[field.key] = resolveTemplateFieldValue(field, slots, values);
  }
  return resolved;
}

function setAction(deviceId: string, exposeName: string, data: unknown): AutomationTriggerAction {
  return {
    id: deviceId,
    type: 'trigger',
    exposes: [{ name: exposeName, data }],
    publishMode: PublishModes.Batch,
  };
}

function notifyAction(title: string, message: string): AutomationNotifyAction {
  return { id: '', type: 'notify', title, message, priority: 3 };
}

function recipe(host: Device, description: string, triggers: AutomationTrigger[]): Automation {
  return {
    id: host.id,
    type: 'device',
    friendlyname: host.friendly_name,
    description,
    enabled: false,
    schedules: [],
    triggers,
  };
}

function exposeCondition(name: string, value: unknown, equality = '=') {
  return { type: 'expose' as const, name, value, equality };
}

function motionLight(slots: TemplateSlots): Automation | null {
  const sensor = slots.motion;
  const light = slots.light;
  if (!sensor || !light) return null;
  const motion = motionExpose(sensor);
  const state = lightExpose(light);
  if (!motion || !state) return null;
  const on = binaryOnValue(motion);
  const off = binaryOffValue(motion);
  const lightOn = binaryOnValue(state);
  const lightOff = binaryOffValue(state);
  if (on === off || lightOn === lightOff) return null;
  return recipe(sensor, 'Turn a light on while motion is detected and off when it clears.', [
    {
      name: motion.name,
      type: 'deviceTrigger',
      conditions: [exposeCondition(motion.name, on)],
      actions: [setAction(light.id, state.name, lightOn)],
    },
    {
      name: motion.name,
      type: 'deviceTrigger',
      conditions: [exposeCondition(motion.name, off)],
      actions: [setAction(light.id, state.name, lightOff)],
    },
  ]);
}

function buttonLight(slots: TemplateSlots, values: TemplateValues): Automation | null {
  const button = slots.button;
  const light = slots.light;
  if (!button || !light) return null;
  const expose = buttonExpose(button);
  const state = lightExpose(light);
  if (!expose || !state) return null;
  const actionValue = values.actionValue;
  const options = buttonActionOptions(button);
  if (!options.some((option) => option.value === actionValue)) return null;
  const lightOn = binaryOnValue(state);
  return recipe(button, 'Turn a light on from a button or remote action.', [
    {
      name: expose.name,
      type: 'deviceTrigger',
      conditions: [exposeCondition(expose.name, actionValue)],
      actions: [setAction(light.id, state.name, lightOn)],
    },
  ]);
}

function sunsetLight(slots: TemplateSlots): Automation | null {
  const light = slots.light;
  if (!light) return null;
  const state = lightExpose(light);
  if (!state) return null;
  return recipe(light, 'Turn a light on at sunset.', [
    {
      name: 'sunset',
      type: 'sun',
      event: 'sunset',
      offsetMinutes: 0,
      conditions: [],
      actions: [setAction(light.id, state.name, binaryOnValue(state))],
    },
  ]);
}

function doorNotify(slots: TemplateSlots): Automation | null {
  const sensor = slots.contact;
  if (!sensor) return null;
  const contact = contactExpose(sensor);
  if (!contact) return null;
  return recipe(sensor, 'Send a notification when a door or window opens.', [
    {
      name: contact.name,
      type: 'deviceTrigger',
      conditions: [exposeCondition(contact.name, binaryOnValue(contact))],
      actions: [notifyAction('Door or window opened', `${sensor.friendly_name} opened.`)],
    },
  ]);
}

function temperatureAlert(slots: TemplateSlots, values: TemplateValues): Automation | null {
  const sensor = slots.temperature;
  if (!sensor) return null;
  const temperature = temperatureExpose(sensor);
  if (!temperature) return null;
  const threshold = values.threshold;
  if (typeof threshold !== 'number' || !Number.isFinite(threshold)) return null;
  const quantity = formatWithUnit(threshold, temperature.unit?.trim() ?? '', {
    digits: Number.isInteger(threshold) ? 0 : 1,
    spaced: true,
  });
  const message = `Temperature is below ${quantity}.`;
  return recipe(sensor, 'Send a notification when temperature drops below a threshold.', [
    {
      name: temperature.name,
      type: 'deviceTrigger',
      conditions: [exposeCondition(temperature.name, threshold, '<')],
      actions: [notifyAction('Low temperature', message)],
    },
  ]);
}

/** Built-in template gallery; order is the displayed order. */
export const AUTOMATION_TEMPLATES: readonly AutomationTemplate[] = [
  {
    id: 'motion-light',
    name: 'Motion turns a light on',
    summary: 'Turn a light on when motion is detected, and off again when motion clears.',
    host: 'motion',
    slots: ['motion', 'light'],
    build: motionLight,
  },
  {
    id: 'button-light',
    name: 'Button turns on a light',
    summary: 'Turn a light on when a chosen button or dial action happens.',
    host: 'button',
    slots: ['button', 'light'],
    fields: [
      {
        key: 'actionValue',
        kind: 'select',
        label: 'Button action',
        help: 'The button, remote or dial event this automation reacts to.',
        options: (slots) => buttonActionOptions(slots.button),
      },
    ],
    build: buttonLight,
  },
  {
    id: 'sunset-light',
    name: 'Light on at sunset',
    summary: 'Turn a light or smart plug on at sunset using the hub’s location and timezone.',
    host: 'light',
    slots: ['light'],
    build: sunsetLight,
  },
  {
    id: 'door-notify',
    name: 'Door or window opened',
    summary: 'Send a notification when a contact sensor opens.',
    host: 'contact',
    slots: ['contact'],
    build: doorNotify,
  },
  {
    id: 'temperature-alert',
    name: 'Low temperature alert',
    summary: 'Send a notification when a temperature sensor drops below a threshold.',
    host: 'temperature',
    slots: ['temperature'],
    fields: [
      {
        key: 'threshold',
        kind: 'number',
        label: 'Alert when temperature is below',
        help: 'Uses the sensor’s own temperature unit.',
        defaultValue: 5,
        step: 0.5,
      },
    ],
    build: temperatureAlert,
  },
];

/**
 * Builds a concrete, disabled recipe for a template from chosen slot devices and fields.
 *
 * @param template Built-in template.
 * @param slots Selected devices for each required slot.
 * @param values Raw field values; omitted/invalid selects resolve to their first option and
 *   omitted numbers use their default, while invalid numeric input yields null.
 * @returns A valid-shaped device automation or null when slots or values are incomplete.
 */
export function instantiateAutomationTemplate(
  template: AutomationTemplate,
  slots: TemplateSlots,
  values: TemplateValues = {}
): Automation | null {
  for (const slotKey of template.slots) {
    const device = slots[slotKey];
    if (!device || !deviceMatchesCapability(device, slotKey)) return null;
  }
  const resolved = resolveTemplateValues(template, slots, values);
  const automation = template.build(slots, resolved);
  if (!automation || automation.id !== slots[template.host]?.id) return null;
  return automation;
}
