<script setup lang="ts">
  import { computed } from 'vue';
  import { RouteName } from '@/types/router';
  import type { ConnectionInstance } from '@/types/integrations';
  import {
    connectionEntryState,
    connectionWidget,
    type ConnectionEntryState,
  } from '@/domain/integrations/connection-board';
  import { integrationTypeIcon } from '@/domain/integrations/catalog';
  import { formatScheduleInterval } from '@/domain/schedule';
  import { formatLocalDateTime } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  interface StatusPresentation {
    label: string;
    tone: 'ok' | 'warn' | 'danger' | 'muted' | 'pending';
    icon: IconName;
  }

  const STATUS_VIEW: Record<ConnectionEntryState, StatusPresentation> = {
    ready: { label: 'Ready', tone: 'ok', icon: 'check' },
    stale: { label: 'Needs refreshing', tone: 'warn', icon: 'refresh' },
    error: { label: 'Error', tone: 'danger', icon: 'warn' },
    disabled: { label: 'Disabled', tone: 'muted', icon: 'disabled' },
    pending: { label: 'Checking…', tone: 'pending', icon: 'refresh' },
  };

  const props = defineProps<{
    item: ConnectionInstance;
    typeTitle: string;
    providerName?: string;
    showTypeLabel: boolean;
    editing: boolean;
    busy: boolean;
    first: boolean;
    last: boolean;
  }>();
  const { timezone } = useHubTimezone();
  defineEmits<{
    open: [event: MouseEvent];
    refresh: [];
    hide: [];
    move: [offset: number];
  }>();

  const summary = computed(() => connectionWidget(props.item));
  const displayState = computed(() => connectionEntryState(props.item));
  const statusView = computed(() => STATUS_VIEW[displayState.value]);
  const typeId = computed(() => props.item.provider_key.split('/')[0]);
  const schedule = computed(() => {
    const value = props.item.schedule;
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
  const continuous = computed(() => props.item.continuous === true);
  const firstRow = computed(() => summary.value.rows[0]);
  const fallbackResult = computed(() =>
    displayState.value === 'ready' && !firstRow.value ? summary.value.status : ''
  );
  const reason = computed(() => {
    if (displayState.value !== 'error') return '';
    return props.item.last_error?.message ?? summary.value.status;
  });
  const providerLabel = computed(() => {
    const provider = props.providerName?.trim() ?? '';
    return provider && provider !== props.item.name ? provider : '';
  });
  const subtitleParts = computed(() =>
    [providerLabel.value, props.item.postcode.trim()].filter((part): part is string => Boolean(part))
  );
  /**
   * Where the entry leads.
   *
   * A capability may name its own live surface, which is the page a person wants when they click a
   * continuously-read integration. Everything else falls back to the integration page.
   */
  const target = computed(() => {
    const own = summary.value.destination as { name: string; label: string } | undefined;
    if (!own) return { route: { name: RouteName.Integration, params: { id: props.item.id } }, label: 'integration' };
    return { route: { name: own.name }, label: own.label };
  });
  /** Accessible name that matches what the click actually opens. */
  const openLabel = computed(() => `Open ${props.item.name} ${target.value.label}`);
  const refreshText = computed(() =>
    props.item.operation_id ? 'Check status' : displayState.value === 'error' ? 'Retry' : 'Refresh'
  );
  const refreshLabel = computed(() => {
    if (props.item.operation_id) return `Check status for ${props.item.name}`;
    if (displayState.value === 'error') return `Retry ${props.item.name}`;
    return `Refresh ${props.item.name}`;
  });
</script>

<template>
  <article
    class="inv-row"
    :class="[`tone-${displayState}`, { 'is-editing': editing }]"
    :aria-label="item.name"
    :data-instance-id="item.id">
    <div class="inv-name">
      <span class="inv-icon">
        <component v-if="summary.icon" :is="summary.icon.component" v-bind="summary.icon.props" />
        <UiIcon v-else :name="integrationTypeIcon(typeId)" />
      </span>
      <div class="inv-name-copy">
        <h3>
          <span v-if="editing">{{ item.name }}</span>
          <!--
            The link carries an overlay so the whole row is the target rather than the name alone.
            Only the name is focusable, keeping one tab stop per integration instead of a full-width
            link plus its own actions.
          -->
          <RouterLink
            v-else
            :to="target.route"
            class="inv-link"
            :data-instance-id="item.id"
            :aria-label="openLabel"
            @click="$emit('open', $event)"
            >{{ item.name }}</RouterLink
          >
        </h3>
        <span v-if="showTypeLabel || subtitleParts.length" class="provider">
          <span v-if="showTypeLabel" class="inv-type-label"
            >{{ typeTitle }}<template v-if="subtitleParts.length"> · </template></span
          >
          {{ subtitleParts.join(' · ') }}
        </span>
      </div>
    </div>

    <div class="inv-result">
      <p v-if="firstRow" class="result-main">
        <span>{{ firstRow.name }}</span>
        <strong>{{ firstRow.date }}</strong>
        <span v-if="summary.remaining" class="result-more"
          >+{{ summary.remaining }} {{ summary.remainingLabel }}</span
        >
      </p>
      <p v-else-if="fallbackResult" class="result-main">{{ fallbackResult }}</p>
      <p class="result-meta">{{ continuous ? 'Continuous' : schedule }}</p>
    </div>

    <div class="inv-status">
      <span class="status-pill" :class="`tone-${statusView.tone}`">
        <UiIcon :name="statusView.icon" />
        {{ statusView.label }}
      </span>
      <span v-if="reason" class="inv-reason">{{ reason }}</span>
      <span v-if="summary.checked" class="inv-checked">Checked {{ summary.checked }}</span>
    </div>

    <div class="inv-actions">
      <template v-if="editing">
        <UiButton
          variant="ghost"
          icon="moveUp"
          :label="`Move ${item.name} earlier`"
          :disabled="busy || first"
          data-move="-1"
          @click="$emit('move', -1)" />
        <UiButton
          variant="ghost"
          icon="moveDown"
          :label="`Move ${item.name} later`"
          :disabled="busy || last"
          data-move="1"
          @click="$emit('move', 1)" />
        <UiButton
          variant="ghost"
          icon="hide"
          :aria-label="`Hide ${item.name} from page`"
          :disabled="busy"
          @click="$emit('hide')"
          ><span>Hide</span></UiButton
        >
      </template>
      <template v-else>
        <UiButton
          v-if="!continuous && item.enabled"
          size="sm"
          :icon="item.operation_id ? 'interview' : 'refresh'"
          :aria-label="refreshLabel"
          :disabled="busy"
          @click="$emit('refresh')"
          >{{ refreshText }}</UiButton
        >
        <UiButton
          variant="ghost"
          icon="settings"
          :to="{ name: RouteName.Integration, params: { id: item.id } }"
          :label="`Open ${item.name} settings`" />
      </template>
    </div>
  </article>
</template>

<style scoped>
  .inv-row {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1.15fr) minmax(0, 1.35fr) minmax(7.75rem, 0.85fr) auto;
    gap: 0.75rem;
    align-items: center;
    min-width: 0;
    padding: 0.65rem 0.8rem;
    border-top: 1px solid var(--nh-border);
    background: var(--nh-surface);
  }
  .inv-row:first-of-type {
    border-top: 0;
  }
  .inv-row:hover {
    background: color-mix(in srgb, var(--nh-surface-2) 34%, transparent);
  }
  .inv-row.tone-stale {
    box-shadow: inset 3px 0 0 var(--nh-warn);
  }
  .inv-row.tone-error {
    box-shadow: inset 3px 0 0 var(--nh-danger);
  }
  .inv-row.tone-disabled {
    background: color-mix(in srgb, var(--nh-surface) 76%, var(--nh-bg));
  }
  .inv-row.tone-disabled .inv-icon {
    color: var(--nh-text-muted);
  }
  .inv-name {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    min-width: 0;
  }
  .inv-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 2.15rem;
    height: 2.15rem;
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    color: var(--nh-accent);
  }
  .inv-icon :deep(.nh-ic),
  .inv-icon :deep(svg) {
    width: 1.15rem;
    height: 1.15rem;
  }
  .inv-name-copy {
    min-width: 0;
  }
  .inv-name h3 {
    margin: 0;
    font-size: 0.82rem;
    font-weight: 650;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .inv-link {
    text-decoration: none;
  }
  .inv-link:hover {
    text-decoration: underline;
  }
  .inv-link::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
  }
  .inv-link:focus-visible {
    outline: none;
  }
  .inv-link:focus-visible::after {
    outline: 3px solid var(--nh-focus);
    outline-offset: -3px;
  }
  .provider {
    display: block;
    margin-top: 0.1rem;
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    overflow-wrap: anywhere;
  }
  .inv-type-label {
    display: none;
  }
  .inv-result {
    min-width: 0;
  }
  .result-main {
    display: flex;
    flex-wrap: wrap;
    gap: 0.2rem 0.35rem;
    margin: 0;
    color: var(--nh-text);
    font-size: 0.78rem;
    line-height: 1.4;
    overflow-wrap: anywhere;
  }
  .result-main strong {
    font-weight: 600;
  }
  .result-more {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
  }
  .result-meta {
    margin: 0.15rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }
  .inv-status {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
    min-width: 0;
  }
  .status-pill {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    padding: 0.22rem 0.5rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    font-size: 0.66rem;
    font-weight: 700;
    line-height: 1;
    white-space: nowrap;
  }
  .status-pill .nh-ic {
    width: 0.75rem;
    height: 0.75rem;
    stroke-width: 2.1;
  }
  .status-pill.tone-ok {
    color: var(--nh-ok-strong);
    background: var(--nh-ok-soft);
    border-color: color-mix(in srgb, var(--nh-ok) 32%, transparent);
  }
  .status-pill.tone-warn {
    color: var(--nh-warn-strong);
    background: var(--nh-warn-soft);
    border-color: color-mix(in srgb, var(--nh-warn) 34%, transparent);
  }
  .status-pill.tone-danger {
    color: var(--nh-danger-strong);
    background: var(--nh-danger-soft);
    border-color: color-mix(in srgb, var(--nh-danger) 34%, transparent);
  }
  .status-pill.tone-muted {
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
    border-color: var(--nh-border);
  }
  .status-pill.tone-pending {
    color: var(--nh-info-strong);
    background: var(--nh-info-soft);
    border-color: color-mix(in srgb, var(--nh-info) 34%, transparent);
  }
  .inv-reason {
    color: var(--nh-danger-strong);
    font-size: 0.68rem;
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .inv-checked {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    overflow-wrap: anywhere;
  }
  .inv-actions {
    position: relative;
    z-index: 1;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.35rem;
  }
  .inv-actions .nh-btn {
    min-height: 2.25rem;
    padding: 0 0.6rem;
    font-size: 0.72rem;
  }
  .inv-actions .nh-btn.is-icon {
    width: 2.25rem;
    padding: 0;
  }
  .inv-actions .nh-btn .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
  }

  @container integrations-page (max-width: 900px) {
    .inv-row {
      grid-template-columns: minmax(0, 1fr) auto;
      grid-template-areas:
        'name name'
        'result result'
        'status actions';
      gap: 0.5rem 0.6rem;
      align-items: start;
      padding: 0.75rem;
      border: 1px solid var(--nh-border);
      border-radius: var(--nh-radius-m);
      background: var(--nh-surface);
    }
    .inv-row:first-of-type {
      border-top: 1px solid var(--nh-border);
    }
    .inv-row.tone-stale {
      border-color: color-mix(in srgb, var(--nh-warn) 30%, var(--nh-border));
    }
    .inv-row.tone-error {
      border-color: color-mix(in srgb, var(--nh-danger) 34%, var(--nh-border));
    }
    .inv-row.is-editing {
      grid-template-columns: minmax(0, 1fr);
      grid-template-areas:
        'name'
        'result'
        'status'
        'actions';
    }
    .inv-row.is-editing .inv-actions {
      justify-content: flex-start;
    }
    .inv-name {
      grid-area: name;
    }
    .inv-result {
      grid-area: result;
    }
    .inv-status {
      grid-area: status;
      flex-direction: row;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.25rem 0.5rem;
    }
    .inv-actions {
      grid-area: actions;
      align-self: end;
    }
    .inv-type-label {
      display: inline;
    }
    .inv-actions .nh-btn {
      min-height: 2.75rem;
      padding: 0 0.7rem;
      font-size: 0.78rem;
    }
    .inv-actions .nh-btn.is-icon {
      width: 2.75rem;
      padding: 0;
    }
    .inv-actions .nh-btn .nh-ic {
      width: 1.05rem;
      height: 1.05rem;
    }
    .inv-name .inv-icon {
      width: 2.25rem;
      height: 2.25rem;
    }
  }
</style>
