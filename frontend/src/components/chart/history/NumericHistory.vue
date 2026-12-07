<script setup lang="ts">
  import { computed, defineAsyncComponent } from 'vue';
  import type { Expose } from '@/types/device';
  import type { HistorySeries } from '@/domain/history/types';
  import { historyResolutionLabel, isAggregatedHistory } from '@/domain/history/types';
  import { displayNumber } from '@/domain/controls';
  import { decimate } from '@/domain/history/numeric';
  import { isEnergyCounter, energyBuckets } from '@/domain/history/energy';
  import { historyDisplayUnit } from '@/domain/history/stats';
  import { exposeDisplayLabel } from '@/domain/exposes';
  import { useChartAppearance } from '@/composables/history/useChartAppearance';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { historyOptions, type HistoryChartPoint, type HistoryChartSeries } from './options';
  import type { HistoryRange } from '@/domain/history/range';
  import type { HistoryInteraction } from './interactions';
  const HistoryCanvas = defineAsyncComponent(() => import('./HistoryCanvas.vue'));
  const props = defineProps<{ series: HistorySeries; expose: Expose; compact?: boolean; viewRange?: HistoryRange; interaction?: HistoryInteraction }>();
  const appearance = useChartAppearance(props.expose, () => !!props.compact);
  const { timezone: zone } = useHubTimezone();
  const energy = computed(() => isEnergyCounter(props.series));
  const aggregated = computed(() => isAggregatedHistory(props.series));
  // Aggregated points are already bounded by the backend (≤10,001) and each carries a
  // min/max band; decimating them by mean would drop true extremes. Raw series keep the
  // tighter render budget.
  const points = computed(() => (aggregated.value ? props.series.data : decimate(props.series.data)));
  // A cumulative counter's bucket mean is meaningless; its last reading is the counter value.
  const counterPoints = computed(() =>
    energy.value ? points.value.map((point) => (point.last === undefined ? point : { ...point, value: point.last })) : []
  );
  const buckets = computed(() => (energy.value ? energyBuckets(counterPoints.value, props.series.from, props.series.to) : []));
  const chartable = computed(
    () => !energy.value || buckets.value.some((bucket) => bucket.value !== null && bucket.value !== 0)
  );
  const chartNotice = computed(() => {
    if (chartable.value) return '';
    return buckets.value.some((bucket) => bucket.value !== null)
      ? 'No measurable consumption in this period.'
      : 'No complete counter interval in this period.';
  });
  const meanData = computed(() =>
    energy.value
      ? buckets.value.map((point) => ({ x: point.timestamp, y: point.value }))
      : points.value.map((point) => ({ x: point.timestamp, y: displayValue(point.value) }))
  );
  const hasBand = computed(
    () => aggregated.value && !energy.value && points.value.some((point) => point.min !== undefined && point.max !== undefined)
  );
  const bandData = computed<HistoryChartPoint[]>(() =>
    points.value
      .filter((point) => point.min !== undefined && point.max !== undefined)
      .map((point) => {
        const low = displayValue(point.min);
        const high = displayValue(point.max);
        return {
          x: point.timestamp,
          y: low === null || high === null ? null : [Math.min(low, high), Math.max(low, high)] as [number, number],
        };
      })
  );
  const plotted = computed<HistoryChartSeries[]>(() => {
    const mean: HistoryChartSeries = { name: props.expose.name, data: meanData.value };
    if (!hasBand.value) return [mean];
    const color = appearance.value.color;
    return [
      {
        // One floating-range dataset so the tooltip describes the full low–high band
        // instead of a single bound, and the mean line stays the only line series.
        name: 'Minimum–maximum range',
        type: 'bar',
        data: bandData.value,
        color,
        backgroundColor: `${color}26`,
        barPercentage: 1,
        categoryPercentage: 1,
        borderRadius: 0,
        parsing: { xAxisKey: 'x', yAxisKey: 'y' },
        pointRadius: 0,
      },
      mean,
    ];
  });
  // One owner for the display unit; this used to be a second copy of the domain's ternary.
  const unit = computed(() => historyDisplayUnit(props.series, props.expose));
  function displayValue(value: unknown): number | null {
    if (typeof value !== 'number') return null;
    return displayNumber(props.expose, value);
  }
  const options = computed(() => {
    const configured = historyOptions(
      appearance.value,
      props.viewRange?.from ?? props.series.from,
      props.viewRange?.to ?? props.series.to,
      unit.value,
      ['brightness', 'color_temp', 'battery', 'battpercentage'].includes(props.expose.name),
      energy.value || props.series.name === 'event_count',
      ['power', 'current', 'voltage'].includes(props.expose.name),
      zone.value
    );
    // Floating min/max bars need x/y object parsing; line points use the same shape.
    if (hasBand.value) configured.parsing = { xAxisKey: 'x', yAxisKey: 'y' };
    return configured;
  });
  const label = computed(() => {
    const resolution = historyResolutionLabel(props.series.resolution);
    return resolution ? ` (${resolution}, line shows the average)` : '';
  });
</script>
<template>
  <div
    class="history-numeric"
    :class="{ 'is-compact': compact }"
    role="img"
    :aria-label="`${exposeDisplayLabel(expose)} history in ${unit}${label}`">
    <p v-if="chartNotice" class="history-notice">{{ chartNotice }}</p>
    <p v-else-if="!meanData.length" class="history-notice">
      History has too many gaps to plot. Choose a shorter period in device history.
    </p>
    <HistoryCanvas
      v-else
      :key="energy || series.name === 'event_count' ? 'bar' : 'line'"
      :type="energy || series.name === 'event_count' ? 'bar' : 'line'"
      :height="compact ? 105 : 235"
      :end-marker="!compact && !energy && series.name !== 'event_count'"
      :options="options"
      :interaction="interaction"
      :series="plotted" />
    <small v-if="energy">Observed consumption · incomplete intervals are partial</small>
  </div>
</template>
<style scoped>
  .history-numeric {
    width: 100%;
    min-width: 0;
  }
  .history-notice {
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  small {
    display: block;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
</style>
