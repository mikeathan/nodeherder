<script setup lang="ts">
  /*
   * Session range-activity heatmap: time on the horizontal axis, estimated range bands on the
   * vertical axis. One BLE proxy measures signal strength only, so this deliberately does not
   * claim a 2D position; it makes movement across range bands visible over the current session.
   */
  import { computed } from 'vue';
  import type { ObservationActivityGrid } from '@/domain/observations/activity';

  const props = defineProps<{
    activity: ObservationActivityGrid;
  }>();

  const hasData = computed(() => props.activity.frameCount > 0 && props.activity.columns > 0);

  /** Opacity bucket for a cell, with zero staying fully transparent. */
  function cellOpacity(value: number): number {
    if (value <= 0 || props.activity.max <= 0) return 0;
    return Math.min(1, 0.18 + (value / props.activity.max) * 0.82);
  }

  function minutes(ms: number): string {
    const value = Math.max(0, Math.round(ms / 60000));
    return value === 0 ? '<1 min' : `${value} min`;
  }

  const spanLabel = computed(() => {
    if (!hasData.value) return '';
    return `${minutes(Math.max(0, props.activity.end - props.activity.start))} session`;
  });

  const gridStyle = computed(() => ({
    gridTemplateColumns: `repeat(${props.activity.columns}, minmax(0, 1fr))`,
  }));
</script>

<template>
  <figure class="observation-activity" aria-labelledby="observation-activity-title">
    <figcaption id="observation-activity-title" class="observation-activity__caption">
      <span class="observation-activity__title">Range activity</span>
      <span v-if="hasData" class="observation-activity__meta">
        {{ spanLabel }} · {{ activity.frameCount }} samples · each cell counts devices in that range band
      </span>
    </figcaption>

    <div v-if="!hasData" class="observation-activity__empty">
      Activity builds while this page is open. Range-band samples appear after the first snapshots.
    </div>

    <div v-else class="observation-activity__grid-wrap">
      <div class="observation-activity__axis-labels" aria-hidden="true">
        <span>far</span>
        <span>range</span>
        <span>near</span>
      </div>
      <div
        class="observation-activity__grid"
        role="img"
        :aria-label="`Range activity heatmap for the ${spanLabel}; rows are distance bands and columns are time`"
      >
        <div v-for="row in activity.rows" :key="row.bandId" class="observation-activity__row">
          <span class="observation-activity__label">{{ row.label }}</span>
          <span class="observation-activity__cells" :style="gridStyle">
            <span
              v-for="(count, column) in row.cells"
              :key="`${row.bandId}-${column}`"
              class="observation-activity__cell"
              :class="{ 'is-zero': count === 0 }"
              :style="count > 0 ? { opacity: cellOpacity(count) } : undefined"
              :title="`${row.label}: ${count} ${count === 1 ? 'device' : 'devices'}`"
            />
          </span>
        </div>
      </div>
    </div>
    <p class="observation-activity__note">
      Samples are kept in memory only and clear on reload. They show range-band activity, not a
      direction or a true 2D position.
    </p>
  </figure>
</template>

<style scoped>
  .observation-activity {
    margin: 0.75rem 0 0;
    padding: 0.65rem 0.75rem;
    border: 1px solid var(--nh-border);
    border-radius: 0.5rem;
    background: var(--nh-surface-2);
    min-width: 0;
  }

  .observation-activity__caption {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0.35rem 0.65rem;
    margin-bottom: 0.5rem;
  }

  .observation-activity__title {
    font-size: 0.8rem;
    font-weight: 600;
    color: var(--nh-text);
  }

  .observation-activity__meta {
    font-size: 0.7rem;
    color: var(--nh-text-muted);
  }

  .observation-activity__empty {
    font-size: 0.75rem;
    color: var(--nh-text-muted);
  }

  .observation-activity__grid-wrap {
    display: grid;
    grid-template-columns: 1.6rem minmax(0, 1fr);
    gap: 0.35rem;
    align-items: stretch;
  }

  .observation-activity__axis-labels {
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    font-size: 0.6rem;
    color: var(--nh-text-muted);
    text-align: center;
    line-height: 1.1;
  }

  .observation-activity__grid {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    min-width: 0;
  }

  .observation-activity__row {
    display: grid;
    grid-template-columns: 4.3rem minmax(0, 1fr);
    gap: 0.35rem;
    align-items: center;
  }

  .observation-activity__label {
    font-size: 0.65rem;
    color: var(--nh-text-muted);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }

  .observation-activity__cells {
    display: grid;
    gap: 1px;
    min-width: 0;
  }

  .observation-activity__cell {
    display: block;
    height: 0.65rem;
    border-radius: 1px;
    background: var(--nh-accent);
  }

  .observation-activity__cell.is-zero {
    background: var(--nh-surface);
  }

  .observation-activity__note {
    margin: 0.45rem 0 0;
    font-size: 0.65rem;
    line-height: 1.35;
    color: var(--nh-text-muted);
  }
</style>
