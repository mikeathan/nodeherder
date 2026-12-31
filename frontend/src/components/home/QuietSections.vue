<script setup lang="ts">
  /*
   * Read-only Rooms view: one open section per Home section on the shared measured block grid.
   * Same DOM order, column rule and row spans as Edit layout so switching modes never moves a
   * block. No enclosing room panel; the heading and card grid are the section.
   */
  import { computed } from 'vue';
  import { homeCardTitle } from '@/domain/home/cards';
  import { quietBlockClasses } from '@/domain/home/quiet';
  import { quietIsStale } from '@/domain/home/quietReading';
  import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
  import { findDevice, presentationStatusOf } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import type { HomeBlock } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { sectionIconPath } from '@/components/ui/icons';
  import QuietSectionCards from './QuietSectionCards.vue';
  import { useHomeGrid } from '@/composables/home/useHomeGrid';

  const props = defineProps<{
    blocks: readonly HomeBlock[];
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    sourceError?: string | null;
  }>();
  defineEmits<{ focus: [blockId: string] }>();
  const now = useNow();
  const gridChanges = computed(() =>
    props.blocks.map((block) => `${block.id}:${block.cards.map((card) => card.id).join(',')}`).join('|')
  );
  const gridRoot = useHomeGrid(gridChanges);

  /** Count each section's stale/not-reporting device readings with the card's own classification. */
  const staleCounts = computed(() => {
    const counts = new Map<string, number>();
    for (const block of props.blocks) {
      let stale = 0;
      for (const card of block.cards) {
        if (card.kind !== 'device') continue;
        const device = findDevice(card.device_id);
        if (!device || !device.exposes[card.expose]) continue;
        const presentation = presentationStatusOf(device, now.value);
        const freshness = reportFreshness(device.last_seen, now.value, freshnessPolicy(device));
        if (quietIsStale(presentation, freshness)) stale++;
      }
      counts.set(block.id, stale);
    }
    return counts;
  });
</script>

<template>
  <div ref="gridRoot" class="q-board-root">
    <div class="nh-areas q-board">
      <div
        v-for="block in blocks"
        :key="block.id"
        class="nh-home-block"
        :class="quietBlockClasses(block)"
        :data-home-block="block.id">
        <div class="nh-home-block-content">
          <section
            class="q-section nh-area"
            :data-area="block.name"
            :data-home-block="block.id"
            :aria-labelledby="block.name ? `quiet-${block.id}` : undefined"
            :aria-label="block.name ? undefined : homeCardTitle(block.cards[0], sources)">
            <header class="q-section-head nh-area-head">
              <button
                type="button"
                class="q-section-trigger"
                :aria-label="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                :title="`Focus ${block.name || homeCardTitle(block.cards[0], sources)}`"
                @click="$emit('focus', block.id)"></button>
              <span class="q-section-mark" aria-hidden="true"><UiIcon :path="sectionIconPath(block.icon)" /></span>
              <h2 v-if="block.name" :id="`quiet-${block.id}`">{{ block.name }}</h2>
              <span v-else class="q-standalone-title">{{ homeCardTitle(block.cards[0], sources) }}</span>
              <span class="q-count">{{ block.cards.length }} {{ block.cards.length === 1 ? 'reading' : 'readings' }}</span>
              <span class="q-section-right">
                <span v-if="staleCounts.get(block.id)" class="q-stale-badge">
                  <span class="q-stale-dot" aria-hidden="true"></span>{{ staleCounts.get(block.id) }} stale
                </span>
                <span class="q-section-hint" aria-hidden="true"><UiIcon name="chevronRight" /></span>
              </span>
            </header>
            <p v-if="!block.cards.length" class="q-empty">No readings yet. Use Edit layout to add some.</p>
            <QuietSectionCards v-else :block="block" :sources="sources" :source-error="sourceError" />
          </section>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
  .q-board {
    min-width: 0;
  }
  .q-section {
    min-width: 0;
  }
  .q-section-head {
    position: relative;
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-height: 1.55rem;
    margin-bottom: 0.6rem;
  }
  .q-section-head > :not(.q-section-trigger) {
    position: relative;
    z-index: 1;
    pointer-events: none;
  }
  .q-section-trigger {
    position: absolute;
    inset: -0.2rem -0.35rem;
    z-index: 0;
    padding: 0;
    border: 0;
    border-radius: var(--nh-radius-s);
    background: transparent;
    cursor: pointer;
  }
  .q-section-trigger:hover { background: var(--nh-accent-soft); }
  .q-section-trigger:focus-visible {
    outline: 2px solid var(--nh-accent);
    outline-offset: 2px;
  }
  .q-section-mark {
    display: inline-grid;
    place-items: center;
    width: 1.4rem;
    height: 1.4rem;
    flex: none;
    border-radius: var(--nh-radius-s);
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .q-section-mark :deep(.nh-ic) { width: 0.85rem; height: 0.85rem; }
  .q-section-head h2 {
    margin: 0;
    min-width: 0;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1rem;
    font-weight: 650;
    letter-spacing: -0.012em;
    line-height: 1.1;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .q-standalone-title {
    min-width: 0;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1rem;
    font-weight: 650;
    letter-spacing: -0.012em;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .q-count {
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    font-weight: 500;
    white-space: nowrap;
  }

  .q-section-right { margin-left: auto; display: flex; align-items: center; gap: 0.35rem; flex: none; }
  .q-stale-badge {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    height: 1.3rem;
    padding: 0 0.45rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-warn) 34%, var(--nh-border));
    border-radius: 999px;
    background: var(--nh-warn-soft);
    color: color-mix(in srgb, var(--nh-warn) 50%, var(--nh-text));
    font-size: 0.62rem;
    font-weight: 600;
    line-height: 1;
    white-space: nowrap;
  }
  .q-stale-dot {
    width: 5px;
    height: 5px;
    border-radius: 50%;
    background: currentColor;
    flex: none;
  }
  .q-section-hint {
    display: inline-grid;
    place-items: center;
    width: 1.35rem;
    height: 1.35rem;
    color: var(--nh-text-muted);
  }
  .q-section-hint :deep(.nh-ic) { width: 0.85rem; height: 0.85rem; }
  .q-section-head:hover .q-section-hint { color: var(--nh-accent-strong); }
  .q-section-head:has(.q-section-trigger:focus-visible) .q-section-hint { color: var(--nh-accent-strong); }
  @media (pointer: coarse) {
    .q-section-head { min-height: var(--nh-touch-h); }
  }
  .q-empty {
    margin: 0;
    padding: 0.85rem;
    border: var(--nh-border-w) dashed var(--nh-border);
    border-radius: var(--nh-radius-l);
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
</style>
