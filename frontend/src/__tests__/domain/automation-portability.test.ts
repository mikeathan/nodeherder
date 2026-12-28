import { describe, expect, test } from '@jest/globals';
import type { Automation } from '@/types/automation.type';
import {
  automationDeviceReferences,
  collectAutomationDeviceReferences,
  prepareImportedAutomation,
  suggestImportedDeviceMappings,
  validateImportedAutomation,
} from '@/domain/automation-portability';
import { device, expose } from '../helpers/devices';

const button = device('button', { friendly_name: 'Hall button' }, [
  expose('action', { type: 'enum' as never, values: { 0: 'press' } }),
]);
const lamp = device('lamp', { friendly_name: 'Hall lamp' }, [
  expose('state', { type: 'binary' as never, access_mode: 'readwrite' as never, values: { on: 'ON', off: 'OFF' } }),
]);
const dial = device('dial', { friendly_name: 'Dimmer dial' }, [
  expose('action', { type: 'enum' as never, values: { 0: 'turn' } }),
  expose('brightness', { access_mode: 'readwrite' as never }),
]);
const readingOnly = device('sensor', { friendly_name: 'Sensor' }, [expose('temperature', { unit: '°C' })]);
const devices = [button, lamp, dial, readingOnly];
const lookup = (id: string) => devices.find((item) => item.id === id);

function automation(overrides: Partial<Automation> = {}): Automation {
  return {
    id: 'old-button',
    type: 'device',
    friendlyname: 'Old button',
    description: '',
    enabled: true,
    schedules: [],
    triggers: [
      {
        name: 'action',
        type: 'deviceTrigger',
        conditions: [{ type: 'expose', name: 'action', value: 'press', equality: '=' }],
        actions: [
          { id: 'old-lamp', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' } as never,
          {
            id: 'old-dial',
            type: 'step',
            property: 'brightness',
            data: 10,
            steps: [{ id: 'old-sensor', property: 'temperature', operator: '+' }],
          } as never,
          { id: '', type: 'notify', title: 'Done', message: 'Rule ran', priority: 3 } as never,
        ],
      },
    ],
    ...overrides,
  };
}

describe('automation device references', () => {
  test('covers host, action and step ids with roles and skips notify actions', () => {
    expect(automationDeviceReferences(automation())).toEqual([
      { id: 'old-button', roles: ['source'] },
      { id: 'old-lamp', roles: ['target'] },
      { id: 'old-dial', roles: ['target'] },
      { id: 'old-sensor', roles: ['target'] },
    ]);
  });

  test('merges unique references across multiple automations', () => {
    const second = automation({ id: 'old-lamp' });
    expect(collectAutomationDeviceReferences([automation(), second]).map((ref) => ref.id)).toEqual([
      'old-button',
      'old-lamp',
      'old-dial',
      'old-sensor',
    ]);
    expect(collectAutomationDeviceReferences([automation(), second])[1].roles).toEqual(['target', 'source']);
  });
});

describe('import device mapping', () => {
  test('suggests same ids first, then unique friendly-name matches only', () => {
    const references = [
      { id: 'old-button', roles: ['source'] as const },
      { id: 'old-lamp', roles: ['target'] as const },
      { id: 'duplicate-name', roles: ['target'] as const },
      { id: 'unknown', roles: ['target'] as const },
    ];
    const ambiguous = [
      ...devices,
      device('lamp-a', { friendly_name: 'Shared' }),
      device('lamp-b', { friendly_name: 'Shared' }),
    ];
    const mapping = suggestImportedDeviceMappings(
      references.map((ref) => ({ id: ref.id, roles: [...ref.roles] })),
      [
        { id: 'old-lamp', friendly_name: ' hall lamp ' },
        { id: 'duplicate-name', friendly_name: 'shared' },
      ],
      ambiguous
    );
    expect(mapping).toEqual({ 'old-lamp': 'lamp' });
    // Same id always wins even when another device shares the friendly name.
    const byId = suggestImportedDeviceMappings(
      [{ id: 'button', roles: ['source'] }],
      [{ id: 'old-button', friendly_name: 'Hall button' }],
      devices
    );
    expect(byId).toEqual({ button: 'button' });
  });

  test('remaps host, actions and steps, names the host and forces the recipe off', () => {
    const original = automation();
    const mapped = prepareImportedAutomation(
      original,
      {
        'old-button': 'button',
        'old-lamp': 'lamp',
        'old-dial': 'dial',
        'old-sensor': 'sensor',
      },
      lookup('button')
    );
    expect(mapped.id).toBe('button');
    expect(mapped.friendlyname).toBe('Hall button');
    expect(mapped.enabled).toBe(false);
    expect(mapped.triggers[0].actions[0].id).toBe('lamp');
    expect(mapped.triggers[0].actions[1].id).toBe('dial');
    expect((mapped.triggers[0].actions[1] as { steps: { id: string }[] }).steps[0].id).toBe('sensor');
    expect(original.id).toBe('old-button');
    expect(original.enabled).toBe(true);
  });
});

describe('import validation', () => {
  const mapping = {
    'old-button': 'button',
    'old-lamp': 'lamp',
    'old-dial': 'dial',
    'old-sensor': 'sensor',
  };
  const prepared = prepareImportedAutomation(automation(), mapping, lookup('button'));

  test('accepts a fully mapped recipe with compatible exposes', () => {
    expect(validateImportedAutomation(prepared, lookup).errors).toEqual([]);
  });

  test('reports missing host, unavailable exposes, read-only targets and occupied hosts', () => {
    const missingHost = validateImportedAutomation(automation(), lookup);
    expect(missingHost.errors.map((issue) => issue.message)).toContain('Choose a replacement device for this automation.');

    const readOnly = automation({
      id: 'button',
      friendlyname: 'Hall button',
      triggers: [
        {
          name: 'action',
          type: 'deviceTrigger',
          conditions: [{ type: 'expose', name: 'action', value: 'press', equality: '=' }],
          actions: [{ id: 'sensor', type: 'trigger', exposes: [{ name: 'missing', data: 1 }], publishMode: 'batch' } as never],
        },
      ],
    });
    const missingExpose = validateImportedAutomation(readOnly, lookup).errors.map((issue) => issue.message);
    expect(missingExpose).toContain('This property is not available on the selected device.');

    const readOnlyAction = automation({
      id: 'button',
      friendlyname: 'Hall button',
      triggers: [
        {
          name: 'action',
          type: 'deviceTrigger',
          conditions: [{ type: 'expose', name: 'action', value: 'press', equality: '=' }],
          actions: [{ id: 'sensor', type: 'trigger', exposes: [{ name: 'temperature', data: 20 }], publishMode: 'batch' } as never],
        },
      ],
    });
    expect(validateImportedAutomation(readOnlyAction, lookup).errors.map((issue) => issue.message)).toContain(
      'This property is read-only on the selected device.'
    );

    expect(validateImportedAutomation(prepared, lookup, { occupiedIds: ['button'] }).errors.map((issue) => issue.message)).toContain(
      'This device already has an automation.'
    );

    const readOnlyStep = automation({
      id: 'button',
      friendlyname: 'Hall button',
      triggers: [
        {
          name: 'action',
          type: 'deviceTrigger',
          conditions: [{ type: 'expose', name: 'action', value: 'press', equality: '=' }],
          actions: [
            {
              id: 'sensor',
              type: 'step',
              property: 'temperature',
              data: 1,
              steps: [{ id: 'sensor', property: 'temperature', operator: '+' }],
            } as never,
            { id: 'sensor', type: 'preset', property: 'temperature' } as never,
          ],
        },
      ],
    });
    const readOnlyErrors = validateImportedAutomation(readOnlyStep, lookup).errors;
    expect(readOnlyErrors.filter((issue) => issue.message === 'This property is read-only on the selected device.')).toHaveLength(2);
  });
});
