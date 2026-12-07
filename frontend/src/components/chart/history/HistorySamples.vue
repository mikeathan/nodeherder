<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import type { HistorySeries } from '@/domain/history/types';
  import type { Expose } from '@/types/device';
  import { formatExposeValue } from '@/domain/exposes';
  import { displayNumber } from '@/domain/controls';
  import { formatHistoryMoment } from '@/domain/history/format';
  import { isAggregatedHistory } from '@/domain/history/types';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  const props = defineProps<{ series: HistorySeries; expose: Expose }>();
  const { timezone: zone, label: zoneLabel } = useHubTimezone();
  const samplePage = ref(0);
  const pageCount = computed(() => Math.ceil(props.series.data.length / 100));
  const aggregated = computed(() => isAggregatedHistory(props.series));
  const samples = computed(() => [...props.series.data].reverse().slice(samplePage.value * 100, (samplePage.value + 1) * 100));
  watch(() => props.series, () => { samplePage.value = 0; });
  const format = (value: unknown) => formatExposeValue({ ...props.expose, unit: props.series.unit || props.expose.unit }, value);
  const range = (point: { min?: number; max?: number }) => {
    if (point.min === undefined || point.max === undefined) return format(null);
    // Display conversions can invert order (mired → kelvin); format the lower displayed bound first.
    const [low, high] =
      displayNumber(props.expose, point.min) <= displayNumber(props.expose, point.max)
        ? [point.min, point.max]
        : [point.max, point.min];
    return `${format(low)} – ${format(high)}`;
  };
</script>
<template>
      <details class="history-samples">
        <summary>Inspect recorded samples</summary>
        <p>
          Page {{ samplePage + 1 }} of {{ pageCount }} ·
          {{ aggregated ? 'aggregated buckets' : 'recorded samples' }} · {{ zoneLabel }}
        </p>
        <div class="sample-table">
        <table>
          <thead>
            <tr>
              <th>Time</th>
              <th>{{ aggregated ? 'Average' : 'Value' }}</th>
              <th v-if="aggregated">Last</th>
              <th v-if="aggregated">Range</th>
              <th v-if="aggregated">Samples</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(point, i) in samples" :key="i">
              <td :title="new Date(point.timestamp).toISOString()">{{ formatHistoryMoment(point.timestamp, zone) }}</td>
              <td>{{ format(point.value) }}</td>
              <td v-if="aggregated">{{ format(point.last ?? null) }}</td>
              <td v-if="aggregated">{{ range(point) }}</td>
              <td v-if="aggregated">{{ point.count ?? format(null) }}</td>
            </tr>
          </tbody>
        </table>
        </div>
        <div class="sample-pages">
          <button type="button" class="nh-btn" :disabled="samplePage === 0" @click="samplePage--">Newer samples</button>
          <button type="button" class="nh-btn" :disabled="samplePage + 1 >= pageCount" @click="samplePage++">
            Older samples
          </button>
        </div>
      </details>
</template>
<style scoped>
  .history-samples {
    margin-top: 1rem;
    font-size: 0.8rem;
  }
  summary {
    cursor: pointer;
    padding: 0.5rem 0;
    color: var(--nh-text-muted);
  }
  .sample-pages {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    padding-top: 0.75rem;
  }
  .sample-table {
    overflow-x: auto;
  }
  table {
    width: 100%;
    border-collapse: collapse;
  }
  td,
  th {
    text-align: left;
    padding: 0.5rem 0.2rem;
    border-bottom: 1px solid var(--nh-border);
  }
</style>
