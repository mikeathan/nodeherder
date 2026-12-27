import { readonly, ref } from 'vue';
import {
  DEFAULT_INTEGRATION_VIEW,
  isIntegrationView,
  storedIntegrationView,
  type IntegrationView,
} from '@/domain/integrations/integration-view';
import { safeStorage } from '@/utils/storage';

/** Browser-local key holding only the Integrations presentation choice. */
export const INTEGRATIONS_VIEW_KEY = 'nodeherder_integrations_view';

const initial = storedIntegrationView(safeStorage.getItem(INTEGRATIONS_VIEW_KEY));
const view = ref<IntegrationView>(initial);

/**
 * Shared presentation state for the Integrations board, defaulting to List and persisting
 * only the chosen view name. Selecting the default clears storage so no preference is kept.
 * @returns Readonly current view and a setter that validates and persists changes.
 */
export function useIntegrationView() {
  /**
   * Switch the Integrations board presentation. Unsupported runtime values are ignored.
   * @param next Requested view; List removes the stored preference, Card stores `card`.
   */
  function setView(next: IntegrationView) {
    if (!isIntegrationView(next)) return;
    view.value = next;
    if (next === DEFAULT_INTEGRATION_VIEW) safeStorage.removeItem(INTEGRATIONS_VIEW_KEY);
    else safeStorage.setItem(INTEGRATIONS_VIEW_KEY, next);
  }
  return { view: readonly(view), setView };
}
