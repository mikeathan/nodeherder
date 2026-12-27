<script setup lang="ts">
  import UiChip from '@/components/ui/UiChip.vue';

  /** Shared compact integration type chip used by inventory rows and cards. */
  defineProps<{ label: string }>();
</script>

<template>
  <UiChip class="inv-type-label" tone="accent">{{ label }}</UiChip>
</template>

<style scoped>
  .inv-type-label {
    min-height: 1.35rem;
    padding: 0 0.45rem;
    font-size: 0.64rem;
    font-weight: 650;
    line-height: 1.1;
    white-space: normal;
  }
</style>
