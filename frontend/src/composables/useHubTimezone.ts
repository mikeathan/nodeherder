import { computed } from 'vue';
import { store } from '@/store';
import { displayTimeZoneLabel } from '@/utils/display-time';

/**
 * Hub-configured display zone and its label.
 *
 * Components read this instead of duplicating "saved zone or browser zone" in each
 * surface. `timezone` may be empty for a legacy payload; `label` always resolves to a
 * readable zone name.
 */
export function useHubTimezone() {
  const configured = computed(() => (store.getters['hub/timezone'] as string) || '');
  // Calendar and formatter helpers require a real IANA zone. A legacy/empty payload
  // follows the browser rather than handing Intl an empty string.
  const timezone = computed(() => configured.value || displayTimeZoneLabel());
  const label = computed(() => timezone.value);
  return { timezone, label, configured };
}
