import {
  automationOriginLabel,
  formatAutomationRunTime,
  isAutomationHistoryCleared,
  isAutomationRun,
  isAutomationRunSummary,
  summarizeAutomationRuns,
} from '@/domain/automation-history';

test('labels known run origins and keeps unknown values visible', () => {
  expect(automationOriginLabel('device')).toBe('Device');
  expect(automationOriginLabel('manual')).toBe('Manual');
  expect(automationOriginLabel('sun')).toBe('Sun');
  expect(automationOriginLabel('integration')).toBe('Integration');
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
  expect(isAutomationRun({ ...run, origin: 'integration', triggerName: 'inst-air/category' })).toBe(true);
  expect(isAutomationRun({ ...run, error: undefined })).toBe(true);
  expect(isAutomationRun({ ...run, id: '1' })).toBe(false);
  expect(isAutomationRun({ ...run, id: 0 })).toBe(false);
  expect(isAutomationRun({ ...run, id: -1 })).toBe(false);
  expect(isAutomationRun({ ...run, id: 1.5 })).toBe(false);
  expect(isAutomationRun({ ...run, automationId: '' })).toBe(false);
  expect(isAutomationRun({ ...run, at: 'not-a-date' })).toBe(false);
  expect(isAutomationRun({ ...run, origin: 'future' })).toBe(false);
  expect(isAutomationRun({ ...run, outcome: 'maybe' })).toBe(false);
  expect(isAutomationRun({ ...run, error: 3 })).toBe(false);
  expect(isAutomationRun({ ...run, generation: '2' })).toBe(false);
  expect(isAutomationRun({ ...run, generation: -1 })).toBe(false);
  expect(isAutomationRun({ ...run, generation: 1.5 })).toBe(false);
  expect(isAutomationRun(null)).toBe(false);
});

test('validates and summarizes bounded run data', () => {
  expect(isAutomationRunSummary({ total: 2, failures: 1, lastAt: '2026-12-10T12:00:00Z', lastOutcome: 'failure' })).toBe(true);
  expect(isAutomationRunSummary({
    total: 1, failures: 1, generation: 2,
    recent: [{ id: 3, outcome: 'failure', at: '2026-12-10T12:00:00Z' }],
  })).toBe(true);
  expect(isAutomationRunSummary({
    total: 1, failures: 1,
    recent: [{ id: 0, outcome: 'failure', at: '2026-12-10T12:00:00Z' }],
  })).toBe(false);
  expect(isAutomationRunSummary({
    total: 1, failures: 1,
    recent: [{ id: 1, outcome: 'failure', at: 'not-a-date' }],
  })).toBe(false);
  expect(isAutomationRunSummary({
    total: 1, failures: 1,
    recent: [{ id: 1.5, outcome: 'failure', at: '2026-12-10T12:00:00Z' }],
  })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 1, generation: -1 })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 1, generation: 1.5 })).toBe(false);
  expect(isAutomationRunSummary({ total: 1.5, failures: 0 })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 0.5 })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 2 })).toBe(false);
  expect(isAutomationRunSummary({ total: -1, failures: 0 })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 0, lastAt: 'yesterday' })).toBe(false);
  expect(isAutomationRunSummary({ total: 1, failures: 0, lastOutcome: 'unknown' })).toBe(false);
  expect(isAutomationRunSummary(null)).toBe(false);

  expect(isAutomationHistoryCleared({ runs: 3, automations: 2, generations: { a: 1 }, clearedThrough: 7 })).toBe(true);
  expect(isAutomationHistoryCleared({ runs: 3, automations: 2, generations: { a: 1 } })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1, clearedThrough: -1 })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: -1, automations: 0 })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1, generations: { a: -1 } })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1, generations: [] })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1.5, automations: 1, clearedThrough: 0 })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1.5, clearedThrough: 0 })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1, clearedThrough: 1.5 })).toBe(false);
  expect(isAutomationHistoryCleared({ runs: 1, automations: 1, generations: { a: 1.5 }, clearedThrough: 0 })).toBe(false);

  const run = {
    id: 1,
    automationId: 'a',
    triggerName: 'action',
    at: '2026-12-10T12:00:00Z',
    origin: 'device' as const,
    outcome: 'success' as const,
  };
  expect(summarizeAutomationRuns([])).toEqual({ total: 0, failures: 0 });
  expect(summarizeAutomationRuns([run, { ...run, id: 2, outcome: 'failure', error: 'failed' }])).toEqual({
    total: 2,
    failures: 1,
    lastAt: '2026-12-10T12:00:00Z',
    lastOutcome: 'failure',
  });
});
