<script setup lang="ts">
  import IntegrationStatGrid from '@/components/integrations/shared/IntegrationStatGrid.vue';
  import type { WeatherStat } from '@/integrations/weather/stats';

  defineProps<{ stats: readonly WeatherStat[]; compact?: boolean }>();
</script>

<template>
  <IntegrationStatGrid :stats="stats" :compact="compact" />
</template>
