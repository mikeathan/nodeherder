<script setup lang="ts">
  /*
   * Home tile for one device expose (spec 007 US-02). The icon toggles the expose when it is
   * a switch, otherwise the device's on/off state when it has one; the body opens the
   * history view. Missing, offline and disabled devices say so instead of showing values.
   */
  import { computed } from 'vue';
  import { Expose } from '@/types/device';
  import {
    binaryOffValue,
    binaryOnValue,
    exposeDisplayLabel,
    exposeKind,
    exposeLabel,
    formatExposeValue,
    isBinaryOn,
    stateExposeOf,
  } from '@/domain/exposes';
  import { exposeIcon } from '@/components/ui/icons';
  import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
  import { useNow } from '@/composables/useClock';
  import FreshnessLabel from './FreshnessLabel.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import { findDevice, presentationStatusOf } from '@/composables/useHub';
  import { isLastKnownStatus, PRESENTATION_DETAIL, PRESENTATION_LABEL, type DevicePresentationStatus } from '@/domain/devices/presentation';
  import { useDeviceCommand } from '@/composables/useDeviceCommand';
  import { emitOpenEntityViewDialog } from '@/contracts/dialog-events';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const props = defineProps<{ deviceId: string; expose: string; editing?: boolean; busy?: boolean }>();
  const emit = defineEmits<{ (e: 'remove'): void }>();

  const { send, isPending, canControl } = useDeviceCommand();

  const device = computed(() => findDevice(props.deviceId));
  const entity = computed<Expose | undefined>(() => device.value?.exposes[props.expose]);
  const now = useNow();
  const presentation = computed<DevicePresentationStatus | 'missing'>(() =>
    device.value ? presentationStatusOf(device.value, now.value) : 'missing'
  );
  const displayValue = computed(() => (entity.value ? formatExposeValue(entity.value) : '—'));
  const hasReading = computed(() => displayValue.value !== '—' && displayValue.value !== 'Unknown');
  const lastKnown = computed(() => {
    if (presentation.value === 'missing' || presentation.value === 'offline') return false;
    return isLastKnownStatus(presentation.value) && hasReading.value;
  });
  const statusLabel = computed(() =>
    presentation.value === 'missing' ? 'Removed' : PRESENTATION_LABEL[presentation.value]
  );
  const freshness = computed(() =>
    device.value ? reportFreshness(device.value.last_seen, now.value, freshnessPolicy(device.value)) : 'unknown'
  );

  /** The switch this tile toggles: itself, or the device's state expose. */
  const switchExpose = computed<Expose | undefined>(() => {
    const e = entity.value;
    if (!e || !device.value) return undefined;
    if (e.type === 'binary' && e.access_mode !== 'read') return e;
    return stateExposeOf(device.value);
  });
  const isOn = computed(() => {
    const e = entity.value;
    if (!e || presentation.value !== 'online') return false;
    if (e.type === 'binary') return isBinaryOn(e);
    return switchExpose.value ? isBinaryOn(switchExpose.value) : false;
  });
  const isAlert = computed(
    () => ['smoke', 'alarm', 'water_leak', 'tamper', 'device_fault'].includes(props.expose) && isOn.value
  );
  const pending = computed(() => !!switchExpose.value && isPending(props.deviceId, switchExpose.value.name));
  const toggleable = computed(() => !!switchExpose.value && canControl(device.value) && !props.editing);

  const label = computed(() => (entity.value ? exposeDisplayLabel(entity.value) : exposeLabel(props.expose)));
  const value = computed(() => {
    if (presentation.value === 'missing') return 'Device removed';
    if (presentation.value === 'offline') return 'Offline';
    if (presentation.value === 'disabled') return 'Disabled';
    if (presentation.value === 'unknown') return '—';
    return displayValue.value;
  });

  function toggle() {
    const target = switchExpose.value;
    if (!target || !toggleable.value) return;
    send(device.value, target.name, isBinaryOn(target) ? binaryOffValue(target) : binaryOnValue(target));
  }

  function openHistory() {
    // The store can clear devices for a tick during a reconnect/refresh; the tile stays in
    // the DOM, so open by identity and let the dialog resolve the device when data returns.
    if (props.editing) return;
    emitOpenEntityViewDialog(() => {}, {
      id: props.deviceId,
      name: props.expose,
      title: `${label.value} · ${device.value?.friendly_name ?? props.deviceId}`,
    });
  }
</script>

<template>
  <div
    class="nh-tile"
    :class="[
      `kind-${exposeKind(expose)}`,
      `is-${presentation}`,
      presentation === 'online' ? `is-${freshness}` : '',
      { 'is-on': isOn, 'is-alert': isAlert },
    ]"
    :data-device="deviceId"
    :data-expose="expose">
    <button
      v-if="switchExpose"
      type="button"
      class="nh-tile-ic"
      :aria-label="`${isOn ? 'Turn off' : 'Turn on'} ${device?.friendly_name ?? label}`"
      :aria-pressed="isOn"
      :aria-busy="pending || undefined"
      :disabled="!toggleable"
      @click="toggle">
      <UiIcon :path="exposeIcon(expose, isOn)" />
    </button>
    <span v-else class="nh-tile-ic"><UiIcon :path="exposeIcon(expose, isOn)" /></span>
    <button type="button" class="nh-tile-body" :disabled="editing" @click="openHistory">
      <span class="nh-tile-label">{{ label }}</span>
      <span class="nh-tile-value">
        <UiIcon v-if="presentation === 'offline'" name="offline" />
        <UiIcon v-else-if="presentation === 'disabled'" name="disabled" />
        <UiIcon v-else-if="presentation === 'unknown'" name="unknown" />
        <UiIcon v-else-if="presentation === 'not-reporting'" name="warn" />
        {{ value }}
        <span v-if="lastKnown" class="nh-tile-last-known">{{ PRESENTATION_DETAIL['not-reporting'] }}</span>
      </span>
      <span v-if="device" class="nh-tile-meta">
        <UiIcon name="clock" class="nh-tile-age-icon" />
        <template v-if="presentation === 'online'">
          <span class="sr-only">Report age </span>
          <FreshnessLabel class="nh-tile-age" :device="device" short mode="updated" />
        </template>
        <template v-else-if="presentation === 'starting'">
          <span class="nh-tile-state is-starting">{{ statusLabel }}</span>
          <span>· {{ PRESENTATION_DETAIL.starting }}</span>
        </template>
        <template v-else-if="presentation === 'not-reporting'">
          <span class="nh-tile-state is-not-reporting">{{ statusLabel }}</span>
          <span>· last known <RelativeTime :value="device.last_seen" /></span>
        </template>
        <template v-else-if="presentation === 'offline'">
          <span class="nh-tile-state is-offline">{{ statusLabel }}</span>
          <span>· last seen <RelativeTime :value="device.last_seen" /></span>
        </template>
        <template v-else-if="presentation === 'disabled'">
          <span>{{ statusLabel }}</span>
        </template>
        <template v-else-if="presentation === 'unknown'">
          <span>{{ statusLabel }} · {{ PRESENTATION_DETAIL.unknown }}</span>
        </template>
        <template v-else>
          <span>{{ statusLabel }}</span>
        </template>
      </span>
    </button>
    <button
      v-if="editing"
      type="button"
      class="nh-tile-del"
      :disabled="busy"
      :aria-label="`Remove ${label} from this area`"
      @click="emit('remove')">
      <UiIcon name="close" />
    </button>
  </div>
</template>

<style scoped>
  .nh-tile {
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.65rem;
    min-height: var(--nh-tile-h);
    padding: 0.6rem 0.75rem;
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    box-shadow: var(--nh-shadow-1);
    transition:
      background var(--nh-motion),
      border-color var(--nh-motion);
    min-width: 0;
  }
  [data-mode='dark'] .nh-tile {
    border-color: var(--nh-border);
  }
  .nh-tile:hover {
    border-color: var(--nh-border-strong);
  }
  .nh-tile-ic {
    display: grid;
    place-items: center;
    width: 2.25rem;
    height: 2.25rem;
    border-radius: 50%;
    flex: none;
    border: 0;
    padding: 0;
    background: var(--nh-surface-2);
    color: var(--nh-kc, var(--nh-text-muted));
    transition:
      background var(--nh-motion),
      box-shadow var(--nh-motion);
  }
  button.nh-tile-ic {
    cursor: pointer;
  }
  button.nh-tile-ic:hover:not(:disabled) {
    box-shadow: 0 0 0 3px var(--nh-accent-soft);
  }
  button.nh-tile-ic:disabled {
    cursor: default;
  }
  .nh-tile-body {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    justify-content: center;
    min-width: 0;
    flex: 1;
    align-self: stretch;
    border: 0;
    background: none;
    color: inherit;
    text-align: left;
    padding: 0;
    cursor: pointer;
  }
  .nh-tile-body:disabled {
    cursor: grab;
  }
  .nh-tile-label {
    font-weight: 600;
    font-size: 0.875rem;
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  .nh-tile-value {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: 0.82rem;
    color: var(--nh-text-muted);
    white-space: nowrap;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-tile-value .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
  }
  .nh-tile-meta {
    display: flex;
    align-items: center;
    justify-content: flex-start;
    gap: 0.3rem;
    width: 100%;
    min-width: 0;
    margin-top: 0.15rem;
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }
  .nh-tile-age-icon {
    inline-size: 0.85rem;
    block-size: 0.85rem;
    flex: none;
    opacity: 0.8;
  }
  .nh-tile-age {
    flex: none;
  }
  .nh-tile.is-quiet {
    box-shadow: inset 3px 0 0 var(--nh-warn);
    border-color: color-mix(in srgb, var(--nh-warn) 30%, transparent);
  }
  .nh-tile.is-stale {
    box-shadow: inset 3px 0 0 var(--nh-danger);
    border-color: color-mix(in srgb, var(--nh-danger) 30%, transparent);
  }
  .nh-tile.is-not-reporting {
    box-shadow: inset 3px 0 0 var(--nh-warn);
    border-color: color-mix(in srgb, var(--nh-warn) 45%, transparent);
    background: linear-gradient(180deg, var(--nh-warn-soft), transparent 70%), var(--nh-surface);
  }
  .nh-tile.is-not-reporting .nh-tile-ic {
    color: var(--nh-warn);
    background: var(--nh-warn-soft);
  }
  .nh-tile.is-starting {
    border-color: color-mix(in srgb, var(--nh-info) 35%, transparent);
  }
  .nh-tile.is-starting .nh-tile-ic {
    color: var(--nh-info);
    background: var(--nh-info-soft);
  }
  .nh-tile.is-unknown {
    opacity: 0.9;
  }
  .nh-tile-last-known {
    display: inline-flex;
    align-items: center;
    border: 1px solid color-mix(in srgb, var(--nh-warn) 35%, transparent);
    background: var(--nh-warn-soft);
    color: var(--nh-warn);
    border-radius: 999px;
    padding: 0 0.3rem;
    font-size: 0.58rem;
    font-weight: 700;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    white-space: nowrap;
  }
  .nh-tile-state {
    font-weight: 650;
  }
  .nh-tile-state.is-not-reporting {
    color: var(--nh-warn);
  }
  .nh-tile-state.is-starting {
    color: var(--nh-info);
  }
  .nh-tile-state.is-offline {
    color: var(--nh-danger);
  }
  .nh-tile.is-on {
    background: color-mix(in srgb, var(--nh-kc, var(--nh-accent)) 9%, var(--nh-surface));
  }
  .nh-tile.is-on .nh-tile-ic {
    background: color-mix(in srgb, var(--nh-kc, var(--nh-accent)) 22%, transparent);
  }
  .nh-tile.is-alert {
    border-color: var(--nh-danger);
    background: var(--nh-danger-soft);
  }
  .nh-tile.is-alert .nh-tile-ic {
    background: var(--nh-danger);
    color: #fff;
    animation: nh-pulse 1.2s infinite;
  }
  .nh-tile.is-offline,
  .nh-tile.is-disabled,
  .nh-tile.is-missing {
    opacity: 0.75;
  }
  .nh-tile.is-offline .nh-tile-ic,
  .nh-tile.is-disabled .nh-tile-ic,
  .nh-tile.is-missing .nh-tile-ic {
    filter: grayscale(1);
    opacity: 0.6;
  }
  .nh-tile.is-offline .nh-tile-value,
  .nh-tile.is-missing .nh-tile-value {
    color: var(--nh-danger);
  }
  .nh-tile-del {
    position: absolute;
    top: -0.5rem;
    right: -0.5rem;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    border: 2px solid var(--nh-surface);
    background: var(--nh-danger);
    color: #fff;
    display: grid;
    place-items: center;
    cursor: pointer;
    padding: 0;
  }
  .nh-tile-del .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
  }
</style>
