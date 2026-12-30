import { quietReadingFacts } from '@/domain/home/quietReading';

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
