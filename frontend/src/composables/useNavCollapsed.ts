import { ref } from 'vue';
import { safeStorage } from '@/utils/storage';

/** Browser-local presentation preference; never household data or authentication state. */
export const NAV_COLLAPSED_STORAGE_KEY = 'nodeherder_nav_collapsed';

function readCollapsed(): boolean {
  return safeStorage.getItem(NAV_COLLAPSED_STORAGE_KEY) === '1';
}

const collapsed = ref(readCollapsed());

/**
 * Shared desktop navigation rail preference. Collapsing hides the sidebar and reveals the
 * existing header menu button to expand it again; mobile drawer state stays independent.
 *
 * @returns Reactive collapsed flag plus collapse/expand/toggle commands that persist locally.
 */
export function useNavCollapsed() {
  function set(value: boolean) {
    collapsed.value = value;
    safeStorage.setItem(NAV_COLLAPSED_STORAGE_KEY, value ? '1' : '0');
  }
  return {
    collapsed,
    collapse: () => set(true),
    expand: () => set(false),
    toggle: () => set(!collapsed.value),
  };
}
