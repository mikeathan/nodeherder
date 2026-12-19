/*
 * Editable copy of one automation (spec 007 US-04, AC-10…AC-15; spec 107 re-target).
 * The draft is a JSON copy of the stored automation, so saving without edits sends exactly
 * what the hub sent (AC-14). New automations start from the triggering device. Validation
 * runs on every change, including source-device checks for an orphaned recipe.
 */
import { computed, ref, watch } from 'vue';
import { store } from '@/store';
import { Automation, AutomationStatus } from '@/types/automation.type';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';
import { cloneAutomation, newAutomation, sameAutomation, validateAutomation } from '@/domain/automation';
import { findDevice } from './useHub';
import { useAutomations } from './useAutomations';

/** Wait for the inventory broadcast to confirm a re-target move. */
function waitForInventoryMove(fromId: string, toId: string, timeoutMs = 10_000): Promise<boolean> {
  return new Promise((resolve) => {
    const deadline = Date.now() + timeoutMs;
    const check = () => {
      const find = store.getters['automations/find'] as (id: string) => Automation | undefined;
      if (!find(fromId) && find(toId)) {
        resolve(true);
        return;
      }
      if (Date.now() >= deadline) {
        resolve(false);
        return;
      }
      setTimeout(check, 50);
    };
    check();
  });
}

/**
 * Builds the editable draft for one automation route id.
 *
 * @param id Getter for the route id; may be a device id for a new automation.
 * @param integrationCatalog Getter for the loaded integration signal catalog; absent keeps
 * only structural validation while the backend enforces references at save.
 * @returns Draft/baseline state and save/discard/remove actions. Saving a changed
 * source id dispatches the guarded re-target move (spec 107) instead of a normal save.
 */
export function useAutomationDraft(
  id: () => string,
  integrationCatalog?: () => AutomationSignalCatalog | null
) {
  const { find, save: saveAutomation, retarget, remove: removeAutomation, loaded, automations } = useAutomations();

  const stored = computed(() => find(id()) as Automation | undefined);
  const isNew = computed(() => !stored.value && (!draft.value || draft.value.id === id()));
  const originalId = computed(() => stored.value?.id ?? baseline.value?.id ?? id());
  const draft = ref<Automation | null>(null);
  /** What the draft is compared with: the stored automation, or the blank new one. */
  const baseline = ref<Automation | null>(null);

  function load() {
    const source = stored.value ?? (findDevice(id()) ? newAutomation(findDevice(id())!) : null);
    baseline.value = source ? cloneAutomation(source) : null;
    draft.value = source ? cloneAutomation(source) : null;
  }

  const dirty = computed(() => !!draft.value && (isNew.value || !baseline.value || !sameAutomation(draft.value, baseline.value)));
  /** True when the editor moved the recipe to a replacement host id. */
  const sourceChanged = computed(() => !!draft.value && draft.value.id !== originalId.value);

  const status = computed<AutomationStatus | undefined>(() => (stored.value ? stored.value.status : undefined));
  const occupiedIds = computed(() => automations.value.filter((a) => a.id !== originalId.value).map((a) => a.id));

  // (re)load when the id changes, when automations arrive, or when the hub updates this one
  // while there are no local edits. A changed source id is a local edit and must survive
  // unrelated inventory broadcasts.
  watch([id, stored, loaded, () => !!findDevice(id())], () => {
    if (!draft.value || !dirty.value) load();
  }, { immediate: true });

  const validation = computed(() =>
    draft.value
      ? validateAutomation(draft.value, findDevice, {
          requireSource: status.value === 'missing-device',
          checkSourceProperties: status.value === 'missing-device' || status.value === 'unavailable' || sourceChanged.value,
          occupiedIds: occupiedIds.value,
          integrationCatalog: integrationCatalog?.() ?? null,
        })
      : { errors: [], warnings: [] }
  );

  return {
    draft,
    stored,
    originalId,
    sourceChanged,
    status,
    occupiedIds,
    isNew,
    dirty,
    validation,
    discard: load,
    /** Sends the draft to the hub. Returns false when validation or offline blocks it. */
    async save(): Promise<boolean> {
      if (!draft.value || validation.value.errors.length) return false;
      const payload = cloneAutomation(draft.value);
      if (payload.id !== originalId.value) {
        // Re-target is not committed optimistically: wait for the hub inventory
        // broadcast so a rejected/offline move leaves the editor on the old recipe.
        const sent = await retarget(originalId.value, payload);
        if (!sent) return false;
        if (!(await waitForInventoryMove(originalId.value, payload.id))) {
          store.dispatch('alerts/showError', 'The move may still be processing. The automations list will refresh when the hub answers.', { root: true });
          store.dispatch('ws/emit', { event: 'loadAutomations' }, { root: true });
          return false;
        }
      } else {
        const sent = await saveAutomation(payload);
        if (!sent) return false;
      }
      baseline.value = cloneAutomation(payload);
      return true;
    },
    remove() {
      if (draft.value && !isNew.value) removeAutomation(originalId.value);
    },
  };
}
