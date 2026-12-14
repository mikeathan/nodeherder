import { Module } from 'vuex';
import { RootState } from '../../state';
import { AutomationModuleState } from './state';
import { AutomationHistoryCleared, AutomationHistorySnapshot, AutomationMap, Automation, Automations, AutomationRun, AutomationRunSummary, AutomationRunSummaryEntry } from '../../../types/automation.type';
import { automationPayload } from '@/contracts/automations';
import { isAutomationHistoryCleared, isAutomationRun, isAutomationRunSummary } from '@/domain/automation-history';

/** Keep the browser copy bounded even if the hub sends more (spec 071). */
const MAX_HISTORY_PER_AUTOMATION = 100;

/** Summarize bounded outcome entries directly (no full records needed). */
function summarizeEntries(entries: readonly AutomationRunSummaryEntry[]): AutomationRunSummary | undefined {
  if (!entries.length) return undefined;
  let failures = 0;
  for (const entry of entries) {
    if (entry.outcome === 'failure') failures += 1;
  }
  const last = entries[entries.length - 1];
  return {
    total: entries.length,
    failures,
    ...(last.at ? { lastAt: last.at } : {}),
    lastOutcome: last.outcome,
  };
}

function entriesFromRecords(records: readonly AutomationRun[]): AutomationRunSummaryEntry[] {
  return records.slice(-MAX_HISTORY_PER_AUTOMATION).map((record) => ({
    id: record.id,
    outcome: record.outcome,
    at: record.at,
  }));
}

/** Read the bounded real-run ring provided by the hub inventory summary. */
function entriesFromSummary(summary: AutomationRunSummary | undefined): AutomationRunSummaryEntry[] {
  if (!summary?.recent?.length) return [];
  return summary.recent
    .slice(-MAX_HISTORY_PER_AUTOMATION)
    .map((entry) => ({ id: entry.id, outcome: entry.outcome, at: entry.at }))
    .sort((a, b) => a.id - b.id)
    .slice(-MAX_HISTORY_PER_AUTOMATION);
}

function invalidateHistoryForGeneration(state: AutomationModuleState, id: string, generation: number): void {
  const keep = (record: AutomationRun) => record.generation === undefined || record.generation >= generation;
  if (state.history[id]) state.history[id] = state.history[id].filter(keep);
  if (state.historyPending[id]) state.historyPending[id] = state.historyPending[id].filter(keep);
  if (state.historyOpen[id] && state.historyLoaded[id]) {
    // The open dialog will reload the newer-generation snapshot; keeping it
    // loaded would mix old-generation records into later summaries.
    delete state.historyLoaded[id];
  }
}

function syncSummaryFromEntries(
  state: AutomationModuleState,
  id: string,
  entries: readonly AutomationRunSummaryEntry[]
): void {
  const bounded = entries.slice(-MAX_HISTORY_PER_AUTOMATION);
  if (!bounded.length) {
    delete state.runSummaryRecent[id];
    delete state.runSummaries[id];
    return;
  }
  state.runSummaryRecent[id] = bounded;
  state.runSummaries[id] = summarizeEntries(bounded)!;
}

function syncSummaryFromRecords(state: AutomationModuleState, id: string, records: readonly AutomationRun[]): void {
  const entries = entriesFromRecords(records);
  syncSummaryFromEntries(state, id, entries);
  if (entries.length) {
    state.runSummaryLastId[id] = Math.max(state.runSummaryLastId[id] ?? 0, entries[entries.length - 1].id);
  }
}

/**
 * Apply a clear to one automation's local summary/history. When a clearedThrough
 * watermark is present, newer records that raced ahead of the clear broadcast are
 * preserved and the summary is recomputed from them.
 */
function applyCleared(state: AutomationModuleState, id: string, clearedThrough: number | undefined): void {
  const open = Boolean(state.historyOpen[id]);
  if (clearedThrough === undefined) {
    if (open) {
      state.history[id] = [];
      state.historyLoaded[id] = true;
      delete state.historyPending[id];
      delete state.historyError[id];
    } else {
      delete state.history[id];
      delete state.historyLoaded[id];
      delete state.historyPending[id];
      delete state.historyError[id];
    }
    delete state.runSummaryRecent[id];
    delete state.runSummaries[id];
    delete state.runSummaryLastId[id];
    return;
  }
  if (open) {
    const combined = [...(state.history[id] ?? []), ...(state.historyPending[id] ?? [])]
      .filter((record) => record.id > clearedThrough)
      .sort((a, b) => a.id - b.id)
      .slice(-MAX_HISTORY_PER_AUTOMATION);
    state.history[id] = combined;
    state.historyLoaded[id] = true;
    delete state.historyPending[id];
    delete state.historyError[id];
    // Preserve newer summary-ring entries observed while the dialog was closed
    // too, not only records currently in the open cache/pending list.
    const byId = new Map<number, AutomationRunSummaryEntry>();
    for (const entry of state.runSummaryRecent[id] ?? []) {
      if (entry.id > clearedThrough) byId.set(entry.id, entry);
    }
    for (const record of combined) {
      byId.set(record.id, { id: record.id, outcome: record.outcome, at: record.at });
    }
    const union = [...byId.values()].sort((a, b) => a.id - b.id).slice(-MAX_HISTORY_PER_AUTOMATION);
    if (union.length) {
      syncSummaryFromEntries(state, id, union);
    } else {
      delete state.runSummaryRecent[id];
      delete state.runSummaries[id];
    }
    state.runSummaryLastId[id] = Math.max(
      state.runSummaryLastId[id] ?? 0,
      clearedThrough,
      union.length ? union[union.length - 1].id : 0,
    );
    return;
  }
  delete state.history[id];
  delete state.historyLoaded[id];
  delete state.historyPending[id];
  delete state.historyError[id];
  const kept = (state.runSummaryRecent[id] ?? []).filter((entry) => entry.id > clearedThrough);
  if (kept.length) {
    syncSummaryFromEntries(state, id, kept);
    state.runSummaryLastId[id] = Math.max(
      state.runSummaryLastId[id] ?? 0,
      clearedThrough,
      kept[kept.length - 1].id,
    );
  } else {
    delete state.runSummaryRecent[id];
    delete state.runSummaries[id];
    state.runSummaryLastId[id] = Math.max(state.runSummaryLastId[id] ?? 0, clearedThrough);
  }
}

export const AutomationModule: Module<AutomationModuleState, RootState> = {
  namespaced: true,

  state: () => ({
    automationsMap: {} as AutomationMap,
    initialized: false,
    runSummaries: {} as Record<string, AutomationRunSummary>,
    runSummaryRecent: {} as Record<string, AutomationRunSummaryEntry[]>,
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
      delete state.runSummaryRecent[id];
      delete state.runSummaryLastId[id];
    },

    clear(state: AutomationModuleState) {
      Object.entries(state.automationsMap).forEach(([key, value]) => {
        delete state.automationsMap[key];
      });

      state.initialized = false;
      state.runSummaries = {};
      state.runSummaryRecent = {};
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
      const id = snapshot.automationId;
      const current = state.historyGeneration[id] ?? 0;
      if (snapshot.generation !== undefined && snapshot.generation < current) return;
      if (snapshot.generation !== undefined) state.historyGeneration[id] = snapshot.generation;
      if (snapshot.cleared) {
        // Cleared snapshots advance fencing and summaries even for closed views.
        applyCleared(state, id, typeof snapshot.clearedThrough === 'number' ? snapshot.clearedThrough : undefined);
        return;
      }
      if (!state.historyOpen[id]) return;
      const merged = new Map<number, AutomationRun>();
      for (const run of [
        ...(state.history[id] ?? []),
        ...(state.historyPending[id] ?? []),
        ...snapshot.records,
      ]) {
        if (!isAutomationRun(run)) continue;
        // A snapshot generation also fences its records: stale records from an
        // interleaved clear must not survive even if the generation is newer.
        if (snapshot.generation !== undefined && run.generation !== undefined && run.generation < snapshot.generation) continue;
        merged.set(run.id, run);
      }
      delete state.historyPending[id];
      const bounded = [...merged.values()]
        .sort((a, b) => a.id - b.id)
        .slice(-MAX_HISTORY_PER_AUTOMATION);
      state.history[id] = bounded;
      state.historyLoaded[id] = true;
      delete state.historyError[id];
      syncSummaryFromRecords(state, id, bounded);
      if (!bounded.length) {
        delete state.runSummaryRecent[id];
        delete state.runSummaries[id];
      }
    },

    appendRun(state: AutomationModuleState, run: AutomationRun) {
      if (!isAutomationRun(run)) return;
      const id = run.automationId;
      const generation = state.historyGeneration[id] ?? 0;
      if (run.generation !== undefined) {
        if (run.generation < generation) return;
        if (run.generation > generation) {
          state.historyGeneration[id] = run.generation;
          invalidateHistoryForGeneration(state, id, run.generation);
          delete state.runSummaries[id];
          delete state.runSummaryRecent[id];
          delete state.runSummaryLastId[id];
        }
      }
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
          syncSummaryFromRecords(state, id, bounded);
          return;
        }
      }
      const lastId = state.runSummaryLastId[id] ?? 0;
      if (run.id <= lastId) return;
      const previous = state.runSummaries[id];
      const existing = state.runSummaryRecent[id] ?? [];
      if (existing.some((entry) => entry.id === run.id)) return;
      const entry = { id: run.id, outcome: run.outcome, at: run.at };
      if (previous === undefined || existing.length === previous.total) {
        // The ring covers every retained run, so cap eviction is exact.
        const entries = [...existing, entry].slice(-MAX_HISTORY_PER_AUTOMATION);
        syncSummaryFromEntries(state, id, entries);
      } else {
        // Compatibility path for an older inventory summary without per-run
        // entries: keep aggregate counts and still retain observed entries for
        // future clear-watermark reconciliation.
        const total = Math.min(MAX_HISTORY_PER_AUTOMATION, (previous.total ?? 0) + 1);
        const failures = Math.min(total, (previous.failures ?? 0) + (run.outcome === 'failure' ? 1 : 0));
        state.runSummaries[id] = {
          ...previous,
          total,
          failures,
          lastAt: run.at,
          lastOutcome: run.outcome,
        };
        state.runSummaryRecent[id] = [...existing, entry].slice(-MAX_HISTORY_PER_AUTOMATION);
      }
      state.runSummaryLastId[id] = run.id;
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
      delete state.historyPending[id];
      // Keep the generation (and compact summary ring) for lifecycle fencing
      // while the dialog is closed; only the detailed cache is dropped.
    },

    /** Drop cached history after a hub reconnect so the next open view reloads. */
    resetHistory(state: AutomationModuleState) {
      state.history = {};
      state.historyLoaded = {};
      state.historyGeneration = {};
      state.historyPending = {};
      // A restarted hub may fall back to in-memory or restored history with a
      // different ID epoch; drop summary state/fences so reconnect inventory and
      // live frames re-establish authoritative counts.
      state.runSummaries = {};
      state.runSummaryRecent = {};
      state.runSummaryLastId = {};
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
      const parsed: AutomationHistoryCleared | null = isAutomationHistoryCleared(payload) ? payload : null;
      if (!parsed) return;
      const generations = parsed.generations ?? {};
      for (const [id, next] of Object.entries(generations)) {
        if (typeof next === 'number') {
          state.historyGeneration[id] = Math.max(state.historyGeneration[id] ?? 0, next);
        }
      }
      const clearedThrough = typeof parsed.clearedThrough === 'number' ? parsed.clearedThrough : undefined;
      if (clearedThrough === undefined) {
        state.runSummaries = {};
        state.runSummaryRecent = {};
        state.runSummaryLastId = {};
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
        return;
      }
      const ids = new Set([
        ...Object.keys(state.automationsMap),
        ...Object.keys(state.runSummaries),
        ...Object.keys(state.runSummaryRecent),
        ...Object.keys(state.runSummaryLastId),
        ...Object.keys(state.history),
        ...Object.keys(state.historyOpen),
      ]);
      for (const id of ids) applyCleared(state, id, clearedThrough);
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
        delete state.runSummaryRecent[id];
        delete state.runSummaryLastId[id];
        delete state.history[id];
        delete state.historyLoaded[id];
        delete state.historyError[id];
        delete state.historyOpen[id];
        delete state.historyGeneration[id];
        delete state.historyPending[id];
      }
      automations.forEach((item: Automation) => {
        const { run, ...recipe } = item;
        state.automationsMap[item.id] = recipe as Automation;
        const validRun = run && isAutomationRunSummary(run) && run.total > 0 ? run : undefined;
        const currentGeneration = state.historyGeneration[item.id] ?? 0;
        const inventoryGeneration = validRun?.generation ?? 0;
        const inventoryEntries = entriesFromSummary(validRun);
        const latestInventoryId = inventoryEntries.length ? inventoryEntries[inventoryEntries.length - 1].id : 0;
        const localLastId = state.runSummaryLastId[item.id];
        const localEntries = state.runSummaryRecent[item.id] ?? [];
        let applyInventory = true;
        if (inventoryGeneration < currentGeneration) {
          applyInventory = false;
        } else {
          if (localLastId !== undefined && latestInventoryId < localLastId) applyInventory = false;
          if (
            applyInventory && inventoryGeneration === currentGeneration && localEntries.length > 0 &&
            inventoryEntries.length === 0 && (localLastId ?? 0) > 0
          ) {
            // Preserve exact locally observed entries over a legacy summary
            // that lacks per-run identities.
            applyInventory = false;
          }
        }
        if (inventoryGeneration > currentGeneration) {
          state.historyGeneration[item.id] = inventoryGeneration;
          invalidateHistoryForGeneration(state, item.id, inventoryGeneration);
          delete state.runSummaries[item.id];
          delete state.runSummaryRecent[item.id];
          delete state.runSummaryLastId[item.id];
        }
        if (!applyInventory) return;
        if (validRun) {
          state.runSummaries[item.id] = validRun;
          if (inventoryEntries.length) {
            state.runSummaryRecent[item.id] = inventoryEntries;
            state.runSummaryLastId[item.id] = Math.max(state.runSummaryLastId[item.id] ?? 0, latestInventoryId);
          } else {
            delete state.runSummaryRecent[item.id];
          }
        } else {
          delete state.runSummaries[item.id];
          delete state.runSummaryRecent[item.id];
        }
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
