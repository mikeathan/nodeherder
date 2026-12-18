<script setup lang="ts">
  /*
   * Detail view for the selected stable identity, shown as the main page content. Range is
   * displayed as a linear band with uncertainty and an explicit single-receiver caption, never
   * as a bearing or 2D position.
   */
  import { computed, ref, watch } from 'vue';
  import type { ObservationDecision, ObservationIdentityView } from '@/types/observations.type';
  import { ObservationDecisions } from '@/types/observations.type';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { zonedFormatter } from '@/utils/display-time';
  import { formatDistance } from '@/utils/units';
  import {
    DEFAULT_PATH_LOSS_EXPONENT,
    DEFAULT_RX_OFFSET_DB,
    DEFAULT_TX_POWER_AT_1M,
    isValidRSSI,
  } from '@/domain/observations/range';
  import {
    appearanceLabel,
    appleContinuityLabel,
    deviceTypeLabel,
    identityDecisionKey,
    identityIdentifier,
    identityTitle,
    isProvisional,
    kindLabel,
    seenLabel,
    serviceUUIDLabel,
    trendDeltaText,
    trendPresentation,
    vendorLabel,
  } from '@/domain/observations/presentation';
  import { summarizeIdentityRange } from '@/domain/observations/rangeView';
  import ClassBadge from './ClassBadge.vue';
  import EvidenceTimeline from './EvidenceTimeline.vue';
  import UiButton from '@/components/ui/UiButton.vue';

  const props = defineProps<{
    identity: ObservationIdentityView;
    pending: boolean;
    now: number;
  }>();
  const { timezone } = useHubTimezone();

  const emit = defineEmits<{
    (event: 'decide', key: string, decision: ObservationDecision): void;
    (event: 'label', key: string, label: string): void;
    (event: 'clear'): void;
  }>();

  const range = computed(() => summarizeIdentityRange(props.identity, props.now));
  const identifier = computed(() => identityIdentifier(props.identity));
  const services = computed(() =>
    (props.identity.serviceUUIDs ?? []).map(serviceUUIDLabel).filter(Boolean).join(' · '),
  );
  const appearance = computed(() => appearanceLabel(props.identity.appearance));
  const appleMessage = computed(() =>
    props.identity.kind === 'ibeacon' || props.identity.kind === 'eddystone'
      ? ''
      : appleContinuityLabel(props.identity.appleType),
  );
  const trend = computed(() => trendPresentation(props.identity.trend));
  const trendDelta = computed(() => trendDeltaText(props.identity.trend, props.identity.trendDeltaDb));
  const provisional = computed(() => isProvisional(props.identity.classification));
  const isUntriaged = computed(() => props.identity.decision === ObservationDecisions.Unknown);

  const gaugeBand = computed(() => {
    const interval = range.value.interval;
    if (!interval) return null;
    const scale = (metres: number) => Math.min(100, Math.max(0, (metres / 10) * 100));
    const left = scale(interval.minMetres);
    const right = scale(interval.maxMetres);
    const center = scale(range.value.centerMetres ?? interval.minMetres);
    const width = Math.min(100, Math.max(1, right - left));
    return { left: Math.min(left, 100 - width), width, center };
  });

  const intervalText = computed(() => {
    const interval = range.value.interval;
    if (!interval) return '';
    const fmt = (metres: number) => formatDistance(metres, { digits: metres < 10 ? 1 : 0 });
    return `about ${fmt(interval.minMetres)}–${fmt(interval.maxMetres)}`;
  });

  const labelDraft = ref('');
  watch(
    () => [props.identity.key, props.identity.label] as const,
    ([, label]) => {
      labelDraft.value = label ?? '';
    },
    { immediate: true },
  );

  function saveLabel(): void {
    emit('label', identityDecisionKey(props.identity), labelDraft.value.trim());
  }

  function time(value: string): string {
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return '—';
    return zonedFormatter(timezone.value, { hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(parsed);
  }

  function dateTime(value: string): string {
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return '—';
    return zonedFormatter(timezone.value, {
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    }).format(parsed);
  }

  function signal(rssi: number | null | undefined): string {
    if (!isValidRSSI(rssi)) return '—';
    return `${rssi} dBm`;
  }

  const spark = computed(() => {
    const samples = (props.identity.signal ?? []).filter((value): value is number => isValidRSSI(value));
    if (samples.length < 2) return null;
    const min = Math.min(...samples);
    const max = Math.max(...samples);
    const span = max - min || 1;
    const points = samples
      .map((value, index) => {
        const x = (index / (samples.length - 1)) * 100;
        const y = 100 - ((value - min) / span) * 100;
        return `${x.toFixed(2)},${y.toFixed(2)}`;
      })
      .join(' ');
    return { points, min, max };
  });
</script>

<template>
  <section class="observation-focus" aria-labelledby="observation-focus-title">
    <header class="observation-focus__header">
      <UiButton size="sm" variant="ghost" @click="emit('clear')">
        <span aria-hidden="true">‹</span> Back to devices
      </UiButton>
      <span class="observation-focus__tag">stable</span>
    </header>

    <div class="observation-focus__heading">
      <div>
        <h2 id="observation-focus-title" class="observation-focus__title">
          {{ identityTitle(props.identity) }}
        </h2>
        <p class="observation-focus__key">
          <span class="observation-focus__identifier-label">{{ identifier.label }}</span>
          <span class="observation-focus__identifier-value">{{ identifier.value }}</span>
        </p>
      </div>
      <span
        class="observation-focus__decision"
        :class="{ 'is-unknown': props.identity.decision === ObservationDecisions.Unknown }"
      >
        {{ props.identity.decision === ObservationDecisions.Known ? '✓ known' : '? untriaged' }}
      </span>
    </div>
    <p class="observation-focus__submeta">
      {{ vendorLabel(props.identity) }}
      <template v-if="props.identity.deviceType"> · {{ deviceTypeLabel(props.identity.deviceType) }}</template>
      · {{ kindLabel(props.identity.kind) }}
    </p>

    <p class="observation-focus__headline" role="status">
      <span class="observation-focus__value">{{ range.label }}</span>
      <span class="observation-focus__motion" :class="`is-${props.identity.trend ?? 'unknown'}`">
        <span v-if="trend.arrow" aria-hidden="true">{{ trend.arrow }}</span>
        {{ trend.label }}
      </span>
      <span v-if="trendDelta" class="observation-focus__motion-detail">{{ trendDelta }}</span>
    </p>

    <section class="observation-focus__range" aria-label="Range band">
      <div class="observation-focus__gauge-labels" aria-hidden="true">
        <span>Near · &lt; 2 m</span><span>Mid · 2–6 m</span><span>Far · ≥ 6 m</span>
      </div>
      <div
        class="observation-focus__gauge"
        role="img"
        :aria-label="range.usable ? `Estimated range ${intervalText}, single receiver, no direction` : range.label"
      >
        <span class="observation-focus__gauge-seg is-near"></span>
        <span class="observation-focus__gauge-seg is-mid"></span>
        <span class="observation-focus__gauge-seg is-far"></span>
        <template v-if="gaugeBand">
          <span
            class="observation-focus__gauge-band"
            :style="{ left: `${gaugeBand.left}%`, width: `${gaugeBand.width}%` }"
          />
          <span class="observation-focus__gauge-marker" :style="{ left: `${gaugeBand.center}%` }" />
        </template>
      </div>
      <div class="observation-focus__gauge-readout">
        <strong>{{ range.usable ? intervalText : range.label }}</strong>
        <span>{{ range.usable ? 'signal-based estimate' : (range.stale ? 'stale' : `${range.samples} ${range.samples === 1 ? 'sample' : 'samples'}`) }}</span>
      </div>
      <p class="observation-focus__caption">
        Single receiver estimates range from signal strength only — no direction or 2D position.
        <template v-if="!range.usable"> {{ range.explanation }}</template>
      </p>
    </section>

    <section v-if="props.identity.classification" class="observation-focus__class">
      <ClassBadge :classification="props.identity.classification" compact />
      <p v-if="props.identity.classification.reason" class="observation-focus__reason">
        {{ props.identity.classification.reason }}
      </p>
      <p class="observation-focus__note">
        <template v-if="provisional">A guess from the first packet, not a verdict. </template>
        Advisory only — your own decision overrules it.
      </p>
    </section>

    <figure v-if="spark" class="observation-focus__spark">
      <figcaption class="observation-focus__section-label">Signal · recent window</figcaption>
      <svg viewBox="0 0 100 30" preserveAspectRatio="none" role="img" aria-label="Recent signal strength">
        <polyline class="observation-focus__spark-line" :points="spark.points" />
      </svg>
      <figcaption class="observation-focus__spark-meta">
        {{ spark.min }} to {{ spark.max }} dBm over the recent window.
      </figcaption>
    </figure>
    <p v-else class="observation-focus__note">
      Signal history builds as advertisements arrive. A range band needs at least 3 fresh readings.
    </p>

    <dl class="observation-focus__facts">
      <div><dt>Latest signal</dt><dd>{{ signal(props.identity.rssi) }}</dd></div>
      <div><dt>Smoothed signal</dt><dd>{{ signal(props.identity.rssiSmoothed) }}</dd></div>
      <div><dt>Recent samples</dt><dd>{{ range.samples }}</dd></div>
      <div><dt>Freshness</dt><dd>{{ range.stale ? 'stale' : seenLabel(props.identity.lastSeen, props.now) }}</dd></div>
      <div><dt>Packets heard</dt><dd>{{ props.identity.packets }}</dd></div>
      <div><dt>First seen</dt><dd>{{ dateTime(props.identity.firstSeen) }}</dd></div>
      <div><dt>Last seen</dt><dd>{{ time(props.identity.lastSeen) }}</dd></div>
      <div><dt>Vendor</dt><dd>{{ vendorLabel(props.identity) }}</dd></div>
      <div v-if="props.identity.deviceType"><dt>Type hint</dt><dd>{{ deviceTypeLabel(props.identity.deviceType) }}</dd></div>
      <div v-if="appearance"><dt>Appearance</dt><dd>{{ appearance }}</dd></div>
      <div v-if="appleMessage"><dt>Apple message</dt><dd>{{ appleMessage }}</dd></div>
      <div v-if="services" class="observation-focus__fact--wide"><dt>Services</dt><dd>{{ services }}</dd></div>
      <div>
        <dt>Range calibration</dt>
        <dd>{{ DEFAULT_TX_POWER_AT_1M }} dBm · n {{ DEFAULT_PATH_LOSS_EXPONENT }} · offset {{ DEFAULT_RX_OFFSET_DB }} dB</dd>
      </div>
      <div class="observation-focus__fact--wide"><dt>Technical ID</dt><dd>{{ props.identity.key }}</dd></div>
      <div v-for="reading in props.identity.sources" :key="reading.id">
        <dt>Reading from {{ reading.id }}</dt><dd>{{ signal(reading.rssi) }}</dd>
      </div>
    </dl>

    <section class="observation-focus__label">
      <label class="observation-focus__section-label" :for="`observation-label-${props.identity.key}`">
        Operator label
      </label>
      <div class="observation-focus__label-row">
        <input
          :id="`observation-label-${props.identity.key}`"
          v-model="labelDraft"
          type="text"
          maxlength="120"
          placeholder="Optional friendly name"
        />
        <UiButton size="sm" :disabled="props.pending" @click="saveLabel">Save</UiButton>
      </div>
    </section>

    <EvidenceTimeline :identity-key="props.identity.summaryKey || props.identity.key" />

    <div class="observation-focus__actions">
      <UiButton
        v-if="isUntriaged"
        size="sm"
        variant="primary"
        :disabled="props.pending"
        @click="emit('decide', identityDecisionKey(props.identity), ObservationDecisions.Known)"
      >
        Mark known
      </UiButton>
      <UiButton
        v-if="props.identity.decision !== ObservationDecisions.Ignored"
        size="sm"
        variant="ghost"
        :disabled="props.pending"
        @click="emit('decide', identityDecisionKey(props.identity), ObservationDecisions.Ignored)"
      >
        Ignore
      </UiButton>
      <span v-if="props.pending" class="observation-focus__pending" role="status">Saving…</span>
    </div>
  </section>
</template>

<style scoped>
  .observation-focus {
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
    padding: 0.85rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    min-width: 0;
  }

  .observation-focus__header,
  .observation-focus__heading,
  .observation-focus__gauge-readout,
  .observation-focus__label-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  .observation-focus__tag {
    padding: 0 0.4rem;
    border: 1px solid var(--nh-border);
    border-radius: 0.7rem;
    font-size: 0.65rem;
    color: var(--nh-text-muted);
  }

  .observation-focus__title {
    margin: 0;
    font-size: 1.05rem;
    line-height: 1.25;
  }

  .observation-focus__key,
  .observation-focus__submeta {
    margin: 0.15rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    overflow-wrap: anywhere;
  }

  .observation-focus__key {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.15rem 0.4rem;
  }

  .observation-focus__identifier-value {
    font-family: var(--nh-font-mono);
    color: var(--nh-text);
    font-size: 0.72rem;
    font-weight: 500;
  }

  .observation-focus__decision {
    font-size: 0.7rem;
    color: var(--nh-ok-strong);
    white-space: nowrap;
  }

  .observation-focus__decision.is-unknown {
    color: var(--nh-warn-strong);
  }

  .observation-focus__headline {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin: 0;
  }

  .observation-focus__value {
    font-weight: 700;
    font-size: 0.95rem;
  }

  .observation-focus__motion {
    font-size: 0.8rem;
    color: var(--nh-accent-strong);
  }

  .observation-focus__motion-detail {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
  }

  .observation-focus__range {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.65rem;
    border: 1px solid var(--nh-border);
    border-radius: 0.6rem;
    background: var(--nh-surface-2);
  }

  .observation-focus__gauge-labels {
    display: flex;
    justify-content: space-between;
    color: var(--nh-text-muted);
    font-size: 0.65rem;
  }

  .observation-focus__gauge {
    position: relative;
    display: grid;
    grid-template-columns: 20fr 40fr 40fr;
    gap: 2px;
    height: 0.75rem;
    padding: 2px 0;
  }

  .observation-focus__gauge-seg {
    border-radius: 999px;
    opacity: 0.55;
  }

  .observation-focus__gauge-seg.is-near { background: var(--nh-ok); }
  .observation-focus__gauge-seg.is-mid { background: var(--nh-info); }
  .observation-focus__gauge-seg.is-far { background: var(--nh-warn); }

  .observation-focus__gauge-band {
    position: absolute;
    top: 0;
    bottom: 0;
    border: 1.5px solid var(--nh-text);
    border-radius: 999px;
    background: color-mix(in srgb, var(--nh-text) 16%, transparent);
  }

  .observation-focus__gauge-marker {
    position: absolute;
    top: 100%;
    width: 0;
    height: 0;
    transform: translateX(-50%);
    border-left: 5px solid transparent;
    border-right: 5px solid transparent;
    border-bottom: 6px solid var(--nh-text);
  }

  .observation-focus__gauge-readout strong {
    font-size: 0.9rem;
  }

  .observation-focus__gauge-readout span {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }

  .observation-focus__caption,
  .observation-focus__note {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    line-height: 1.4;
  }

  .observation-focus__class {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.25rem;
  }

  .observation-focus__reason {
    margin: 0;
    max-width: 72ch;
    font-size: 0.75rem;
    line-height: 1.4;
  }

  .observation-focus__spark {
    margin: 0;
    padding: 0.55rem 0.65rem;
    border: 1px solid var(--nh-border);
    border-radius: 0.6rem;
    background: var(--nh-surface-2);
  }

  .observation-focus__section-label {
    display: block;
    margin: 0 0 0.3rem;
    color: var(--nh-text-muted);
    font-size: 0.65rem;
    font-weight: 650;
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }

  .observation-focus__spark svg {
    display: block;
    width: 100%;
    height: 2.7rem;
  }

  .observation-focus__spark-line {
    fill: none;
    stroke: var(--nh-accent);
    stroke-width: 1.8;
    stroke-linejoin: round;
    stroke-linecap: round;
  }

  .observation-focus__spark-meta {
    margin-top: 0.2rem;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
  }

  .observation-focus__facts {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(145px, 1fr));
    gap: 0.35rem;
    margin: 0;
  }

  .observation-focus__facts > div {
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    padding: 0.4rem 0.5rem;
    background: var(--nh-surface-2);
    min-width: 0;
  }

  .observation-focus__facts > .observation-focus__fact--wide {
    grid-column: 1 / -1;
  }

  .observation-focus__facts dt {
    color: var(--nh-text-muted);
    font-size: 0.62rem;
  }

  .observation-focus__facts dd {
    margin: 0.1rem 0 0;
    font-family: var(--nh-font-mono);
    font-size: 0.7rem;
    overflow-wrap: anywhere;
  }

  .observation-focus__label-row input {
    flex: 1;
    min-width: 0;
    min-height: 2rem;
    padding: 0 0.5rem;
    border: 1px solid var(--nh-border);
    border-radius: 0.45rem;
    background: var(--nh-bg);
    color: inherit;
    font: inherit;
    font-size: 0.78rem;
  }

  .observation-focus__actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
  }

  .observation-focus__pending {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
  }
</style>
