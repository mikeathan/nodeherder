<script setup lang="ts">
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  /** One labelled integration reading; values are already formatted by the owning capability. */
  interface IntegrationStat {
    id: string;
    label: string;
    value: string;
    icon?: IconName;
    sub?: string;
  }

  withDefaults(defineProps<{ stats: readonly IntegrationStat[]; compact?: boolean }>(), {
    compact: false,
  });
</script>

<template>
  <div v-if="stats.length" class="integration-stats" :class="{ 'is-compact': compact }">
    <div v-for="stat in stats" :key="stat.id" class="integration-stat">
      <span class="integration-stat-label">
        <UiIcon v-if="stat.icon" :name="stat.icon" />
        {{ stat.label }}
      </span>
      <strong>{{ stat.value }}</strong>
      <small v-if="stat.sub">{{ stat.sub }}</small>
    </div>
  </div>
</template>

<style scoped>
  .integration-stats {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 8.5rem), 1fr));
    gap: 0.65rem;
    min-width: 0;
  }
  .integration-stats.is-compact {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .integration-stat {
    display: grid;
    gap: 0.3rem;
    min-width: 0;
    padding: 0.7rem 0.75rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .integration-stat-label {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    line-height: 1.25;
  }
  .integration-stat-label :deep(.nh-ic) {
    width: 1rem;
    height: 1rem;
  }
  .integration-stat strong {
    font-size: 0.95rem;
    font-weight: 650;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .integration-stat small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  @media (max-width: 700px) {
    .integration-stats:not(.is-compact) {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
