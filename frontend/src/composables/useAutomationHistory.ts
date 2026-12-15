/*
 * Bounded automation run history for one dialog (spec 071). The store owns the records and
 * live appends; this composable requests the snapshot, exposes a bounded error, and
 * registers the dialog so records stop when it closes.
 */
import { computed, getCurrentInstance, onBeforeUnmount, watch } from 'vue';
import { store } from '@/store';
import { AutomationRun } from '@/types/automation.type';

/**
 * Binds a history dialog to one automation id.
 *
 * @param id Getter for the automation id; an empty id performs no request.
 * @returns Reactive records/loaded/error state plus load and clear actions. The
 * dialog is registered while mounted; unmounting forgets the cache and stops live appends.
 */
export function useAutomationHistory(id: () => string) {
  const records = computed(() => store.getters['automations/history'](id()) as AutomationRun[]);
  const loaded = computed(() => store.getters['automations/historyLoaded'](id()) as boolean);
  const error = computed(() => store.getters['automations/historyError'](id()) as string);

  /** Request the hub snapshot; safe to call again after a reconnect or failure. */
  const load = () => {
    const automationId = id();
    if (automationId) store.dispatch('automations/loadHistory', automationId);
  };

  /** Clear the hub and local copies; never changes the automation's enabled state. */
  const clear = () => {
    const automationId = id();
    if (automationId) store.dispatch('automations/clearHistory', automationId);
  };

  const automationId = id();
  let active = true;
  if (automationId) store.commit('automations/openHistory', automationId);
  if (getCurrentInstance()) {
    onBeforeUnmount(() => {
      active = false;
      if (automationId) store.commit('automations/closeHistory', automationId);
    });
  }

  // The dialog mounts when opened, so this is the one request per open. A reconnect
  // retries an unloaded or failed view instead of leaving it on "Loading history…".
  watch(id, () => load(), { immediate: true });
  watch(
    () => store.getters['ws/getConnectionStatus'],
    (status) => {
      if (status === 'connected' && (!loaded.value || !!error.value)) load();
    }
  );
  // A newer generation invalidates an already-loaded open dialog; request the
  // fresh snapshot so it does not remain on "Loading history..." indefinitely.
  watch(loaded, (isLoaded, wasLoaded) => {
    if (active && wasLoaded && !isLoaded) load();
  });

  return { records, loaded, error, load, clear };
}
