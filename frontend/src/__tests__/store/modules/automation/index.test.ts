import 'jest';
import {
  describe,
  expect,
  test,
  beforeEach,
  jest,
} from '@jest/globals';
import { createStore } from 'vuex';
import { AutomationModule } from '@/store/modules/automation';
import { store } from '../../../../store/index';
import { default as automation1 } from '../../../../../../backend/testing/hubharness/testdata/automations/0x000000000000000d.json';
import { default as automation2 } from '../../../../../../backend/testing/hubharness/testdata/automations/0x0000000000000013.json';

import {
  Automation,
  AutomationHistorySnapshot,
  AutomationRun,
  Automations,
} from '../../../../types/automation.type';

describe('test automation module', () => {
  test('save uses the same canonical command for Vuex and the wire without changing the draft', async () => {
    const emit = jest.fn(async (_context: unknown, _payload: { event: string; message: unknown }) => true);
    const isolated = createStore({ modules: {
      automations: AutomationModule,
      ws: { namespaced: true, actions: { emit } },
    } });
    const draft: Automation = {
      id: 'dial', type: 'device', friendlyname: 'Test dial', description: '', enabled: true, schedules: [],
      triggers: [{ name: 'action', type: 'deviceTrigger', conditions: [], actions: [{
        id: 'light', type: 'trigger', publishMode: 'batch', exposes: [{ name: 'state', data: 'TOGGLE' }], delay: { unit: 'seconds', value: 0 },
      }] }],
    };
    const before = JSON.stringify(draft);
    await isolated.dispatch('automations/save', draft);
    const stored = isolated.getters['automations/find']('dial');
    expect(stored.triggers[0].actions[0]).not.toHaveProperty('delay');
    expect(stored.triggers[0].actions[0].exposes).toEqual([{ name: 'state', data: 'TOGGLE' }]);
    expect(emit).toHaveBeenCalledTimes(1);
    expect(emit.mock.calls[0][1]).toEqual({ event: 'saveAutomation', message: stored });
    expect(JSON.stringify(draft)).toBe(before);
  });

  beforeEach(() => {
    store.commit('automations/clear');
  });
  test('test automations/find can load an inserted automation', () => {
    // add them to store
    var json = JSON.stringify(automation1);
    const newAutomation: Automation = JSON.parse(json);
    store.commit('automations/add', newAutomation);

    // assert
    const result = store.getters['automations/find'](
      newAutomation.id
    ) as Automation;
    expect(result).toEqual(newAutomation);
  });

  test('test automations/listAll returns a list of all automations', () => {
    const testData = [automation1, automation2];
    const automations: Automations = [];
    // add them to store
    testData.forEach((data) => {
      var json = JSON.stringify(data);
      const newAutomation: Automation = JSON.parse(json);
      store.commit('automations/add', newAutomation);

      automations.push(newAutomation);
    });

    // assert
    const result = store.getters[
      'automations/listAll'
    ]() as Automations;

    automations.forEach((automation, idx) => {
      expect(automation).toEqual(result[idx]);
    });
  });

  test('test automations/initialized returns correct value ', () => {
    // assert value before initialization
    var result = store.getters[
      'automations/initialized'
    ]() as boolean;
    expect(result).toEqual(false);

    const testData = [automation1, automation2];
    const automations: Automations = [];

    // add them to store
    testData.forEach((data) => {
      var json = JSON.stringify(data);
      const newAutomation: Automation = JSON.parse(json);
      automations.push(newAutomation);
    });

    store.dispatch('automations/init', automations);

    // assert values after initialization
    var result = store.getters[
      'automations/initialized'
    ]() as boolean;
    expect(result).toEqual(true);
  });

  test('test automations/init stores the items ', () => {
    const testData = [automation1, automation2];
    const automations: Automations = [];

    // add them to store
    testData.forEach((data) => {
      var json = JSON.stringify(data);
      const newAutomation: Automation = JSON.parse(json);
      automations.push(newAutomation);
    });

    store.dispatch('automations/init', automations);

    // assert values
    const items = store.getters[
      'automations/listAll'
    ]() as Automations;
    automations.forEach((automation, idx) => {
      expect(automation).toEqual(items[idx]);
    });

    const result = store.getters[
      'automations/initialized'
    ]() as boolean;
    expect(result).toEqual(true);
  });

  test('test automations/clear removes all automations from store', () => {
    const testData = [automation1, automation2];
    const automations: Automations = [];

    // add them to store
    testData.forEach((data) => {
      var json = JSON.stringify(data);
      const newAutomation: Automation = JSON.parse(json);
      automations.push(newAutomation);
    });

    store.dispatch('automations/init', automations);

    // assert values
    store.commit('automations/clear');
    const result = store.getters[
      'automations/listAll'
    ]() as Automations;

    expect(result.length).toBe(0);
  });

  test('test automations/update operation', () => {
    // add to store
    var json = JSON.stringify(automation1);
    const newAutomation: Automation = JSON.parse(json);
    store.commit('automations/add', newAutomation);

    // update data
    newAutomation.friendlyname = 'name changed';
    newAutomation.enabled = false;

    newAutomation.triggers[0].name = 'trigger name updated';
    (newAutomation.triggers[0].conditions[0] as any).value = 50;
    (newAutomation.triggers[0].actions[0] as any).data = 12.9;
    store.commit('automations/update', newAutomation);

    // assert values
    const result = store.getters['automations/find'](
      newAutomation.id
    ) as Automation;
    expect(result).toEqual(newAutomation);
  });

  test('test automations/delete operation', () => {
    // add to store
    var json = JSON.stringify(automation1);
    const newAutomation: Automation = JSON.parse(json);
    store.commit('automations/add', newAutomation);

    store.commit('automations/delete', newAutomation.id);

    // assert values
    const result = store.getters['automations/find'](
      newAutomation.id
    ) as Automation;
    expect(result).toBeUndefined();
  });

  test('save keeps inventory status locally but strips it from the wire', async () => {
    const emit = jest.fn(async (_context: unknown, _payload: { event: string; message: unknown }) => true);
    const isolated = createStore({ modules: {
      automations: AutomationModule,
      ws: { namespaced: true, actions: { emit } },
    } });
    const unavailable: Automation = {
      id: 'old', type: 'device', friendlyname: 'Dial', description: '', enabled: false, schedules: [], triggers: [],
      status: 'unavailable', issue: 'action target missing',
    };
    await isolated.dispatch('automations/init', [unavailable]);
    await isolated.dispatch('automations/save', unavailable);
    expect(isolated.getters['automations/find']('old')).toMatchObject({ status: 'unavailable', issue: 'action target missing' });
    expect((emit.mock.calls[0][1] as { message: Automation }).message).not.toHaveProperty('status');
    expect((emit.mock.calls[0][1] as { message: Automation }).message).not.toHaveProperty('run');
  });

  test('retarget sends the move without optimistic local state', async () => {
    const emit = jest.fn(async (_context: unknown, _payload: { event: string; message: unknown }) => true);
    const isolated = createStore({ modules: {
      automations: AutomationModule,
      ws: { namespaced: true, actions: { emit } },
    } });
    const source: Automation = {
      id: 'old', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
    };
    await isolated.dispatch('automations/init', [source]);
    const sent = await isolated.dispatch('automations/retarget', { fromId: 'old', automation: { ...source, id: 'new', enabled: false } });

    expect(sent).toBe(true);
    expect(isolated.getters['automations/find']('old')).toMatchObject({ id: 'old' });
    expect(isolated.getters['automations/find']('new')).toBeUndefined();
    expect(emit.mock.calls[0][1]).toEqual({
      event: 'retargetAutomation',
      message: { fromId: 'old', automation: expect.objectContaining({ id: 'new', enabled: false }) },
    });

    // The hub inventory broadcast is the confirmation.
    await isolated.dispatch('automations/init', [{ ...source, id: 'new', enabled: false }]);
    expect(isolated.getters['automations/find']('old')).toBeUndefined();
    expect(isolated.getters['automations/find']('new')).toMatchObject({ id: 'new', enabled: false });
  });

  test('history is bounded, live only while open, deduped and clearable', async () => {
    await store.dispatch('automations/init', []);
    store.commit('automations/openHistory', 'a');
    const run: AutomationRun = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success',
    };
    store.commit('automations/setHistory', { automationId: 'a', records: [run] });
    expect(store.getters['automations/history']('a')).toEqual([run]);
    expect(store.getters['automations/historyLoaded']('a')).toBe(true);

    store.commit('automations/appendRun', { ...run, id: 2 });
    store.commit('automations/appendRun', { ...run, id: 2 });
    expect(store.getters['automations/history']('a')).toHaveLength(2);

    // A closed or unloaded automation must not accumulate broadcasts.
    store.commit('automations/appendRun', { ...run, automationId: 'b', id: 3 });
    expect(store.getters['automations/history']('b')).toEqual([]);
    store.commit('automations/closeHistory', 'a');
    store.commit('automations/appendRun', { ...run, id: 4 });
    expect(store.getters['automations/history']('a')).toEqual([]);

    // Reopening and applying a snapshot merges any live records by id.
    store.commit('automations/openHistory', 'a');
    store.commit('automations/appendRun', { ...run, id: 4 });
    store.commit('automations/setHistory', { automationId: 'a', records: [run, { ...run, id: 4 }] });
    expect(store.getters['automations/history']('a').map((r: AutomationRun) => r.id)).toEqual([1, 4]);

    for (let i = 0; i < 120; i++) {
      store.commit('automations/appendRun', { ...run, id: 100 + i });
    }
    expect(store.getters['automations/history']('a')).toHaveLength(100);

    // A live run arriving before the snapshot is buffered and merged, not dropped.
    store.commit('automations/closeHistory', 'a');
    store.commit('automations/openHistory', 'a');
    store.commit('automations/appendRun', { ...run, id: 9 });
    expect(store.getters['automations/history']('a')).toEqual([]);
    store.commit('automations/setHistory', { automationId: 'a', records: [run] });
    expect(store.getters['automations/history']('a').map((r: AutomationRun) => r.id)).toEqual([1, 9]);

    store.commit('automations/setHistory', { automationId: 'a', records: [], cleared: true, clearedThrough: 1000 });
    expect(store.getters['automations/history']('a')).toEqual([]);
  });

  test('history generations drop stale snapshots and live records', async () => {
    await store.dispatch('automations/init', []);
    store.commit('automations/openHistory', 'a');
    const run: AutomationRun = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success', generation: 2,
    };
    store.commit('automations/setHistory', { automationId: 'a', records: [run], generation: 2 });
    store.commit('automations/appendRun', { ...run, id: 2, generation: 1 });
    expect(store.getters['automations/history']('a')).toHaveLength(1);

    store.commit('automations/setHistory', { automationId: 'a', records: [run], generation: 1 });
    expect(store.getters['automations/history']('a')).toHaveLength(1);

    store.commit('automations/appendRun', { ...run, id: 3, generation: 2 });
    expect(store.getters['automations/history']('a')).toHaveLength(2);

    store.commit('automations/setHistory', { automationId: 'a', records: [], cleared: true, generation: 3, clearedThrough: 1000 });
    expect(store.getters['automations/history']('a')).toHaveLength(0);
    store.commit('automations/appendRun', { ...run, id: 4, generation: 2 });
    expect(store.getters['automations/history']('a')).toHaveLength(0);
  });

  test('history snapshot filters records from an older generation', async () => {
    await store.dispatch('automations/init', []);
    store.commit('automations/openHistory', 'a');
    const run: AutomationRun = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success', generation: 1,
    };
    store.commit('automations/setHistory', { automationId: 'a', records: [run], generation: 2 });
    expect(store.getters['automations/history']('a')).toEqual([]);
  });

  test('resetHistory drops cache but keeps open dialogs and shows offline', async () => {
    await store.dispatch('automations/init', []);
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', { automationId: 'a', records: [{
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success',
    }] });
    store.commit('automations/resetHistory');
    expect(store.getters['automations/history']('a')).toEqual([]);
    expect(store.getters['automations/historyLoaded']('a')).toBe(false);
    store.commit('automations/markHistoryOffline');
    expect(store.getters['automations/historyError']('a')).toContain('Not connected');
  });

  test('resetHistory clears summaries and IDs for a restarted hub epoch', async () => {
    await store.dispatch('automations/init', []);
    const run: AutomationRun = {
      id: 5, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z',
      origin: 'device', outcome: 'failure', generation: 0,
    };
    store.commit('automations/appendRun', run);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    const mutations: string[] = [];
    const unsubscribe = store.subscribe((mutation) => mutations.push(mutation.type));
    await store.dispatch('automations/init', []);
    expect(mutations).toContain('automations/init');
    unsubscribe();
    store.commit('automations/appendRun', run);
    store.commit('automations/resetHistory');
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    expect(store.getters['automations/initialized']()).toBe(false);
    // A restarted in-memory hub starts IDs from 1 again; the old last-id fence
    // must not drop the new epoch's frames.
    store.commit('automations/appendRun', { ...run, id: 1, outcome: 'success' });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 0, lastOutcome: 'success' });
  });

  test('malformed clear-all frames are ignored without wiping local state', async () => {
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: {
        total: 1, failures: 1, lastAt: '2026-12-10T12:00:00Z', lastOutcome: 'failure', generation: 0,
        recent: [{ id: 1, outcome: 'failure', at: '2026-12-10T12:00:00Z' }],
      },
    }]);
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', {
      automationId: 'a', generation: 0,
      records: [{
        id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z',
        origin: 'device', outcome: 'failure', generation: 0,
      }],
    });
    for (const malformed of [
      null, 'bad', { runs: -1, automations: 0 },
      { runs: 1, automations: 1, generations: { a: 2 } },
      { runs: 1, automations: 1, clearedThrough: '1' },
      { runs: 1, automations: 1, clearedThrough: 1.5 },
    ]) {
      store.commit('automations/clearAllHistory', malformed);
    }
    for (const malformed of [
      { automationId: 'a', records: [], generation: '999' },
      { automationId: 'a', records: [], generation: -1 },
      { automationId: 'a', records: [], generation: 1.5 },
      { automationId: 'a', records: [], cleared: true },
      { automationId: 'a', records: [], cleared: true, clearedThrough: -1 },
      { automationId: 'a', records: [], cleared: true, clearedThrough: '1' },
      { automationId: 'a', records: [], cleared: true, clearedThrough: 1.5 },
      { automationId: 'a', records: [], cleared: 'yes', clearedThrough: 1 },
    ]) {
      store.commit('automations/setHistory', malformed as unknown as AutomationHistorySnapshot);
    }
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    expect(store.getters['automations/history']('a')).toHaveLength(1);
    store.commit('automations/appendRun', {
      id: 2, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:01Z',
      origin: 'device', outcome: 'success', generation: 0,
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([1, 2]);
  });

  test('run summaries initialise from inventory and update live while closed', async () => {
    const withRun: Automation = {
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: { total: 2, failures: 1, lastAt: '2026-12-10T12:00:00Z', lastOutcome: 'failure' },
    };
    await store.dispatch('automations/init', [withRun]);
    expect(store.getters['automations/runSummary']('a')).toEqual(withRun.run);
    // Inventory-only run data is never kept on the recipe or sent back to the hub.
    expect(store.getters['automations/find']('a')).not.toHaveProperty('run');

    const run: AutomationRun = {
      id: 3, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:01:00Z', origin: 'manual', outcome: 'success',
    };
    store.commit('automations/appendRun', run);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 3, failures: 1, lastOutcome: 'success' });
    // A duplicate live frame must not overcount the closed-view summary.
    store.commit('automations/appendRun', run);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 3, failures: 1, lastOutcome: 'success' });
    expect(store.getters['automations/history']('a')).toEqual([]);

    // Closed-view summaries stay bounded at 100 retained runs.
    for (let i = 0; i < 105; i++) {
      store.commit('automations/appendRun', { ...run, id: 10 + i, outcome: i % 2 ? 'failure' : 'success' });
    }
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 100 });
    expect(store.getters['automations/runSummary']('a').failures).toBeLessThanOrEqual(100);

    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', { automationId: 'a', records: [] });
    store.commit('automations/appendRun', { ...run, id: 200, outcome: 'failure', error: 'failed' });
    expect(store.getters['automations/history']('a')).toHaveLength(1);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1, lastOutcome: 'failure' });
    store.commit('automations/setHistory', { automationId: 'a', records: [], cleared: true, clearedThrough: 200 });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
  });

  test('clear-all event clears summaries and keeps open views empty', async () => {
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: { total: 1, failures: 1, lastOutcome: 'failure' },
    }]);
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', {
      automationId: 'a',
      generation: 1,
      records: [{
        id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'failure', generation: 1,
      }],
    });
    await store.dispatch('automations/init', [
      {
        id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
        run: { total: 1, failures: 1, lastOutcome: 'failure' },
      },
      {
        id: 'closed', type: 'device', friendlyname: 'Closed view', description: '', enabled: true, schedules: [], triggers: [],
        run: { total: 2, failures: 0, lastOutcome: 'success' },
      },
    ]);
    store.commit('automations/clearAllHistory', { runs: 3, automations: 2, generations: { a: 2, closed: 2 }, clearedThrough: 1 });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    expect(store.getters['automations/runSummary']('closed')).toBeUndefined();
    expect(store.getters['automations/history']('a')).toEqual([]);
    expect(store.getters['automations/historyLoaded']('a')).toBe(true);
    // A late frame from the cleared generation stays rejected, including for
    // automations whose history view is not open.
    store.commit('automations/appendRun', {
      id: 2, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:01Z', origin: 'device', outcome: 'success', generation: 1,
    });
    store.commit('automations/appendRun', {
      id: 3, automationId: 'closed', triggerName: 'action', at: '2026-12-10T12:00:01Z', origin: 'device', outcome: 'success', generation: 1,
    });
    expect(store.getters['automations/history']('a')).toEqual([]);
    expect(store.getters['automations/runSummary']('closed')).toBeUndefined();
    store.commit('automations/appendRun', {
      id: 4, automationId: 'closed', triggerName: 'action', at: '2026-12-10T12:00:02Z', origin: 'device', outcome: 'success', generation: 2,
    });
    expect(store.getters['automations/runSummary']('closed')).toMatchObject({ total: 1, lastOutcome: 'success' });
  });


  test('cleared snapshots converge closed views and keep generation fencing', async () => {
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: { total: 2, failures: 1, lastOutcome: 'failure' },
    }]);
    const baseRun: AutomationRun = {
      id: 5, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:05:00Z', origin: 'manual', outcome: 'success', generation: 1,
    };
    store.commit('automations/appendRun', baseRun);
    // The history dialog is closed, but a clear broadcast still resets the row
    // summary and advances the generation fence.
    store.commit('automations/setHistory', {
      automationId: 'a', records: [], generation: 2, cleared: true, clearedThrough: 5,
    });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    store.commit('automations/appendRun', { ...baseRun, id: 4, generation: 1 });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    store.commit('automations/appendRun', { ...baseRun, id: 6, generation: 2 });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 0, lastOutcome: 'success' });

    // Reopening and closing the dialog retains the generation fence.
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', { automationId: 'a', records: [{ ...baseRun, generation: 2 }], generation: 2 });
    expect(store.getters['automations/history']('a')).toHaveLength(1);
    store.commit('automations/closeHistory', 'a');
    expect(store.getters['automations/history']('a')).toEqual([]);
    store.commit('automations/appendRun', { ...baseRun, id: 7, generation: 1 });
    expect(store.getters['automations/history']('a')).toEqual([]);
    // A cleared snapshot from an older generation is ignored.
    store.commit('automations/setHistory', {
      automationId: 'a', records: [], generation: 1, cleared: true, clearedThrough: 7,
    });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1 });
  });

  test('clear watermarks preserve newer runs that raced ahead of clear broadcasts', async () => {
    await store.dispatch('automations/init', [
      { id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [] },
      { id: 'closed', type: 'device', friendlyname: 'Closed', description: '', enabled: true, schedules: [], triggers: [] },
    ]);
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', {
      automationId: 'a',
      generation: 1,
      records: [{
        id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success', generation: 1,
      }],
    });
    // A new-generation run arrives before the clear response/broadcast.
    const raced: AutomationRun = {
      id: 11, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:01:00Z', origin: 'device', outcome: 'failure', generation: 2,
    };
    store.commit('automations/appendRun', raced);
    store.commit('automations/appendRun', { ...raced, automationId: 'closed', outcome: 'success' });
    store.commit('automations/setHistory', {
      automationId: 'a', records: [], generation: 2, cleared: true, clearedThrough: 5,
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([11]);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1, lastOutcome: 'failure' });
    store.commit('automations/clearAllHistory', {
      runs: 2, automations: 2, generations: { a: 3, closed: 2 }, clearedThrough: 10,
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([11]);
    expect(store.getters['automations/runSummary']('closed')).toMatchObject({ total: 1, failures: 0, lastOutcome: 'success' });
    // Everything at/below the watermark is removed.
    store.commit('automations/clearAllHistory', {
      runs: 1, automations: 1, generations: { a: 4, closed: 3 }, clearedThrough: 11,
    });
    expect(store.getters['automations/history']('a')).toEqual([]);
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    expect(store.getters['automations/runSummary']('closed')).toBeUndefined();
  });

  test('closed-view failure summaries stay exact after cap eviction', async () => {
    await store.dispatch('automations/init', []);
    const run: AutomationRun = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'failure',
    };
    for (let i = 0; i < 100; i++) {
      store.commit('automations/appendRun', { ...run, id: 1 + i });
    }
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 100, failures: 100 });
    for (let i = 0; i < 100; i++) {
      store.commit('automations/appendRun', { ...run, id: 101 + i, outcome: 'success' });
    }
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 100, failures: 0, lastOutcome: 'success' });
  });


  test('inventory recent entries keep closed summaries exact across cap eviction', async () => {
    const at = (offset: number) => `2026-12-10T12:00:${String(offset % 60).padStart(2, '0')}Z`;
    const recent = Array.from({ length: 100 }, (_, index) => ({
      id: index + 1,
      outcome: index === 0 ? 'success' as const : 'failure' as const,
      at: at(index),
    }));
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: { total: 100, failures: 99, lastAt: at(99), lastOutcome: 'failure', generation: 0, recent },
    }]);
    const run: AutomationRun = {
      id: 101, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:02:00Z', origin: 'device', outcome: 'success',
    };
    // Evicts the actual oldest success, so failures stay 99.
    store.commit('automations/appendRun', run);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 100, failures: 99, lastOutcome: 'success' });
    // Evicts the next oldest (a failure), so failures decrement to 98.
    store.commit('automations/appendRun', { ...run, id: 102 });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 100, failures: 98, lastOutcome: 'success' });
  });

  test('stale inventory does not discard live summaries or clear fencing', async () => {
    const at = '2026-12-10T12:00:00Z';
    const initial = {
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: {
        total: 1, failures: 0, lastAt: at, lastOutcome: 'success' as const, generation: 0,
        recent: [{ id: 1, outcome: 'success' as const, at }],
      },
    };
    await store.dispatch('automations/init', [initial]);
    const live: AutomationRun = {
      id: 2, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:01:00Z', origin: 'device', outcome: 'failure',
    };
    store.commit('automations/appendRun', live);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 2, failures: 1 });
    // Inventory broadcast built before the live frame must not roll the row back.
    await store.dispatch('automations/init', [initial]);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 2, failures: 1, lastOutcome: 'failure' });

    store.commit('automations/clearAllHistory', {
      runs: 2, automations: 1, generations: { a: 1 }, clearedThrough: 2,
    });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    // A stale pre-clear inventory snapshot must not resurrect the old summary.
    await store.dispatch('automations/init', [initial]);
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    store.commit('automations/appendRun', { ...live, id: 3, generation: 0 });
    expect(store.getters['automations/runSummary']('a')).toBeUndefined();
    store.commit('automations/appendRun', { ...live, id: 4, generation: 1 });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
  });

  test('zero clear watermark still preserves raced-ahead runs', async () => {
    await store.dispatch('automations/init', [
      { id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [] },
      { id: 'closed', type: 'device', friendlyname: 'Closed', description: '', enabled: true, schedules: [], triggers: [] },
    ]);
    const raced: AutomationRun = {
      id: 1, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success',
    };
    store.commit('automations/openHistory', 'a');
    store.commit('automations/appendRun', raced);
    store.commit('automations/setHistory', {
      automationId: 'a', records: [], generation: 1, cleared: true, clearedThrough: 0,
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([1]);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1 });

    store.commit('automations/appendRun', { ...raced, automationId: 'closed', id: 2 });
    store.commit('automations/clearAllHistory', {
      runs: 0, automations: 0, generations: { a: 1, closed: 1 }, clearedThrough: 0,
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([1]);
    expect(store.getters['automations/runSummary']('closed')).toMatchObject({ total: 1 });
  });


  test('live newer-generation runs advance fencing and reject stale inventory', async () => {
    const at = '2026-12-10T12:00:00Z';
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: {
        total: 1, failures: 0, lastAt: at, lastOutcome: 'success', generation: 1,
        recent: [{ id: 1, outcome: 'success', at }],
      },
    }]);
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', {
      automationId: 'a', generation: 1,
      records: [{
        id: 1, automationId: 'a', triggerName: 'action', at, origin: 'device', outcome: 'success', generation: 1,
      }],
    });
    const live: AutomationRun = {
      id: 10, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:01:00Z',
      origin: 'device', outcome: 'failure', generation: 2,
    };
    store.commit('automations/appendRun', live);
    // The newer generation invalidates old retained summaries and an open cache.
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    expect(store.getters['automations/historyLoaded']('a')).toBe(false);
    expect(store.getters['automations/history']('a')).toEqual([]);
    store.commit('automations/setHistory', {
      automationId: 'a', generation: 2,
      records: [{ ...live, generation: 2 }],
    });
    expect(store.getters['automations/history']('a').map((run: AutomationRun) => run.id)).toEqual([10]);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });

    // An inventory summary for generation 2 captured before the live run must
    // not replace the newer local ring.
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
      run: {
        total: 1, failures: 0, lastAt: '2026-12-10T12:00:30Z', lastOutcome: 'success', generation: 2,
        recent: [{ id: 9, outcome: 'success', at: '2026-12-10T12:00:30Z' }],
      },
    }]);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1, lastOutcome: 'failure' });
    store.commit('automations/appendRun', { ...live, id: 11, outcome: 'success' });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 2, failures: 1 });
  });

  test('open clear reconciliation keeps newer closed-ring entries and high watermark', async () => {
    await store.dispatch('automations/init', [{
      id: 'a', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
    }]);
    const newer: AutomationRun = {
      id: 5, automationId: 'a', triggerName: 'action', at: '2026-12-10T12:00:00Z',
      origin: 'device', outcome: 'failure', generation: 1,
    };
    store.commit('automations/appendRun', newer);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    // Opening and receiving a clear watermark lower than the raced-ahead run
    // must preserve its summary entry and never lower the last-id fence.
    store.commit('automations/openHistory', 'a');
    store.commit('automations/setHistory', {
      automationId: 'a', records: [], generation: 1, cleared: true, clearedThrough: 3,
    });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    store.commit('automations/appendRun', newer);
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 1, failures: 1 });
    store.commit('automations/appendRun', { ...newer, id: 6, outcome: 'success' });
    expect(store.getters['automations/runSummary']('a')).toMatchObject({ total: 2, failures: 1, lastOutcome: 'success' });
  });

  test('inventory init preserves history for recipes that remain', async () => {
    const source: Automation = {
      id: 'old', type: 'device', friendlyname: 'Dial', description: '', enabled: true, schedules: [], triggers: [],
    };
    await store.dispatch('automations/init', [source]);
    store.commit('automations/openHistory', 'old');
    store.commit('automations/setHistory', { automationId: 'old', records: [{
      id: 1, automationId: 'old', triggerName: 'action', at: '2026-12-10T12:00:00Z', origin: 'device', outcome: 'success',
    }] });
    await store.dispatch('automations/init', [{ ...source, issue: 'updated reason' }]);
    expect(store.getters['automations/history']('old')).toHaveLength(1);
    expect(store.getters['automations/historyLoaded']('old')).toBe(true);
  });
});
