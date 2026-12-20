import {
  applyIntegrationTriggerPatch,
  automationStatusLabel,
  cloneAutomation,
  describeCondition,
  describeTrigger,
  describeTriggerParts,
  enabledRunnableCount,
  isAutomationUnready,
  issuesUnder,
  matchingEventCondition,
  matchingIntegrationCondition,
  newAutomation,
  newIntegrationTrigger,
  parseSunOffsetDraft,
  sameAutomation,
  setDeviceTriggerProperty,
  shouldSyncSunOffsetDraft,
  validateAutomation,
} from '@/domain/automation';
import { Automation, AutomationTrigger } from '@/types/automation.type';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';
import { device, expose } from '../helpers/devices';

const lamp = device('lamp', { friendly_name: 'Desk lamp' }, [
  expose('state', { type: 'binary' as never, access_mode: 'readwrite' as never, values: { on: 'ON', off: 'OFF', toggle: 'TOGGLE' } }),
  expose('brightness', { access_mode: 'readwrite' as never, attributes: { min: 0, max: 254 } }),
]);
const sensor = device('pir', { friendly_name: 'Hall sensor' }, [expose('occupancy', { type: 'binary' as never, values: { on: true, off: false } })]);
const offline = device('plug', { friendly_name: 'Plug', availability: 'offline' as never }, [expose('state')]);
const lookup = (id: string) => [lamp, sensor, offline].find((d) => d.id === id);

const trigger = (partial: Partial<AutomationTrigger> = {}): AutomationTrigger => ({
  name: 'occupancy',
  type: 'deviceTrigger',
  conditions: [{ type: 'expose', name: 'occupancy', value: true, equality: '=' }],
  actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' } as never],
  ...partial,
});
const automation = (triggers: AutomationTrigger[]): Automation => ({
  id: 'pir', friendlyname: 'Hall sensor', type: 'device', description: '', enabled: true, schedules: [], triggers,
});

describe('describeTrigger', () => {
  it('summarises a native toggle as a command, while conditions remain state comparisons', () => {
    const t = trigger({ actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'TOGGLE' }] } as never] });
    const a = automation([t]);
    expect(describeTrigger(a, t, lookup)).toContain('then set Desk lamp state to Toggle.');
    expect(describeCondition({ ...a, id: 'lamp' }, { type: 'expose', name: 'state', equality: '=', value: 'TOGGLE' }, lookup)).toBe('state = Unknown');
    expect(sameAutomation(a, cloneAutomation(a))).toBe(true);
    expect(validateAutomation(a, lookup).errors).toEqual([]);
  });

  it('summarises a device trigger as a sentence and folds its matching event condition', () => {
    const a = automation([trigger()]);
    expect(describeTrigger(a, a.triggers[0], lookup)).toBe('When Hall sensor occupancy is Detected, then set Desk lamp state to On.');
  });

  it('keeps additional conditions in the IF clause after folding the event condition', () => {
    const t = trigger({
      conditions: [
        { type: 'expose', name: 'occupancy', value: true, equality: '=' },
        { type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } },
      ],
    });
    expect(describeTrigger(automation([t]), t, lookup)).toBe(
      'When Hall sensor occupancy is Detected, if the time is between 22:00 and 06:00 (overnight), then set Desk lamp state to On.'
    );
  });

  it('describes time conditions and delays', () => {
    const t = trigger({
      conditions: [{ type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } }],
      actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'brightness', data: 127 }], publishMode: 'batch', delay: { value: 5, unit: 'seconds' } } as never],
    });
    expect(describeTrigger(automation([t]), t, lookup)).toBe('When Hall sensor occupancy changes, if the time is between 22:00 and 06:00 (overnight), then set Desk lamp brightness to 50 % after 5 seconds.');
  });

  it('handles empty states', () => {
    const a = automation([]);
    expect(describeTrigger(a, undefined, lookup)).toBe('No triggers yet.');
    expect(describeTrigger(a, trigger({ conditions: [], actions: [] }), lookup)).toMatch(/, then …\.$/);
  });
});

describe('describeTriggerParts', () => {
  it('splits a matching expose condition and action into compact WHEN/THEN parts', () => {
    const t = trigger();
    const a = automation([t]);
    expect(describeTriggerParts(a, t, lookup)).toEqual({
      when: 'occupancy = Detected',
      then: 'Desk lamp · state to On',
    });
    // The editor's full sentence folds the matching condition for the same trigger.
    expect(describeTrigger(a, t, lookup)).toBe(
      'When Hall sensor occupancy is Detected, then set Desk lamp state to On.'
    );
  });

  it('keeps non-matching conditions and action delays explicit', () => {
    const t = trigger({
      conditions: [{ type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } }],
      actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'brightness', data: 127 }], publishMode: 'batch', delay: { value: 5, unit: 'seconds' } } as never],
    });
    expect(describeTriggerParts(automation([t]), t, lookup)).toEqual({
      when: 'occupancy changes if the time is between 22:00 and 06:00 (overnight)',
      then: 'Desk lamp · brightness to 50 % after 5 seconds',
    });
  });

  it('folds a matching event condition while keeping extra compact conditions', () => {
    const t = trigger({
      conditions: [
        { type: 'expose', name: 'occupancy', value: true, equality: '=' },
        { type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } },
      ],
    });
    expect(describeTriggerParts(automation([t]), t, lookup).when).toBe(
      'occupancy = Detected if the time is between 22:00 and 06:00 (overnight)'
    );
  });

  it('handles missing triggers, missing conditions and missing actions', () => {
    const a = automation([]);
    expect(describeTriggerParts(a, undefined, lookup)).toEqual({ when: 'No triggers yet', then: '' });
    const bare = trigger({ conditions: [], actions: [] });
    expect(describeTriggerParts(a, bare, lookup)).toEqual({ when: 'occupancy changes', then: '…' });
  });

  it('omits a repeated same-device target and joins multiple actions', () => {
    const t = trigger({
      name: 'occupancy',
      conditions: [{ type: 'expose', name: 'occupancy', value: true, equality: '=' }],
      actions: [
        { id: 'pir', type: 'trigger', exposes: [{ name: 'occupancy', data: false }], publishMode: 'batch' } as never,
        { id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'OFF' }], publishMode: 'batch' } as never,
      ],
    });
    const a = { ...automation([t]), friendlyname: 'Night motion' };
    expect(describeTriggerParts(a, t, lookup)).toEqual({
      when: 'occupancy = Detected',
      then: 'occupancy to Clear, then Desk lamp · state to Off',
    });
  });

  it('keeps sun offsets, step formulas, preset cycling and notify text', () => {
    const sun = {
      name: 'sunset',
      type: 'sun' as const,
      event: 'sunset' as const,
      offsetMinutes: 15,
      conditions: [],
      actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' } as never],
    };
    expect(describeTriggerParts(automation([sun]), sun, lookup)).toEqual({
      when: 'the sun sets, 15 minutes later',
      then: 'Desk lamp · state to On',
    });

    const step = trigger({
      actions: [{ id: 'lamp', type: 'step', property: 'brightness', data: 0.5, steps: [{ id: 'lamp', property: 'brightness', operator: '+' }, { id: 'pir', property: 'action_time', operator: '*' }] } as never],
    });
    expect(describeTriggerParts(automation([step]), step, lookup).then).toBe(
      'Desk lamp · brightness to brightness + (action time × 0.5)'
    );

    const preset = trigger({ actions: [{ id: 'lamp', type: 'preset', property: 'mode' } as never] });
    expect(describeTriggerParts(automation([preset]), preset, lookup).then).toBe('Desk lamp · cycle mode presets');

    const notify = trigger({ actions: [{ id: '', type: 'notify', title: 'Lamp on', message: 'The lamp turned on', priority: 4 } as never] });
    expect(describeTriggerParts(automation([notify]), notify, lookup).then).toBe('send a notification “Lamp on”');
  });
});

describe('event-first device trigger helpers', () => {
  it('finds the first expose condition matching the trigger property', () => {
    const first = { type: 'expose' as const, name: 'occupancy', value: true, equality: '=' };
    const duplicate = { type: 'expose' as const, name: 'occupancy', value: false, equality: '=' };
    const t = trigger({ conditions: [{ type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } }, first, duplicate] });
    const match = matchingEventCondition(t);
    expect(match).toEqual({ index: 1, condition: first });
    // Existing recipes with no matching condition (or an empty property) keep their legacy form.
    expect(matchingEventCondition(trigger({ conditions: [] }))).toBeUndefined();
    expect(matchingEventCondition(trigger({ name: '', conditions: [first] }))).toBeUndefined();
    expect(matchingEventCondition(trigger({ conditions: [{ type: 'expose', name: 'lux', value: 10, equality: '=' }] }))).toBeUndefined();
  });

  it('adds a matching expose condition when a property is chosen on an empty trigger', () => {
    const t = newAutomation({ id: 'pir', friendly_name: 'Hall sensor' }).triggers[0];
    setDeviceTriggerProperty(t, 'occupancy');
    expect(t.name).toBe('occupancy');
    expect(t.conditions).toEqual([{ type: 'expose', name: 'occupancy', value: null, equality: '=' }]);
  });

  it('updates an existing matching condition in place without disturbing other conditions', () => {
    const t = trigger({
      name: 'occupancy',
      conditions: [
        { type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } },
        { type: 'expose', name: 'occupancy', value: true, equality: '=' },
        { type: 'expose', name: 'lux', value: 10, equality: '<' },
      ],
    });
    setDeviceTriggerProperty(t, 'contact');
    expect(t.name).toBe('contact');
    expect(t.conditions).toEqual([
      { type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } },
      { type: 'expose', name: 'contact', value: null, equality: '=' },
      { type: 'expose', name: 'lux', value: 10, equality: '<' },
    ]);
  });

  it('keeps legacy conditions when no condition matches the trigger property', () => {
    const t = trigger({
      name: 'occupancy',
      conditions: [{ type: 'expose', name: 'lux', value: 10, equality: '<' }],
    });
    setDeviceTriggerProperty(t, 'contact');
    expect(t.name).toBe('contact');
    expect(t.conditions).toEqual([{ type: 'expose', name: 'lux', value: 10, equality: '<' }]);
    setDeviceTriggerProperty(t, '');
    expect(t.name).toBe('');
    expect(t.conditions).toHaveLength(1);
  });

  it('reuses an existing condition on the new property instead of creating a duplicate', () => {
    const t = trigger({
      name: 'occupancy',
      conditions: [
        { type: 'expose', name: 'lux', value: 10, equality: '<' },
        { type: 'expose', name: 'occupancy', value: true, equality: '=' },
      ],
    });
    setDeviceTriggerProperty(t, 'lux');
    expect(t.name).toBe('lux');
    expect(t.conditions).toEqual([
      { type: 'expose', name: 'lux', value: 10, equality: '<' },
      { type: 'expose', name: 'occupancy', value: true, equality: '=' },
    ]);
    expect(matchingEventCondition(t)).toMatchObject({ index: 0, condition: { name: 'lux', equality: '<', value: 10 } });
  });

  it('does not rename or remove conditions when the property is cleared', () => {
    const t = trigger({
      name: 'occupancy',
      conditions: [{ type: 'expose', name: 'occupancy', value: true, equality: '=' }],
    });
    setDeviceTriggerProperty(t, '');
    expect(t.name).toBe('');
    expect(t.conditions).toEqual([{ type: 'expose', name: 'occupancy', value: true, equality: '=' }]);
    expect(matchingEventCondition(t)).toBeUndefined();
  });
});

describe('validateAutomation', () => {
  it('accepts a complete automation', () => {
    expect(validateAutomation(automation([trigger()]), lookup)).toEqual({ errors: [], warnings: [] });
  });

  it('treats no wait as valid and explains zero in the delay error', () => {
    const withDelay = (value: number): AutomationTrigger => trigger({
      actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], delay: { value, unit: 'seconds' } } as never],
    });
    expect(validateAutomation(automation([withDelay(0)]), lookup).errors).toEqual([]);
    const errors = validateAutomation(automation([withDelay(-1)]), lookup).errors;
    expect(errors.find((e) => e.path === 'triggers.0.actions.0.delay.value')?.message)
      .toBe('Enter a wait of 0 or more; 0 means no wait.');
  });

  it('reports field errors with dot paths', () => {
    const t = trigger({
      name: '',
      conditions: [{ type: 'time', timeRange: { startAt: '25:00', endAt: '' } }, { type: 'expose', name: 'occupancy', value: '', equality: '=' }],
      actions: [
        { id: '', type: 'trigger', exposes: [] } as never,
        { id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: null }], delay: { value: -1, unit: 'seconds' } } as never,
        { id: 'lamp', type: 'step', property: '', steps: [], data: 'x' } as never,
        { id: 'lamp', type: 'preset', property: '' } as never,
      ],
    });
    const paths = validateAutomation(automation([t]), lookup).errors.map((e) => e.path);
    expect(paths).toEqual([
      'triggers.0.name',
      'triggers.0.conditions.0.timeRange.startAt',
      'triggers.0.conditions.0.timeRange.endAt',
      'triggers.0.conditions.1.value',
      'triggers.0.actions.0.id',
      'triggers.0.actions.1.exposes.0.data',
      'triggers.0.actions.1.delay.value',
      'triggers.0.actions.2.property',
      'triggers.0.actions.2.data',
      'triggers.0.actions.2.steps',
      'triggers.0.actions.3.property',
    ]);
  });

  it('warns about no triggers, missing conditions, offline targets and loops', () => {
    expect(validateAutomation(automation([]), lookup).warnings.map((w) => w.path)).toEqual(['triggers']);
    const t = trigger({
      conditions: [],
      actions: [
        { id: 'plug', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }] } as never,
        { id: 'pir', type: 'trigger', exposes: [{ name: 'occupancy', data: false }] } as never,
      ],
    });
    const { errors, warnings } = validateAutomation(automation([t]), lookup);
    expect(errors).toEqual([]);
    expect(warnings.map((w) => w.path)).toEqual(['triggers.0', 'triggers.0.actions.0', 'triggers.0.actions.1']);
  });

  it('treats a trigger without a type as a device trigger (legacy payloads)', () => {
    const t = { ...trigger({ conditions: [] }), type: undefined } as unknown as AutomationTrigger;
    expect(validateAutomation(automation([t]), lookup).warnings.map((w) => w.path)).toContain('triggers.0');
  });

  it('flags actions targeting removed devices', () => {
    const t = trigger({ actions: [{ id: 'gone', type: 'preset', property: 'mode' } as never] });
    expect(validateAutomation(automation([t]), lookup).errors).toEqual([{ path: 'triggers.0.actions.0.id', message: 'This device no longer exists.' }]);
  });

  it('requires a replacement source for an orphaned recipe', () => {
    const orphan = { ...automation([trigger()]), id: 'gone', status: 'missing-device' as const };
    expect(validateAutomation(orphan, lookup, { requireSource: true }).errors)
      .toContainEqual({ path: 'id', message: 'Choose a replacement device for this automation.' });
    expect(validateAutomation({ ...orphan, id: 'pir' }, lookup, { requireSource: true }).errors).toEqual([]);
  });

  it('checks trigger and condition names against the selected source', () => {
    const t = trigger({ name: 'unknown', conditions: [{ type: 'expose', name: 'other', value: true, equality: '=' }] });
    const errors = validateAutomation(automation([t]), lookup, { checkSourceProperties: true }).errors;
    expect(errors.map((e) => e.path)).toEqual(['triggers.0.name', 'triggers.0.conditions.0.name']);
  });

  it('rejects a replacement source that already has an automation', () => {
    expect(validateAutomation(automation([trigger()]), lookup, { occupiedIds: ['pir'] }).errors)
      .toContainEqual({ path: 'id', message: 'This device already has an automation.' });
  });
});

describe('inventory presentation helpers', () => {
  it('identifies unready inventory rows and counts only runnable enabled automations', () => {
    const ready = { ...automation([trigger()]), enabled: true };
    const missing = { ...automation([trigger()]), enabled: true, status: 'missing-device' as const };
    const unavailable = { ...automation([trigger()]), enabled: true, status: 'unavailable' as const };
    const disabled = { ...automation([trigger()]), enabled: false };
    expect(isAutomationUnready(ready)).toBe(false);
    expect(isAutomationUnready(missing)).toBe(true);
    expect(isAutomationUnready(unavailable)).toBe(true);
    expect(automationStatusLabel(missing)).toBe('Device missing');
    expect(automationStatusLabel(unavailable)).toBe('Unavailable');
    expect(enabledRunnableCount([ready, missing, unavailable, disabled])).toBe(1);
  });
});

describe('issuesUnder', () => {
  it('matches the path and its children only', () => {
    const issues = [{ path: 'triggers.1', message: 'a' }, { path: 'triggers.1.name', message: 'b' }, { path: 'triggers.10', message: 'c' }];
    expect(issuesUnder(issues, 'triggers.1').map((i) => i.message)).toEqual(['a', 'b']);
  });
});

describe('new automations', () => {
  it('starts with one empty device trigger and is disabled', () => {
    const a = newAutomation({ id: 'pir', friendly_name: 'Hall sensor' });
    expect(a).toEqual({ id: 'pir', friendlyname: 'Hall sensor', type: 'device', description: '', enabled: false, schedules: [], triggers: [{ name: '', type: 'deviceTrigger', conditions: [], actions: [] }] });
  });

  it('clones without sharing state and compares by payload', () => {
    const a = automation([trigger()]);
    const b = cloneAutomation(a);
    expect(sameAutomation(a, b)).toBe(true);
    b.triggers[0].conditions = [];
    expect(sameAutomation(a, b)).toBe(false);
    expect(a.triggers[0].conditions).toHaveLength(1);
  });
});

describe('step actions', () => {
  it('describe the backend formula, innermost step last', () => {
    const t = trigger({
      actions: [{ id: 'lamp', type: 'step', property: 'brightness', data: 0.5, steps: [{ id: 'lamp', property: 'brightness', operator: '+' }, { id: 'pir', property: 'action_time', operator: '*' }] } as never],
    });
    expect(describeTrigger(automation([t]), t, lookup)).toBe('When Hall sensor occupancy is Detected, then set Desk lamp brightness to brightness + (action time × 0.5).');
  });
});

describe('sun triggers (spec 104)', () => {
  const sunTrigger = (partial: Partial<AutomationTrigger> = {}): AutomationTrigger => ({
    name: 'sunset',
    type: 'sun',
    event: 'sunset',
    offsetMinutes: 15,
    conditions: [],
    actions: [{ id: 'lamp', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' } as never],
    ...partial,
  });

  it('summarises the event and offset in plain language', () => {
    const t = sunTrigger();
    expect(describeTrigger(automation([t]), t, lookup)).toBe('When the sun sets, 15 minutes later, then set Desk lamp state to On.');
    expect(describeTrigger(automation([t]), sunTrigger({ event: 'dawn', name: 'dawn', offsetMinutes: -30 }), lookup)).toContain(
      'When civil dawn begins (first light), 30 minutes earlier, then'
    );
    expect(describeTrigger(automation([t]), sunTrigger({ event: 'sunrise', name: 'sunrise', offsetMinutes: 0 }), lookup)).toContain(
      'When the sun rises, then'
    );
  });

  it('validates event and offset without requiring a device property name', () => {
    expect(validateAutomation(automation([sunTrigger()]), lookup).errors).toEqual([]);
    const badEvent = validateAutomation(automation([sunTrigger({ event: 'noon' as never })]), lookup);
    expect(badEvent.errors).toEqual(expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.event' })]));
    const badOffset = validateAutomation(automation([sunTrigger({ offsetMinutes: 721 })]), lookup);
    expect(badOffset.errors).toEqual(expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.offsetMinutes' })]));
    // No conditions on a sun trigger is fine (the timer is the primary input):
    // no "run by hand only" warning may appear.
    expect(validateAutomation(automation([sunTrigger()]), lookup).warnings).toEqual([]);
  });
});

describe('sun offset draft (spec 104 review N1)', () => {
  it('parses typed text without coercing incomplete input', () => {
    expect(parseSunOffsetDraft('-30')).toBe(-30);
    expect(parseSunOffsetDraft(' 15 ')).toBe(15);
    expect(parseSunOffsetDraft('')).toBeNaN();
    expect(parseSunOffsetDraft('-')).toBeNaN();
    expect(parseSunOffsetDraft('1e')).toBeNaN();
  });

  it('never overwrites the draft while the user types a non-finite value', () => {
    // Typing "-" yields NaN; the draft must survive so the minus is kept.
    expect(shouldSyncSunOffsetDraft('-', Number.NaN)).toBe(false);
    // A complete "-30" agrees with the parsed value: no rewrite needed.
    expect(shouldSyncSunOffsetDraft('-30', -30)).toBe(false);
    // An external change (reload, another tab) does replace the draft.
    expect(shouldSyncSunOffsetDraft('15', -30)).toBe(true);
    expect(shouldSyncSunOffsetDraft('15', undefined)).toBe(true);
  });
});

describe('notify actions (spec 105)', () => {
  const notifyTrigger = (action: object): AutomationTrigger =>
    trigger({ actions: [action] as never });

  it('summarises the notification title as a request, never confirmed delivery', () => {
    const t = notifyTrigger({ id: '', type: 'notify', title: 'Lamp on', message: 'The lamp turned on', priority: 4 });
    expect(describeTrigger(automation([t]), t, lookup)).toContain('then send a notification “Lamp on”.');
  });

  it('validates message, title and priority without a device target', () => {
    const valid = notifyTrigger({ id: '', type: 'notify', title: '', message: 'Hello', priority: 3 });
    expect(validateAutomation(automation([valid]), lookup).errors).toEqual([]);
    // Priority 0 is the hub's unset/default and stays valid (spec 105).
    const unset = notifyTrigger({ id: '', type: 'notify', title: '', message: 'Hello', priority: 0 });
    expect(validateAutomation(automation([unset]), lookup).errors).toEqual([]);
    const empty = validateAutomation(automation([notifyTrigger({ id: '', type: 'notify', title: '', message: '', priority: 3 })]), lookup);
    expect(empty.errors).toEqual(expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.actions.0.message' })]));
    const badPriority = validateAutomation(
      automation([notifyTrigger({ id: '', type: 'notify', title: '', message: 'x', priority: 9 })]),
      lookup
    );
    expect(badPriority.errors).toEqual(expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.actions.0.priority' })]));
  });
});

test('button automation accepts only an explicit null action payload', () => {
  const button = device('button', { provider: 'esphome' }, [expose('restart', { type: 'button' as never, access_mode: 'write' as never, attributes: { label: 'Restart' } })]);
  const find = (id: string) => id === button.id ? button : lookup(id);
  const t = trigger({ actions: [{ id: button.id, type: 'trigger', exposes: [{ name: 'restart', data: null }] } as never] });
  const a = automation([t]);
  expect(validateAutomation(a, find).errors).toEqual([]);
  expect(describeTrigger(a, t, find)).toContain('run Restart');
  (t.actions[0] as { exposes: { data: unknown }[] }).exposes[0].data = 'press';
  expect(validateAutomation(a, find).errors).toEqual(expect.arrayContaining([expect.objectContaining({ message: 'Button actions must have no value.' })]));
});


describe('integration triggers, conditions and notification values (spec 131)', () => {
  const integrationCatalog: AutomationSignalCatalog = {
    instances: [
      {
        id: 'inst-air',
        name: 'Home air',
        providerKey: 'air_quality/open_meteo',
        capability: 'air_quality/v1',
        enabled: true,
        status: 'ready',
        freshness: 'fresh',
        updatedAt: '2026-12-19T12:00:00Z',
        signals: [
          {
            id: 'category',
            label: 'Air quality category',
            kind: 'enum',
            options: [
              { value: 'good', label: 'Good' },
              { value: 'poor', label: 'Poor' },
            ],
            available: true,
            value: { kind: 'enum', text: 'poor' },
          },
          {
            id: 'index',
            label: 'Air quality index',
            kind: 'number',
            unit: 'AQI',
            options: [],
            available: true,
            value: { kind: 'number', number: 72 },
          },
          {
            id: 'highest_severity',
            label: 'Highest alert severity',
            kind: 'enum',
            ordered: true,
            options: [
              { value: 'minor', label: 'Minor', rank: 1 },
              { value: 'severe', label: 'Severe', rank: 3 },
              { value: 'unknown', label: 'Unknown' },
            ],
            available: true,
            value: { kind: 'enum', text: 'severe' },
          },
        ],
      },
    ],
  };
  const notify = {
    id: '',
    type: 'notify' as const,
    title: 'Air alert',
    message: 'Air is {{integration:inst-air:category}}',
    priority: 3,
  };
  const configuredIntegrationTrigger = (): AutomationTrigger => {
    const t = newIntegrationTrigger();
    t.actions = [notify];
    return applyIntegrationTriggerPatch(t, { instanceId: 'inst-air', signal: 'category', equality: '=', value: 'poor' });
  };

  it('builds a stable composite name and matching inline condition', () => {
    const t = configuredIntegrationTrigger();
    expect(t).toMatchObject({
      type: 'integration',
      instanceId: 'inst-air',
      signal: 'category',
      name: 'inst-air/category',
    });
    expect(matchingIntegrationCondition(t)).toMatchObject({
      index: 0,
      condition: { type: 'integration', instanceId: 'inst-air', signal: 'category', equality: '=', value: 'poor' },
    });
  });

  it('summarises integration WHEN and IF clauses with names and units', () => {
    const t = configuredIntegrationTrigger();
    t.conditions.push({ type: 'integration', instanceId: 'inst-air', signal: 'index', equality: '>=', value: 80 });
    expect(describeTrigger(automation([t]), t, lookup, integrationCatalog)).toBe(
      'When integration “Home air” air quality category is Poor, if integration “Home air” air quality index is at least 80 AQI, then send a notification “Air alert”.'
    );
    expect(describeTriggerParts(automation([t]), t, lookup, integrationCatalog)).toEqual({
      when: 'integration “Home air” air quality category is Poor if integration “Home air” air quality index is at least 80 AQI',
      then: 'send a notification “Air alert”',
    });
    expect(describeCondition(automation([t]), t.conditions[0], lookup, integrationCatalog)).toBe(
      'integration “Home air” air quality category is Poor'
    );
    expect(describeCondition(automation([t]), t.conditions[1], lookup, integrationCatalog)).toBe(
      'integration “Home air” air quality index is at least 80 AQI'
    );
  });

  it('describes ordered enums and falls back to stable ids without a catalog', () => {
    const t = newIntegrationTrigger();
    applyIntegrationTriggerPatch(t, { instanceId: 'inst-air', signal: 'highest_severity', equality: '>=', value: 'severe' });
    expect(describeTriggerParts(automation([t]), t, lookup, integrationCatalog).when).toBe(
      'integration “Home air” highest alert severity is at least Severe'
    );
    const noCatalog = newIntegrationTrigger('inst-air', 'category');
    expect(describeTriggerParts(automation([noCatalog]), noCatalog, lookup).when).toBe(
      'integration “inst-air” category changes'
    );
    expect(describeTrigger(automation([noCatalog]), noCatalog, lookup)).toBe(
      'When integration “inst-air” category changes, then ….'
    );
  });

  it('updates source and comparison in place while preserving other conditions', () => {
    const t = configuredIntegrationTrigger();
    t.conditions.unshift({ type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } });
    applyIntegrationTriggerPatch(t, { instanceId: 'inst-air', signal: 'category', equality: '=', value: 'good' });
    expect(t.conditions).toHaveLength(2);
    expect(t.conditions[1]).toEqual({
      type: 'integration', instanceId: 'inst-air', signal: 'category', equality: '=', value: 'good',
    });
    expect(t.conditions[0]).toEqual({ type: 'time', timeRange: { startAt: '22:00', endAt: '06:00' } });
    applyIntegrationTriggerPatch(t, { instanceId: 'inst-air', signal: 'index', equality: '>=', value: 50 });
    expect(t.name).toBe('inst-air/index');
    expect(t.conditions[1]).toMatchObject({ signal: 'index', equality: '>=', value: 50 });
    expect(t.conditions).toHaveLength(2);
    applyIntegrationTriggerPatch(t, { instanceId: 'inst-air', signal: '', equality: '=', value: null });
    expect(t.name).toBe('');
    expect(t.conditions).toHaveLength(1);
    expect(matchingIntegrationCondition(t)).toBeUndefined();
  });

  it('validates integration references, operators, targets and placeholders', () => {
    const valid = automation([configuredIntegrationTrigger()]);
    expect(validateAutomation(valid, lookup, { integrationCatalog }).errors).toEqual([]);
    expect(validateAutomation(valid, lookup).errors).toEqual([]);

    const noInstance = automation([newIntegrationTrigger()]);
    expect(validateAutomation(noInstance, lookup, { integrationCatalog }).errors).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: 'triggers.0.instanceId' }),
        expect.objectContaining({ path: 'triggers.0.signal' }),
      ])
    );

    const missingSource = configuredIntegrationTrigger();
    missingSource.instanceId = 'removed';
    missingSource.name = 'removed/category';
    const missing = validateAutomation(automation([missingSource]), lookup, { integrationCatalog });
    expect(missing.errors).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: 'triggers.0.instanceId', message: 'This integration is no longer available.' }),
    ]));

    const badCondition = configuredIntegrationTrigger();
    badCondition.conditions.push({
      type: 'integration', instanceId: 'inst-air', signal: 'category', equality: '>=', value: 'poor',
    });
    const conditionErrors = validateAutomation(automation([badCondition]), lookup, { integrationCatalog }).errors;
    expect(conditionErrors).toEqual(expect.arrayContaining([
      expect.objectContaining({ path: 'triggers.0.conditions.1.value' }),
    ]));

    const badPlaceholder = configuredIntegrationTrigger();
    badPlaceholder.actions = [{ ...notify, message: 'Air is {{integration:inst-air:removed}}' }];
    expect(validateAutomation(automation([badPlaceholder]), lookup, { integrationCatalog }).errors).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ path: 'triggers.0.actions.0.message', message: 'This integration signal is no longer available.' }),
      ])
    );
    const brokenTemplate = configuredIntegrationTrigger();
    brokenTemplate.actions = [{ ...notify, title: 'Air {{integration:inst-air:category', message: 'plain' }];
    expect(validateAutomation(automation([brokenTemplate]), lookup, { integrationCatalog }).errors).toEqual(
      expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.actions.0.title' })])
    );
    // Malformed syntax is rejected even before the catalog loads.
    expect(validateAutomation(automation([brokenTemplate]), lookup).errors).toEqual(
      expect.arrayContaining([expect.objectContaining({ path: 'triggers.0.actions.0.title' })])
    );
  });

  it('keeps existing device and sun validation unchanged', () => {
    const deviceAutomation = automation([trigger()]);
    expect(validateAutomation(deviceAutomation, lookup, { integrationCatalog }).errors).toEqual([]);
    const sun = {
      name: 'sunset', type: 'sun' as const, event: 'sunset' as const, offsetMinutes: 0,
      conditions: [], actions: [notify],
    } as AutomationTrigger;
    expect(validateAutomation(automation([sun]), lookup, { integrationCatalog }).errors).toEqual([]);
  });
});
