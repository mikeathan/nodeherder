import { effectScope, nextTick, type EffectScope } from 'vue';
import { store } from '@/store';
import { useAutomationHistory } from '@/composables/useAutomationHistory';
import { AutomationRun } from '@/types/automation.type';
import { captureWsFrames } from '../helpers/ws-capture';

let capture: ReturnType<typeof captureWsFrames>;
let scope: EffectScope;

beforeEach(() => {
  store.commit('automations/clear');
  store.dispatch('automations/init', []);
  capture = captureWsFrames();
  scope = effectScope();
});

afterEach(() => {
  scope.stop();
  store.dispatch('ws/disconnect');
  store.commit('automations/clear');
  capture.restore();
});

function bindHistory(id = 'a') {
  return scope.run(() => useAutomationHistory(() => id))!;
}

test('requests the snapshot on open and follows live records from the store', () => {
  const history = bindHistory();
  expect(capture.frames.at(-1)?.type).toBe('loadAutomationHistory');
  expect(capture.frames.at(-1)?.payload).toEqual({ automationId: 'a' });

  const run: AutomationRun = {
    id: 1,
    automationId: 'a',
    triggerName: 'action',
    at: '2026-12-10T12:00:00Z',
    origin: 'device',
    outcome: 'success',
  };
  store.commit('automations/setHistory', { automationId: 'a', records: [run] });
  expect(history.records.value).toEqual([run]);
  expect(history.loaded.value).toBe(true);

  store.commit('automations/appendRun', { ...run, id: 2, outcome: 'failure', error: 'publish failed' });
  expect(history.records.value).toHaveLength(2);
});

test('clear sends the request and waits for the empty snapshot', () => {
  const history = bindHistory();
  store.commit('automations/setHistory', { automationId: 'a', records: [{
    id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'manual', outcome: 'success',
  }] });

  history.clear();
  expect(capture.frames.at(-1)?.type).toBe('clearAutomationHistory');
  expect(capture.frames.at(-1)?.payload).toEqual({ automationId: 'a' });
  expect(history.records.value).toHaveLength(1);

  // The hub's empty snapshot is the confirmation.
  store.commit('automations/setHistory', { automationId: 'a', records: [], cleared: true, clearedThrough: 1 });
  expect(history.records.value).toEqual([]);
});

test('exposes a bounded history error and clears it on the next snapshot', () => {
  const history = bindHistory();
  store.commit('automations/setHistoryError', { id: 'a', error: 'The hub did not answer.' });
  expect(history.error.value).toBe('The hub did not answer.');

  store.commit('automations/setHistory', { automationId: 'a', records: [] });
  expect(history.error.value).toBe('');
});

test('reloads an open dialog invalidated by a newer generation', async () => {
  const history = bindHistory();
  const run: AutomationRun = {
    id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z',
    origin: 'device', outcome: 'success', generation: 1,
  };
  store.commit('automations/setHistory', { automationId: 'a', records: [run], generation: 1 });
  expect(history.loaded.value).toBe(true);
  await nextTick();
  capture.frames.length = 0;

  store.commit('automations/appendRun', { ...run, id: 2, generation: 2 });
  expect(history.loaded.value).toBe(false);
  await nextTick();
  expect(capture.frames.at(-1)?.type).toBe('loadAutomationHistory');

  store.commit('automations/setHistory', {
    automationId: 'a', generation: 2, records: [{ ...run, id: 2, generation: 2 }],
  });
  expect(history.loaded.value).toBe(true);
});
