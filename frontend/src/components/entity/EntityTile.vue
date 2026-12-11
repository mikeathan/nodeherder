<script setup lang="ts">
  /*
   * Home tile for one device expose (spec 007 US-02). The icon toggles the expose when it is
   * a switch, otherwise the device's on/off state when it has one; the body opens the
   * history view. Missing, offline and disabled devices say so; restored, starting and
   * not-reporting devices keep their last value with a compact status cue.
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
  import { isKnownTime } from '@/domain/time';
  import { useNow } from '@/composables/useClock';
  import FreshnessLabel from './FreshnessLabel.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import { findDevice, presentationStatusOf } from '@/composables/useHub';
  import {
    PRESENTATION_DETAIL,
    PRESENTATION_LABEL,
    PRESENTATION_SHORT_DETAIL,
    PRESENTATION_TONE,
    type DevicePresentationStatus,
  } from '@/domain/devices/presentation';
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
  const statusLabel = computed(() =>
    presentation.value === 'missing' ? 'Removed' : PRESENTATION_LABEL[presentation.value]
  );
  const shortDetail = computed(() =>
    presentation.value === 'starting' || presentation.value === 'unknown'
      ? PRESENTATION_SHORT_DETAIL[presentation.value]
      : ''
  );
  const presentationTone = computed(() =>
    presentation.value === 'missing' ? 'muted' : PRESENTATION_TONE[presentation.value]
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
      presentation === 'online' ? `is-freshness-${freshness}` : '',
      { 'is-on': isOn, 'is-alert': isAlert },
    ]"
    :data-device="deviceId"
    :data-expose="expose"
    :data-presentation="presentation"
    :data-tone="presentationTone">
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
      <span class="nh-tile-label" :title="label">{{ label }}</span>
      <span class="nh-tile-value">
        <UiIcon v-if="presentation === 'offline'" name="offline" />
        <UiIcon v-else-if="presentation === 'disabled'" name="disabled" />
        <UiIcon v-else-if="presentation === 'unknown'" name="unknown" />
        <span class="nh-tile-value-text">{{ value }}</span>
      </span>
      <span
        v-if="device && presentation !== 'disabled'"
        class="nh-tile-meta"
        :class="{ 'is-not-reporting': presentation === 'not-reporting', 'is-starting': presentation === 'starting' }">
        <template v-if="presentation === 'online'">
          <UiIcon name="clock" class="nh-tile-age-icon" />
          <span class="sr-only">Report age </span>
          <FreshnessLabel class="nh-tile-age" :device="device" short mode="updated" />
        </template>
        <template v-else-if="presentation === 'not-reporting'">
          <UiIcon name="warn" class="nh-tile-age-icon nh-tile-status-icon" />
          <span class="sr-only">{{ statusLabel }}: last known </span>
          <RelativeTime class="nh-tile-age" :value="device.last_seen" />
        </template>
        <template v-else-if="presentation === 'starting'">
          <UiIcon name="clock" class="nh-tile-age-icon" />
          <span class="sr-only">{{ statusLabel }}: {{ PRESENTATION_DETAIL.starting }}</span>
          <span class="nh-tile-age" aria-hidden="true">{{ shortDetail }}</span>
        </template>
        <template v-else-if="presentation === 'offline'">
          <UiIcon name="clock" class="nh-tile-age-icon" />
          <template v-if="isKnownTime(device.last_seen)">
            <span class="sr-only">Last seen </span>
            <RelativeTime class="nh-tile-age" :value="device.last_seen" />
          </template>
          <span v-else class="nh-tile-age">last seen unknown</span>
        </template>
        <template v-else-if="presentation === 'unknown'">
          <UiIcon name="clock" class="nh-tile-age-icon" />
          <span class="sr-only">{{ statusLabel }}: {{ PRESENTATION_DETAIL.unknown }}</span>
          <span class="nh-tile-age" aria-hidden="true">{{ shortDetail }}</span>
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
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-tile-value {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    font-size: 0.82rem;
    color: var(--nh-text-muted);
    white-space: nowrap;
    max-width: 100%;
    min-width: 0;
    overflow: hidden;
  }
  .nh-tile-value-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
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
    white-space: nowrap;
    overflow: hidden;
  }
  .nh-tile-meta.is-not-reporting {
    color: var(--nh-warn-strong);
  }
  .nh-tile-meta.is-starting {
    color: var(--nh-info-strong);
  }
  .nh-tile-age-icon {
    inline-size: 0.85rem;
    block-size: 0.85rem;
    flex: none;
    opacity: 0.8;
  }
  /* The warning glyph is the non-colour state cue, so it must stay at full opacity. */
  .nh-tile-status-icon {
    opacity: 1;
  }
  .nh-tile-age {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-tile.is-freshness-quiet {
    box-shadow: inset 3px 0 0 var(--nh-warn);
    border-color: color-mix(in srgb, var(--nh-warn) 30%, transparent);
  }
  .nh-tile.is-freshness-stale {
    box-shadow: inset 3px 0 0 var(--nh-danger);
    border-color: color-mix(in srgb, var(--nh-danger) 30%, transparent);
  }
  .nh-tile.is-not-reporting .nh-tile-ic {
    color: var(--nh-warn-strong);
    background: var(--nh-warn-soft);
  }
  .nh-tile.is-starting .nh-tile-ic {
    color: var(--nh-info-strong);
    background: var(--nh-info-soft);
  }
  .nh-tile.is-unknown .nh-tile-ic {
    color: var(--nh-text-muted);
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
  .nh-tile.is-offline .nh-tile-ic {
    color: var(--nh-danger-strong);
    background: var(--nh-danger-soft);
  }
  .nh-tile.is-disabled,
  .nh-tile.is-missing {
    opacity: 0.75;
  }
  .nh-tile.is-disabled .nh-tile-ic,
  .nh-tile.is-missing .nh-tile-ic {
    filter: grayscale(1);
    opacity: 0.6;
  }
  .nh-tile.is-offline .nh-tile-value,
  .nh-tile.is-missing .nh-tile-value {
    color: var(--nh-danger-strong);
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
