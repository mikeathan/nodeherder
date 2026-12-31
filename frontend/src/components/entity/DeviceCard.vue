<script setup lang="ts">
  /* Device summary with live values and controls (Devices screen). */
  import { computed } from 'vue';
  import { Device } from '@/types/device';
  import { RouteName } from '@/types/router';
  import { measurementExposes } from '@/domain/exposes';
  import { freshnessMode } from '@/domain/devices/freshness';
  import { isKnownTime } from '@/domain/time';
  import { presentationStatusOf } from '@/composables/useHub';
  import { PRESENTATION_LABEL, PRESENTATION_TONE } from '@/domain/devices/presentation';
  import { useNow } from '@/composables/useClock';
  import { deviceIcon } from '@/components/ui/icons';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import ExposeRow from './ExposeRow.vue';
  import DeviceChips from './DeviceChips.vue';
  import DeviceStatusChip from './DeviceStatusChip.vue';
  import FreshnessLabel from './FreshnessLabel.vue';

  const props = defineProps<{ device: Device }>();
  const now = useNow();
  const presentation = computed(() => presentationStatusOf(props.device, now.value));
  const tone = computed(() => PRESENTATION_TONE[presentation.value]);
  const rows = computed(() => measurementExposes(props.device).filter((e) => !e.name.startsWith('action')));
</script>

<template>
  <article
    class="nh-dcard"
    :class="`is-${presentation}`"
    :data-device="device.id"
    :data-presentation="presentation"
    :data-tone="tone">
    <RouterLink
      :to="{ name: RouteName.DevicePage, params: { id: device.id } }"
      class="nh-dcard-head"
      :title="device.friendly_name">
      <span class="sr-only">Open device page: </span>
      <span class="nh-dcard-ic"><UiIcon :path="deviceIcon(device)" /></span>
      <span class="nh-dcard-t">
        <b>{{ device.friendly_name }}</b>
        <small>{{ device.description || device.id }}</small>
        <DeviceStatusChip
          v-if="presentation !== 'online'"
          class="nh-dcard-status"
          :device="device"
          :presentation="presentation" />
        <span v-else class="sr-only">{{ PRESENTATION_LABEL[presentation] }}</span>
      </span>
      <UiIcon name="chevronRight" class="nh-muted" />
    </RouterLink>
    <div v-if="presentation === 'offline' || presentation === 'disabled'" class="nh-overlay">
      <UiIcon :name="presentation === 'offline' ? 'offline' : 'disabled'" />
      <span v-if="presentation === 'offline'">Offline<template v-if="isKnownTime(device.last_seen)"> · last seen <RelativeTime :value="device.last_seen" /></template></span>
      <span v-else>Disabled in device settings</span>
    </div>
    <div v-else-if="rows.length && presentation !== 'unknown'" class="nh-dcard-rows">
      <ExposeRow v-for="e in rows" :key="e.name" :device="device" :expose="e" card />
    </div>
    <p v-else class="nh-dcard-none">No live values. Open the device for details.</p>
    <footer class="nh-dcard-foot">
      <DeviceChips :device="device" :readings="presentation !== 'unknown'" inline />
      <span class="sr-only">, </span>
      <FreshnessLabel :device="device" :mode="freshnessMode(presentation)" class="nh-dcard-seen" />
    </footer>
  </article>
</template>

<style scoped>
  .nh-dcard {
    display: flex;
    flex-direction: column;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
    overflow: hidden;
    min-width: 0;
  }
  [data-mode='dark'] .nh-dcard {
    border-color: var(--nh-border);
  }
  .nh-dcard-head {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    padding: 0.56rem 0.75rem;
    text-decoration: none;
    border-bottom: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-dcard-head:hover {
    background: var(--nh-surface-2);
  }
  .nh-dcard-head:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: -3px;
  }
  .nh-dcard-ic {
    display: grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
    flex: none;
  }
  .nh-dcard-ic :deep(.nh-ic) { width: 1.05rem; height: 1.05rem; }
  .nh-dcard-head > .nh-ic { width: 15px; height: 15px; }
  /* The name owns a full row; the status chip shares only the description row so it
     never reduces the title to a few truncated characters. */
  .nh-dcard-t {
    flex: 1;
    min-width: 0;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    column-gap: 0.5rem;
    row-gap: 0.15rem;
  }
  .nh-dcard-t b {
    grid-column: 1 / -1;
    font-size: 0.9rem;
  }
  .nh-dcard-t b,
  .nh-dcard-t small {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-dcard-t small {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }
  .nh-dcard-t :deep(.nh-dcard-status) {
    grid-column: 2;
    grid-row: 2;
    justify-self: end;
    align-self: center;
  }
  .nh-dcard-rows {
    padding: 0;
  }
  .nh-overlay {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.6rem;
    padding: 1.6rem 1rem;
    color: var(--nh-text-muted);
    font-size: 0.875rem;
    text-align: center;
    background: color-mix(in srgb, var(--nh-surface-2) 45%, var(--nh-surface));
  }
  .is-offline .nh-overlay .nh-ic {
    color: var(--nh-danger-strong);
  }
  .is-not-reporting .nh-dcard-ic {
    color: var(--nh-warn-strong);
    background: var(--nh-warn-soft);
  }
  .is-starting .nh-dcard-ic {
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
  }
  .is-offline .nh-dcard-ic {
    color: var(--nh-danger-strong);
    background: var(--nh-danger-soft);
  }
  .is-unknown .nh-dcard-ic {
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
  }
  .is-not-reporting :deep(.nh-chip.is-warn .nh-ic) {
    color: var(--nh-warn-strong);
  }
  .is-offline :deep(.nh-chip.is-danger .nh-ic) {
    color: var(--nh-danger-strong);
  }
  .nh-dcard-none {
    margin: 0;
    padding: 1rem var(--nh-space);
    color: var(--nh-text-muted);
    font-size: 0.875rem;
  }
  .nh-dcard-foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.5rem;
    padding: 0.4rem 0.75rem 0.5rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
    margin-top: auto;
  }
  .nh-dcard-seen {
    margin-left: auto;
    font-size: 0.68rem;
    color: var(--nh-text-muted);
  }
</style>
