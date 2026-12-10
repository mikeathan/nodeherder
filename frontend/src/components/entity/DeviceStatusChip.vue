<script setup lang="ts">
  import { computed } from 'vue';
  import { Device } from '@/types/device';
  import { presentationStatusOf } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { PRESENTATION_LABEL, PRESENTATION_TONE, type DevicePresentationStatus } from '@/domain/devices/presentation';
  import UiChip from '@/components/ui/UiChip.vue';

  const props = defineProps<{ device: Device; presentation?: DevicePresentationStatus }>();
  const now = useNow();
  const status = computed(() => props.presentation ?? presentationStatusOf(props.device, now.value));
  const icons: Record<DevicePresentationStatus, 'check' | 'offline' | 'disabled' | 'unknown' | 'clock' | 'warn'> = {
    online: 'check',
    offline: 'offline',
    disabled: 'disabled',
    unknown: 'unknown',
    starting: 'clock',
    'not-reporting': 'warn',
  };
</script>

<template>
  <UiChip :tone="PRESENTATION_TONE[status]" :icon="icons[status]">{{ PRESENTATION_LABEL[status] }}</UiChip>
</template>
