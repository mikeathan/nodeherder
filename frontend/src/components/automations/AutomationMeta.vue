<script setup lang="ts">
  /* Status, run-history and extra-trigger metadata shared by every automation view. */
  import type { AutomationRow } from './automation-row';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  defineProps<{ row: AutomationRow }>();
  const emit = defineEmits<{ (e: 'history'): void }>();
</script>

<template>
  <div v-if="row.unready || row.scheduled || row.runSummary || row.more" class="nh-auto-meta">
    <UiChip v-if="row.unready" :tone="row.statusTone" icon="warn">{{ row.statusLabel }}</UiChip>
    <span v-if="row.scheduled" class="nh-auto-meta-item"><UiIcon name="schedule" />Scheduled</span>
    <button
      v-if="row.runSummary"
      type="button"
      class="nh-auto-meta-item nh-auto-run"
      :class="row.runSummary.failures > 0 ? 'is-danger' : 'is-ok'"
      :aria-label="row.runAria"
      title="View run history"
      @click="emit('history')">
      <UiIcon :name="row.runSummary.failures > 0 ? 'error' : 'history'" />
      <span>{{ row.runLabel }}</span>
    </button>
    <span v-if="row.more" class="nh-auto-meta-item is-accent">+{{ row.more }} more trigger{{ row.more === 1 ? '' : 's' }}</span>
  </div>
</template>

<style scoped>
  .nh-auto-meta {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem 0.65rem;
    min-width: 0;
  }
  .nh-auto-meta-item {
    display: inline-flex;
    align-items: center;
    gap: 0.28rem;
    font: 500 0.72rem/1.2 var(--nh-font-ui);
    color: var(--nh-text-muted);
    white-space: nowrap;
  }
  .nh-auto-meta-item .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
  }
  .nh-auto-meta-item.is-accent {
    color: var(--nh-accent-strong);
  }
  .nh-auto-meta-item.is-accent .nh-ic {
    color: var(--nh-accent);
  }
  .nh-auto-run {
    border: 0;
    background: none;
    padding: 0;
    cursor: pointer;
    border-radius: var(--nh-radius-s);
  }
  .nh-auto-run.is-ok .nh-ic {
    color: var(--nh-ok);
  }
  .nh-auto-run.is-danger {
    color: var(--nh-danger-strong);
  }
  .nh-auto-run.is-danger .nh-ic {
    color: var(--nh-danger);
  }
  .nh-auto-run:hover {
    color: var(--nh-text);
  }
  .nh-auto-run.is-danger:hover {
    color: var(--nh-danger-strong);
  }
  .nh-auto-run:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 2px;
  }
  @media (pointer: coarse) {
    .nh-auto-run {
      min-height: var(--nh-touch-h);
    }
  }
</style>
