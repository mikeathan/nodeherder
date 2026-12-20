import {
  findIntegrationSignalMatch,
  formatIntegrationTarget,
  integrationInstanceNotice,
  integrationPlaceholder,
  integrationSignalOperators,
  integrationTriggerName,
  scanIntegrationTemplate,
  validIntegrationToken,
  validateIntegrationTarget,
  validateIntegrationTemplate,
} from '@/domain/integration-signals';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';

const catalog: AutomationSignalCatalog = {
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
            { value: 'none', label: 'None', rank: 0 },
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

describe('integration signal identifiers and formatting', () => {
  test('accepts safe tokens and rejects separators/whitespace', () => {
    expect(validIntegrationToken('inst-air')).toBe(true);
    expect(validIntegrationToken('current.temperature')).toBe(true);
    expect(validIntegrationToken('')).toBe(false);
    expect(validIntegrationToken('bad/id')).toBe(false);
    expect(validIntegrationToken('bad:id')).toBe(false);
    expect(validIntegrationToken('bad id')).toBe(false);
    expect(integrationTriggerName('inst-air', 'category')).toBe('inst-air/category');
    expect(integrationTriggerName('', 'category')).toBe('');
    expect(integrationPlaceholder('inst-air', 'category')).toBe('{{integration:inst-air:category}}');
  });

  test('offers operators by signal kind/order and formats values with units/labels', () => {
    const category = findIntegrationSignalMatch(catalog, 'inst-air', 'category')!.signal;
    const index = findIntegrationSignalMatch(catalog, 'inst-air', 'index')!.signal;
    const severity = findIntegrationSignalMatch(catalog, 'inst-air', 'highest_severity')!.signal;
    expect(integrationSignalOperators(category).map((option) => option.value)).toEqual(['=']);
    expect(integrationSignalOperators(index).map((option) => option.value)).toEqual(['=', '<=', '>=', '>', '<']);
    expect(integrationSignalOperators(severity).map((option) => option.value)).toContain('>=');
    expect(integrationSignalOperators(undefined).map((option) => option.value)).toEqual(['=']);
    expect(formatIntegrationTarget(category, 'poor')).toBe('Poor');
    expect(formatIntegrationTarget(index, 72)).toBe('72 AQI');
    expect(formatIntegrationTarget(index, 12.5)).toBe('12.5 AQI');
    expect(formatIntegrationTarget(undefined, 'raw')).toBe('raw');
    expect(formatIntegrationTarget(category, null)).toBe('…');
  });

  test('reports disabled/stale instances and validates typed targets', () => {
    expect(integrationInstanceNotice(undefined)).toBe('');
    expect(integrationInstanceNotice({ ...catalog.instances[0], enabled: false })).toContain('Disabled');
    expect(integrationInstanceNotice({ ...catalog.instances[0], status: 'stale_source' })).toContain('status');
    expect(integrationInstanceNotice({ ...catalog.instances[0], freshness: 'stale' })).toContain('stale');
    expect(integrationInstanceNotice(catalog.instances[0])).toBe('');
    const category = findIntegrationSignalMatch(catalog, 'inst-air', 'category')!.signal;
    const index = findIntegrationSignalMatch(catalog, 'inst-air', 'index')!.signal;
    expect(validateIntegrationTarget(category, '=', 'poor')).toBeNull();
    expect(validateIntegrationTarget(category, '>=', 'poor')).toContain('Only “is”');
    expect(validateIntegrationTarget(category, '=', 'missing')).toContain('signal’s values');
    expect(validateIntegrationTarget(index, '>=', 80)).toBeNull();
    expect(validateIntegrationTarget(index, '>=', '80')).toContain('Enter a number');
    expect(validateIntegrationTarget(index, '!=', 80)).toContain('Choose a comparison');
    expect(validateIntegrationTarget(undefined, '=', null)).toContain('Choose a value');
  });
});

describe('integration notification templates', () => {
  test('scans strict placeholders and leaves plain text untouched', () => {
    expect(scanIntegrationTemplate('plain text')).toEqual({ placeholders: [], error: null });
    expect(scanIntegrationTemplate('}} literal')).toEqual({ placeholders: [], error: null });
    expect(scanIntegrationTemplate('prefix {{oops}} suffix')).toEqual({ placeholders: [], error: null });
    expect(scanIntegrationTemplate('literal {{without close')).toEqual({ placeholders: [], error: null });
    const scan = scanIntegrationTemplate('Air {{integration:inst-air:category}} AQI {{integration:inst-air:index}}');
    expect(scan.error).toBeNull();
    expect(scan.placeholders.map((entry) => [entry.instanceId, entry.signal])).toEqual([
      ['inst-air', 'category'],
      ['inst-air', 'index'],
    ]);
  });

  test('rejects unclosed, unknown and malformed placeholders', () => {
    for (const template of [
      '{{integration:inst-air:category',
      '{{integration::category}}',
      '{{integration:inst-air:}}',
      '{{integration:inst-air:category:extra}}',
      '{{integration:bad/id:category}}',
    ]) {
      expect(scanIntegrationTemplate(template).error).toBeTruthy();
    }
  });

  test('validates references against a loaded catalog and fails closed when removed', () => {
    expect(validateIntegrationTemplate('Air {{integration:inst-air:category}}')).toBeNull();
    expect(validateIntegrationTemplate('Air {{integration:inst-air:category}}', catalog)).toBeNull();
    expect(validateIntegrationTemplate('Air {{integration:inst-air:missing}}', catalog)).toContain('signal is no longer');
    expect(validateIntegrationTemplate('Air {{integration:removed:category}}', catalog)).toContain('integration is no longer');
    expect(validateIntegrationTemplate('Air {{bad}}', catalog)).toBeNull();
  });
});
