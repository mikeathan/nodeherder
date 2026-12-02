import { readonly, ref } from 'vue';
import { isDefaultView, storedDefaultView, type DefaultView } from '@/domain/default-view';
import { safeStorage } from '@/utils/storage';

export const DEFAULT_VIEW_KEY = 'nodeherder_default_view';
const stored = safeStorage.getItem(DEFAULT_VIEW_KEY);
const preferred = ref<DefaultView | null>(storedDefaultView(stored));
/** Rewrites a legacy value once so later builds only read the current vocabulary. */
if (preferred.value !== null && preferred.value !== stored) safeStorage.setItem(DEFAULT_VIEW_KEY, preferred.value);

/** One browser-local start-view preference, also usable when storage is blocked. */
export function useDefaultView() {
  /**
   * Pins or unpins one start view. Invalid values are ignored; the stored value is
   * presentation-only and never contains household data.
   */
  function toggle(view: DefaultView) {
    if (!isDefaultView(view)) return;
    if (preferred.value === view) {
      preferred.value = null;
      safeStorage.removeItem(DEFAULT_VIEW_KEY);
      return;
    }
    preferred.value = view;
    safeStorage.setItem(DEFAULT_VIEW_KEY, view);
  }
  return { preferred: readonly(preferred), toggle };
}
