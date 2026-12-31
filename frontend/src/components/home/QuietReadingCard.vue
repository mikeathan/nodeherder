<script setup lang="ts">
  /*
   * One device reading in a Quiet Grid section / Group Focus panel.
   *
   * Presentation only: role and footprint come from `domain/home/quiet` (persisted size + reading
   * facts, never array position). Device state, commands, freshness and the more-info dialog stay
   * owned by the existing hub/device contracts. Binary/safety readings never render a chart.
   */
  import { computed } from 'vue';
  import type { HomeCard } from '@/types/home';
  import type { QuietCardRole, QuietRoleFootprint } from '@/domain/home/quiet';
  import {
    binaryOffValue,
    binaryOnValue,
    binaryStateOf,
    exposeDisplayLabel,
    exposeKind,
    exposeLabel,
    exposeSemanticName,
    formatExposeValue,
    isBinaryOn,
    stateExposeOf,
  } from '@/domain/exposes';
  import { exposeIcon, type IconName } from '@/components/ui/icons';
  import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
  import { findDevice, presentationStatusOf } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { useDeviceCommand } from '@/composables/useDeviceCommand';
  import { emitOpenEntityViewDialog } from '@/contracts/dialog-events';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import {
    QUIET_SAFETY_EXPOSES,
    quietAgeLabel,
    quietBinaryStateTone,
    quietIsStale,
    quietRingPercent,
    quietSparklineEligible,
    quietValueParts,
  } from '@/domain/home/quietReading';
  import {
    QUIET_SPARKLINE_HEIGHT,
    QUIET_SPARKLINE_WIDTH,
  } from '@/domain/home/quietChart';
  import { useQuietSparkline } from '@/composables/home/useQuietSparkline';

  const props = withDefaults(
    defineProps<{
      card: HomeCard & { kind: 'device' };
      role: QuietCardRole;
      footprint: QuietRoleFootprint;
      /** False when the phone Home grid hides the featured chart; avoids invisible history loads. */
      chartEnabled?: boolean;
    }>(),
    { chartEnabled: true }
  );

  const { send, isPending, canControl } = useDeviceCommand();
  const now = useNow();
  const device = computed(() => findDevice(props.card.device_id));
  const entity = computed(() => device.value?.exposes[props.card.expose]);
  const presentation = computed(() =>
    device.value ? presentationStatusOf(device.value, now.value) : ('missing' as const)
  );
  const kind = computed(() => exposeKind(props.card.expose));
  const label = computed(() => (entity.value ? exposeDisplayLabel(entity.value) : exposeLabel(props.card.expose)));
  const isBinary = computed(() => entity.value?.type === 'binary');
  const semanticName = computed(() => (entity.value ? exposeSemanticName(entity.value) : props.card.expose));
  const isSafety = computed(() => QUIET_SAFETY_EXPOSES.has(semanticName.value));
  const missingExpose = computed(() => !!device.value && !entity.value);
  const freshness = computed(() =>
    device.value ? reportFreshness(device.value.last_seen, now.value, freshnessPolicy(device.value)) : 'unknown'
  );
  const statusKind = computed(() => {
    if (presentation.value === 'missing' || missingExpose.value) return 'unavailable';
    if (presentation.value === 'disabled') return 'disabled';
    if (presentation.value === 'offline') return 'offline';
    if (presentation.value === 'unknown') return 'unknown';
    if (presentation.value === 'starting') return 'starting';
    if (quietIsStale(presentation.value, freshness.value)) return 'stale';
    return 'none';
  });
  /** Only fresh online numeric readings may draw live rings or request sparkline history. */
  const liveNumeric = computed(
    () =>
      presentation.value === 'online' &&
      statusKind.value === 'none' &&
      entity.value?.type === 'numeric'
  );
  const wantsSpark = computed(
    () =>
      props.chartEnabled &&
      liveNumeric.value &&
      props.role !== 'wide' &&
      !!entity.value &&
      quietSparklineEligible(entity.value)
  );
  const { points: sparkPoints, ready: sparkReady } = useQuietSparkline(() =>
    wantsSpark.value ? { deviceId: props.card.device_id, expose: props.card.expose } : null
  );
  const sparkArea = computed(() =>
    sparkPoints.value
      ? `${sparkPoints.value} ${QUIET_SPARKLINE_WIDTH},${QUIET_SPARKLINE_HEIGHT} 0,${QUIET_SPARKLINE_HEIGHT}`
      : ''
  );
  const isActive = computed(() => !!entity.value && presentation.value === 'online' && isBinaryOn(entity.value));
  const ringPercent = computed(() =>
    liveNumeric.value && entity.value ? quietRingPercent(entity.value) : null
  );
  const ringStyle = computed(() => ({ '--q-ring': String(ringPercent.value ?? 0) }));
  const isAlert = computed(() => isSafety.value && isActive.value);
  const isOpen = computed(() => semanticName.value === 'contact' && isActive.value);
  /** Restored/offline values are last-known; only missing/unavailable replacements hide the reading. */
  const displayValue = computed(() => {
    if (presentation.value === 'missing') return 'Device removed';
    if (missingExpose.value) return 'Unavailable';
    if (presentation.value === 'offline') return 'Offline';
    if (presentation.value === 'disabled') return 'Disabled';
    if (presentation.value === 'unknown') return '—';
    return entity.value ? formatExposeValue(entity.value) : '—';
  });
  const ageLabel = computed(() => quietAgeLabel(device.value?.last_seen, now.value));
  const showAge = computed(() => statusKind.value === 'stale' && ageLabel.value.length > 0);
  const cueIcon = computed<IconName | null>(() => {
    if (isAlert.value || isOpen.value) return 'warn';
    switch (statusKind.value) {
      case 'offline': return 'offline';
      case 'disabled': return 'disabled';
      case 'unknown': return 'unknown';
      case 'unavailable': return 'warn';
      case 'starting': return 'clock';
      case 'stale': return showAge.value ? null : 'clock';
      default: return null;
    }
  });
  const valueParts = computed(() =>
    quietValueParts(displayValue.value, entity.value?.type === 'numeric')
  );
  const binaryState = computed(() => {
    if (
      !isBinary.value ||
      !entity.value ||
      presentation.value !== 'online' ||
      statusKind.value !== 'none'
    ) {
      return null;
    }
    const state = binaryStateOf(entity.value);
    return state === null ? null : quietBinaryStateTone(semanticName.value, state);
  });
  const statusAria = computed(() => {
    if (isAlert.value) return 'Alert active';
    switch (statusKind.value) {
      case 'stale': return 'Stale';
      case 'starting': return 'Starting';
      case 'unknown': return 'No updates';
      default: return '';
    }
  });
  const cardLabel = computed(() =>
    statusAria.value ? `${label.value}: ${displayValue.value}, ${statusAria.value}` : `${label.value}: ${displayValue.value}`
  );
  const tone = computed(() => {
    if (isAlert.value) return 'danger';
    if (isOpen.value) return 'warn';
    if (statusKind.value === 'stale' || statusKind.value === 'starting') return 'warn';
    if (statusKind.value === 'offline' || statusKind.value === 'unavailable' || statusKind.value === 'disabled' || statusKind.value === 'unknown') {
      return 'muted';
    }
    if (isBinary.value && presentation.value === 'online' && binaryState.value === null) return 'muted';
    if (isSafety.value && isBinary.value && binaryState.value === 'ok') return 'ok';
    return 'neutral';
  });

  /** Same quick action as EntityTile: the writable binary itself, or the device's state switch. */
  const switchExpose = computed(() => {
    if (presentation.value !== 'online' || !device.value || !entity.value) return undefined;
    if (entity.value.type === 'binary' && entity.value.access_mode !== 'read') return entity.value;
    return stateExposeOf(device.value);
  });
  const pending = computed(() => !!switchExpose.value && isPending(props.card.device_id, switchExpose.value.name));
  const toggleable = computed(() => !!switchExpose.value && canControl(device.value));
  const toggleOn = computed(() => (switchExpose.value ? isBinaryOn(switchExpose.value) : false));

  function toggle() {
    const target = switchExpose.value;
    if (!target || !toggleable.value || !device.value) return;
    send(device.value, target.name, isBinaryOn(target) ? binaryOffValue(target) : binaryOnValue(target));
  }

  function openHistory() {
    emitOpenEntityViewDialog(() => {}, {
      id: props.card.device_id,
      name: props.card.expose,
      title: `${label.value} · ${device.value?.friendly_name ?? props.card.device_id}`,
    });
  }
</script>

<template>
  <article
    class="q-card nh-tile nh-home-card"
    :class="[`q-role-${role}`, `is-tone-${tone}`, { 'is-binary': isBinary, 'is-stale': statusKind === 'stale' }]"
    :style="{
      '--kind': `var(--nh-kind-${kind})`,
      gridColumn: `span ${footprint.columns}`,
      gridRow: `span ${footprint.rows}`,
    }"
    :data-home-quiet-card="card.id"
    :data-card-id="card.id"
    :data-device="card.device_id"
    :data-expose="card.expose"
    :data-presentation="presentation"
    :data-tone="tone"
    :aria-label="cardLabel"
    @click="openHistory">
    <span v-if="statusAria" class="sr-only">{{ statusAria }}</span>
    <header class="q-head">
      <span class="q-label">
        <span class="nh-tile-label" :title="label">{{ label }}</span>
      </span>
      <span v-if="showAge" class="q-age" :title="`Stale · ${ageLabel} ago`">
        <UiIcon name="clock" />{{ ageLabel }}
      </span>
      <UiIcon v-if="cueIcon" :name="cueIcon" class="q-cue" :class="`is-${tone}`" />
    </header>

    <div class="q-row">
      <button
        v-if="switchExpose"
        type="button"
        class="q-icon-btn nh-tile-ic"
        :class="{ 'is-on': toggleOn }"
        :aria-label="`${toggleOn ? 'Turn off' : 'Turn on'} ${device?.friendly_name ?? label}`"
        :aria-pressed="toggleOn"
        :aria-busy="pending || undefined"
        :disabled="!toggleable || pending"
        @click.stop="toggle">
        <UiIcon :path="exposeIcon(card.expose, toggleOn)" />
      </button>
      <span v-else-if="ringPercent === null" class="q-icon-plain" aria-hidden="true">
        <UiIcon v-if="entity" :path="exposeIcon(card.expose, isActive)" />
      </span>
      <button
        type="button"
        class="q-main nh-tile-body"
        :aria-label="`${label}: ${displayValue}, open details`"
        @click.stop="openHistory">
        <span class="q-value nh-tile-value">
          <span
            v-if="binaryState"
            class="q-state-dot"
            :class="`is-${binaryState}`"
            aria-hidden="true"></span>
          <span class="nh-tile-value-text">{{ valueParts.value }}</span>
          <span v-if="valueParts.unit" class="q-unit">{{ ' ' }}{{ valueParts.unit }}</span>
        </span>
      </button>
      <span v-if="ringPercent !== null" class="q-ring" :style="ringStyle" aria-hidden="true">
        <UiIcon v-if="entity" :path="exposeIcon(card.expose, isActive)" />
      </span>
      <button
        v-if="isAlert"
        type="button"
        class="q-alert-action"
        :aria-label="`Open ${label} sensor`"
        @click.stop="openHistory">
        Open
      </button>
    </div>

    <div v-if="sparkReady" class="q-chart" aria-hidden="true">
      <svg
        :viewBox="`0 0 ${QUIET_SPARKLINE_WIDTH} ${QUIET_SPARKLINE_HEIGHT}`"
        preserveAspectRatio="none">
        <polygon class="q-chart-area" :points="sparkArea" />
        <polyline
          :points="sparkPoints"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
          vector-effect="non-scaling-stroke" />
      </svg>
    </div>
  </article>
</template>

<style scoped>
  .q-card {
    --kind: var(--nh-kind-misc);
    position: relative;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    min-width: 0;
    min-height: 86px;
    padding: 11px 12px 10px;
    border-radius: var(--nh-radius-l);
    border: var(--nh-border-w) solid color-mix(in srgb, var(--kind) 18%, var(--nh-border));
    background: linear-gradient(
      180deg,
      color-mix(in srgb, var(--kind) 6%, var(--nh-surface)) 0%,
      var(--nh-surface) 82%
    );
    box-shadow: var(--nh-shadow-1);
    overflow: hidden;
    color: var(--nh-text);
    cursor: pointer;
  }
  .q-card.is-binary {
    border-color: color-mix(in srgb, var(--kind) 30%, var(--nh-border));
    background: linear-gradient(
      150deg,
      color-mix(in srgb, var(--kind) 13%, var(--nh-surface)) 0%,
      color-mix(in srgb, var(--kind) 5%, var(--nh-surface)) 60%,
      var(--nh-surface) 100%
    );
  }
  .q-card.is-tone-warn:not(.is-stale) {
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface));
  }
  .q-card.is-tone-danger {
    background: color-mix(in srgb, var(--nh-danger) 5%, var(--nh-surface));
  }
  .q-card.is-tone-muted {
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface));
    color: var(--nh-text-muted);
  }
  .q-card.is-stale {
    background: var(--nh-surface);
    border-color: var(--nh-border);
  }
  .q-card.q-role-featured {
    padding: 0.85rem 0.95rem 0.8rem;
  }
  .q-card.q-role-tall {
    align-items: center;
    text-align: center;
    padding: 0.8rem 0.4rem 0.75rem;
  }
  .q-card.q-role-safety .q-value {
    font-family: var(--nh-font-ui);
    font-size: 1.08rem;
    letter-spacing: -0.01em;
  }
  .q-card.q-role-wide { flex-direction: row; align-items: center; gap: 0.75rem; }

  .q-chart {
    flex: 1;
    min-height: 1.5rem;
    margin-top: 0.3rem;
    color: color-mix(in srgb, var(--kind) 82%, var(--nh-text));
  }
  .q-card:not(.q-role-featured) .q-chart {
    flex: none;
    height: 1.5rem;
  }
  .q-chart svg { display: block; width: 100%; height: 100%; overflow: visible; }
  .q-chart-area {
    fill: color-mix(in srgb, currentColor 15%, transparent);
    stroke: none;
  }
  .q-chart polyline {
    fill: none;
    stroke: currentColor;
    stroke-width: 2;
    stroke-linecap: round;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }

  .q-head {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    min-width: 0;
    margin-bottom: 11px;
    flex: none;
  }
  .q-label {
    display: inline-flex;
    align-items: center;
    flex: 1 1 auto;
    min-width: 0;
    color: var(--nh-text-muted);
    font-size: 0.6rem;
    font-weight: 700;
    letter-spacing: 0.075em;
    text-transform: uppercase;
    line-height: 1.1;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .q-label .nh-tile-label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .q-age {
    display: inline-flex;
    align-items: center;
    gap: 3px;
    height: 18px;
    flex: none;
    padding: 0 5px;
    border-radius: var(--nh-radius-s);
    background: var(--nh-warn-soft);
    color: color-mix(in srgb, var(--nh-warn) 50%, var(--nh-text));
    font-size: 0.58rem;
    font-weight: 650;
    line-height: 1;
    white-space: nowrap;
  }
  .q-age :deep(.nh-ic) { width: 0.62rem; height: 0.62rem; }
  .q-cue {
    width: 0.72rem;
    height: 0.72rem;
    flex: none;
    color: var(--nh-text-muted);
  }
  .q-cue.is-warn { color: color-mix(in srgb, var(--nh-warn-strong) 70%, var(--nh-text)); }
  .q-cue.is-danger { color: var(--nh-danger-strong); }
  .q-cue.is-muted { color: var(--nh-text-muted); }

  .q-row {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    min-width: 0;
    margin-top: auto;
  }
  .q-main {
    display: inline-flex;
    align-items: baseline;
    flex: 0 1 auto;
    min-width: 0;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    text-align: left;
    line-height: 1;
    cursor: pointer;
  }
  .q-role-tall .q-row { flex-direction: column; align-items: center; gap: 0.4rem; margin-top: auto; }
  .q-role-tall .q-main { align-items: center; text-align: center; }
  .q-role-wide .q-row { margin-top: 0; }
  .q-role-wide .q-head { flex: 1; margin-bottom: 0; }
  .q-icon-btn,
  .q-icon-plain {
    display: inline-grid;
    place-items: center;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    flex: none;
    border: 0;
    padding: 0;
    background: color-mix(in srgb, var(--kind) 16%, var(--nh-surface-2));
    color: color-mix(in srgb, var(--kind) 82%, var(--nh-text));
  }
  .q-icon-btn { cursor: pointer; }
  .q-icon-btn.is-on { background: color-mix(in srgb, var(--kind) 22%, var(--nh-surface-2)); }
  .q-role-tall .q-icon-btn,
  .q-role-tall .q-icon-plain,
  .q-role-tall .q-ring { width: 2rem; height: 2rem; }
  .q-role-tall .q-ring { margin-left: 0; }
  .q-icon-btn :deep(.nh-ic),
  .q-icon-plain :deep(.nh-ic) { width: 1.05rem; height: 1.05rem; }
  .q-ring {
    --q-ring: 0;
    position: relative;
    display: inline-grid;
    place-items: center;
    width: 1.9rem;
    height: 1.9rem;
    margin-left: auto;
    flex: none;
    border-radius: 50%;
    background: conic-gradient(
      color-mix(in srgb, var(--kind) 80%, var(--nh-text)) calc(var(--q-ring) * 1%),
      color-mix(in srgb, var(--nh-text-muted) 16%, transparent) 0
    );
  }
  .q-ring::before {
    content: '';
    position: absolute;
    inset: 3px;
    border-radius: 50%;
    background: var(--nh-surface);
  }
  .q-ring :deep(.nh-ic) {
    position: relative;
    width: 0.78rem;
    height: 0.78rem;
    color: color-mix(in srgb, var(--kind) 82%, var(--nh-text));
  }

  .q-value {
    display: inline-flex;
    align-items: baseline;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    font-family: var(--nh-font-display);
    font-size: 1.4rem;
    font-weight: 650;
    letter-spacing: -0.025em;
    line-height: 1.05;
    color: var(--nh-text);
    font-variant-numeric: tabular-nums;
  }
  .q-value .nh-tile-value-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .q-unit {
    flex: none;
    margin-bottom: 2px;
    color: var(--nh-text-muted);
    font-family: var(--nh-font-ui);
    font-size: 0.66rem;
    font-weight: 600;
    letter-spacing: 0;
    line-height: 1;
    white-space: nowrap;
  }
  .q-state-dot {
    width: 7px;
    height: 7px;
    flex: none;
    align-self: center;
    margin-right: 4px;
    border-radius: 50%;
    background: currentColor;
    box-shadow: 0 0 0 2.5px color-mix(in srgb, currentColor 20%, transparent);
  }
  .q-state-dot.is-ok { color: var(--nh-ok); }
  .q-state-dot.is-warn { color: var(--nh-warn); }
  .q-state-dot.is-danger { color: var(--nh-danger); }
  .q-state-dot.is-muted { color: var(--nh-text-muted); }
  .q-card.is-binary .q-value {
    font-family: var(--nh-font-ui);
    font-size: 1.02rem;
    letter-spacing: -0.012em;
  }
  .q-role-featured .q-value { font-size: 2.15rem; letter-spacing: -0.04em; line-height: 1; margin-top: 0.45rem; }
  .q-role-tall .q-value { font-size: 1.3rem; }
  .q-card.is-tone-muted .q-value { color: var(--nh-text-muted); font-family: var(--nh-font-ui); font-size: 1.05rem; }
  .q-role-wide .q-value { font-size: 1.25rem; }

  .q-alert-action {
    margin-left: auto;
    align-self: center;
    height: 1.4rem;
    padding: 0 0.45rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-danger) 40%, var(--nh-border));
    border-radius: var(--nh-radius-s);
    background: var(--nh-danger-soft);
    color: var(--nh-danger-strong);
    font: 650 0.62rem/1 var(--nh-font-ui);
    white-space: nowrap;
    cursor: pointer;
  }
  .q-role-tall .q-alert-action { margin-left: 0; }

  @media (pointer: coarse) {
    /* Padded card frame keeps a full 44px pseudo hit area inside overflow:hidden while visual
       controls stay compact; QuietSectionCards gives coarse pointers a taller grid row. */
    .q-card { padding-left: 0.95rem; padding-right: 0.95rem; padding-bottom: 0.85rem; }
    .q-icon-btn,
    .q-alert-action { position: relative; }
    .q-icon-btn::after { content: ''; position: absolute; inset: -8px; }
    .q-alert-action::after { content: ''; position: absolute; inset: -11px -8px; }
  }
</style>
