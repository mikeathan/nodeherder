<script setup lang="ts">
  import type { ConnectionWidgetRow } from '@/domain/integrations/connection-board';

  /** Shared current-result block for one inventory entity (compact list or prominent card). */
  defineProps<{
    firstRow?: ConnectionWidgetRow;
    fallback?: string;
    remaining?: number;
    remainingLabel?: string;
    continuous: boolean;
    schedule: string;
    prominent?: boolean;
  }>();
</script>

<template>
  <div class="inv-result" :class="{ 'is-prominent': prominent }">
    <p v-if="firstRow" class="result-main">
      <span>{{ firstRow.name }}</span>
      <strong>{{ firstRow.date }}</strong>
      <span v-if="remaining" class="result-more">+{{ remaining }} {{ remainingLabel }}</span>
    </p>
    <p v-else-if="fallback" class="result-main">{{ fallback }}</p>
    <p class="result-meta">{{ continuous ? 'Continuous' : schedule }}</p>
  </div>
</template>

<style scoped>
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
    overflow-wrap: anywhere;
  }
  .inv-result.is-prominent {
    flex: 1 1 auto;
  }
  .inv-result.is-prominent .result-main {
    font-size: 0.95rem;
    line-height: 1.35;
  }
  .inv-result.is-prominent .result-main strong {
    font-weight: 650;
  }
  .inv-result.is-prominent .result-more {
    font-size: 0.72rem;
  }
  .inv-result.is-prominent .result-meta {
    margin-top: 0.25rem;
    font-size: 0.7rem;
  }
</style>
