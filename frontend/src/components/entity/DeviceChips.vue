<script setup lang="ts">
  /*
   * Protocol, signal and power for a device (spec 007 FR-07). Presentation values
   * and thresholds live in domain/device-chips.ts; this component only renders.
   */
  import { computed } from 'vue';
  import { Device } from '@/types/device';
  import { resolveProtocol } from '@/domain/devices';
  import { linkChip, powerChip } from '@/domain/devices/chips';
  import { protocolIcon } from '@/components/ui/icons';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const props = withDefaults(defineProps<{ device: Device; readings?: boolean; inline?: boolean }>(), {
    readings: true,
    inline: false,
  });
  const protocol = computed(() => resolveProtocol(props.device.connection_type));
  const link = computed(() => linkChip(props.device));
  const power = computed(() => powerChip(props.device));
</script>

<template>
  <span v-if="inline" class="nh-chipline">
    <span class="nh-chipline-item" :class="`is-proto-${protocol.id}`">
      <UiIcon :path="protocolIcon(device.connection_type)" />{{ protocol.label }}
    </span>
    <template v-if="readings && link">
      <span class="sr-only">, </span>
      <span class="nh-chipline-sep" aria-hidden="true">·</span>
      <span
        class="nh-chipline-item"
        :class="link.tone && link.tone !== 'default' ? `is-${link.tone}` : undefined"
        :title="link.title">
        <UiIcon :name="link.icon" />{{ link.label }}
      </span>
    </template>
    <template v-if="readings && power">
      <span class="sr-only">, </span>
      <span class="nh-chipline-sep" aria-hidden="true">·</span>
      <span class="nh-chipline-item" :class="power.tone && power.tone !== 'default' ? `is-${power.tone}` : undefined">
        <UiIcon v-if="power.icon" :name="power.icon" />{{ power.label }}
      </span>
    </template>
  </span>
  <template v-else>
    <UiChip :icon-path="protocolIcon(device.connection_type)" :class="`is-proto-${protocol.id}`">{{ protocol.label }}</UiChip>
    <UiChip v-if="readings && link" :icon="link.icon" :tone="link.tone" :title="link.title">{{ link.label }}</UiChip>
    <UiChip v-if="readings && power" :icon="power.icon" :tone="power.tone">{{ power.label }}</UiChip>
  </template>
</template>

<style scoped>
  .nh-chipline {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.2rem 0.35rem;
    min-width: 0;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 500;
    line-height: 1.2;
  }
  .nh-chipline-item {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    white-space: nowrap;
  }
  .nh-chipline-item .nh-ic {
    width: 11px;
    height: 11px;
    flex: none;
  }
  .nh-chipline-sep { opacity: 0.55; }
  .nh-chipline-item.is-warn { color: var(--nh-warn-strong); }
  .nh-chipline-item.is-danger { color: var(--nh-danger-strong); }
  .nh-chipline-item.is-ok { color: var(--nh-ok-strong); }
  .nh-chipline-item.is-info { color: var(--nh-info-strong); }
  .nh-chipline-item.is-accent { color: var(--nh-accent-strong); }
  .is-proto-mqtt :deep(.nh-ic),
  .is-proto-mqtt .nh-ic {
    color: var(--nh-kind-zigbee);
  }
  .is-proto-http :deep(.nh-ic),
  .is-proto-http .nh-ic,
  .is-proto-esphome :deep(.nh-ic),
  .is-proto-esphome .nh-ic {
    color: var(--nh-kind-wifi);
  }
</style>
