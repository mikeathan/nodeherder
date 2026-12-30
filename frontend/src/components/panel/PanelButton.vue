<script setup lang="ts">
  /*
   * Large touch target for one device in panel mode (spec 073, direction B). The card body opens
   * the panel detail sheet; a separate power control toggles devices with a writable state. This
   * keeps the pane's inspection and control jobs distinct without shrinking the wall targets.
   */
  import { computed } from 'vue';
  import { binaryOffValue, binaryOnValue, exposeKind, exposeRange, formatExposeValue, isBinaryOn, stateExposeOf } from '@/domain/exposes';
  import { findDevice, presentationStatusOf, useHub } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { useDeviceCommand } from '@/composables/useDeviceCommand';
  import { panelStatusLabel } from '@/domain/panel';
  import { deviceIcon, exposeIcon } from '@/components/ui/icons';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const props = defineProps<{ deviceId: string; expose: string; label: string }>();
  const emit = defineEmits<{ (e: 'open', device: { deviceId: string; expose: string; label: string }): void }>();

  const { send, isPending, canControl } = useDeviceCommand();
  const { isConnected } = useHub();

  const device = computed(() => findDevice(props.deviceId));
  const entity = computed(() => device.value?.exposes[props.expose]);
  const now = useNow();
  const presentation = computed(() => (device.value ? presentationStatusOf(device.value, now.value) : 'missing'));
  const sw = computed(() => {
    const e = entity.value;
    if (!device.value || !e) return undefined;
    return e.type === 'binary' && e.access_mode !== 'read' ? e : stateExposeOf(device.value);
  });
  const on = computed(() => presentation.value === 'online' && !!sw.value && isBinaryOn(sw.value));
  const pending = computed(() => !!sw.value && isPending(props.deviceId, sw.value.name));
  const brightness = computed(() => device.value?.exposes['brightness']);
  const ring = computed(() => {
    const b = brightness.value;
    if (!b || !on.value || typeof b.data !== 'number') return null;
    return Math.round((b.data / (exposeRange(b)?.max || 254)) * 100);
  });
  /** Last-known state remains readable while the hub link is down; the control is disabled. */
  const paused = computed(() => presentation.value === 'online' && !isConnected.value);
  const text = computed(() => {
    if (presentation.value === 'missing') return 'Removed';
    if (presentation.value === 'offline') return 'Offline';
    if (presentation.value === 'disabled') return 'Disabled';
    if (presentation.value === 'unknown') return 'No updates yet';
    const value = sw.value
      ? (on.value ? 'On' : 'Off') + (ring.value !== null && brightness.value ? ` · ${formatExposeValue(brightness.value)}` : '')
      : entity.value
        ? formatExposeValue(entity.value)
        : '—';
    return paused.value ? `Paused · ${value}` : value;
  });
  const statusLabel = computed(() => panelStatusLabel(presentation.value, paused.value));
  const statusTone = computed(() => {
    if (paused.value) return 'warn';
    if (presentation.value === 'online') return 'ok';
    if (presentation.value === 'offline' || presentation.value === 'not-reporting' || presentation.value === 'missing') return 'warn';
    return 'muted';
  });
  const icon = computed(() => (sw.value && device.value ? deviceIcon(device.value) : exposeIcon(props.expose, on.value)));

  function toggle() {
    const target = sw.value;
    if (!target || !canControl(device.value)) return;
    send(device.value, target.name, isBinaryOn(target) ? binaryOffValue(target) : binaryOnValue(target));
  }

  function openDetails() {
    emit('open', { deviceId: props.deviceId, expose: props.expose, label: props.label });
  }
</script>

<template>
  <article
    class="pb"
    :class="[`kind-${exposeKind(expose)}`, { 'is-on': on, 'is-off': presentation !== 'online' }]"
    :data-device="deviceId">
    <button
      type="button"
      class="pb-open"
      :class="{ 'has-power': !!sw }"
      :data-panel-device="deviceId"
      @click="openDetails">
      <span class="sr-only">Open details: </span>
      <span class="pb-ic">
        <svg v-if="ring !== null" class="pb-ring" viewBox="0 0 100 100" aria-hidden="true"><circle cx="50" cy="50" r="44" pathLength="100" :stroke-dasharray="`${ring} 100`" /></svg>
        <UiIcon :path="icon" />
      </span>
      <b>{{ label }}</b>
      <span class="pb-txt">{{ text }}</span>
      <span class="pb-status" :class="`is-${statusTone}`">
        <span class="pb-dot" aria-hidden="true" />
        {{ statusLabel }}
      </span>
    </button>
    <button
      v-if="sw"
      type="button"
      class="pb-power"
      :aria-pressed="on"
      :aria-busy="pending || undefined"
      :disabled="!canControl(device)"
      :aria-label="paused ? `${label}: paused while the hub is offline` : `Turn ${label} ${on ? 'off' : 'on'}`"
      @click="toggle">
      <UiIcon name="power" />
    </button>
  </article>
</template>

<style scoped>
  .pb {
    position: relative;
    display: flex;
    flex-direction: column;
    min-height: 9.5rem;
    border-radius: var(--nh-radius-l);
    border: var(--nh-border-w) solid var(--nh-border);
    background: var(--nh-surface);
    color: var(--nh-text);
    min-width: 0;
    overflow: hidden;
  }
  .pb-open {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
    width: 100%;
    min-height: 100%;
    padding: 1.1rem;
    border: 0;
    border-radius: inherit;
    background: none;
    color: inherit;
    text-align: left;
    text-decoration: none;
    cursor: pointer;
    font: inherit;
    transition: background var(--nh-motion), transform 80ms;
  }
  .pb-open:active {
    transform: scale(0.99);
  }
  .pb-open:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: -3px;
  }
  .pb-open.has-power {
    padding-right: 4.4rem;
  }
  .pb b {
    font-size: 1.1rem;
    font-weight: 500;
    margin-top: auto;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pb-txt {
    color: var(--nh-text-muted);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pb-status {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    margin-top: 0.35rem;
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }
  .pb-dot {
    width: 0.42rem;
    height: 0.42rem;
    border-radius: 50%;
    background: var(--nh-ok);
  }
  .pb-status.is-warn .pb-dot {
    background: var(--nh-warn);
  }
  .pb-status.is-muted .pb-dot {
    background: var(--nh-text-muted);
  }
  .pb-ic {
    position: relative;
    display: grid;
    place-items: center;
    width: 3.6rem;
    height: 3.6rem;
    border-radius: 50%;
    background: var(--nh-surface-2);
    color: var(--nh-kc, var(--nh-text-muted));
  }
  .pb-ic .nh-ic {
    width: 1.7rem;
    height: 1.7rem;
  }
  .pb-ring {
    position: absolute;
    inset: -6px;
    width: calc(100% + 12px);
    height: calc(100% + 12px);
    transform: rotate(-90deg);
  }
  .pb-ring circle {
    fill: none;
    stroke: #2b1a00;
    stroke-width: 6;
    stroke-linecap: round;
    opacity: 0.5;
  }
  .pb-power {
    position: absolute;
    top: 0.9rem;
    right: 0.9rem;
    display: grid;
    place-items: center;
    width: 3.25rem;
    height: 3.25rem;
    border-radius: 50%;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    cursor: pointer;
    transition: background var(--nh-motion), color var(--nh-motion);
  }
  .pb-power .nh-ic {
    width: 1.35rem;
    height: 1.35rem;
  }
  .pb-power:hover:not(:disabled) {
    border-color: var(--nh-text-muted);
    color: var(--nh-text);
  }
  .pb-power:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .pb-power[aria-pressed='true'] {
    background: var(--dk-lamp);
    border-color: var(--dk-lamp);
    color: #2b1a00;
  }
  .pb.is-on {
    background: var(--dk-lamp);
    border-color: transparent;
    color: #2b1a00;
    box-shadow: 0 10px 40px color-mix(in srgb, var(--dk-lamp) 35%, transparent);
  }
  .pb.is-on .pb-txt,
  .pb.is-on .pb-status {
    color: #2b1a00;
    opacity: 0.8;
  }
  .pb.is-on .pb-ic {
    background: rgb(255 255 255 / 0.45);
    color: #2b1a00;
  }
  .pb.is-on .pb-power {
    background: #2b1a00;
    border-color: #2b1a00;
    color: var(--dk-lamp);
  }
  .pb.is-on .pb-dot {
    background: #2b1a00;
  }
  .pb.is-off {
    opacity: 0.6;
  }
  @media (max-width: 760px) {
    .pb {
      min-height: 8rem;
    }
    .pb-open {
      padding: 0.9rem;
    }
    .pb-open.has-power {
      padding-right: 4rem;
    }
    .pb-power {
      top: 0.7rem;
      right: 0.7rem;
      width: 2.9rem;
      height: 2.9rem;
    }
    .pb b {
      font-size: 1rem;
    }
  }
</style>
