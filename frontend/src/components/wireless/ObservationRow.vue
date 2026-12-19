<script setup lang="ts">
  /*
   * One stable wireless identity in the list. Range is a coarse signal-derived band, never a
   * bearing or 2D position; only stable identities reach this component so duplicate rotating
   * address rows cannot appear as fake devices.
   */
  import { computed } from 'vue';
  import type { ObservationDecision, ObservationIdentityView } from '@/types/observations.type';
  import { ObservationDecisions } from '@/types/observations.type';
  import {
    identityDecisionKey,
    identityIdentifier,
    identityMetadataHints,
    identityTitle,
    seenLabel,
    trendDeltaText,
    trendPresentation,
    vendorLabel,
  } from '@/domain/observations/presentation';
  import { isValidRSSI } from '@/domain/observations/range';
  import type { ObservationRangeSummary } from '@/domain/observations/rangeView';
  import ClassBadge from './ClassBadge.vue';
  import SignalSparkline from './SignalSparkline.vue';
  import UiButton from '@/components/ui/UiButton.vue';

  const props = defineProps<{
    identity: ObservationIdentityView;
    /** Calibrated, hysteresis-applied range summary shared with filters/detail. */
    range: ObservationRangeSummary;
    pending: boolean;
    now: number;
  }>();

  const emit = defineEmits<{
    (event: 'decide', key: string, decision: ObservationDecision): void;
    (event: 'select', key: string): void;
  }>();
  const cleanSignal = computed(() =>
    (props.identity.signal ?? []).filter((value): value is number => isValidRSSI(value)),
  );
  const view = computed(() => {
    const trend = trendPresentation(props.identity.trend);
    const reading = isValidRSSI(props.identity.rssiSmoothed)
      ? props.identity.rssiSmoothed
      : isValidRSSI(props.identity.rssi)
        ? props.identity.rssi
        : null;
    const identifier = identityIdentifier(props.identity, { compact: true });
    const hints = identityMetadataHints(props.identity);
    return {
      title: identityTitle(props.identity),
      identifier,
      hints: hints.join(' · '),
      trend,
      trendDelta:
        trend.label === 'Approaching' || trend.label === 'Receding'
          ? trendDeltaText(props.identity.trend, props.identity.trendDeltaDb)
          : '',
      vendor: vendorLabel(props.identity),
      seen: seenLabel(props.identity.lastSeen, props.now),
      signal: reading,
      accessibleName: `Open details for ${identityTitle(props.identity)}, ${identifier.label} ${identifier.value}, ${props.range.label}`,
    };
  });

  const showSpark = computed(() => cleanSignal.value.length > 1);
</script>

<template>
  <li class="observation-row">
    <button
      type="button"
      class="observation-row__main"
      :aria-label="view.accessibleName"
      @click="emit('select', props.identity.key)"
    >
      <span class="observation-row__identity">
        <span class="observation-row__name">{{ view.title }}</span>
        <ClassBadge :classification="props.identity.classification" compact />
        <span class="observation-row__vendor">{{ view.vendor }}</span>
        <span
          class="observation-row__triage"
          :class="{ 'is-unknown': props.identity.decision === ObservationDecisions.Unknown }"
        >
          {{ props.identity.decision === ObservationDecisions.Known ? '✓ known' : '? untriaged' }}
        </span>
      </span>
      <span class="observation-row__identifier" :title="`${view.identifier.label}: ${view.identifier.value}`">
        <span class="observation-row__identifier-label">{{ view.identifier.label }}</span>
        <span class="observation-row__identifier-value">{{ view.identifier.value }}</span>
      </span>
      <span v-if="view.hints" class="observation-row__hints">{{ view.hints }}</span>
      <span class="observation-row__meta">
        <span class="observation-row__band" :class="`is-${props.range.band}`">{{ props.range.label }}</span>
        <span class="observation-row__trend">
          <span v-if="view.trend.arrow" aria-hidden="true">{{ view.trend.arrow }}</span>
          {{ view.trend.label }}
          <template v-if="view.trendDelta"> · {{ view.trendDelta }}</template>
        </span>
        <span v-if="view.signal !== null" class="observation-row__signal">{{ view.signal }} dBm</span>
        <span class="observation-row__seen">{{ view.seen }}</span>
      </span>
    </button>

    <span v-if="showSpark" class="observation-row__spark" aria-hidden="true">
      <SignalSparkline :signal="cleanSignal" :width="56" :height="18" />
    </span>
    <span class="observation-row__samples">
      {{ props.range.samples }} {{ props.range.samples === 1 ? 'sample' : 'samples' }}
    </span>

    <span class="observation-row__actions" role="group" :aria-label="`Triage for ${view.title}`">
      <UiButton
        v-if="props.identity.decision !== ObservationDecisions.Known"
        :disabled="props.pending"
        size="sm"
        variant="default"
        @click="emit('decide', identityDecisionKey(props.identity), ObservationDecisions.Known)"
      >
        Known
      </UiButton>
      <UiButton
        v-if="props.identity.decision !== ObservationDecisions.Ignored"
        :disabled="props.pending"
        size="sm"
        variant="ghost"
        @click="emit('decide', identityDecisionKey(props.identity), ObservationDecisions.Ignored)"
      >
        Ignore
      </UiButton>
      <span v-if="props.pending" class="observation-row__pending" role="status">Saving…</span>
    </span>
  </li>
</template>

<style scoped>
  .observation-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: 0.75rem;
    padding: 0.6rem 0.7rem;
    border-bottom: 1px solid color-mix(in srgb, var(--nh-border) 55%, transparent);
  }

  .observation-row__main {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    min-width: 0;
    background: none;
    border: 0;
    color: inherit;
    font: inherit;
    padding: 0;
    text-align: left;
    cursor: pointer;
  }

  .observation-row__main:focus-visible {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
    border-radius: 0.35rem;
  }

  .observation-row__identity {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.35rem 0.45rem;
    min-width: 0;
  }

  .observation-row__name {
    font-weight: 650;
    font-size: 0.86rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 100%;
  }

  .observation-row__vendor,
  .observation-row__triage {
    font-size: 0.68rem;
    color: var(--nh-text-muted);
    white-space: nowrap;
  }

  .observation-row__triage.is-unknown {
    color: var(--nh-warn-strong);
  }

  .observation-row__identifier {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.15rem 0.4rem;
    min-width: 0;
    font-size: 0.68rem;
    line-height: 1.35;
  }

  .observation-row__identifier-label {
    color: var(--nh-text-muted);
    white-space: nowrap;
  }

  .observation-row__identifier-value {
    font-family: var(--nh-font-mono);
    color: var(--nh-text);
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .observation-row__hints {
    color: var(--nh-text-muted);
    font-size: 0.66rem;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }

  .observation-row__meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.6rem;
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }

  .observation-row__band {
    display: inline-flex;
    align-items: center;
    padding: 0.08rem 0.5rem;
    border-radius: 999px;
    border: 1px solid var(--nh-border);
    font-weight: 650;
    font-size: 0.68rem;
    white-space: nowrap;
  }

  .observation-row__band.is-near {
    color: var(--nh-ok-strong);
    border-color: color-mix(in srgb, var(--nh-ok) 40%, transparent);
    background: color-mix(in srgb, var(--nh-ok) 12%, transparent);
  }

  .observation-row__band.is-mid {
    color: var(--nh-info-strong);
    border-color: color-mix(in srgb, var(--nh-info) 40%, transparent);
    background: color-mix(in srgb, var(--nh-info) 12%, transparent);
  }

  .observation-row__band.is-far {
    color: var(--nh-warn-strong);
    border-color: color-mix(in srgb, var(--nh-warn) 40%, transparent);
    background: color-mix(in srgb, var(--nh-warn) 12%, transparent);
  }

  .observation-row__band.is-unknown {
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
  }

  .observation-row__signal {
    font-family: var(--nh-font-mono);
    font-variant-numeric: tabular-nums;
  }

  .observation-row__spark {
    display: inline-flex;
    align-items: center;
  }

  .observation-row__samples {
    font-size: 0.66rem;
    color: var(--nh-text-muted);
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }

  .observation-row__actions {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    justify-content: flex-end;
  }

  .observation-row__pending {
    font-size: 0.68rem;
    color: var(--nh-text-muted);
  }

  @media (max-width: 760px) {
    .observation-row {
      grid-template-columns: minmax(0, 1fr) auto;
      gap: 0.35rem 0.5rem;
    }

    .observation-row__spark,
    .observation-row__samples {
      display: none;
    }

    .observation-row__actions {
      grid-column: 1 / -1;
      justify-content: flex-start;
    }
  }
</style>
