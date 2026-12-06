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
  const timezone = computed(() => (store.getters['hub/timezone'] as string) || '');
  const label = computed(() => timezone.value || displayTimeZoneLabel());
  return { timezone, label };
}
