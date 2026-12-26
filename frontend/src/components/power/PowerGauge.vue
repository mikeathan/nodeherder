<script setup lang="ts">
  /*
   * Generic radial gauge for one live electricity quantity. The arc is a proportional
   * indicator, not a device command or threshold; text carries the value, aggregate
   * meaning, coverage and scale so colour is never the only cue.
   */
  import { computed } from 'vue';
  import type { LiveQuantitySummary } from '@/domain/power/sensors';
  import { formatQuantity } from '@/utils/units';

  const props = defineProps<{ summary: LiveQuantitySummary }>();
  const MAX_VISIBLE_SOURCES = 3;
  const R = 70;
  const CIRCUMFERENCE = 2 * Math.PI * R;
  const ARC = CIRCUMFERENCE * 0.75;
  const ratio = computed(() => {
    if (props.summary.value === null || props.summary.max <= 0) return 0;
    return Math.max(0, Math.min(1, (props.summary.value - props.summary.min) / (props.summary.max - props.summary.min)));
  });
  const fill = computed(() => ARC * ratio.value);
  const valueText = computed(() => formatQuantity(props.summary.value, props.summary.quantity));
  const minText = computed(() =>
    props.summary.min === 0 ? '0' : formatQuantity(props.summary.min, props.summary.quantity)
  );
  const maxText = computed(() => formatQuantity(props.summary.max, props.summary.quantity));
  const coverageText = computed(() => {
    const { reporting, total } = props.summary;
    if (reporting === 0) return `No live readings · 0 of ${total} reporting`;
    return `${reporting} of ${total} included sensor${total === 1 ? '' : 's'} reporting`;
  });
  const reportingSources = computed(() =>
    props.summary.sources.filter((source) => source.live).map((source) => source.label)
  );
  const nonReportingSources = computed(() =>
    props.summary.sources.filter((source) => !source.live).map((source) => source.label)
  );
  function sourceSummary(labels: readonly string[]) {
    const visible = labels.slice(0, MAX_VISIBLE_SOURCES);
    const hidden = labels.length - visible.length;
    const joined = visible.join(', ');
    return hidden > 0 ? `${joined} +${hidden} more in Sensors below` : joined;
  }
  const reportingSummary = computed(() => sourceSummary(reportingSources.value));
  const nonReportingSummary = computed(() => sourceSummary(nonReportingSources.value));
  const sourceText = computed(() => {
    const parts: string[] = [];
    if (reportingSources.value.length) parts.push(`Reporting: ${reportingSources.value.join(', ')}`);
    if (nonReportingSources.value.length) parts.push(`Not reporting: ${nonReportingSources.value.join(', ')}`);
    return parts.join('. ');
  });
  const ariaLabel = computed(() => {
    const sources = sourceText.value ? ` ${sourceText.value}.` : '';
    return `${props.summary.label} ${props.summary.aggregateLabel.toLowerCase()}: ${valueText.value}. ${coverageText.value}.${sources} Scale ${minText.value} to ${maxText.value}.`;
  });
</script>

<template>
  <figure class="nh-power-gauge" :class="`is-${summary.quantity}`" role="img" :aria-label="ariaLabel">
    <div class="nh-power-gauge-dial">
      <svg viewBox="0 0 180 180" aria-hidden="true">
        <circle cx="90" cy="90" :r="R" class="ng-track" :stroke-dasharray="`${ARC} ${CIRCUMFERENCE}`" transform="rotate(135 90 90)" />
        <circle cx="90" cy="90" :r="R" class="ng-arc" :stroke-dasharray="`${fill} ${CIRCUMFERENCE}`" transform="rotate(135 90 90)" />
      </svg>
      <div class="nh-power-gauge-center">
        <strong>{{ valueText }}</strong>
        <span>{{ summary.label }} · {{ summary.aggregateLabel }}</span>
      </div>
    </div>
    <figcaption>
      <span>{{ coverageText }}</span>
      <span v-if="reportingSources.length" class="nh-power-gauge-sources">
        Reporting: {{ reportingSummary }}
      </span>
      <span v-if="nonReportingSources.length" class="nh-power-gauge-sources">
        Not reporting: {{ nonReportingSummary }}
      </span>
      <small>Scale {{ minText }}–{{ maxText }}</small>
    </figcaption>
  </figure>
</template>

<style scoped>
  .nh-power-gauge {
    margin: 0;
    min-width: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.35rem;
    padding: 0.75rem 0.6rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
  }
  .nh-power-gauge-dial {
    position: relative;
    width: 100%;
    max-width: 10.5rem;
    aspect-ratio: 1;
    display: grid;
    place-items: center;
  }
  .nh-power-gauge-dial svg {
    width: 100%;
    height: 100%;
  }
  .nh-power-gauge-dial circle {
    fill: none;
    stroke-width: 11;
    stroke-linecap: round;
  }
  .ng-track {
    stroke: var(--nh-surface-2);
  }
  .ng-arc {
    stroke: var(--ng-color);
    transition: stroke-dasharray 300ms;
  }
  .nh-power-gauge-center {
    position: absolute;
    inset: 1.45rem;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    gap: 0.15rem;
  }
  .nh-power-gauge-center strong {
    font-size: clamp(1.15rem, 2.2vw, 1.55rem);
    font-weight: 650;
    line-height: 1.1;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .nh-power-gauge-center span {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    line-height: 1.25;
  }
  figcaption {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.12rem;
    width: 100%;
    min-width: 0;
    text-align: center;
    font-size: 0.72rem;
    color: var(--nh-text-muted);
    line-height: 1.3;
  }
  .nh-power-gauge-sources {
    max-width: 100%;
    overflow-wrap: anywhere;
  }
  figcaption small {
    font-size: 0.66rem;
  }
  .is-power { --ng-color: var(--nh-kind-power); }
  .is-energy { --ng-color: var(--nh-kind-energy); }
  .is-current { --ng-color: var(--nh-info); }
  .is-voltage { --ng-color: var(--nh-warn); }
  .is-frequency { --ng-color: var(--nh-kind-contact); }
  .is-power_factor { --ng-color: var(--nh-ok); }
  .is-apparent_power { --ng-color: var(--nh-accent); }
  .is-reactive_power { --ng-color: var(--nh-kind-motion); }
</style>
