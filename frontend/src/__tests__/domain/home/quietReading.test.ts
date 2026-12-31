import {
  quietAgeLabel,
  quietBinaryStateTone,
  quietIsStale,
  quietReadingFacts,
  quietRingPercent,
  quietSparklineAllowed,
  quietSparklineEligible,
  quietSparklineRecent,
  quietValueParts,
} from '@/domain/home/quietReading';

test('reading facts use semantic expose names and only short numeric values qualify Tall', () => {
  expect(quietReadingFacts({ name: 'temperature', type: 'numeric', data: 21.5, unit: '°C' } as never)).toMatchObject({
    binary: false,
    safety: false,
    shortValue: true,
  });
  expect(quietReadingFacts({ name: 'temperature', type: 'numeric', data: -1234.56, unit: '°C' } as never)).toMatchObject({
    shortValue: false,
  });
  // ESPHome/provider opaque expose IDs carry device_class metadata instead of semantic names.
  expect(
    quietReadingFacts({
      name: '00000000-00000001',
      type: 'binary',
      data: true,
      attributes: { device_class: 'smoke' },
      values: { on: true, off: false },
    } as never)
  ).toMatchObject({ binary: true, safety: true, shortValue: false });
  expect(
    quietReadingFacts({
      name: '00000000-00000002',
      type: 'binary',
      data: 'OPEN',
      attributes: { device_class: 'moisture' },
      values: { on: 'OPEN', off: 'CLOSED' },
    } as never)
  ).toMatchObject({ binary: true, safety: true });
  expect(
    quietReadingFacts({ name: '00000000-00000003', type: 'binary', data: 'OPEN', attributes: { device_class: 'door' }, values: { on: 'OPEN', off: 'CLOSED' } } as never)
  ).toMatchObject({ binary: true, safety: false });
  expect(quietReadingFacts({ name: 'mode', type: 'enum', data: 'eco' } as never)).toMatchObject({
    binary: false,
    shortValue: false,
  });
});

test('sparkline eligibility is limited to numeric Power, Temperature, Humidity and CO₂ readings', () => {
  const numeric = (name: string, extra: Record<string, unknown> = {}) =>
    ({ name, type: 'numeric', data: 12, ...extra }) as never;
  expect(quietSparklineEligible(numeric('power'))).toBe(true);
  expect(quietSparklineEligible(numeric('temperature'))).toBe(true);
  expect(quietSparklineEligible(numeric('local_temperature'))).toBe(true);
  expect(quietSparklineEligible(numeric('device_temperature'))).toBe(true);
  expect(quietSparklineEligible(numeric('humidity'))).toBe(true);
  expect(quietSparklineEligible(numeric('co2'))).toBe(true);
  // Device-class metadata classifies opaque provider exposes by semantics.
  expect(
    quietSparklineEligible(numeric('00000000-00000010', { attributes: { device_class: 'temperature' } }))
  ).toBe(true);
  for (const name of ['energy', 'energy_today', 'brightness', 'illuminance', 'pressure', 'current', 'voltage'])
    expect(quietSparklineEligible(numeric(name))).toBe(false);
  expect(quietSparklineEligible({ name: 'power', type: 'binary', data: 1 } as never)).toBe(false);
  expect(quietSparklineEligible({ name: 'mode', type: 'enum', data: 'eco' } as never)).toBe(false);
});

test('sparkline history allows fresh and last-known numeric cards but not missing/offline states', () => {
  const temperature = { name: 'temperature', type: 'numeric', data: 21 } as never;
  const humidity = { name: 'humidity', type: 'numeric', data: 55 } as never;
  const energy = { name: 'energy', type: 'numeric', data: 5 } as never;
  expect(quietSparklineAllowed('online', temperature)).toBe(true);
  expect(quietSparklineAllowed('starting', humidity)).toBe(true);
  expect(quietSparklineAllowed('not-reporting', temperature)).toBe(true);
  expect(quietSparklineAllowed('offline', temperature)).toBe(false);
  expect(quietSparklineAllowed('disabled', temperature)).toBe(false);
  expect(quietSparklineAllowed('unknown', temperature)).toBe(false);
  expect(quietSparklineAllowed('missing', temperature)).toBe(false);
  expect(quietSparklineAllowed('online', energy)).toBe(false);
});

test('sparkline recency skips history older than the 24-hour window', () => {
  const now = 10 * 24 * 60 * 60 * 1000;
  const ago = (ms: number) => new Date(now - ms).toISOString();
  expect(quietSparklineRecent(ago(39 * 60 * 1000), now)).toBe(true);
  expect(quietSparklineRecent(ago(24 * 60 * 60 * 1000), now)).toBe(true);
  expect(quietSparklineRecent(ago(25 * 60 * 60 * 1000), now)).toBe(false);
  expect(quietSparklineRecent(null, now)).toBe(true);
  expect(quietSparklineRecent('not-a-date', now)).toBe(true);
});

test('ring percentage uses live Brightness values only and clamps to 0–100', () => {
  const brightness = (data: unknown) =>
    ({ name: 'brightness', type: 'numeric', data, attributes: { max: 254, min: 0 } }) as never;
  expect(quietRingPercent(brightness(184))).toBe(72);
  expect(quietRingPercent(brightness(127))).toBe(50);
  expect(quietRingPercent(brightness(0))).toBe(0);
  expect(quietRingPercent(brightness(400))).toBe(100);
  expect(quietRingPercent({ name: 'humidity', type: 'numeric', data: 69.4 } as never)).toBeNull();
  expect(quietRingPercent({ name: 'temperature', type: 'numeric', data: 21 } as never)).toBeNull();
  expect(quietRingPercent({ name: 'brightness', type: 'binary', data: 1 } as never)).toBeNull();
  // Provider exposes can carry an opaque ID and classify Brightness through device_class.
  expect(
    quietRingPercent({
      name: '00000000-00000020',
      type: 'numeric',
      data: 184,
      attributes: { device_class: 'brightness', max: 254, min: 0 },
    } as never)
  ).toBe(72);
});

test('value/unit split keeps formatted numbers intact and leaves non-numeric text alone', () => {
  expect(quietValueParts('72 %', true)).toEqual({ value: '72', unit: '%' });
  expect(quietValueParts('14.8 °C', true)).toEqual({ value: '14.8', unit: '°C' });
  expect(quietValueParts('1013 hPa', true)).toEqual({ value: '1013', unit: 'hPa' });
  expect(quietValueParts('—', true)).toEqual({ value: '—', unit: '' });
  expect(quietValueParts('Detected', false)).toEqual({ value: 'Detected', unit: '' });
  expect(quietValueParts('Device removed', false)).toEqual({ value: 'Device removed', unit: '' });
});

test('stale clock labels are compact and unknown timestamps stay empty', () => {
  const now = 10 * 24 * 60 * 60 * 1000;
  const ago = (ms: number) => new Date(now - ms).toISOString();
  expect(quietAgeLabel(ago(22 * 60 * 1000), now)).toBe('22 min');
  expect(quietAgeLabel(ago(5 * 60 * 60 * 1000), now)).toBe('5 h');
  expect(quietAgeLabel(ago(2 * 24 * 60 * 60 * 1000), now)).toBe('2 d');
  // Rounding carries into the next unit instead of rendering "60 min" or "24 h".
  expect(quietAgeLabel(ago(59 * 60 * 1000 + 40 * 1000), now)).toBe('1 h');
  expect(quietAgeLabel(ago(23 * 60 * 60 * 1000 + 40 * 60 * 1000), now)).toBe('1 d');
  expect(quietAgeLabel(ago(59 * 60 * 1000 + 20 * 1000), now)).toBe('59 min');
  expect(quietAgeLabel(ago(10 * 1000), now)).toBe('1 min');
  expect(quietAgeLabel(null, now)).toBe('');
  expect(quietAgeLabel('not-a-date', now)).toBe('');
});

test('stale classification matches card presentation and ignores stronger offline states', () => {
  expect(quietIsStale('online', 'stale')).toBe(true);
  expect(quietIsStale('online', 'fresh')).toBe(false);
  expect(quietIsStale('not-reporting', 'unknown')).toBe(true);
  expect(quietIsStale('offline', 'stale')).toBe(false);
  expect(quietIsStale('disabled', 'stale')).toBe(false);
  expect(quietIsStale('starting', 'fresh')).toBe(false);
});

test('binary state tone prioritises alarms, then open contacts, then normal on/off', () => {
  expect(quietBinaryStateTone('smoke', true)).toBe('danger');
  expect(quietBinaryStateTone('smoke', false)).toBe('ok');
  expect(quietBinaryStateTone('contact', true)).toBe('warn');
  expect(quietBinaryStateTone('contact', false)).toBe('ok');
  expect(quietBinaryStateTone('presence', true)).toBe('ok');
  expect(quietBinaryStateTone('presence', false)).toBe('muted');
  expect(quietBinaryStateTone('state', true)).toBe('ok');
  expect(quietBinaryStateTone('state', false)).toBe('muted');
});
