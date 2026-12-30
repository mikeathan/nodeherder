<script setup lang="ts">
  import type { ConnectionInstance } from '@/types/integrations';
  import { useIntegrationEntry } from '@/composables/integrations/useIntegrationEntry';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import IntegrationEntryActions from './IntegrationEntryActions.vue';
  import IntegrationEntryResult from './IntegrationEntryResult.vue';
  import IntegrationStatusPill from './IntegrationStatusPill.vue';
  import IntegrationTypeChip from './IntegrationTypeChip.vue';

  /** Card presentation of one configured integration, sharing all entry mapping with the list row. */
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
    class="inv-card"
    :class="[`tone-${displayState}`, { 'is-editing': editing }]"
    :aria-label="title"
    :data-instance-id="item.id">
    <div class="inv-card-head">
      <span class="inv-icon">
        <component v-if="summary.icon" :is="summary.icon.component" v-bind="summary.icon.props" />
        <UiIcon v-else :name="typeIcon" />
      </span>
      <div class="inv-card-heading">
        <IntegrationTypeChip v-if="showTypeLabel && typeLabel" :label="typeLabel" />
        <h3>
          <span v-if="editing">{{ title }}</span>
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
        <span v-if="subtitleParts.length" class="provider">{{ subtitleParts.join(' · ') }}</span>
      </div>
    </div>

    <IntegrationEntryResult
      prominent
      :first-row="firstRow"
      :fallback="fallbackResult"
      :remaining="summary.remaining"
      :remaining-label="summary.remainingLabel"
      :continuous="continuous"
      :schedule="schedule" />

    <div class="inv-card-foot">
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
    </div>
  </article>
</template>

<style scoped>
  .inv-card {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    min-width: 0;
    padding: 0.9rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-1);
  }
  .inv-card:hover {
    background: color-mix(in srgb, var(--nh-surface-2) 34%, var(--nh-surface));
  }
  .inv-card.tone-stale {
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface));
  }
  .inv-card.tone-stale:hover {
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface-2));
  }
  .inv-card.tone-error {
    box-shadow: inset 3px 0 0 var(--nh-danger), var(--nh-shadow-1);
    border-color: color-mix(in srgb, var(--nh-danger) 34%, var(--nh-border));
  }
  .inv-card.tone-disabled {
    background: color-mix(in srgb, var(--nh-surface) 76%, var(--nh-bg));
  }
  .inv-card.tone-disabled .inv-icon {
    color: var(--nh-text-muted);
  }
  .inv-card-head {
    display: flex;
    align-items: flex-start;
    gap: 0.65rem;
    min-width: 0;
  }
  .inv-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 2.5rem;
    height: 2.5rem;
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    color: var(--nh-accent);
  }
  .inv-icon :deep(.nh-ic),
  .inv-icon :deep(svg) {
    width: 1.25rem;
    height: 1.25rem;
  }
  .inv-card-heading {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.18rem;
    min-width: 0;
  }
  .inv-card h3 {
    margin: 0;
    font-size: 0.98rem;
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
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    overflow-wrap: anywhere;
  }
  .inv-card-foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.55rem;
    padding-top: 0.65rem;
    border-top: 1px solid var(--nh-border);
  }
  .inv-status {
    display: flex;
    flex: 1 1 auto;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.5rem;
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
  .inv-card.is-editing .inv-card-foot {
    align-items: flex-start;
  }
</style>
