<script setup lang="ts">
  import WeatherIcon from '@/components/integrations/weather/WeatherIcon.vue';

  defineProps<{ condition?: string }>();
</script>

<template><WeatherIcon :condition="condition" size="xs" /></template>
