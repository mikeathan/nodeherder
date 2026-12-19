import {
  automationPayload,
  createActionFromType,
  createConditionFromType,
  EditableAutomationTrigger,
  isNotifyAction,
  isValid,
} from '@/contracts/automations';
import { Automation, AutomationNotifyAction, AutomationTrigger, AutomationTriggerAction } from '@/types/automation.type';

describe('automationPayload', () => {
  const recipe = (delay?: AutomationTriggerAction['delay']): Automation => ({
    id: 'dial', friendlyname: 'Test dial', type: 'device', description: '', enabled: true, schedules: [],
    triggers: [{ name: 'action', type: 'deviceTrigger', conditions: [], actions: [{
      ...createActionFromType('trigger'), id: 'light', type: 'trigger',
      exposes: [{ name: 'state', data: 'TOGGLE' }, { name: 'brightness', data: 0 }], delay,
    }] }],
  });

  // Spec 025 AC-06: the intentional exception to spec 007 AC-14's exact-payload rule.
  it('omits a zero wait, preserving native commands and the local draft', () => {
    const a = recipe({ unit: 'minutes', value: 0 });
    const before = JSON.stringify(a);
    const payload = automationPayload(a);
    expect(payload.triggers[0].actions[0]).not.toHaveProperty('delay');
    expect((payload.triggers[0].actions[0] as AutomationTriggerAction).exposes).toEqual([
      { name: 'state', data: 'TOGGLE' }, { name: 'brightness', data: 0 },
    ]);
    expect(JSON.stringify(a)).toBe(before);
  });

  it.each([undefined, { unit: 'seconds' as const, value: 5 }, { unit: 'hours' as const, value: 1 }])(
    'preserves valid existing payload bytes for delay %p', (delay) => {
      const a = recipe(delay);
      expect(JSON.stringify(automationPayload(a))).toBe(JSON.stringify(a));
    }
  );

  it('does not echo inventory-only status or issue to the hub', () => {
    const payload = automationPayload({ ...recipe(), status: 'missing-device', issue: 'source gone' });
    expect(payload).not.toHaveProperty('status');
    expect(payload).not.toHaveProperty('issue');
  });
});

describe('notify actions and sun triggers (specs 104–105)', () => {
  it('creates a notify action with no target device and default priority', () => {
    const action = createActionFromType('notify');
    expect(action).toEqual({ id: '', type: 'notify', title: '', message: '', priority: 3 });
    expect(isNotifyAction(action)).toBe(true);
    expect(isNotifyAction({ ...action, type: 'trigger' } as never)).toBe(false);
  });

  it('counts notify actions as valid without a device id', () => {
    const trigger: AutomationTrigger = {
      name: 'state',
      type: 'deviceTrigger',
      conditions: [],
      actions: [createActionFromType('notify')],
    };
    expect(isValid(trigger)).toBe(true);
    const deviceAction = { ...(createActionFromType('notify') as AutomationNotifyAction), type: 'trigger' as const };
    expect(isValid({ ...trigger, actions: [deviceAction as never] })).toBe(false);
  });

  it('preserves sun fields when wrapping a trigger for editing', () => {
    const sun: AutomationTrigger = {
      name: 'dusk',
      type: 'sun',
      event: 'dusk',
      offsetMinutes: -20,
      conditions: [],
      actions: [],
    };
    const editable = EditableAutomationTrigger.createFrom(sun);
    expect(editable.type).toBe('sun');
    expect(editable.event).toBe('dusk');
    expect(editable.offsetMinutes).toBe(-20);
  });

  it('creates and round-trips integration recipe fields without altering existing recipes', () => {
    expect(createConditionFromType('integration')).toEqual({
      type: 'integration', instanceId: '', signal: '', equality: '=', value: null,
    });
    const integration: AutomationTrigger = {
      name: 'inst-air/category',
      type: 'integration',
      instanceId: 'inst-air',
      signal: 'category',
      conditions: [{ type: 'integration', instanceId: 'inst-air', signal: 'category', equality: '=', value: 'poor' }],
      actions: [{ ...createActionFromType('notify'), title: 'Air', message: 'Air is {{integration:inst-air:category}}' }],
    };
    const editable = EditableAutomationTrigger.createFrom(integration);
    expect(editable).toMatchObject({ type: 'integration', instanceId: 'inst-air', signal: 'category' });
    const base: Automation = {
      id: 'host', friendlyname: 'Hall', type: 'device', description: '', enabled: true, schedules: [],
      triggers: [integration],
    };
    expect(automationPayload(base).triggers[0]).toEqual(integration);
    expect(isValid(integration)).toBe(true);
  });
});
