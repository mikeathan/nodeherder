import { computed, toValue, type MaybeRefOrGetter } from 'vue';
import { RouteName } from '@/types/router';
import type { ConnectionInstance } from '@/types/integrations';
import {
  connectionEntryState,
  connectionIdentity,
  connectionWidget,
  type ConnectionEntryState,
} from '@/domain/integrations/connection-board';
import { integrationTypeIcon } from '@/domain/integrations/catalog';
import { formatScheduleInterval } from '@/domain/schedule';
import { formatLocalDateTime } from '@/utils/date.utils';
import { useHubTimezone } from '@/composables/useHubTimezone';
import type { IconName } from '@/components/ui/icons';

/** Shared presentation for one fine-grained entry state in icon + text form. */
export interface IntegrationStatusView {
  label: string;
  tone: 'ok' | 'warn' | 'danger' | 'muted' | 'pending';
  icon: IconName;
}

const STATUS_VIEW: Record<ConnectionEntryState, IntegrationStatusView> = {
  ready: { label: 'Ready', tone: 'ok', icon: 'check' },
  stale: { label: 'Needs refreshing', tone: 'warn', icon: 'refresh' },
  error: { label: 'Error', tone: 'danger', icon: 'warn' },
  disabled: { label: 'Disabled', tone: 'muted', icon: 'disabled' },
  pending: { label: 'Checking…', tone: 'pending', icon: 'refresh' },
};

/**
 * Build every label, state, schedule and navigation target shared by list rows and cards.
 *
 * The composable owns display-only mapping, reading the hub display timezone and reacting to the
 * supplied instance/type/provider values. It performs no requests and does not mutate the instance.
 * @param item Configured integration instance (ref, computed or getter).
 * @param typeTitle Human-readable integration type title for this entry.
 * @param providerName Catalog provider display name, if known.
 * @returns Computed presentation fields used by entry components.
 */
export function useIntegrationEntry(
  item: MaybeRefOrGetter<ConnectionInstance>,
  typeTitle: MaybeRefOrGetter<string>,
  providerName: MaybeRefOrGetter<string | undefined> = ''
) {
  const { timezone } = useHubTimezone();
  const current = computed(() => toValue(item));
  const summary = computed(() => connectionWidget(current.value));
  const displayState = computed(() => connectionEntryState(current.value));
  const statusView = computed(() => STATUS_VIEW[displayState.value]);
  const typeId = computed(() => current.value.provider_key.split('/')[0]);
  const identity = computed(() =>
    connectionIdentity(current.value, toValue(typeTitle), toValue(providerName) ?? '')
  );
  const title = computed(() => identity.value.title);
  const typeLabel = computed(() => identity.value.typeLabel);
  const subtitleParts = computed(() =>
    [identity.value.providerLabel, current.value.postcode.trim()].filter((part): part is string => Boolean(part))
  );
  const schedule = computed(() => {
    const value = current.value.schedule;
    if (!value?.enabled) return 'Manual refresh';
    const interval = `Auto ${formatScheduleInterval(value.interval_seconds)}`;
    return value.next_due_at
      ? `${interval} · next ${formatLocalDateTime(value.next_due_at, timezone.value)}`
      : interval;
  });
  /**
   * Whether this integration updates continuously, so there is nothing to refresh on demand.
   *
   * Read from the instance because the server owns the answer.
   */
  const continuous = computed(() => current.value.continuous === true);
  const firstRow = computed(() => summary.value.rows[0]);
  const fallbackResult = computed(() =>
    displayState.value === 'ready' && !firstRow.value ? summary.value.status : ''
  );
  const reason = computed(() => {
    if (displayState.value !== 'error') return '';
    return current.value.last_error?.message ?? summary.value.status;
  });
  /**
   * Where the entry leads.
   *
   * A capability may name its own live surface, which is the page a person wants when they click a
   * continuously-read integration. Everything else falls back to the integration page.
   */
  const target = computed(() => {
    const own = summary.value.destination as { name: string; label: string } | undefined;
    if (!own) return { route: { name: RouteName.Integration, params: { id: current.value.id } }, label: 'integration' };
    return { route: { name: own.name }, label: own.label };
  });
  /** Accessible name matching the visible title and the destination the click opens. */
  const openLabel = computed(() => `Open ${title.value} ${target.value.label}`);
  const refreshText = computed(() =>
    current.value.operation_id ? 'Check status' : displayState.value === 'error' ? 'Retry' : 'Refresh'
  );
  const refreshLabel = computed(() => {
    if (current.value.operation_id) return `Check status for ${current.value.name}`;
    if (displayState.value === 'error') return `Retry ${current.value.name}`;
    return `Refresh ${current.value.name}`;
  });
  return {
    summary,
    displayState,
    statusView,
    typeId,
    typeIcon: computed(() => integrationTypeIcon(typeId.value)),
    title,
    typeLabel,
    subtitleParts,
    schedule,
    continuous,
    firstRow,
    fallbackResult,
    reason,
    target,
    openLabel,
    refreshText,
    refreshLabel,
  };
}
