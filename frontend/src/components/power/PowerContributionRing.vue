<script setup lang="ts">
  /*
   * CSS ring chart for each sensor's share of observed period consumption. Slices come
   * already sorted and capped by the domain; legend rows carry the values and explicit
   * Partial markers so the visual ring is not the only information channel.
   */
  import { computed } from 'vue';
  import type { ContributionSlice } from '@/domain/power/overview';
  import { formatQuantity } from '@/utils/units';

  const props = defineProps<{ slices: readonly ContributionSlice[] }>();

  const COLORS = [
    'var(--nh-kind-power)',
    'var(--nh-kind-energy)',
    'var(--nh-info)',
    'var(--nh-accent)',
    'var(--nh-warn)',
    'var(--nh-kind-contact)',
    'var(--nh-kind-motion)',
  ] as const;

  const rows = computed(() => {
    let cursor = 0;
    return props.slices.map((slice, index) => {
      const start = cursor * 100;
      cursor += slice.share;
      return {
        ...slice,
        color: COLORS[index % COLORS.length],
        start,
        end: cursor * 100,
        valueText: formatQuantity(slice.kwh, 'energy'),
        shareText: `${Math.round(slice.share * 100)}%`,
      };
    });
  });
  const totalText = computed(() => {
    const total = props.slices.reduce((sum, slice) => sum + slice.kwh, 0);
    return total > 0 ? formatQuantity(total, 'energy') : '—';
  });
  const gradient = computed(() => {
    if (!rows.value.length) return 'conic-gradient(var(--nh-surface-2) 0 100%)';
    return `conic-gradient(${rows.value.map((row) => `${row.color} ${row.start}% ${row.end}%`).join(', ')})`;
  });
  const ariaLabel = computed(() => {
    if (!props.slices.length) return 'No measured consumption from included counters in this period.';
    return `Consumption by sensor: ${rows.value
      .map((row) => `${row.label} ${row.valueText}, ${row.shareText}${row.partial ? ', partial' : ''}`)
      .join('; ')}. Total ${totalText.value}.`;
  });
</script>

<template>
  <div v-if="!slices.length" class="nh-power-ring-empty">
    <p role="status">No positive observed consumption from included counters in this period.</p>
  </div>
  <div v-else class="nh-power-ring">
    <div class="nh-power-ring-visual" role="img" :aria-label="ariaLabel" :style="{ background: gradient }">
      <div class="nh-power-ring-hole">
        <strong>{{ totalText }}</strong>
        <span>Observed</span>
      </div>
    </div>
    <ul class="nh-power-ring-legend" aria-label="Consumption shares">
      <li v-for="row in rows" :key="row.key">
        <span class="nh-power-ring-color" :style="{ background: row.color }" aria-hidden="true" />
        <span class="nh-power-ring-copy">
          <b>{{ row.label }}</b>
          <small>{{ row.valueText }} · {{ row.shareText }}<template v-if="row.partial"> · Partial coverage</template></small>
        </span>
      </li>
    </ul>
  </div>
</template>

<style scoped>
  .nh-power-ring {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 1rem;
    min-width: 0;
  }
  .nh-power-ring-empty p {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
  }
  .nh-power-ring-visual {
    flex: 0 0 auto;
    width: 9.5rem;
    height: 9.5rem;
    border-radius: 50%;
    display: grid;
    place-items: center;
    position: relative;
  }
  .nh-power-ring-hole {
    width: 62%;
    height: 62%;
    border-radius: 50%;
    background: var(--nh-surface);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    text-align: center;
    gap: 0.1rem;
    min-width: 0;
    padding: 0.25rem;
  }
  .nh-power-ring-hole strong {
    font-size: 0.85rem;
    font-weight: 700;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .nh-power-ring-hole span {
    color: var(--nh-text-muted);
    font-size: 0.64rem;
  }
  .nh-power-ring-legend {
    list-style: none;
    margin: 0;
    padding: 0;
    flex: 1 1 12rem;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .nh-power-ring-legend li {
    display: flex;
    align-items: flex-start;
    gap: 0.45rem;
    min-width: 0;
  }
  .nh-power-ring-color {
    width: 0.65rem;
    height: 0.65rem;
    border-radius: 2px;
    margin-top: 0.25rem;
    flex: none;
  }
  .nh-power-ring-copy {
    display: flex;
    flex-direction: column;
    min-width: 0;
    gap: 0.08rem;
  }
  .nh-power-ring-copy b {
    font-size: 0.78rem;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .nh-power-ring-copy small {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  @media (max-width: 420px) {
    .nh-power-ring {
      flex-direction: column;
      align-items: stretch;
    }
    .nh-power-ring-visual {
      align-self: center;
      width: 8.5rem;
      height: 8.5rem;
    }
  }
</style>
