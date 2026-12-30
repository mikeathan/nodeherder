<script setup lang="ts">
  import type { ConnectionInstance } from '@/types/integrations';
  import { useIntegrationEntry } from '@/composables/integrations/useIntegrationEntry';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import IntegrationEntryActions from './IntegrationEntryActions.vue';
  import IntegrationEntryResult from './IntegrationEntryResult.vue';
  import IntegrationStatusPill from './IntegrationStatusPill.vue';
  import IntegrationTypeChip from './IntegrationTypeChip.vue';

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
  defineEmits<{
    open: [event: MouseEvent];
    refresh: [];
    hide: [];
    move: [offset: number];
  }>();

  const {
    summary,
    displayState,
    statusView,
    typeIcon,
    typeLabel,
    title,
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
  } = useIntegrationEntry(
    () => props.item,
    () => props.typeTitle,
    () => props.providerName
  );
</script>

<template>
  <article
    class="inv-row"
    :class="[`tone-${displayState}`, { 'is-editing': editing }]"
    :aria-label="title"
    :data-instance-id="item.id">
    <div class="inv-name">
      <span class="inv-icon">
        <component v-if="summary.icon" :is="summary.icon.component" v-bind="summary.icon.props" />
        <UiIcon v-else :name="typeIcon" />
      </span>
      <div class="inv-name-copy">
        <h3>
          <span v-if="editing">{{ title }}</span>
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
            >{{ title }}</RouterLink
          >
        </h3>
        <span v-if="(showTypeLabel && typeLabel) || subtitleParts.length" class="provider">
          <IntegrationTypeChip v-if="showTypeLabel && typeLabel" :label="typeLabel" />
          <span v-if="subtitleParts.length" class="inv-secondary">{{ subtitleParts.join(' · ') }}</span>
        </span>
      </div>
    </div>

    <IntegrationEntryResult
      :first-row="firstRow"
      :fallback="fallbackResult"
      :remaining="summary.remaining"
      :remaining-label="summary.remainingLabel"
      :continuous="continuous"
      :schedule="schedule" />

    <div class="inv-status">
      <IntegrationStatusPill :tone="statusView.tone" :icon="statusView.icon" :label="statusView.label" />
      <span v-if="reason" class="inv-reason">{{ reason }}</span>
      <span v-if="summary.checked" class="inv-checked">Checked {{ summary.checked }}</span>
    </div>

    <IntegrationEntryActions
      :item="item"
      :editing="editing"
      :busy="busy"
      :first="first"
      :last="last"
      :continuous="continuous"
      :refresh-text="refreshText"
      :refresh-label="refreshLabel"
      @refresh="$emit('refresh')"
      @hide="$emit('hide')"
      @move="$emit('move', $event)" />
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
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface));
  }
  .inv-row.tone-stale:hover {
    background: color-mix(in srgb, var(--nh-warn) 4%, color-mix(in srgb, var(--nh-surface-2) 34%, var(--nh-surface)));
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
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem;
    margin-top: 0.18rem;
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    overflow-wrap: anywhere;
  }
  .inv-secondary {
    min-width: 0;
  }
  .inv-status {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
    min-width: 0;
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
    .inv-row.is-editing > :last-child {
      justify-content: flex-start;
    }
    .inv-name {
      grid-area: name;
    }
    .inv-row > .inv-result {
      grid-area: result;
    }
    .inv-status {
      grid-area: status;
      flex-direction: row;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.25rem 0.5rem;
    }
    .inv-row > :last-child {
      grid-area: actions;
      align-self: end;
    }
    .inv-name .inv-icon {
      width: 2.25rem;
      height: 2.25rem;
    }
  }
</style>
