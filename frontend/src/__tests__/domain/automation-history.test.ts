import { automationOriginLabel, formatAutomationRunTime, isAutomationRun } from '@/domain/automation-history';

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

test('validates run frames at the WS ingress', () => {
  const run = {
    id: 1,
    automationId: 'a',
    triggerName: 'action',
    at: '2026-12-10T12:00:00Z',
    origin: 'device',
    outcome: 'failure',
    error: 'publish failed',
    generation: 2,
  };
  expect(isAutomationRun(run)).toBe(true);
  expect(isAutomationRun({ ...run, error: undefined })).toBe(true);
  expect(isAutomationRun({ ...run, id: '1' })).toBe(false);
  expect(isAutomationRun({ ...run, automationId: '' })).toBe(false);
  expect(isAutomationRun({ ...run, at: 'not-a-date' })).toBe(false);
  expect(isAutomationRun({ ...run, origin: 'future' })).toBe(false);
  expect(isAutomationRun({ ...run, outcome: 'maybe' })).toBe(false);
  expect(isAutomationRun({ ...run, error: 3 })).toBe(false);
  expect(isAutomationRun({ ...run, generation: '2' })).toBe(false);
  expect(isAutomationRun(null)).toBe(false);
});
