import { automationOriginLabel, formatAutomationRunTime } from '@/domain/automation-history';

test('labels known run origins and keeps unknown values visible', () => {
  expect(automationOriginLabel('device')).toBe('Device');
  expect(automationOriginLabel('manual')).toBe('Manual');
  expect(automationOriginLabel('sun')).toBe('Sun');
  expect(automationOriginLabel('future-origin')).toBe('Unknown');
});

test('formats a run timestamp without milliseconds', () => {
  const text = formatAutomationRunTime('2026-12-10T12:00:00.123Z');
  expect(text).not.toMatch(/\.\d{3}$/);
  expect(text).toContain('12:00:00');
});
