import { Module } from 'vuex';
import { RootState } from '../../state';
import { AutomationModuleState } from './state';
import { AutomationHistoryCleared, AutomationHistorySnapshot, AutomationMap, Automation, Automations, AutomationRun, AutomationRunSummary } from '../../../types/automation.type';
import { automationPayload } from '@/contracts/automations';
import { isAutomationHistoryCleared, isAutomationRun, isAutomationRunSummary, summarizeAutomationRuns } from '@/domain/automation-history';

/** Keep the browser copy bounded even if the hub sends more (spec 071). */
const MAX_HISTORY_PER_AUTOMATION = 100;

export const AutomationModule: Module<AutomationModuleState, RootState> = {
  namespaced: true,

  state: () => ({
    automationsMap: {} as AutomationMap,
    initialized: false,
    runSummaries: {} as Record<string, AutomationRunSummary>,
    runSummaryLastId: {} as Record<string, number>,
    history: {} as Record<string, AutomationRun[]>,
    historyLoaded: {} as Record<string, boolean>,
    historyError: {} as Record<string, string>,
    historyOpen: {} as Record<string, number>,
    historyGeneration: {} as Record<string, number>,
    historyPending: {} as Record<string, AutomationRun[]>,
  }),

  getters: {
    listAll: (state: AutomationModuleState) => (): Automations => {
      return Object.values(state.automationsMap) as Automations;
    },

    initialized: (state: AutomationModuleState) => (): boolean => state.initialized,

    find:
      (state: AutomationModuleState) =>
      (id: string): Automation => {
        return state.automationsMap[id];
      },

    /** Bounded row summary for one automation; undefined when it has no retained runs. */
    runSummary:
      (state: AutomationModuleState) =>
      (id: string): AutomationRunSummary | undefined => {
        return state.runSummaries[id];
      },

    /** Bounded run records for one automation; empty when not loaded. */
    history:
      (state: AutomationModuleState) =>
      (id: string): AutomationRun[] => {
        return state.history[id] ?? [];
      },

    /** Whether this tab has requested the automation's history. */
    historyLoaded:
      (state: AutomationModuleState) =>
      (id: string): boolean => {
        return state.historyLoaded[id] === true;
      },

    /** Bounded history read failure for one automation, if any. */
    historyError:
      (state: AutomationModuleState) =>
      (id: string): string => {
        return state.historyError[id] ?? '';
      },
  },

  mutations: {
    add(state: AutomationModuleState, automation: Automation) {
      state.automationsMap[automation.id] = automation;
    },

    update(state: AutomationModuleState, automation: Automation) {
      if (automation.id in state.automationsMap) {
        state.automationsMap[automation.id] = automation;
      }
    },

    delete(state: AutomationModuleState, id: string) {
      delete state.automationsMap[id];
      delete state.runSummaries[id];
      delete state.runSummaryLastId[id];
    },

    clear(state: AutomationModuleState) {
      Object.entries(state.automationsMap).forEach(([key, value]) => {
        delete state.automationsMap[key];
      });

      state.initialized = false;
      state.runSummaries = {};
      state.runSummaryLastId = {};
      state.history = {};
      state.historyLoaded = {};
      state.historyError = {};
      state.historyOpen = {};
      state.historyGeneration = {};
      state.historyPending = {};
    },

    /** Merge a snapshot with any live records already received, deduped by run id. */
    setHistory(state: AutomationModuleState, snapshot: AutomationHistorySnapshot) {
      if (!snapshot || typeof snapshot.automationId !== 'string' || !Array.isArray(snapshot.records)) return;
      if (!state.historyOpen[snapshot.automationId]) return;
      const current = state.historyGeneration[snapshot.automationId] ?? 0;
      if (snapshot.generation !== undefined && snapshot.generation < current) return;
      if (snapshot.generation !== undefined) state.historyGeneration[snapshot.automationId] = snapshot.generation;
      if (snapshot.cleared) {
        state.history[snapshot.automationId] = [];
        state.historyLoaded[snapshot.automationId] = true;
        delete state.historyPending[snapshot.automationId];
        delete state.historyError[snapshot.automationId];
        delete state.runSummaries[snapshot.automationId];
        delete state.runSummaryLastId[snapshot.automationId];
        return;
      }
      const merged = new Map<number, AutomationRun>();
      for (const run of [
        ...(state.history[snapshot.automationId] ?? []),
        ...(state.historyPending[snapshot.automationId] ?? []),
        ...snapshot.records,
      ]) {
        if (!isAutomationRun(run)) continue;
        // A snapshot generation also fences its records: stale records from an
        // interleaved clear must not survive even if the generation is newer.
        if (snapshot.generation !== undefined && run.generation !== undefined && run.generation < snapshot.generation) continue;
        merged.set(run.id, run);
      }
      delete state.historyPending[snapshot.automationId];
      state.history[snapshot.automationId] = [...merged.values()]
        .sort((a, b) => a.id - b.id)
        .slice(-MAX_HISTORY_PER_AUTOMATION);
      state.historyLoaded[snapshot.automationId] = true;
      delete state.historyError[snapshot.automationId];
      const summary = summarizeAutomationRuns(state.history[snapshot.automationId]);
      if (summary.total > 0) state.runSummaries[snapshot.automationId] = summary;
      else delete state.runSummaries[snapshot.automationId];
      const lastId = state.history[snapshot.automationId].reduce((max, record) => Math.max(max, record.id), 0);
      if (lastId > 0) {
        state.runSummaryLastId[snapshot.automationId] = Math.max(state.runSummaryLastId[snapshot.automationId] ?? 0, lastId);
      }
    },

    appendRun(state: AutomationModuleState, run: AutomationRun) {
      if (!isAutomationRun(run)) return;
      const id = run.automationId;
      const generation = state.historyGeneration[id] ?? 0;
      if (run.generation !== undefined && run.generation < generation) return;
      if (state.historyOpen[id]) {
        if (!state.historyLoaded[id]) {
          // The snapshot may have been copied before this run; merge it when the
          // reply arrives instead of dropping the live row.
          const pending = state.historyPending[id] ?? [];
          if (pending.some((record) => record.id === run.id)) return;
          pending.push(run);
          state.historyPending[id] = pending.slice(-MAX_HISTORY_PER_AUTOMATION);
        } else {
          const records = state.history[id] ?? [];
          if (records.some((record) => record.id === run.id)) return;
          const bounded = [...records, run]
            .sort((a, b) => a.id - b.id)
            .slice(-MAX_HISTORY_PER_AUTOMATION);
          state.history[id] = bounded;
          const summary = summarizeAutomationRuns(bounded);
          if (summary.total > 0) state.runSummaries[id] = summary;
          else delete state.runSummaries[id];
          state.runSummaryLastId[id] = Math.max(state.runSummaryLastId[id] ?? 0, run.id);
          return;
        }
      }
      const lastId = state.runSummaryLastId[id] ?? 0;
      if (run.id <= lastId) return;
      state.runSummaryLastId[id] = run.id;
      const previous = state.runSummaries[id];
      const total = Math.min(MAX_HISTORY_PER_AUTOMATION, (previous?.total ?? 0) + 1);
      const failures = Math.min(total, (previous?.failures ?? 0) + (run.outcome === 'failure' ? 1 : 0));
      state.runSummaries[id] = {
        total,
        failures,
        lastAt: run.at,
        lastOutcome: run.outcome,
      };
    },

    /** Mark one history dialog mounted; live appends are only kept while open. */
    openHistory(state: AutomationModuleState, id: string) {
      state.historyOpen[id] = (state.historyOpen[id] ?? 0) + 1;
    },

    /** Mark one history dialog unmounted and drop its cache (spec 071 AC-09). */
    closeHistory(state: AutomationModuleState, id: string) {
      const next = (state.historyOpen[id] ?? 1) - 1;
      if (next > 0) {
        state.historyOpen[id] = next;
        return;
      }
      delete state.historyOpen[id];
      delete state.history[id];
      delete state.historyLoaded[id];
      delete state.historyError[id];
      delete state.historyGeneration[id];
      delete state.historyPending[id];
    },

    /** Drop cached history after a hub reconnect so the next open view reloads. */
    resetHistory(state: AutomationModuleState) {
      state.history = {};
      state.historyLoaded = {};
      state.historyGeneration = {};
      state.historyPending = {};
    },

    /** Show the offline state for every open history dialog. */
    markHistoryOffline(state: AutomationModuleState) {
      for (const id of Object.keys(state.historyOpen)) {
        state.historyError[id] = 'Not connected to the hub. Reconnect and retry.';
      }
    },

    setHistoryError(state: AutomationModuleState, { id, error }: { id: string; error: string }) {
      if (!state.historyOpen[id]) return;
      state.historyError[id] = error;
    },

    clearHistoryError(state: AutomationModuleState, id: string) {
      delete state.historyError[id];
    },

    /** Clear every local summary/history view after the hub confirms a clear-all. */
    clearAllHistory(state: AutomationModuleState, payload: unknown) {
      state.runSummaries = {};
      state.runSummaryLastId = {};
      const parsed: AutomationHistoryCleared | null = isAutomationHistoryCleared(payload) ? payload : null;
      const generations = parsed?.generations ?? {};
      for (const [id, next] of Object.entries(generations)) {
        if (typeof next === 'number') {
          state.historyGeneration[id] = Math.max(state.historyGeneration[id] ?? 0, next);
        }
      }
      for (const id of Object.keys(state.historyOpen)) {
        state.history[id] = [];
        state.historyLoaded[id] = true;
        delete state.historyPending[id];
        delete state.historyError[id];
      }
      for (const id of Object.keys(state.history)) {
        if (state.historyOpen[id]) continue;
        delete state.history[id];
        delete state.historyLoaded[id];
        delete state.historyError[id];
        delete state.historyPending[id];
      }
    },
  },

  actions: {
    /** Replace the inventory while preserving history for recipes that remain. */
    init({ state }, automations: Automations) {
      const next = new Set(automations.map((item) => item.id));
      for (const id of Object.keys(state.automationsMap)) {
        if (next.has(id)) continue;
        delete state.automationsMap[id];
        delete state.runSummaries[id];
        delete state.runSummaryLastId[id];
        delete state.history[id];
        delete state.historyLoaded[id];
        delete state.historyError[id];
        delete state.historyOpen[id];
        delete state.historyGeneration[id];
        delete state.historyPending[id];
      }
      state.runSummaries = {};
      state.runSummaryLastId = {};
      automations.forEach((item: Automation) => {
        const { run, ...recipe } = item;
        state.automationsMap[item.id] = recipe as Automation;
        if (run && isAutomationRunSummary(run) && run.total > 0) state.runSummaries[item.id] = run;
      });
      state.initialized = true;
    },

    async save({ commit, dispatch }, automation: Automation) {
      const payload = automationPayload(automation);
      const sent = await dispatch('ws/emit', { event: 'saveAutomation', message: payload }, { root: true });
      if (!sent) return false;
      // Keep the inventory-only status/issue in the optimistic row so an
      // unavailable recipe is not shown as runnable after a save attempt.
      commit('add', {
        ...payload,
        ...(automation.status ? { status: automation.status } : {}),
        ...(automation.issue ? { issue: automation.issue } : {}),
      });
      return true;
    },

    /**
     * Move an orphaned recipe to a replacement id (spec 107). The move is not
     * applied locally until the hub broadcasts the new inventory; a failed or
     * offline request therefore leaves the old recipe and UI unchanged.
     */
    retarget({ dispatch }, { fromId, automation }: { fromId: string; automation: Automation }) {
      const payload = automationPayload(automation);
      return dispatch('ws/emit', { event: 'retargetAutomation', message: { fromId, automation: payload } }, { root: true });
    },

    delete({ commit, dispatch, rootState }, id: string) {
      commit('delete', id);
      dispatch('ws/emit', { event: 'deleteAutomation', message: { id: id } }, { root: true });
    },

    /** Request the bounded history snapshot for one automation. */
    async loadHistory({ commit, dispatch }, id: string) {
      commit('clearHistoryError', id);
      const sent = await dispatch('ws/emit', { event: 'loadAutomationHistory', message: { automationId: id } }, { root: true });
      if (!sent) commit('setHistoryError', { id, error: 'Not connected to the hub. Reconnect and retry.' });
    },

    setHistory({ commit }, snapshot: AutomationHistorySnapshot) {
      commit('setHistory', snapshot);
    },

    setHistoryError({ commit }, { id, error }: { id: string; error: string }) {
      commit('setHistoryError', { id, error });
    },

    /** Clear one automation's history; the hub replies with an empty snapshot. */
    async clearHistory({ commit, dispatch }, id: string) {
      const sent = await dispatch('ws/emit', { event: 'clearAutomationHistory', message: { automationId: id } }, { root: true });
      if (!sent) commit('setHistoryError', { id, error: 'Not connected to the hub. Reconnect and retry.' });
      return sent;
    },
  },
};
