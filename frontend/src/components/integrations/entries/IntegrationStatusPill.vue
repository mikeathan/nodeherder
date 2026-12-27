<script setup lang="ts">
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  /** Shared inventory status pill (icon + text, never color alone). */
  defineProps<{
    tone: 'ok' | 'warn' | 'danger' | 'muted' | 'pending';
    icon: IconName;
    label: string;
  }>();
</script>

<template>
  <span class="status-pill" :class="`tone-${tone}`">
    <UiIcon :name="icon" />
    {{ label }}
  </span>
</template>

<style scoped>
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
</style>
