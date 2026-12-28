import { describe, expect, test } from '@jest/globals';
import {
  AUTOMATION_TEMPLATES,
  buttonActionOptions,
  deviceMatchesCapability,
  instantiateAutomationTemplate,
  templateSlotDeviceOptions,
  type AutomationTemplate,
} from '@/domain/automation-templates';
import { validateAutomation } from '@/domain/automation';
import type { Device } from '@/types/device';
import { device, expose, hubDevices } from '../helpers/devices';

const fixtures = hubDevices();
const presence = fixtures.find((item) => item.id === '0x0000000000000013')!;
const light = fixtures.find((item) => item.id === '0x0000000000000009')!;
const dial = fixtures.find((item) => item.id === '0x000000000000000d')!;
const door = fixtures.find((item) => item.id === '0x0000000000000007')!;
const temperature = fixtures.find((item) => item.id === '0x0000000000000005')!;
const devices = [presence, light, dial, door, temperature];
const lookup = (id: string) => devices.find((item) => item.id === id);

function template(id: AutomationTemplate['id']): AutomationTemplate {
  return AUTOMATION_TEMPLATES.find((item) => item.id === id)!;
}

describe('automation template capabilities', () => {
  test('recognises the fixture devices for each role and rejects mismatches', () => {
    expect(deviceMatchesCapability(presence, 'motion')).toBe(true);
    expect(deviceMatchesCapability(presence, 'light')).toBe(false);
    expect(deviceMatchesCapability(light, 'light')).toBe(true);
    expect(deviceMatchesCapability(light, 'motion')).toBe(false);
    expect(deviceMatchesCapability(dial, 'button')).toBe(true);
    expect(deviceMatchesCapability(door, 'contact')).toBe(true);
    expect(deviceMatchesCapability(temperature, 'temperature')).toBe(true);
    expect(deviceMatchesCapability(temperature, 'button')).toBe(false);
  });

  test('excludes occupied hosts and disabled devices from slot options', () => {
    const sunset = template('sunset-light');
    expect(templateSlotDeviceOptions(devices, sunset, 'light').map((item) => item.id)).toContain(light.id);
    expect(templateSlotDeviceOptions(devices, sunset, 'light', { occupiedIds: [light.id] }).map((item) => item.id)).not.toContain(light.id);
    expect(
      templateSlotDeviceOptions(devices, sunset, 'light', { isDisabled: (id) => id === light.id }).map((item) => item.id)
    ).not.toContain(light.id);
    // A non-host slot is still offered when that device owns its own automation.
    const motion = template('motion-light');
    expect(
      templateSlotDeviceOptions(devices, motion, 'light', { occupiedIds: [light.id] }).map((item) => item.id)
    ).toContain(light.id);
  });
});

describe('built-in templates', () => {
  test('motion-light builds on/off triggers from real expose values', () => {
    const built = instantiateAutomationTemplate(template('motion-light'), { motion: presence, light });
    expect(built).not.toBeNull();
    expect(built).toMatchObject({ id: presence.id, friendlyname: presence.friendly_name, enabled: false });
    expect(built!.triggers).toHaveLength(2);
    expect(built!.triggers[0]).toMatchObject({
      name: 'presence',
      conditions: [{ type: 'expose', name: 'presence', value: true, equality: '=' }],
      actions: [{ id: light.id, exposes: [{ name: 'state', data: 'ON' }] }],
    });
    expect(built!.triggers[1]).toMatchObject({
      name: 'presence',
      conditions: [{ type: 'expose', name: 'presence', value: false, equality: '=' }],
      actions: [{ id: light.id, exposes: [{ name: 'state', data: 'OFF' }] }],
    });
    expect(validateAutomation(built!, lookup, { requireSource: true, checkSourceProperties: true, checkActionProperties: true }).errors).toEqual([]);
  });

  test('button-light resolves the first or chosen action value', () => {
    const options = buttonActionOptions(dial);
    expect(options.length).toBeGreaterThan(1);
    const built = instantiateAutomationTemplate(template('button-light'), { button: dial, light });
    expect(built!.triggers[0].conditions).toEqual([{ type: 'expose', name: 'action', value: options[0].value, equality: '=' }]);
    const second = options[1].value;
    const chosen = instantiateAutomationTemplate(template('button-light'), { button: dial, light }, { actionValue: second });
    expect(chosen!.triggers[0].conditions).toEqual([{ type: 'expose', name: 'action', value: second, equality: '=' }]);
    expect(validateAutomation(chosen!, lookup, { requireSource: true, checkSourceProperties: true, checkActionProperties: true }).errors).toEqual([]);
  });

  test('sunset-light uses one device as host and target', () => {
    const built = instantiateAutomationTemplate(template('sunset-light'), { light });
    expect(built).toMatchObject({ id: light.id, friendlyname: light.friendly_name, enabled: false });
    expect(built!.triggers[0]).toMatchObject({
      type: 'sun',
      event: 'sunset',
      offsetMinutes: 0,
      conditions: [],
      actions: [{ id: light.id, exposes: [{ name: 'state', data: 'ON' }] }],
    });
  });

  test('door-notify triggers on the open value and sends a notification', () => {
    const built = instantiateAutomationTemplate(template('door-notify'), { contact: door });
    expect(built!.triggers[0].conditions).toEqual([{ type: 'expose', name: 'contact', value: false, equality: '=' }]);
    expect(built!.triggers[0].actions[0]).toMatchObject({ type: 'notify', title: 'Door or window opened' });
    expect((built!.triggers[0].actions[0] as { message: string }).message).toContain(door.friendly_name);
    expect(validateAutomation(built!, lookup, { requireSource: true, checkSourceProperties: true, checkActionProperties: true }).errors).toEqual([]);
  });

  test('temperature-alert uses the default and custom thresholds and rejects invalid input', () => {
    const built = instantiateAutomationTemplate(template('temperature-alert'), { temperature });
    expect(built!.triggers[0].conditions).toEqual([
      { type: 'expose', name: 'temperature', value: 5, equality: '<' },
    ]);
    expect((built!.triggers[0].actions[0] as { message: string }).message).toContain('5 °C');
    const belowZero = instantiateAutomationTemplate(template('temperature-alert'), { temperature }, { threshold: '0' });
    expect(belowZero!.triggers[0].conditions).toEqual([
      { type: 'expose', name: 'temperature', value: 0, equality: '<' },
    ]);
    expect(instantiateAutomationTemplate(template('temperature-alert'), { temperature }, { threshold: '' })).toBeNull();
    expect(instantiateAutomationTemplate(template('temperature-alert'), { temperature }, { threshold: 'not a number' })).toBeNull();
    expect(validateAutomation(built!, lookup, { requireSource: true, checkSourceProperties: true, checkActionProperties: true }).errors).toEqual([]);
  });

  test('returns null when slots are missing or incompatible', () => {
    expect(instantiateAutomationTemplate(template('motion-light'), { motion: presence })).toBeNull();
    expect(instantiateAutomationTemplate(template('motion-light'), { motion: light as Device, light })).toBeNull();
    expect(instantiateAutomationTemplate(template('sunset-light'), { light: dial })).toBeNull();
  });

  test('custom binary exposes fall back to true/false values', () => {
    const sensor = device('s', { friendly_name: 'Custom motion' }, [
      expose('occupancy', { type: 'binary' as never }),
    ]);
    const plug = device('p', { friendly_name: 'Custom plug' }, [
      expose('state', { type: 'binary' as never, access_mode: 'readwrite' as never }),
    ]);
    const built = instantiateAutomationTemplate(template('motion-light'), { motion: sensor, light: plug });
    expect(built!.triggers[0].conditions[0]).toMatchObject({ value: true });
    expect(built!.triggers[1].conditions[0]).toMatchObject({ value: false });
    expect(built!.triggers[0].actions[0]).toMatchObject({ exposes: [{ name: 'state', data: true }] });
  });
});
