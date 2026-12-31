import {
  SETTINGS_SECTIONS,
  groupSettingsSections,
  resolveSettingsSection,
  sectionQueryValue,
} from '@/components/hub/settings/sections';

test('sections use stable literal ids in category order', () => {
  expect(SETTINGS_SECTIONS.map((section) => section.id)).toEqual([
    'appearance',
    'cleanup',
    'device-defaults',
    'groups',
    'esphome',
    'zigbee-network',
    'firmware',
    'general',
    'system',
    'storage',
    'logger',
    'energy',
    'notifications',
    'mcp',
    'assistant',
  ]);
});

test('every section names its own icon so navigation never reuses a nav or integration glyph', () => {
  const icons = SETTINGS_SECTIONS.map((section) => section.icon);
  expect(new Set(icons).size).toBe(icons.length);
  // These glyphs already mean Integrations, Console or Assistant elsewhere in the shell.
  expect(icons).not.toEqual(expect.arrayContaining(['schedule', 'chart', 'console', 'secure', 'assistant', 'connections']));
});

test('sections are grouped by purpose with Device groups under Devices', () => {
  const groups = groupSettingsSections();
  expect(groups.map((group) => group.label)).toEqual([
    'This browser',
    'Devices',
    'Hub',
    'Services',
  ]);
  expect(groups[0].sections.map((section) => section.id)).toEqual(['appearance', 'cleanup']);
  expect(groups[1].sections.map((section) => section.id)).toEqual([
    'device-defaults',
    'groups',
    'esphome',
    'zigbee-network',
    'firmware',
  ]);
  expect(groups[2].sections.map((section) => section.id)).toEqual([
    'general',
    'system',
    'storage',
    'logger',
    'energy',
  ]);
  expect(groups[3].sections.map((section) => section.id)).toEqual(['notifications', 'mcp', 'assistant']);
  expect(groups.flatMap((group) => group.sections)).toHaveLength(SETTINGS_SECTIONS.length);
  expect(groups.map((group) => group.group)).toEqual(['browser', 'devices', 'hub', 'services']);
});

test('retired ids resolve to their replacements while system is a real section', () => {
  expect(resolveSettingsSection('history').id).toBe('storage');
  expect(resolveSettingsSection('system').id).toBe('system');
  expect(resolveSettingsSection('mcp-server').id).toBe('mcp');
});

test('known ids resolve exactly and the first section keeps a clean URL', () => {
  expect(resolveSettingsSection('logger').id).toBe('logger');
  expect(sectionQueryValue(SETTINGS_SECTIONS[0])).toBeUndefined();
  expect(sectionQueryValue(SETTINGS_SECTIONS.find((section) => section.id === 'storage')!)).toBe('storage');
});

test('missing, empty, repeated and unknown queries fall back to the first section', () => {
  expect(resolveSettingsSection(undefined).id).toBe('appearance');
  expect(resolveSettingsSection('').id).toBe('appearance');
  expect(resolveSettingsSection(['logger', 'mcp']).id).toBe('logger');
  expect(resolveSettingsSection([]).id).toBe('appearance');
  expect(resolveSettingsSection('nope').id).toBe('appearance');
  expect(resolveSettingsSection(['logger']).id).toBe('logger');
});
