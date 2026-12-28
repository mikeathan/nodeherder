import { describe, expect, test } from '@jest/globals';
import {
  MAX_AUTOMATION_IMPORT_BYTES,
  MAX_AUTOMATION_IMPORT_COUNT,
  createAutomationExport,
  parseAutomationExport,
  serializeAutomations,
  type AutomationExport,
} from '@/services/automation-export';
import type { Automation } from '@/types/automation.type';
import { device } from '../helpers/devices';

const automation = {
  id: 'a1',
  type: 'device',
  friendlyname: 'Hallway',
  description: '',
  enabled: true,
  schedules: [],
  triggers: [
    {
      name: 'action',
      type: 'deviceTrigger',
      conditions: [{ type: 'expose', name: 'action', value: 'press', equality: '=' }],
      actions: [{ id: 'light1', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' }],
    },
  ],
} as unknown as Automation;

const deviceList = [
  device('a1', { friendly_name: 'Hall button' }),
  device('light1', { friendly_name: 'Hall light' }),
  device('unused', { friendly_name: 'Unused' }),
];

describe('automation export', () => {
  test('wraps a versioned envelope with hints only for referenced devices', () => {
    const exported = createAutomationExport([automation], deviceList, new Date('2026-11-25T16:00:00Z'));
    expect(exported).toMatchObject({ version: 2, exportedAt: '2026-11-25T16:00:00.000Z' });
    expect(exported.automations).toHaveLength(1);
    expect(exported.automations[0].id).toBe('a1');
    expect(exported.devices).toEqual([
      { id: 'a1', friendly_name: 'Hall button' },
      { id: 'light1', friendly_name: 'Hall light' },
    ]);
  });

  test('serializes as readable JSON that parses back with device hints', () => {
    const text = serializeAutomations([automation], deviceList, new Date('2026-11-25T16:00:00Z'));
    const parsed = parseAutomationExport(text);
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;
    expect(parsed.bundle.version).toBe(2);
    expect(parsed.bundle.automations[0].friendlyname).toBe('Hallway');
    expect(parsed.bundle.devices[0]).toEqual({ id: 'a1', friendly_name: 'Hall button' });
  });

  test('accepts legacy version 1 exports without device hints', () => {
    const legacy = JSON.stringify({
      version: 1,
      exportedAt: '2026-11-25T16:00:00.000Z',
      automations: [automation],
    });
    const parsed = parseAutomationExport(legacy);
    expect(parsed.ok).toBe(true);
    if (!parsed.ok) return;
    expect(parsed.bundle.version).toBe(1);
    expect(parsed.bundle.devices).toEqual([]);
  });

  test('rejects invalid JSON, versions, dates, lists and oversized files with clear errors', () => {
    expect(parseAutomationExport('{')).toEqual({ ok: false, error: 'That file is not valid JSON.' });
    expect(parseAutomationExport('[]')).toEqual({ ok: false, error: 'That file is not a NodeHerder automation export.' });
    expect(parseAutomationExport(JSON.stringify({ version: 3, exportedAt: '2026-11-25T16:00:00Z', automations: [automation] }))).toEqual({
      ok: false,
      error: 'Unsupported automation export version. Choose a NodeHerder export (version 1 or 2).',
    });
    expect(parseAutomationExport(JSON.stringify({ version: 1, exportedAt: 'not-a-date', automations: [automation] }))).toEqual({
      ok: false,
      error: 'The export is missing a valid export date.',
    });
    expect(parseAutomationExport(JSON.stringify({ version: 1, exportedAt: '2026-11-25T16:00:00Z', automations: [] }))).toEqual({
      ok: false,
      error: 'This export contains no automations.',
    });
    const tooMany = Array.from({ length: MAX_AUTOMATION_IMPORT_COUNT + 1 }, () => automation);
    expect(
      parseAutomationExport(JSON.stringify({ version: 2, exportedAt: '2026-11-25T16:00:00Z', automations: tooMany }))
    ).toEqual({ ok: false, error: `This export contains more than ${MAX_AUTOMATION_IMPORT_COUNT} automations.` });
    expect(parseAutomationExport(' '.repeat(MAX_AUTOMATION_IMPORT_BYTES + 1))).toEqual({
      ok: false,
      error: 'That export is too large (maximum 2 MB).',
    });
    expect(
      parseAutomationExport(
        JSON.stringify({ version: 2, exportedAt: '2026-11-25T16:00:00Z', automations: [automation], devices: [{ id: 1 }] })
      )
    ).toEqual({ ok: false, error: 'The export has an invalid device list.' });
  });

  test('rejects structurally invalid recipes before they reach the store', () => {
    const envelope = (bad: unknown) =>
      JSON.stringify({ version: 2, exportedAt: '2026-11-25T16:00:00Z', automations: [bad], devices: [] } as Partial<AutomationExport>);
    expect(parseAutomationExport(envelope({ ...automation, triggers: 'nope' })).ok).toBe(false);
    expect(
      parseAutomationExport(
        envelope({
          ...automation,
          triggers: [{ ...automation.triggers[0], type: 'mystery' }],
        })
      ).ok
    ).toBe(false);
    expect(
      parseAutomationExport(
        envelope({
          ...automation,
          triggers: [{ ...automation.triggers[0], actions: [{ id: 'light1', type: 'trigger', exposes: 'bad' }] }],
        })
      ).ok
    ).toBe(false);
    expect(
      parseAutomationExport(
        envelope({
          ...automation,
          triggers: [{ ...automation.triggers[0], conditions: [{ type: 'time', timeRange: { startAt: '22:00' } }] }],
        })
      ).ok
    ).toBe(false);
  });
});
