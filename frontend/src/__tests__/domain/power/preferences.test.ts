import {
  DEFAULT_POWER_PERIOD,
  POWER_PERIOD_STORAGE_KEY,
  readPowerPeriodPreference,
  writePowerPeriodPreference,
} from '@/domain/power/preferences';

function storage(initial: Record<string, string> = {}) {
  const values = new Map(Object.entries(initial));
  return {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => {
      values.set(key, value);
    },
    removeItem: (key: string) => {
      values.delete(key);
    },
    raw: (key: string) => values.get(key),
  };
}

test('missing, malformed and unknown period preferences fall back to 24 hours', () => {
  expect(readPowerPeriodPreference(storage(), 'Europe/London')).toEqual(DEFAULT_POWER_PERIOD);
  expect(readPowerPeriodPreference({ getItem: () => '{broken' }, 'Europe/London')).toEqual(DEFAULT_POWER_PERIOD);
  expect(
    readPowerPeriodPreference(storage({ [POWER_PERIOD_STORAGE_KEY]: JSON.stringify({ v: 2, preset: '168' }) }), 'Europe/London')
  ).toEqual(DEFAULT_POWER_PERIOD);
  expect(
    readPowerPeriodPreference(storage({ [POWER_PERIOD_STORAGE_KEY]: JSON.stringify({ v: 1, preset: 'nonsense' }) }), 'Europe/London')
  ).toEqual(DEFAULT_POWER_PERIOD);
});

test('known presets round-trip and custom bounds are validated in the hub zone', () => {
  const saved = storage();
  writePowerPeriodPreference(saved, { preset: '168', customFrom: '', customTo: '' }, 'Europe/London');
  expect(readPowerPeriodPreference(saved, 'Europe/London')).toEqual({ preset: '168', customFrom: '', customTo: '' });
  expect(JSON.parse(saved.raw(POWER_PERIOD_STORAGE_KEY)!)).toEqual({ v: 1, preset: '168' });

  writePowerPeriodPreference(
    saved,
    { preset: 'custom', customFrom: '2026-12-20T10:00', customTo: '2026-12-21T10:00' },
    'Europe/London'
  );
  expect(readPowerPeriodPreference(saved, 'Europe/London')).toEqual({
    preset: 'custom',
    customFrom: '2026-12-20T10:00',
    customTo: '2026-12-21T10:00',
  });
  expect(JSON.parse(saved.raw(POWER_PERIOD_STORAGE_KEY)!)).toEqual({
    v: 1,
    preset: 'custom',
    custom: { from: '2026-12-20T10:00', to: '2026-12-21T10:00' },
  });
});

test('invalid custom bounds do not overwrite a valid preference or query a different range', () => {
  const saved = storage();
  writePowerPeriodPreference(
    saved,
    { preset: 'custom', customFrom: '2026-12-20T10:00', customTo: '2026-12-21T10:00' },
    'Europe/London'
  );
  writePowerPeriodPreference(
    saved,
    { preset: 'custom', customFrom: '2026-12-21T10:00', customTo: '2026-12-20T10:00' },
    'Europe/London'
  );
  expect(readPowerPeriodPreference(saved, 'Europe/London')).toEqual({
    preset: 'custom',
    customFrom: '2026-12-20T10:00',
    customTo: '2026-12-21T10:00',
  });

  // Spring-forward gap in London is rejected for custom bounds.
  const invalidGap = storage({
    [POWER_PERIOD_STORAGE_KEY]: JSON.stringify({
      v: 1,
      preset: 'custom',
      custom: { from: '2026-03-29T01:30', to: '2026-03-29T03:00' },
    }),
  });
  expect(readPowerPeriodPreference(invalidGap, 'Europe/London')).toEqual(DEFAULT_POWER_PERIOD);
});
