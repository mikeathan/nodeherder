import { computed, ref } from 'vue';
import { useRouter } from 'vue-router';
import { store } from '@/store';
import type { GroupsState } from '@/store/modules/groups';
import type { DeviceGroupsLayout } from '@/types/groups';
import { GroupsError } from '@/services/groups';
import { RouteName } from '@/types/router';

/** Session-scoped state and transport helpers for the canonical device groups layout. */
export function useDeviceGroups() {
  const router = useRouter();
  const state = computed(() => (store.state as { groups: GroupsState }).groups);
  const layout = computed(() => state.value.layout);
  const groups = computed(() => layout.value?.groups ?? []);
  const assignments = computed(() => layout.value?.assignments ?? {});
  const busy = ref(false);
  const loading = ref(false);
  const error = ref<string | null>(null);

  async function handleFailure(cause: unknown, fallback: string, signal: AbortSignal): Promise<void> {
    if (signal.aborted) return;
    if (cause instanceof GroupsError && cause.status === 401) {
      store.commit('auth/logout');
      await router.replace({ name: RouteName.Login });
      return;
    }
    error.value = cause instanceof GroupsError ? cause.message : fallback;
  }

  /** Reload accepted groups; failures keep the last accepted layout and surface a safe message. */
  async function load(signal: AbortSignal = new AbortController().signal): Promise<boolean> {
    if (loading.value || busy.value) return false;
    loading.value = true;
    error.value = null;
    try {
      await store.dispatch('groups/read', signal);
      return true;
    } catch (cause) {
      await handleFailure(cause, 'Groups could not be loaded.', signal);
      return false;
    } finally {
      loading.value = false;
    }
  }

  /**
   * Save one revision-fenced proposal. Accepted state stays untouched on failure; after a
   * successful save, refresh Home so bound headings/bindings reflect group rename/delete.
   */
  async function save(proposal: DeviceGroupsLayout): Promise<boolean> {
    if (busy.value || loading.value) return false;
    busy.value = true;
    error.value = null;
    const controller = new AbortController();
    try {
      await store.dispatch('groups/save', { proposal, signal: controller.signal });
      try {
        await store.dispatch('home/read', new AbortController().signal);
      } catch {
        // Groups are saved; Home's next load/focus refresh will converge its binding.
      }
      return true;
    } catch (cause) {
      await handleFailure(cause, 'Groups could not be saved.', controller.signal);
      return false;
    } finally {
      busy.value = false;
    }
  }

  return {
    layout,
    groups,
    assignments,
    busy,
    loading,
    error,
    load,
    save,
  };
}
