<script setup lang="ts">
  /*
   * Bar chart for observed energy consumption over fixed buckets. Values are already
   * normalised to kWh by the domain; this component only draws them, marks partial
   * coverage distinctly and exposes the same data as a text legend/table.
   */
  import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import type { Chart, ChartData, ChartOptions } from 'chart.js';
  import type { PowerChartBucket } from '@/domain/power/overview';
  import { useChartAppearance } from '@/composables/history/useChartAppearance';
  import { useThemeSettings } from '@/composables/useThemeSettings';
  import { formatHistoryAxisLabel, formatHistoryMoment } from '@/domain/history/format';
  import { formatQuantity } from '@/utils/units';

  const props = defineProps<{
    buckets: readonly PowerChartBucket[];
    zone: string;
    label?: string;
  }>();

  const canvas = ref<HTMLCanvasElement | null>(null);
  const ready = ref(false);
  const error = ref('');
  const appearance = useChartAppearance();
  const { settings } = useThemeSettings();
  let chart: Chart<'bar', (number | null)[]> | null = null;
  let disposed = false;

  const span = computed(() => {
    const first = props.buckets[0];
    const last = props.buckets[props.buckets.length - 1];
    return first && last ? last.end - first.start : 0;
  });
  const hasData = computed(() => props.buckets.some((bucket) => bucket.valueKwh !== null));
  const hasPartial = computed(() => props.buckets.some((bucket) => bucket.partial && bucket.valueKwh !== null));
  const observedTotal = computed(() => {
    const known = props.buckets.filter((bucket) => bucket.valueKwh !== null);
    return known.length ? known.reduce((sum, bucket) => sum + (bucket.valueKwh ?? 0), 0) : null;
  });
  const summaryText = computed(() => {
    const known = props.buckets.filter((bucket) => bucket.valueKwh !== null).length;
    const partial = props.buckets.filter((bucket) => bucket.partial && bucket.valueKwh !== null).length;
    const total = observedTotal.value === null ? 'no observed total' : `observed total ${formatQuantity(observedTotal.value, 'energy')}`;
    return `${props.label ?? 'Energy consumption'}: ${known} bucket${known === 1 ? '' : 's'} with data, ${partial} partial, ${total}.`;
  });
  const labels = computed(() =>
    props.buckets.map((bucket) => formatHistoryAxisLabel(bucket.start, span.value, false, props.zone))
  );

  function partialColor(color: string): string {
    return /^#[0-9a-f]{6}$/i.test(color) ? `${color}73` : appearance.value.muted;
  }

  function chartData(): ChartData<'bar', (number | null)[]> {
    const style = appearance.value;
    return {
      labels: labels.value,
      datasets: [
        {
          label: props.label ?? 'Consumption',
          data: props.buckets.map((bucket) => bucket.valueKwh),
          backgroundColor: (context) =>
            props.buckets[context.dataIndex]?.partial ? partialColor(style.color) : style.color,
          borderColor: style.color,
          borderWidth: (context) => (props.buckets[context.dataIndex]?.partial ? 1 : 0),
          borderRadius: 4,
          barPercentage: 0.65,
        },
      ],
    };
  }

  function chartOptions(): ChartOptions<'bar'> {
    const style = appearance.value;
    return {
      responsive: true,
      maintainAspectRatio: false,
      animation: style.reducedMotion ? false : { duration: 180 },
      plugins: {
        legend: { display: false },
        tooltip: {
          backgroundColor: style.surface || (style.dark ? '#242529' : '#ffffff'),
          titleColor: style.text || (style.dark ? '#f5f5f5' : '#1a1a1a'),
          bodyColor: style.text || (style.dark ? '#f5f5f5' : '#1a1a1a'),
          borderColor: style.border || 'transparent',
          borderWidth: 1,
          displayColors: false,
          callbacks: {
            title: (items: Array<{ dataIndex: number }>) => {
              const bucket = props.buckets[items[0]?.dataIndex ?? -1];
              return bucket
                ? `${formatHistoryMoment(bucket.start, props.zone)} – ${formatHistoryMoment(bucket.end, props.zone)}`
                : '';
            },
            label: (item: { dataIndex: number }) => {
              const bucket = props.buckets[item.dataIndex];
              if (!bucket) return '';
              const value = bucket.valueKwh === null ? 'No data' : formatQuantity(bucket.valueKwh, 'energy');
              return bucket.partial ? `${value} · Partial coverage` : value;
            },
          },
        },
      },
      scales: {
        x: {
          border: { display: false },
          grid: { display: false },
          ticks: {
            color: style.muted,
            maxRotation: 0,
            autoSkip: true,
            maxTicksLimit: 6,
          },
        },
        y: {
          beginAtZero: true,
          border: { display: false },
          grid: { color: style.grid, drawTicks: false },
          ticks: {
            color: style.muted,
            maxTicksLimit: 4,
            callback: (value: string | number) => formatQuantity(Number(value), 'energy'),
          },
        },
      },
    };
  }

  onMounted(async () => {
    try {
      const { Chart, BarController, BarElement, CategoryScale, LinearScale, Tooltip } = await import('chart.js');
      if (disposed || !canvas.value) return;
      Chart.register(BarController, BarElement, CategoryScale, LinearScale, Tooltip);
      chart = new Chart<'bar', (number | null)[]>(canvas.value, {
        type: 'bar',
        data: chartData(),
        options: chartOptions(),
      });
      ready.value = true;
    } catch {
      if (!disposed) error.value = 'The consumption chart could not be displayed. The bucket table below has the values.';
    }
  });

  watch(
    [() => props.buckets, () => props.zone, () => props.label, appearance, () => settings.value],
    () => {
      if (!chart) return;
      chart.data = chartData();
      chart.options = chartOptions();
      chart.update('none');
    },
    { deep: true }
  );

  onBeforeUnmount(() => {
    disposed = true;
    chart?.destroy();
    chart = null;
  });
</script>

<template>
  <figure class="nh-power-bars">
    <div class="nh-power-chart-wrap">
      <p v-if="error" class="nh-alert is-warn" role="alert">{{ error }}</p>
      <p v-else-if="!buckets.length" class="nh-muted" role="status">No consumption buckets for this range.</p>
      <p v-else-if="!hasData" class="nh-muted" role="status">No recorded consumption for this period.</p>
      <div v-show="!error && buckets.length" class="nh-power-chart-frame" role="img" :aria-label="summaryText">
        <canvas ref="canvas" class="nh-power-bars-canvas" :data-ready="ready" aria-hidden="true" />
      </div>
    </div>
    <p v-if="hasData" class="nh-power-chart-legend">
      <span><i class="nh-power-swatch is-complete" aria-hidden="true" />Complete bucket</span>
      <span v-if="hasPartial"><i class="nh-power-swatch is-partial" aria-hidden="true" />Partial / observed only</span>
    </p>
    <details v-if="buckets.length" class="nh-power-chart-data">
      <summary>Show bucket values</summary>
      <table>
        <caption class="sr-only">{{ label ?? 'Energy consumption' }} bucket values</caption>
        <thead>
          <tr>
            <th scope="col">Period</th>
            <th scope="col">Consumption</th>
            <th scope="col">Coverage</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="bucket in buckets" :key="bucket.index">
            <td>{{ formatHistoryMoment(bucket.start, zone) }} – {{ formatHistoryMoment(bucket.end, zone) }}</td>
            <td>{{ bucket.valueKwh === null ? 'No data' : formatQuantity(bucket.valueKwh, 'energy') }}</td>
            <td>
              {{ bucket.partial ? 'Partial' : 'Complete' }}
              <span v-if="bucket.total" class="nh-muted">· {{ bucket.reported }} of {{ bucket.total }} counters</span>
            </td>
          </tr>
        </tbody>
      </table>
    </details>
  </figure>
</template>

<style scoped>
  .nh-power-bars {
    margin: 0;
    min-width: 0;
  }
  .nh-power-chart-wrap {
    min-height: 14rem;
  }
  .nh-power-chart-frame {
    position: relative;
    height: 14.5rem;
    width: 100%;
    min-width: 0;
  }
  .nh-power-bars-canvas {
    width: 100%;
    height: 100%;
    max-width: 100%;
  }
  .nh-power-chart-legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem 0.9rem;
    margin: 0.45rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .nh-power-chart-legend span {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
  }
  .nh-power-swatch {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 2px;
    display: inline-block;
    flex: none;
  }
  .nh-power-swatch.is-complete {
    background: var(--nh-kind-energy);
  }
  .nh-power-swatch.is-partial {
    background: color-mix(in srgb, var(--nh-kind-energy) 45%, var(--nh-surface-2));
    border: 1px solid var(--nh-kind-energy);
  }
  .nh-power-chart-data {
    margin-top: 0.55rem;
    font-size: 0.78rem;
  }
  .nh-power-chart-data summary {
    cursor: pointer;
    color: var(--nh-text-muted);
    min-height: 2rem;
    display: inline-flex;
    align-items: center;
  }
  .nh-power-chart-data table {
    width: 100%;
    border-collapse: collapse;
    margin-top: 0.35rem;
    font-size: 0.75rem;
  }
  .nh-power-chart-data th,
  .nh-power-chart-data td {
    text-align: left;
    padding: 0.35rem 0.4rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
    overflow-wrap: anywhere;
  }
  .nh-power-chart-data th {
    color: var(--nh-text-muted);
    font-weight: 600;
  }
</style>
