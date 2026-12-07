import {
  displayFormatter,
  displayTimeZoneLabel,
  getDisplayTimeZone,
  setDisplayTimeZone,
  zonedFormatter,
} from '@/utils/display-time';

afterEach(() => setDisplayTimeZone(undefined));

test('display zone switches formatter output and label', () => {
  const instant = new Date('2026-07-01T09:00:00Z');
  setDisplayTimeZone('Europe/Berlin');
  expect(getDisplayTimeZone()).toBe('Europe/Berlin');
  expect(displayTimeZoneLabel()).toBe('Europe/Berlin');
  expect(displayFormatter({ hour: '2-digit', minute: '2-digit' }, 'en-GB').format(instant)).toBe('11:00');

  setDisplayTimeZone('America/New_York');
  expect(displayFormatter({ hour: '2-digit', minute: '2-digit' }, 'en-GB').format(instant)).toBe('05:00');
});

test('blank or missing zone falls back to the browser formatter', () => {
  setDisplayTimeZone('Europe/Berlin');
  setDisplayTimeZone('');
  expect(getDisplayTimeZone()).toBeUndefined();
  expect(displayTimeZoneLabel()).toMatch(/\S/);
});

test('an invalid zone falls back instead of making formatters throw', () => {
  setDisplayTimeZone('Not/AZone');
  expect(getDisplayTimeZone()).toBeUndefined();
  expect(() => displayFormatter({ hour: '2-digit' }).format(new Date())).not.toThrow();
});

test('formatters are cached per zone and options', () => {
  setDisplayTimeZone('Europe/Berlin');
  const first = displayFormatter({ hour: '2-digit', minute: '2-digit' });
  const second = displayFormatter({ hour: '2-digit', minute: '2-digit' });
  expect(second).toBe(first);
});

test('clock fields use a 24-hour cycle in a 12-hour locale', () => {
  setDisplayTimeZone('Europe/Berlin');
  const instant = new Date('2026-07-01T09:00:00Z');
  expect(displayFormatter({ hour: '2-digit', minute: '2-digit' }, 'en-US').format(instant)).toBe('11:00');
  expect(
    zonedFormatter('Europe/Berlin', { hour: '2-digit', minute: '2-digit' }, 'en-US').format(instant)
  ).toBe('11:00');
  // A caller that asks for 12-hour output keeps it.
  expect(displayFormatter({ hour: 'numeric', hour12: true }, 'en-US').format(instant)).toBe('11 AM');
});
