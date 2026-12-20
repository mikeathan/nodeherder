import { parseAutomationSignalCatalog } from '@/contracts/integration-signals';

const validCatalog = () => ({
  instances: [
    {
      id: 'inst-air',
      name: 'Home air',
      provider_key: 'air_quality/open_meteo',
      capability: 'air_quality/v1',
      enabled: true,
      status: 'ready',
      freshness: 'fresh',
      updated_at: '2026-12-19T12:00:00Z',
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
        { id: 'index', label: 'AQI', kind: 'number', unit: 'AQI', available: false },
      ],
    },
  ],
});

describe('parseAutomationSignalCatalog', () => {
  test('accepts the sanitized catalog and keeps typed values', () => {
    const parsed = parseAutomationSignalCatalog(validCatalog());
    expect(parsed.instances[0].signals[0].value).toEqual({ kind: 'enum', text: 'poor' });
    expect(parsed.instances[0].signals[1].available).toBe(false);
  });

  test('rejects malformed envelopes, duplicate ids and invalid timestamps', () => {
    expect(() => parseAutomationSignalCatalog(null)).toThrow();
    expect(() => parseAutomationSignalCatalog({})).toThrow();
    const duplicate = validCatalog();
    duplicate.instances.push({ ...duplicate.instances[0] });
    expect(() => parseAutomationSignalCatalog(duplicate)).toThrow();
    const badDate = validCatalog();
    badDate.instances[0].updated_at = 'never';
    expect(() => parseAutomationSignalCatalog(badDate)).toThrow();
    const badId = validCatalog();
    badId.instances[0].id = 'bad/id';
    expect(() => parseAutomationSignalCatalog(badId)).toThrow();
  });

  test('rejects inconsistent signal descriptors and values', () => {
    const cases: Record<string, (catalog: ReturnType<typeof validCatalog>) => void> = {
      'value kind mismatch': (catalog) => {
        catalog.instances[0].signals[0].value = { kind: 'number', text: 'poor' } as never;
      },
      'value option missing': (catalog) => {
        catalog.instances[0].signals[0].value = { kind: 'enum', text: 'missing' } as never;
      },
      'available without value': (catalog) => {
        delete (catalog.instances[0].signals[0] as { value?: unknown }).value;
      },
      'unavailable with value': (catalog) => {
        (catalog.instances[0].signals[1] as { value?: unknown }).value = { kind: 'number', number: 1 };
      },
      'enum without options': (catalog) => {
        catalog.instances[0].signals[0].options = [];
      },
      'duplicate option': (catalog) => {
        (catalog.instances[0].signals[0] as { options: { value: string; label: string }[] }).options.push({ value: 'poor', label: 'Again' });
      },
      'number with options': (catalog) => {
        (catalog.instances[0].signals[1] as { options: { value: string; label: string }[] }).options = [
          { value: 'a', label: 'A' },
        ];
      },
      'non-finite number value': (catalog) => {
        catalog.instances[0].signals[1].available = true;
        (catalog.instances[0].signals[1] as { value?: unknown }).value = { kind: 'number', number: Number.NaN };
      },
    };
    for (const [name, mutate] of Object.entries(cases)) {
      const catalog = validCatalog();
      if (name === 'available without value') {
        (catalog.instances[0].signals[0] as { value?: unknown }).value = undefined;
      }
      mutate(catalog);
      expect(() => parseAutomationSignalCatalog(catalog)).toThrow();
    }
  });
});
