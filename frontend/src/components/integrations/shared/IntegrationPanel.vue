<script setup lang="ts">
  import UiCard from '@/components/ui/UiCard.vue';
  import type { IconName } from '@/components/ui/icons';

  /** Shared integration result panel: UiCard with an optional title icon and right-aligned meta. */
  defineProps<{ title?: string; icon?: IconName; meta?: string; headingLevel?: 2 | 3 }>();
</script>

<template>
  <UiCard :title="title" :icon="icon" :heading-level="headingLevel" class="integration-panel">
    <template v-if="meta || $slots.tools" #tools>
      <span v-if="meta" class="integration-panel-meta">{{ meta }}</span>
      <slot name="tools" />
    </template>
    <slot />
    <template v-if="$slots.foot" #foot><slot name="foot" /></template>
  </UiCard>
</template>

<style scoped>
  .integration-panel.nh-card {
    margin-top: 0;
    min-width: 0;
  }
  .integration-panel-meta {
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    line-height: 1.35;
  }
</style>
