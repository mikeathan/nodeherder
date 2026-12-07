<script setup lang="ts">
  /* "5 min ago" that stays current; the exact time is in the tooltip. */
  import { computed } from 'vue';
  import { relativeTime } from '@/domain/time';
  import { useNow } from '@/composables/useClock';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { zonedFormatter } from '@/utils/display-time';

  const props = defineProps<{ value: string | number | null | undefined }>();
  const now = useNow();
  const { timezone } = useHubTimezone();
  const iso = computed(() => {
    const t = typeof props.value === 'number' ? props.value : props.value ? Date.parse(props.value) : NaN;
    return Number.isFinite(t) ? new Date(t).toISOString() : undefined;
  });
</script>

<template>
  <time :datetime="iso" :title="iso ? zonedFormatter(timezone, { dateStyle: 'medium', timeStyle: 'medium' }).format(new Date(iso)) : undefined">{{ relativeTime(value, now) }}</time>
</template>
